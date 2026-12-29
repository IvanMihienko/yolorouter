package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/yolorouter/yolorouter/internal/capability/modelname"
	"github.com/yolorouter/yolorouter/internal/protocols"
)

// Keep the fixtures self-contained: this file also runs on the pre-refresh tree.
const (
	refreshChatPath = "/v1/chat/completions"
	refreshText     = `{"model":"alias","messages":[{"role":"user","content":"hello"}]}`
	refreshFirst    = `data: {"id":"c1","model":"private","choices":[{"index":0,"delta":{"role":"assistant","content":"begin"}}]}` + "\n\n"
	refreshDelta    = `data: {"id":"c1","model":"private","choices":[{"index":0,"delta":{"content":"piece"}}]}` + "\n\n"
	refreshStop     = `data: {"id":"c1","model":"private","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":32,"total_tokens":39}}` + "\n\ndata: [DONE]\n\n"
)

func refreshPrepare(b *testing.B, in Ingress, cand Candidate) (Payload, *UpstreamCall) {
	p, rej := NewTextModality().Admit(b.Context(), in)
	if rej != nil {
		b.Fatal(rej.Message)
	}
	if v := p.Supports(cand); !v.OK {
		b.Fatal(v.Reason)
	}
	call, err := p.PrepareUpstream(cand)
	if err != nil {
		b.Fatal(err)
	}
	return p, call
}

func BenchmarkRefreshRequest(b *testing.B) {
	// Synthetic base64, not a decodable movie. Exercise the manifest and both
	// wire formats without introducing a file, URL fetch or media codec.
	video := strings.Repeat("VklE", 16384)
	mixed := `{"model":"alias","messages":[{"role":"user","content":[` +
		`{"type":"text","text":"hello"},{"type":"video_url","video_url":{"url":"data:video/mp4;base64,` + video + `"}},` +
		`{"type":"file","file":{"filename":"note.pdf","file_data":"data:application/pdf;base64,UERG"}},` +
		`{"type":"input_audio","input_audio":{"data":"V0FW","format":"wav"}}]}]}`
	for _, tc := range []struct {
		name, body string
		out        protocols.ProtocolID
	}{
		{"TextChat", refreshText, protocols.ProtocolOpenAI},
		{"MixedChat", mixed, protocols.ProtocolOpenAI},
		{"MixedGemini", mixed, protocols.ProtocolGemini},
	} {
		b.Run(tc.name, func(b *testing.B) {
			in := Ingress{Protocol: protocols.ProtocolOpenAI, Path: refreshChatPath, ContentType: "application/json", Body: []byte(tc.body)}
			cand := Candidate{ProviderModelName: "private", EgressProtocol: tc.out, Passthrough: tc.out == in.Protocol}
			b.ReportAllocs()
			var call *UpstreamCall
			for b.Loop() {
				_, call = refreshPrepare(b, in, cand)
			}
			// Check the final result outside the timed loop, especially the large field.
			if !bytes.Contains(call.Body, []byte("hello")) {
				b.Fatal("missing text")
			}
			if cand.Passthrough {
				if call.Path != refreshChatPath || !bytes.Contains(call.Body, []byte(`"private"`)) {
					b.Fatal("wrong Chat request")
				}
			} else if call.Path != "/models/private:generateContent" {
				b.Fatal("wrong Gemini path")
			}
			if tc.body == mixed {
				rest := string(call.Body)
				for _, part := range []string{video, "UERG", "V0FW"} {
					var ok bool
					_, rest, ok = strings.Cut(rest, part)
					if !ok {
						b.Fatal("missing or reordered attachment")
					}
				}
			}
		})
	}
	b.Run("MixedScanOnly", func(b *testing.B) {
		body := []byte(mixed)
		b.ReportAllocs()
		for b.Loop() {
			m, err := scanInput(protocols.ProtocolOpenAI, body, 0)
			if err != nil || len(m) != 3 {
				b.Fatalf("manifest: %d parts, %v", len(m), err)
			}
		}
	})
}

// The first event is a complete flushed SSE frame, not a header, first
// Write or upstream byte. Both fixtures start with data (no heartbeat).
type refreshRecorder struct {
	*httptest.ResponseRecorder
	first time.Time
	ack   chan<- struct{}
}

func (w *refreshRecorder) Flush() {
	w.ResponseRecorder.Flush()
	if w.first.IsZero() && bytes.Contains(w.Body.Bytes(), []byte("\n\n")) && bytes.Contains(w.Body.Bytes(), []byte("data: ")) {
		w.first = time.Now()
		if w.ack != nil {
			w.ack <- struct{}{}
		}
	}
}

// The recorder has no socket that could stall or need a write deadline.
func (*refreshRecorder) SetWriteDeadline(time.Time) error { return nil }

// One outstanding request. Do not release the tail until the gateway has
// flushed the first event downstream. Client timeout bounds a buffering bug.
func refreshUpstream(b *testing.B, tail string, ack <-chan struct{}) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.URL.Path != refreshChatPath ||
			!bytes.Contains(body, []byte(`"model":"private"`)) || !bytes.Contains(body, []byte(`"stream":true`)) ||
			!bytes.Contains(body, []byte("hello")) {
			http.Error(w, "unexpected upstream request", http.StatusBadRequest)
			return
		}
		// Give both scanners an EOF with the last bytes, even if one stops
		// at the terminal frame instead of reading again. Allow keep-alive.
		w.Header().Set("Content-Length", strconv.Itoa(len(refreshFirst)+len(tail)))
		w.Header().Set("Content-Type", "text/event-stream")
		if _, err := io.WriteString(w, refreshFirst); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-ack:
			_, _ = io.WriteString(w, tail)
		case <-r.Context().Done():
		}
	}))
	b.Cleanup(s.Close)
	return s
}

type refreshRoute struct {
	name, path, terminal string
	proto                protocols.ProtocolID
}

func BenchmarkRefreshDelivery(b *testing.B) {
	for _, route := range []refreshRoute{
		{"ChatToChat", refreshChatPath, "data: [DONE]\n\n", protocols.ProtocolOpenAI},
		{"MessagesToChat", "/v1/messages", "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", protocols.ProtocolClaude},
	} {
		for _, mode := range []string{"JSON", "SSE", "LoopbackSSE"} {
			b.Run(route.name+"/"+mode, func(b *testing.B) {
				benchmarkRefreshRoute(b, route, mode)
			})
		}
	}
}

func benchmarkRefreshRoute(b *testing.B, route refreshRoute, mode string) {
	stream := mode != "JSON"
	body := refreshText
	if route.proto == protocols.ProtocolClaude {
		body = `{"max_tokens":64,` + body[1:]
	}
	if stream {
		body = `{"stream":true,` + body[1:]
	}
	in := Ingress{Protocol: route.proto, Path: route.path, Body: []byte(body), ContentType: "application/json"}
	cand := Candidate{EgressProtocol: protocols.ProtocolOpenAI, Passthrough: route.proto == protocols.ProtocolOpenAI, ProviderModelName: "private"}
	engine := gin.New()
	svc := &Service{}
	RegisterResponseCodecWrapper(svc, modelname.New(), StageModelName, func(e *Exchange) modelname.View { return e })
	text := "begin" + strings.Repeat("piece", 31)
	tail := strings.Repeat(refreshDelta, 31) + refreshStop
	wire, mime := refreshFirst+tail, "text/event-stream"
	if !stream {
		wire = `{"id":"c1","model":"private","choices":[{"index":0,"message":{"role":"assistant","content":"` + text + `"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":32,"total_tokens":39}}`
		mime = "application/json"
	}
	var ack chan struct{}
	var url string
	if mode == "LoopbackSSE" {
		ack = make(chan struct{}, 1)
		url = refreshUpstream(b, tail, ack).URL
	}
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	b.Cleanup(client.CloseIdleConnections)
	var first, total time.Duration
	b.ReportAllocs()
	for b.Loop() {
		start := time.Now()
		p, call := refreshPrepare(b, in, cand)
		w := &refreshRecorder{ResponseRecorder: httptest.NewRecorder(), ack: ack}
		c := gin.CreateTestContextOnly(w, engine)
		c.Request = httptest.NewRequestWithContext(b.Context(), http.MethodPost, route.path, nil)
		rc := &Exchange{ingress: in.Protocol, originalModel: p.Routing().Model, isStream: stream}
		tools, release := svc.newDeliveryTools(c, rc, TransferLimits{}, stream)
		var resp *http.Response
		if url == "" {
			resp = &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {mime}}, Body: io.NopCloser(strings.NewReader(wire))}
		} else {
			var err error
			resp, err = client.Post(url+call.Path, call.ContentType, bytes.NewReader(call.Body))
			if err != nil || resp.StatusCode != http.StatusOK {
				b.Fatalf("loopback POST: %v, %v", resp, err)
			}
		}
		d := p.Deliver(tools, resp)
		release()
		total += time.Since(start)
		out := w.Body.Bytes()
		if !d.Complete || w.Code != 200 || d.Usage == nil || d.Usage.Prompt != 7 || d.Usage.Completion != 32 ||
			!bytes.Contains(out, []byte(`"alias"`)) || bytes.Contains(out, []byte("private")) {
			b.Fatalf("invalid delivery: %+v, %s", d, out)
		}
		if stream {
			if w.first.IsZero() || !bytes.HasSuffix(out, []byte(route.terminal)) ||
				bytes.Count(out, []byte("begin")) != 1 || bytes.Count(out, []byte("piece")) != 31 {
				b.Fatalf("invalid stream: %s", out)
			}
			first += w.first.Sub(start)
		} else if !bytes.Contains(out, []byte(text)) {
			b.Fatal("incomplete JSON answer")
		}
	}
	if stream {
		b.ReportMetric(float64(first)/float64(b.N), "first-ns/op")
	}
	b.ReportMetric(float64(total)/float64(b.N), "total-ns/op")
}
