package gateway

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

// A read after the complete event would block on a persistent connection.
type afterTerminal struct{ read bool }

func (r *afterTerminal) Read([]byte) (int, error) {
	r.read = true
	return 0, errors.New("unexpected read past terminal")
}

func TestRefreshTerminalWithoutEOF(t *testing.T) {
	const caller = `{"model":"lab","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	for _, tc := range []struct{ name, wire string }{
		{"single", `data: {"model":"private","choices":[{"delta":{"content":"hi"}}]}`},
		{"multiline", `data: {"model":"private",` + "\r\n" + `data: "choices":[{"delta":{"content":"hi"}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tail := new(afterTerminal)
			wire := tc.wire + "\r\n\r\n" + `data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":4}}` + "\n\ndata:[DONE]\n\n"
			resp := upstreamStream(t, "")
			resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(wire), tail))
			got := runStream(t, protocols.ProtocolOpenAI, protocols.ProtocolOpenAI, true, "/v1/chat/completions", caller, resp)
			if tail.read || strings.Count(got.clientBody, "[DONE]") != 1 || !strings.HasSuffix(got.clientBody, "data: [DONE]\n\n") || !strings.Contains(got.clientBody, `"model":"lab"`) || strings.Contains(got.clientBody, "private") || got.completionSeen != 4 {
				t.Errorf("read=%v body=%q completion=%d", tail.read, got.clientBody, got.completionSeen)
			}
		})
	}
}
