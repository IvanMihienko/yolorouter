package providerclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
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
				if _, err := fmt.Fprintf(w, "data: %s\n\n", tc.stream); err != nil {
					t.Errorf("write fixture: %v", err)
				}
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
func TestFingerprintReadFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"deadline after headers", context.DeadlineExceeded, "timeout"},
		{"abrupt EOF", io.ErrUnexpectedEOF, "truncated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w := io.Pipe()
			defer func() {
				if err := r.Close(); err != nil {
					t.Errorf("close fixture: %v", err)
				}
			}()
			if err := w.CloseWithError(tc.err); err != nil {
				t.Fatal(err)
			}
			partial := strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"42\"}}]}\n\n")
			got := readFingerprintStream(io.MultiReader(partial, r), chat.NewStreamDecoder())
			if got.Finish != tc.want || got.Text != "" {
				t.Fatalf("finish=%s, want %s; partial bytes=%d", got.Finish, tc.want, len(got.Text))
			}
		})
	}
}
