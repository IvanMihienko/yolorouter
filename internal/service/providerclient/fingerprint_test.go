package providerclient

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

func TestFingerprintTransport(t *testing.T) {
	for _, tc := range []struct {
		proto                protocols.ProtocolID
		path, stream, finish string
	}{
		{protocols.ProtocolOpenAI, "/v1/chat/completions", `{"choices":[{"delta":{"content":"42"},"finish_reason":"stop"}]}`, "stop"},
		{protocols.ProtocolClaude, "/v1/messages", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"42"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}

data: {"type":"message_stop"}`, "stop"},
		{protocols.ProtocolResponses, "/v1/responses", `{"type":"response.output_text.delta","delta":"42"}

data: {"type":"response.completed","response":{"status":"completed"}}`, "stop"},
		{protocols.ProtocolGemini, "/v1beta/models/model:streamGenerateContent?alt=sse", `{"candidates":[{"content":{"parts":[{"text":"42"}]},"finishReason":"STOP"}]}`, "stop"},
		{protocols.ProtocolOpenAI, "/v1/chat/completions", `{"choices":[{"delta":{"content":"42"},"finish_reason":"length"}]}`, "length"},
		{protocols.ProtocolOpenAI, "/v1/chat/completions", `{"choices":[{"delta":{"content":"42"}}]}`, "incomplete"},
		{protocols.ProtocolOpenAI, "/v1/chat/completions", `{"error":{"message":"private"}}`, "stream_error"},
	} {
		t.Run(string(tc.proto)+tc.finish, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if r.URL.RequestURI() != tc.path || json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Errorf("bad path: %s", r.URL.RequestURI())
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\n", tc.stream)
			}))
			defer srv.Close()
			c := NewHTTPProviderClient(true, nil)
			out := c.FingerprintSample(t.Context(), tc.proto, srv.URL+"/v1", "fixture", "model", "test")
			if out.Finish != tc.finish || out.Status != 200 || (tc.finish == "stop" && out.Text != "42") {
				t.Errorf("unexpected result: %+v", out)
			}
		})
	}
}
