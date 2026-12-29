package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/yolorouter/yolorouter/internal/fact"
	"github.com/yolorouter/yolorouter/internal/model"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

const sseFirst = `data: {"id":"c","model":"private","choices":[{"delta":{"content":"first"}}]}` + "\n\n"

func TestSSEGatewayDataFields(t *testing.T) {
	const done = "data: [DONE]\n\n"
	const good = "data:\ndata\n" + `data:{"model":"private",` + "\ndata: \n: ping\n" + `data: "choices":[{"delta":{"content":"β\nok"}}]}` + "\ndata:\n\n"
	const usage = `data:{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":3,"total_tokens":15}}`
	for _, route := range []struct {
		name                   string
		ingress                protocols.ProtocolID
		path, caller, terminal string
	}{
		{"native", protocols.ProtocolOpenAI, "/v1/chat/completions", streamCaller(true), done},
		{"translated", protocols.ProtocolClaude, "/v1/messages", `{"model":"ext","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, "event: message_stop"},
	} {
		for _, tc := range []struct{ name, event string }{
			{"between tokens", good},
			{"inside string", `data:{"model":"private","choices":[{"delta":{"content":"abc` + "\ndata:\ndata:def\"}}]}\n\n"},
			{"inside number", strings.Replace(usage, "12", "1\ndata:2", 1) + "\n\n"},
			{"incomplete", "data:{\"choices\":[\n\n"},
			{"usage fragment", "data:{\ndata:\n" + usage + "\n\n"},
			{"two objects", "data:{}\n" + usage + "\n\n"},
			{"terminal fragment", "data:{\n" + done},
			{"inline error", `data:{"error":{"message":"failed","type":"server_error"}}` + "\n\n"},
		} {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				wire := strings.ReplaceAll(sseFirst+tc.event+done, "\n", "\r\n")
				tail := new(afterTerminal)
				resp := upstreamStream(t, "")
				resp.Body = io.NopCloser(io.MultiReader(iotest.OneByteReader(strings.NewReader(wire)), tail))
				got := runStream(t, route.ingress, protocols.ProtocolOpenAI, route.ingress == protocols.ProtocolOpenAI, route.path, route.caller, resp)
				d := got.delivery
				if tail.read || got.captured != got.clientBody || !strings.Contains(got.clientBody, "first") || strings.Contains(got.clientBody, "private") || d.Usage != nil || !d.Committed || d.Verdict != fact.VerdictSettled {
					t.Errorf("read past terminal=%v delivery=%+v body=%q", tail.read, d, got.clientBody)
				}
				if tc.event == good {
					requireDelivered(t, got)
					if !strings.Contains(got.clientBody, `β\nok`) || !strings.Contains(got.clientBody, `"model":"ext"`) || strings.Count(got.clientBody, route.terminal) != 1 {
						t.Errorf("unexpected successful body: %q", got.clientBody)
					}
				} else if d.Complete || d.Fault != fact.FaultUpstream || !strings.Contains(got.clientBody, `"error"`) || strings.Contains(got.clientBody, "abcdef") || strings.Contains(got.clientBody, "message_stop") {
					t.Errorf("malformed or failed event: delivery=%+v body=%q", d, got.clientBody)
				}
			})
		}
	}
}

// Exercise the real attempt, idle reader, stream delivery and final request
// log. Only the transport is synthetic. Pings arrive faster than either read
// timeout, so only the absolute attempt budget can end a stalled stream.
func TestSSEGatewayHeartbeatBudget(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		finish       bool
		status       int
		reason       string
	}{
		{"only comments", "", false, http.StatusBadGateway, "all_candidates_failed"},
		{"stalled after data", sseFirst, false, http.StatusOK, "stream_partial"},
		{"terminal without EOF", sseFirst, true, http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db := testutil.NewSQLiteDB(t)
				cfg := testGatewayConfig()
				cfg.HeaderTimeout, cfg.FirstByteTimeout, cfg.BodyIdleTimeout = 2*time.Second, 2*time.Second, 2*time.Second
				cfg.AttemptTimeout, cfg.RequestTimeout = 5500*time.Millisecond, 10*time.Second
				prior := videoTasks
				defer func() { videoTasks = prior }()
				svc := newSvcWithGateway(t, db, cfg)
				provider := createProvider(t, db, "heartbeat", "https://heartbeat.invalid")
				createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", "lab", 1, true)
				m := createModelAndCandidate(t, db, provider, "ext", "private", true, true, 1)
				key := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
				c, w := newCtx([]byte(streamCaller(true)))
				calls := 0
				svc.client.httpClient.Transport = createTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					r, writer := io.Pipe()
					go sendHeartbeats(req.Context(), writer, tc.prefix, tc.finish)
					resp := upstreamStream(t, "")
					resp.Body = r
					return resp, nil
				})
				start := time.Now()
				svc.Handle(c, key)
				want := cfg.AttemptTimeout
				if tc.finish {
					want = 4 * time.Second
				}
				if elapsed := time.Since(start); elapsed != want {
					t.Errorf("elapsed=%v want=%v", elapsed, want)
				}
				var row model.RequestLog
				if err := db.First(&row).Error; err != nil {
					t.Fatal(err)
				}
				reason := ""
				if row.FailReason != nil {
					reason = *row.FailReason
				}
				body := w.Body.String()
				if calls != 1 || row.Attempts != 1 || w.Code != tc.status || row.StatusCode != tc.status || row.CostMicros != 0 || row.InputTokens != 0 || row.OutputTokens != 0 || !strings.HasPrefix(reason, tc.reason) {
					t.Fatalf("calls=%d attempts=%d HTTP=%d recorded=%d reason=%q cost=%d tokens=%d/%d", calls, row.Attempts, w.Code, row.StatusCode, reason, row.CostMicros, row.InputTokens, row.OutputTokens)
				}
				if tc.prefix == "" {
					if strings.Contains(body, ": heartbeat") || strings.Contains(body, "[DONE]") || !strings.Contains(body, `"error"`) {
						t.Fatalf("comments committed a stream: %q", body)
					}
					return
				}
				if !strings.Contains(body, "first") || strings.Count(body, "[DONE]") != 1 {
					t.Fatalf("unexpected client stream: %q", body)
				}
				if tc.finish {
					if reason != "" || strings.Contains(body, `"error"`) {
						t.Fatalf("terminal failed: %q %q", reason, body)
					}
				} else if !strings.Contains(reason, context.DeadlineExceeded.Error()) || strings.Count(body, ": heartbeat") != 5 || strings.Count(body, "upstream_error") != 1 {
					t.Fatalf("wrong midstream settlement: %q %q", reason, body)
				}
			})
		})
	}
}

func sendHeartbeats(ctx context.Context, w *io.PipeWriter, prefix string, finish bool) {
	defer func() { _ = w.Close() }()
	if prefix != "" {
		if _, err := io.WriteString(w, prefix); err != nil {
			return
		}
	}
	for i := 1; i <= 8; i++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		if finish && i == 4 {
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			<-ctx.Done() // keep the transport open past completion
			return
		}
		if _, err := io.WriteString(w, ": heartbeat\r\n\r\n"); err != nil {
			return
		}
	}
}
