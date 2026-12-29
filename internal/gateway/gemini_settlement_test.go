package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yolorouter/yolorouter/internal/model"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

// The SSE envelopes are complete JSON even when the tool argument is not.
func messagesToolStream(reason string, fragments ...string) string {
	var wire strings.Builder
	event := func(kind, fields string) {
		fmt.Fprintf(&wire, "event: %s\ndata: {\"type\":%q%s}\n\n", kind, kind, fields)
	}
	event("message_start", `,"message":{"id":"m","model":"private","role":"assistant","content":[],"usage":{"input_tokens":11}}`)
	event("content_block_start", `,"index":0,"content_block":{"type":"tool_use","id":"call_a","name":"lookup","input":{}}`)
	for _, fragment := range fragments {
		event("content_block_delta", fmt.Sprintf(`,"index":0,"delta":{"type":"input_json_delta","partial_json":%q}`, fragment))
	}
	event("content_block_stop", `,"index":0`)
	if reason != "" {
		event("message_delta", fmt.Sprintf(`,"delta":{"stop_reason":%q},"usage":{"output_tokens":7}`, reason))
		event("message_stop", "")
	}
	return wire.String()
}

func TestGeminiSettlementRelay(t *testing.T) {
	for _, tc := range []struct {
		name, reason, finish string
		fragments            []string
	}{
		{"split object", "tool_use", "STOP", []string{`{"n":`, `1}`}},
		{"literal in arguments", "tool_use", "STOP", []string{`{"note":"MALFORMED_FUNCTION_CALL"}`}},
		{"no arguments", "tool_use", "STOP", nil},
		{"incomplete", "tool_use", "", []string{`{"n":`}},
		{"late junk", "tool_use", "", []string{`{}`, `extra`}},
		{"length", "max_tokens", "MAX_TOKENS", []string{`{"n":`}},
		{"filtered", "refusal", "SAFETY", []string{`{"n":`}},
		{"premature EOF", "", "", []string{`{"n":`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := new(stubClient)
			resp := upstreamStream(t, messagesToolStream(tc.reason, tc.fragments...))
			finished := 0
			usage, err := protocols.IRStreamRelayFor(protocols.ProtocolClaude, w, resp, claude.NewStreamDecoder(), gemini.NewStreamEncoder(), nil, nil,
				func(string, bool, bool) { finished++ })
			body := w.received.String()
			if tc.reason != "" {
				require.NotNil(t, usage)
				require.Equal(t, 11, usage.PromptTokens)
				require.Equal(t, 7, usage.CompletionTokens)
				require.Equal(t, 18, usage.TotalTokens)
			}
			if tc.finish == "" {
				require.Errorf(t, err, "onFinish=%d body=%s", finished, body)
				require.NotErrorIs(t, err, protocols.ErrClientWrite)
				require.Zero(t, finished)
				require.NotContains(t, body, `"finishReason"`)
				require.Equal(t, tc.name == "late junk", w.Committed())
				if tc.reason == "" {
					require.ErrorContains(t, err, "ended before completion")
				} else {
					require.ErrorContains(t, err, "malformed upstream function call")
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, finished)
			require.Equal(t, 1, strings.Count(body, `"finishReason"`))
			require.Equal(t, 1, strings.Count(body, `"usageMetadata"`))
			require.Contains(t, body, `"finishReason":"`+tc.finish+`"`)
			require.Contains(t, body, `"totalTokenCount":18`)
		})
	}
}

func TestGeminiSettlementGateway(t *testing.T) {
	for _, tc := range []struct {
		name      string
		fragments []string
		status    int
	}{
		{"valid", []string{`{"n":`, `1}`}, http.StatusOK},
		{"uncommitted", []string{`{"n":`}, http.StatusBadGateway},
		{"committed", []string{`{"n":1}`, `extra`}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req struct {
					Model  string
					Stream bool
					Tools  []struct{ Name string }
				}
				if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" || json.NewDecoder(r.Body).Decode(&req) != nil ||
					req.Model != "private" || !req.Stream || len(req.Tools) != 1 || req.Tools[0].Name != "lookup" {
					t.Error("expected a streaming Messages request with the mapped model and tool")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, messagesToolStream("tool_use", tc.fragments...))
			}))
			defer upstream.Close()
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			provider := createAnthropicProvider(t, db, "messages", upstream.URL)
			createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", "lab", 1, true)
			m := createModelAndCandidate(t, db, provider, "ext", "private", true, true, 1)
			grant := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
			c, w := newCtxPath("/v1beta/models/ext:streamGenerateContent", []byte(`{
				"contents":[{"role":"user","parts":[{"text":"lookup"}]}],
				"tools":[{"functionDeclarations":[{"name":"lookup","parameters":{"type":"OBJECT","properties":{"n":{"type":"INTEGER"}}}}]}]
			}`))
			svc.Handle(c, grant)
			require.EqualValues(t, 1, calls.Load())
			var row model.RequestLog
			require.NoError(t, db.First(&row).Error)
			require.Equal(t, 1, row.Attempts)
			require.NotNil(t, row.AttemptsDetail)
			var attempts []AttemptRecord
			require.NoError(t, json.Unmarshal([]byte(*row.AttemptsDetail), &attempts))
			require.Len(t, attempts, 1)
			body := w.Body.String()
			require.Equal(t, http.StatusOK, attempts[0].StatusCode)
			require.Equal(t, tc.status, w.Code)
			require.Equal(t, tc.status, row.StatusCode)
			require.NotContains(t, body, "private")
			if tc.status == http.StatusOK {
				require.Contains(t, body, `"modelVersion":"ext"`)
				require.Equal(t, 1, strings.Count(body, `"functionCall"`))
				require.Contains(t, body, `"args":{"n":1}`)
				require.Equal(t, 11, row.InputTokens)
				require.Equal(t, 7, row.OutputTokens)
			}
			if tc.name == "valid" {
				require.Equal(t, AttemptSuccess, attempts[0].Outcome)
				require.Nil(t, row.FailReason)
				require.Equal(t, 1, strings.Count(body, `"finishReason"`))
				require.Contains(t, body, `"finishReason":"STOP"`)
				require.NotContains(t, body, `"error"`)
				return
			}
			require.Equal(t, AttemptServerError, attempts[0].Outcome)
			require.NotNil(t, row.FailReason)
			require.Equal(t, 1, strings.Count(body, `"error"`))
			require.Contains(t, body, `"status":"INTERNAL"`)
			require.NotContains(t, body, "[DONE]")
			require.NotContains(t, body, `"finishReason"`)
			if tc.name == "committed" {
				require.Contains(t, *row.FailReason, "stream_partial")
				require.Contains(t, body, `data: {"error":{"code":500`)
			} else {
				require.Contains(t, body, `"code":502`)
				require.NotContains(t, body, `"functionCall"`)
				require.Zero(t, row.CostMicros)
			}
		})
	}
}
