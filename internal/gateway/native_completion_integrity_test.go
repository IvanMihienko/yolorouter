package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yolorouter/yolorouter/internal/protocols"
)

func TestNativeCompletionIntegrity(t *testing.T) {
	t.Run("Messages tool must stay closed", func(t *testing.T) {
		const block = `data: {"type":"message_start","message":{"id":"m","model":"lab","usage":{"input_tokens":11}}}` + "\n\n" +
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"empty","input":{}}}` + "\n\n" +
			`data: {"type":"content_block_stop","index":0}` + "\n\n"
		const late = `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{}"}}` + "\n\n"
		const stop = `data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}` + "\n\n" + `data: {"type":"message_stop"}` + "\n\n"
		for _, tc := range []struct {
			name, extra string
			complete    bool
		}{{"valid", "", true}, {"late", late, false}} {
			t.Run(tc.name, func(t *testing.T) {
				got := runStream(t, protocols.ProtocolClaude, protocols.ProtocolClaude, true, "/v1/messages", r08Messages, upstreamStream(t, block+tc.extra+stop))
				require.Equal(t, tc.complete, got.delivery.Complete)
				if !tc.complete {
					require.NotContains(t, got.clientBody, `"type":"message_stop"`)
					require.Equal(t, 1, strings.Count(got.clientBody, `"type":"error"`))
				}
			})
		}
	})
	t.Run("Responses timeout after terminal data", func(t *testing.T) {
		const tail = `data: {"type":"response.completed","response":{"id":"r","status":"completed","output":[],"usage":{"input_tokens":8,"output_tokens":4,"total_tokens":12}}}` + "\n"
		got := runStream(t, protocols.ProtocolResponses, protocols.ProtocolResponses, true, "/v1/responses", r08Responses, upstreamStreamThatBreaks(t, r08Text+tail, context.DeadlineExceeded))
		require.False(t, got.delivery.Complete)
		var types []string
		for _, frame := range strings.Split(strings.TrimSpace(got.clientBody), "\n\n") {
			var lines []string
			for _, line := range strings.Split(frame, "\n") {
				if strings.HasPrefix(line, "data:") {
					lines = append(lines, strings.TrimSpace(line[5:]))
				}
			}
			if len(lines) == 0 {
				continue
			}
			var event struct {
				Type string `json:"type"`
			}
			require.NoError(t, json.Unmarshal([]byte(strings.Join(lines, "\n")), &event))
			types = append(types, event.Type)
		}
		require.Equal(t, []string{"response.output_text.delta", "error"}, types)
	})
}
