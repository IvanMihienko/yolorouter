package protocols_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

// Unlike a decoder fed individual events by hand, a live relay must not
// wait for a second terminal or settle differently with TCP coalescing.
func TestSSEResponsesDefinitiveUsage(t *testing.T) {
	const start = "event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_1","model":"lab","status":"in_progress"}}` + "\n\n" +
		"event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"hello"}` + "\n\n"
	const counts = `"input_tokens":1000,"output_tokens":50,"total_tokens":1050`
	const details = `,"input_tokens_details":{"cached_tokens":256},"output_tokens_details":{"reasoning_tokens":32}`
	terminal := func(kind, usage string) string {
		return "event: " + kind + "\r\n" + `data: {"type":"` + kind + `","response":{"id":"resp_1","status":"completed",` + "\r\ndata:\r\n" + `data: "usage":{` + usage + `}}}` + "\r\n\r\n"
	}
	for _, tc := range []struct {
		name, first, tail string
		cache, reasoning  int
	}{
		{"enrichment only after completion", terminal("response.completed", counts), terminal("response.done", counts+details), 0, 0},
		{"details on definitive terminal", terminal("response.completed", counts+details), terminal("response.done", counts), 256, 32},
	} {
		for _, buffered := range []bool{false, true} {
			name, wire, late := "separate", start+tc.first, tc.tail
			if buffered {
				name, wire, late = "coalesced", wire+late, ""
			}
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				tail := strings.NewReader(late + "unexpected read")
				remaining := tail.Len()
				resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(io.MultiReader(strings.NewReader(wire), tail))}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				enc := chat.NewStreamEncoder()
				enc.IncludeUsage = true
				finishes := 0
				u, err := protocols.IRStreamRelayFor(protocols.ProtocolResponses, protocols.NewGinClientWriter(c), resp, responses.NewStreamDecoder(), enc, nil, nil, func(string, bool, bool) { finishes++ })
				if err != nil || finishes != 1 || tail.Len() != remaining || u == nil || u.PromptTokens != 1000 || u.CompletionTokens != 50 || u.TotalTokens != 1050 || u.CacheReadTokens != tc.cache || u.ReasoningTokens != tc.reasoning {
					t.Fatalf("err=%v finishes=%d extra bytes read=%d usage=%+v", err, finishes, remaining-tail.Len(), u)
				}
				body := w.Body.String()
				if strings.Count(body, `"content":"hello"`) != 1 || strings.Count(body, `"usage":{`) != 1 || strings.Count(body, `"total_tokens":1050`) != 1 || strings.Count(body, `"finish_reason":"stop"`) != 1 || strings.Count(body, "[DONE]") != 1 {
					t.Errorf("unexpected client stream: %q", body)
				}
			})
		}
	}
}
