package gateway

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yolorouter/yolorouter/internal/fact"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
)

const (
	r08Messages  = `{"model":"lab","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	r08Responses = `{"model":"lab","stream":true,"input":"hi"}`
	r08Claude    = `data: {"type":"message_start","message":{"id":"m","model":"lab","usage":{"input_tokens":8}}}` + "\n\n" +
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"first"}}` + "\n\n" +
		`data: {"type":"content_block_stop","index":0}` + "\n\n" +
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}` + "\n\n"
	r08Chat = sseFirst + `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":4,"total_tokens":12}}` + "\n\n"
	r08Text = "event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","delta":"first"}` + "\n\n"
)

func TestR08RelayRequiresWireTerminal(t *testing.T) {
	for _, tc := range []struct {
		name               string
		protocol           protocols.ProtocolID
		wire, end, success string
	}{
		{"messages", protocols.ProtocolClaude, r08Claude, `data: {"type":"message_stop"}` + "\n\n", "[DONE]"},
		{"chat", protocols.ProtocolOpenAI, r08Chat, "data: [DONE]\n\n", "event: message_stop"},
	} {
		for _, outcome := range []struct {
			name    string
			readErr error
		}{
			{"EOF", nil}, {"unexpected EOF", io.ErrUnexpectedEOF}, {"idle", ErrIdleTimeout},
			{"deadline", context.DeadlineExceeded}, {"cancel", context.Canceled}, {"terminal", nil}, {"generic", nil},
		} {
			t.Run(tc.name+"/"+outcome.name, func(t *testing.T) {
				var dec protocols.StreamDecoder = claude.NewStreamDecoder()
				var enc protocols.StreamEncoder = chat.NewStreamEncoder()
				if tc.protocol == protocols.ProtocolOpenAI {
					dec, enc = chat.NewStreamDecoder(), claude.NewStreamEncoder()
				}
				w := new(stubClient)
				resp := upstreamStream(t, tc.wire)
				tail := new(afterTerminal)
				if outcome.name == "terminal" {
					resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(tc.wire+tc.end), tail))
				} else if outcome.readErr != nil {
					resp = upstreamStreamThatBreaks(t, tc.wire, outcome.readErr)
				}
				finishes := 0
				finish := func(string, bool, bool) { finishes++ }
				var usage *protocols.IRUsage
				var err error
				if outcome.name == "generic" {
					usage, err = protocols.IRStreamRelay(w, resp, dec, enc, nil, nil, finish)
				} else {
					usage, err = protocols.IRStreamRelayFor(tc.protocol, w, resp, dec, enc, nil, nil, finish)
				}
				require.NotNil(t, usage)
				require.Equal(t, 8, usage.PromptTokens)
				require.Equal(t, 4, usage.CompletionTokens)
				require.False(t, tail.read)
				body := w.received.String()
				require.Contains(t, body, "first")
				switch outcome.name {
				case "terminal", "generic":
					require.NoError(t, err)
					require.Equal(t, 1, finishes)
					require.Equal(t, 1, strings.Count(body, tc.success))
				default:
					if outcome.readErr != nil {
						require.ErrorIs(t, err, outcome.readErr)
					} else {
						require.ErrorContains(t, err, "ended before completion")
					}
					require.Zero(t, finishes)
					require.NotContains(t, body, tc.success)
					require.NotContains(t, body, `"finish_reason":"stop"`)
					require.NotContains(t, body, "event: message_delta")
				}
			})
		}
	}
}

func TestR08GatewayAfterStopReason(t *testing.T) {
	for _, route := range []struct {
		name               string
		in, out            protocols.ProtocolID
		path, caller, wire string
	}{
		{"native", protocols.ProtocolClaude, protocols.ProtocolClaude, "/v1/messages", r08Messages, r08Claude},
		{"to chat", protocols.ProtocolOpenAI, protocols.ProtocolClaude, "/v1/chat/completions", streamCaller(true), r08Claude},
		{"to messages", protocols.ProtocolClaude, protocols.ProtocolOpenAI, "/v1/messages", r08Messages, r08Chat},
	} {
		for _, tc := range []struct {
			name string
			err  error
		}{
			{"EOF", nil}, {"unexpected EOF", io.ErrUnexpectedEOF}, {"deadline", context.DeadlineExceeded}, {"cancel", context.Canceled},
		} {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				resp := upstreamStream(t, route.wire)
				if tc.err != nil {
					resp = upstreamStreamThatBreaks(t, route.wire, tc.err)
				}
				native := route.in == route.out
				got := runStream(t, route.in, route.out, native, route.path, route.caller, resp)
				d := got.delivery
				require.True(t, d.Committed)
				require.False(t, d.Complete)
				require.Equal(t, 8, got.promptSeen)
				require.Equal(t, 4, got.completionSeen)
				require.Equal(t, got.clientBody, got.captured)
				require.NotContains(t, got.clientBody, "message_stop")
				require.NotContains(t, got.clientBody, `"finish_reason":"stop"`)
				if tc.err == context.Canceled {
					require.Equal(t, fact.FaultClient, d.Fault)
					require.Equal(t, 499, d.BillingStatus)
					require.NotContains(t, got.clientBody, `"error"`)
					return
				}
				require.Equal(t, fact.FaultUpstream, d.Fault)
				if tc.err != nil {
					require.ErrorIs(t, d.Err, tc.err)
				}
				if native && tc.err == nil {
					require.NotContains(t, got.clientBody, `"error"`)
				} else {
					require.Equal(t, 1, strings.Count(got.clientBody, streamErrorMessage(streamRequestID)))
				}
			})
		}
	}
}

func TestR08ErrorOverridesStopReason(t *testing.T) {
	const failure = "event: error\n" + `data: {"type":"error","error":{"type":"api_error","message":"vendor-marker"}}` + "\n\n"
	tail := new(afterTerminal)
	resp := upstreamStream(t, "")
	resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(r08Claude+failure), tail))
	got := runStream(t, protocols.ProtocolOpenAI, protocols.ProtocolClaude, false, "/v1/chat/completions", streamCaller(true), resp)
	require.False(t, tail.read)
	require.False(t, got.delivery.Complete)
	require.Equal(t, fact.FaultUpstream, got.delivery.Fault)
	require.Equal(t, 4, got.completionSeen)
	require.NotContains(t, got.delivery.FailReason, "vendor-marker")
	require.NotContains(t, got.clientBody, "vendor-marker")
	require.NotContains(t, got.clientBody, `"finish_reason":"stop"`)
	require.Equal(t, 1, strings.Count(got.clientBody, "upstream_error"))
}

func TestR08ResponsesFailure(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		completion int
	}{
		{"error", "event: error\n" + `data: {"type":"error","message":"vendor-marker","code":"fixture"}` + "\n\n", 0},
		{"nonstandard error code", "event: response.failed\n" + `data: {"type":"response.failed","response":{"error":{"code":500,"message":"vendor-marker"},"usage":{"output_tokens":4}}}` + "\n\n", 4},
		{"failed", "event: response.failed\n" + `data: {"type":"response.failed","response":{"status":"failed","error":{"message":"vendor-marker"},"usage":{"input_tokens":8,"output_tokens":4,"total_tokens":12}}}` + "\n\n", 4},
	} {
		for _, route := range []struct {
			name         string
			in           protocols.ProtocolID
			path, caller string
		}{
			{"native", protocols.ProtocolResponses, "/v1/responses", r08Responses},
			{"chat", protocols.ProtocolOpenAI, "/v1/chat/completions", streamCaller(true)},
			{"messages", protocols.ProtocolClaude, "/v1/messages", r08Messages},
		} {
			for _, prefix := range []string{"", r08Text} {
				phase := "first"
				if prefix != "" {
					phase = "after output"
				}
				t.Run(tc.name+"/"+route.name+"/"+phase, func(t *testing.T) {
					tail := new(afterTerminal)
					resp := upstreamStream(t, "")
					resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(prefix+tc.wire), tail))
					native := route.in == protocols.ProtocolResponses
					got := runStream(t, route.in, protocols.ProtocolResponses, native, route.path, route.caller, resp)
					d := got.delivery
					require.False(t, tail.read)
					require.False(t, d.Complete)
					require.Equal(t, fact.FaultUpstream, d.Fault)
					require.Equal(t, tc.completion, got.completionSeen)
					require.Equal(t, got.clientBody, got.captured)
					require.NotContains(t, d.FailReason, "vendor-marker")
					if native {
						require.True(t, d.Committed)
						require.Equal(t, prefix+tc.wire, got.clientBody)
						return
					}
					require.NotContains(t, got.clientBody, "vendor-marker")
					if prefix == "" {
						require.False(t, d.Committed || got.firstByteSent || got.captureExists)
						require.Equal(t, fact.VerdictNextCandidate, d.Verdict)
						require.Empty(t, got.clientBody)
						return
					}
					require.True(t, d.Committed)
					require.Contains(t, got.clientBody, "first")
					// The whole suffix after the last content event must be exactly
					// the ingress error, including Chat's error-path [DONE].
					_, rest, ok := strings.Cut(got.clientBody, "first")
					require.True(t, ok)
					_, rest, ok = strings.Cut(rest, "\n\n")
					require.True(t, ok)
					var want strings.Builder
					for _, frame := range codecsFor(route.in).StreamErrorFrames(streamErrorMessage(streamRequestID)) {
						want.Write(frame)
					}
					require.Equal(t, want.String(), rest)
				})
			}
		}
	}
}

func TestR08NativeFailureAtReadError(t *testing.T) {
	// The last line is valid, but the transport fails before the blank line.
	// It must not cause a second error to be spliced into the provider's event.
	wire := r08Text + "event: error\n" + `data: {"type":"error","message":"vendor-marker"}` + "\n"
	got := runStream(t, protocols.ProtocolResponses, protocols.ProtocolResponses, true, "/v1/responses", r08Responses,
		upstreamStreamThatBreaks(t, wire, io.ErrUnexpectedEOF))
	require.False(t, got.delivery.Complete)
	require.Equal(t, fact.FaultUpstream, got.delivery.Fault)
	require.ErrorIs(t, got.delivery.Err, errNativeStreamFailure)
	require.Equal(t, wire, got.clientBody)
}

func TestR08ResponsesRecoveryEvent(t *testing.T) {
	const bad = "event: response.output_text.delta\nid: 2\ndata: {bad\n\n"
	got := runStream(t, protocols.ProtocolResponses, protocols.ProtocolResponses, true, "/v1/responses", r08Responses, upstreamStream(t, r08Text+bad))
	require.False(t, got.delivery.Complete)
	require.Equal(t, fact.FaultUpstream, got.delivery.Fault)
	require.Equal(t, got.clientBody, got.captured)
	// Parse event names as a caller would, not just the JSON type.
	var events []protocols.SSEEvent
	for _, block := range strings.Split(got.clientBody, "\n\n") {
		var event protocols.SSEEvent
		for _, line := range strings.Split(block, "\n") {
			if name, ok := strings.CutPrefix(line, "event:"); ok {
				event.Event = strings.TrimSpace(name)
			}
			if data, ok := strings.CutPrefix(line, "data:"); ok {
				event.Data += strings.TrimSpace(data) + "\n"
			}
		}
		if event.Data != "" {
			events = append(events, event)
		}
	}
	require.Len(t, events, 2)
	require.Equal(t, "response.output_text.delta", events[0].Event)
	require.JSONEq(t, `{"type":"response.output_text.delta","delta":"first"}`, events[0].Data)
	var failure struct{ Type, Message string }
	require.NoError(t, json.Unmarshal([]byte(events[1].Data), &failure))
	require.Equal(t, "error", failure.Type)
	require.Equal(t, streamErrorMessage(streamRequestID), failure.Message)
	require.Empty(t, events[1].Event)
}
