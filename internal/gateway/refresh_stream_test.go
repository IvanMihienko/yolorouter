package gateway

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/yolorouter/yolorouter/internal/fact"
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

func TestRefreshStreamBoundaries(t *testing.T) {
	const chat = `{"model":"lab","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hi"}]}`
	const claude = `{"model":"lab","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	const responses = `{"model":"lab","stream":true,"input":"hi"}`
	const gemini = `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`
	const chatData = `data:{"id":"x","model":"private",` + "\r\n" + `data: "choices":[{"delta":{"content":"marker"},"finish_reason":"stop"}]}` + "\r\n\r\n"
	const chatUsage = `data:{"choices":[],` + "\n" + `data:"usage":{"prompt_tokens":8,"completion_tokens":4,"total_tokens":12}}` + "\n\n"
	const claudeData = "event: message_start\n" + `data:{"type":"message_start","message":{"id":"m","model":"private"}}` + "\n\n" +
		"event: content_block_delta\n" + `data:{"type":"content_block_delta",` + "\r\n" + `data:"delta":{"type":"text_delta","text":"marker"}}` + "\n\n" +
		`data:{"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\n"
	const claudeStop = "event: message_stop\nid: 9\n" + `data:{"type":"message_stop"}` + "\n\n"
	const responsesData = `data:{"type":"response.created","response":{"id":"r","model":"private"}}` + "\n\n" +
		`data:{"type":"response.output_text.delta","delta":"marker"}` + "\n\n" +
		"event: response.completed\r\n" + `data:{"type":"response.completed",` + "\r\n" + `data:"response":{"model":"private","usage":{"input_tokens":8,"output_tokens":4,"total_tokens":12}}}` + "\r\n\r\n"
	const geminiData = `data:{"modelVersion":"private",` + "\n" + `data:"candidates":[{"content":{"parts":[{"text":"marker"}]},"finishReason":"STOP"}]}` + "\n\n" +
		`data:{"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":4,"totalTokenCount":12}}` + "\n\n"
	const done = "data: [DONE]\n\n"
	const stop = "event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
	for _, tc := range []struct {
		name                       string
		in, out                    protocols.ProtocolID
		path, caller, wire, suffix string
		usage                      bool
	}{
		{"chat native", protocols.ProtocolOpenAI, protocols.ProtocolOpenAI, "/v1/chat/completions", chat, chatData + "data:[DONE]\r\n\r\n", done, false},
		{"chat translated", protocols.ProtocolClaude, protocols.ProtocolOpenAI, "/v1/messages", claude, chatData + chatUsage + done, stop, true},
		{"chat translated no usage", protocols.ProtocolClaude, protocols.ProtocolOpenAI, "/v1/messages", claude, chatData + done, stop, false},
		{"claude native", protocols.ProtocolClaude, protocols.ProtocolClaude, "/v1/messages", claude, claudeData + claudeStop, claudeStop, false},
		{"claude translated", protocols.ProtocolOpenAI, protocols.ProtocolClaude, "/v1/chat/completions", chat, claudeData + claudeStop, done, false},
		{"responses native", protocols.ProtocolResponses, protocols.ProtocolResponses, "/v1/responses", responses, responsesData, "\n\n", true},
		{"responses translated", protocols.ProtocolOpenAI, protocols.ProtocolResponses, "/v1/chat/completions", chat, responsesData, done, true},
		{"gemini native", protocols.ProtocolGemini, protocols.ProtocolGemini, "/v1beta/models/lab:streamGenerateContent", gemini, geminiData, "\n\n", true},
		{"gemini translated", protocols.ProtocolOpenAI, protocols.ProtocolGemini, "/v1/chat/completions", chat, geminiData, done, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := upstreamStream(t, "")
			tail := new(afterTerminal)
			body := iotest.OneByteReader(strings.NewReader(tc.wire))
			// Gemini has no stream sentinel. Its usage can follow finishReason.
			if tc.out != protocols.ProtocolGemini {
				body = io.MultiReader(body, tail)
			}
			resp.Body = io.NopCloser(body)
			got := runStream(t, tc.in, tc.out, tc.in == tc.out, tc.path, tc.caller, resp)
			if tail.read {
				t.Error("read beyond terminal frame")
			}
			if strings.Count(got.clientBody, "marker") != 1 || !strings.Contains(got.clientBody, `"lab"`) || strings.Contains(got.clientBody, "private") || got.captured != got.clientBody || !strings.HasSuffix(got.clientBody, tc.suffix) {
				t.Errorf("unexpected body or capture mismatch: %q", got.clientBody)
			}
			if tc.in == protocols.ProtocolOpenAI && strings.Count(got.clientBody, "[DONE]") != 1 {
				t.Error("expected exactly one sentinel")
			}
			if tc.in == protocols.ProtocolResponses && (!strings.Contains(got.clientBody, "event: response.completed\n") || strings.Contains(got.clientBody, "[DONE]")) {
				t.Errorf("native Responses framing changed: %q", got.clientBody)
			}
			if tc.usage && tc.in == protocols.ProtocolOpenAI && (!strings.Contains(got.clientBody, `"completion_tokens":4`) || !strings.Contains(got.clientBody, `"prompt_tokens":8`)) {
				t.Errorf("missing requested usage: %q", got.clientBody)
			}
			if tc.usage && tc.in == protocols.ProtocolClaude && !strings.Contains(got.clientBody, `"usage":{"input_tokens":8,"output_tokens":4}`) {
				t.Errorf("missing final usage: %q", got.clientBody)
			}
			if tc.usage && (got.promptSeen != 8 || got.completionSeen != 4) || !tc.usage && got.delivery.Usage != nil {
				t.Errorf("usage: %+v", got.delivery.Usage)
			}
			requireDelivered(t, got)
		})
	}
}

func TestRefreshIgnoresBufferedTail(t *testing.T) {
	const wire = `data:{"choices":[{"delta":{"content":"ok"}}]}` + "\n\ndata:[DONE]\n\ndata:[DONE]\n\n" + `data:{"choices":[],"usage":{"prompt_tokens":99}}` + "\n\n"
	got := runStream(t, protocols.ProtocolOpenAI, protocols.ProtocolOpenAI, true, "/v1/chat/completions", streamCaller(true), upstreamStream(t, wire))
	requireDelivered(t, got)
	if got.clientBody != `data: {"choices":[{"delta":{"content":"ok"}}]}`+"\n\ndata: [DONE]\n\n" || got.captured != got.clientBody || got.delivery.Usage != nil {
		t.Fatalf("unexpected trailing payload: %+v", got)
	}
}

func TestRefreshNativeErrorAfterStopReason(t *testing.T) {
	const caller = `{"model":"lab","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	const wire = `data:{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}` + "\n\n" +
		"event: error\n" + `data:{"type":"error","error":{"type":"api_error","message":"failed"}}` + "\n\n"
	tail := new(afterTerminal)
	resp := upstreamStream(t, "")
	resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(wire), tail))
	got := runStream(t, protocols.ProtocolClaude, protocols.ProtocolClaude, true, "/v1/messages", caller, resp)
	if tail.read || got.delivery.Complete || got.delivery.Fault != fact.FaultUpstream || got.completionSeen != 4 || got.clientBody != wire || got.captured != wire {
		t.Fatalf("read=%v, got %+v", tail.read, got)
	}
}
