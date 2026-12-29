package gateway

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
)

func TestTurnLayoutChatReasoning(t *testing.T) {
	// No opaque metadata: thinking belongs to the ordinary assistant layout.
	const call = `{"id":"a","type":"function","function":{"name":"lookup","arguments":"{}"}}`
	for _, tc := range []struct {
		name, field, thinking string
	}{
		{"absent", ``, ""},
		{"null", `,"reasoning_content":null`, ""},
		{"empty", `,"reasoning_content":""`, ""},
		{"whitespace", `,"reasoning_content":" "`, " "},
		{"nonempty", `,"reasoning_content":"plan"`, "plan"},
		{"escaped", `,"reasoning_content":"pl\u0061n"`, "plan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Member order on the wire is deliberately opposite to block order.
			message := `{"role":"assistant","tool_calls":[` + call + `],"content":"answer"` + tc.field + `}`
			req, err := (chat.RequestDecoder{}).DecodeRequest([]byte(`{"messages":[`+message+`]}`), "lab", false)
			require.NoError(t, err)
			require.Len(t, req.Messages, 1)
			var m map[string]any
			require.NoError(t, json.Unmarshal([]byte(message), &m))

			var want, got turnLayout
			var content []protocols.IRContentBlock
			if tc.thinking != "" {
				content = append(content, protocols.BlockThinking{Thinking: tc.thinking})
				_, ok := want.appendBlock('r', tc.thinking)
				require.True(t, ok)
			}
			content = append(content, protocols.BlockText{Text: "answer"})
			require.Equal(t, content, req.Messages[0].Content)
			require.Len(t, req.Messages[0].ToolCalls, 1)
			_, ok := want.appendBlock('s', "answer")
			require.True(t, ok)
			_, ok = want.appendBlock('t', signatureList(m["tool_calls"])[0])
			require.True(t, ok)
			require.True(t, got.chat(m))
			require.Equal(t, want.count, got.count)
			require.True(t, want.digest == got.digest, "expected thinking, then text, then tool call")
			require.Empty(t, got.parts)
		})
	}
}

func TestRefreshR05ChatReasoningContinuation(t *testing.T) {
	const start = `{"model":"lab","messages":[{"role":"user","content":"lookup"}`
	const call = `{"id":"a","type":"function","function":{"name":"lookup","arguments":"{}"},"extra_content":{"google":{"thought_signature":"c2ln"}}}`
	const message = `{"role":"assistant","reasoning_content":"plan","content":"checking","tool_calls":[` + call + `]}`
	const reply = `{"id":"chatcmpl_1","object":"chat.completion","model":"actual","choices":[{"index":0,"message":` + message + `,"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`
	const modelTurn = `{"role":"model","parts":[{"text":"plan","thought":true},{"text":"checking"},` + r05Part + `]}`
	for _, wire := range []string{"chat", "gemini"} {
		t.Run(wire, func(t *testing.T) {
			h := newR05Receiver(t, wire)
			response := reply
			if wire == "gemini" {
				response = strings.Replace(r05Reply, r05Turn, modelTurn, 1)
			}
			first := h.send("chat", start+`]}`, http.StatusOK, response, "firstA")
			var delivered struct {
				Choices []struct{ Message json.RawMessage }
			}
			require.NoError(t, json.Unmarshal(first.Body.Bytes(), &delivered))
			require.Len(t, delivered.Choices, 1)
			msg := string(delivered.Choices[0].Message)
			require.JSONEq(t, message, msg)
			next := start + `,` + msg + `,{"role":"tool","tool_call_id":"a","content":"1"}]}`
			last := h.send("chat", next, http.StatusOK, r01Answer[wire], "firstA")
			r01CheckAnswer(t, "chat", last.Body.Bytes())
			if wire == "chat" {
				require.JSONEq(t, strings.Replace(next, `"lab"`, `"actual"`, 1), string(h.bodies[0]))
			} else {
				var got struct{ Contents []json.RawMessage }
				require.NoError(t, json.Unmarshal(h.bodies[0], &got))
				require.Len(t, got.Contents, 3)
				require.JSONEq(t, modelTurn, string(got.Contents[1]))
			}

			// Only the ordinary fixture text differs. No sender is expected.
			mismatch := strings.Replace(next, `"plan"`, `"edit"`, 1)
			require.NotEqual(t, next, mismatch)
			refused := h.send("chat", mismatch, http.StatusOK, r01Answer[wire])
			var failure struct {
				Error struct{ Code, Type, Message string }
			}
			require.NoError(t, json.Unmarshal(refused.Body.Bytes(), &failure))
			require.Equal(t, "no_route_supports_request", failure.Error.Code)
			require.Equal(t, errTypeInvalidRequest, failure.Error.Type)
			require.Contains(t, failure.Error.Message, signatureRefusal)
		})
	}
}
