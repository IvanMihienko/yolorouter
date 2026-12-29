package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yolorouter/yolorouter/internal/fact"
	"github.com/yolorouter/yolorouter/internal/protocols"
)

func TestMessagesArgumentCompletion(t *testing.T) {
	const closeBlock = "event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n"
	for _, tc := range []struct {
		name, wire      string
		geminiCommitted bool
	}{
		{"partial", messagesToolStream("tool_use", `{"n":`), false},
		{"unclosed", strings.Replace(messagesToolStream("tool_use"), closeBlock, "", 1), false},
		{"unclosed object", strings.Replace(messagesToolStream("tool_use", `{"n":1}`), closeBlock, "", 1), true},
	} {
		for _, route := range []struct {
			name         string
			in           protocols.ProtocolID
			path, caller string
		}{
			{"messages", protocols.ProtocolClaude, "/v1/messages", r08Messages},
			{"chat", protocols.ProtocolOpenAI, "/v1/chat/completions", streamCaller(true)},
			{"responses", protocols.ProtocolResponses, "/v1/responses", r08Responses},
			{"gemini", protocols.ProtocolGemini, "/v1beta/models/lab:streamGenerateContent", `{"contents":[{"role":"user","parts":[{"text":"lookup"}]}]}`},
		} {
			t.Run(tc.name+"/"+route.name, func(t *testing.T) {
				got := runStream(t, route.in, protocols.ProtocolClaude, route.in == protocols.ProtocolClaude, route.path, route.caller, upstreamStream(t, tc.wire))
				require.Falsef(t, got.delivery.Complete, "false success: %s", got.clientBody)
				require.Equal(t, fact.FaultUpstream, got.delivery.Fault)
				require.Equal(t, 11, got.promptSeen)
				require.Equal(t, 7, got.completionSeen)
				if route.in == protocols.ProtocolGemini && !tc.geminiCommitted {
					require.False(t, got.delivery.Committed)
					require.Empty(t, got.clientBody)
					return
				}
				require.True(t, got.delivery.Committed)
				require.Equal(t, got.clientBody, got.captured)
				require.NotContains(t, got.clientBody, "private")
				require.NotContains(t, got.clientBody, "event: message_stop")
				errors, sentinels := 0, 0
				for _, line := range strings.Split(got.clientBody, "\n") {
					data, ok := strings.CutPrefix(line, "data:")
					if !ok {
						continue
					}
					if strings.TrimSpace(data) == "[DONE]" {
						require.Equal(t, protocols.ProtocolOpenAI, route.in)
						require.Equal(t, 1, errors, "Chat sentinel before recovery error")
						sentinels++
						continue
					}
					require.Zero(t, errors, "data after recovery error")
					var frame struct {
						Type    string
						Error   json.RawMessage
						Choices []struct {
							Finish *string `json:"finish_reason"`
						}
						Candidates []struct{ FinishReason string }
					}
					require.NoError(t, json.Unmarshal([]byte(data), &frame))
					require.NotContains(t, []string{"message_stop", "response.completed", "response.function_call_arguments.done", "response.output_item.done"}, frame.Type)
					for _, choice := range frame.Choices {
						require.Nil(t, choice.Finish)
					}
					for _, candidate := range frame.Candidates {
						require.Empty(t, candidate.FinishReason)
					}
					if frame.Type == "error" || frame.Error != nil {
						errors++
						require.Contains(t, data, streamErrorMessage(streamRequestID))
					}
				}
				require.Equal(t, 1, errors)
				if route.in == protocols.ProtocolOpenAI {
					require.Equal(t, 1, sentinels)
				}
			})
		}
	}
}
