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
)

// Parse the delivered records independently: a stale event name or two
// data fields spliced together would not be a usable Responses error.
func recoveryFrames(t *testing.T, body string) []protocols.SSEEvent {
	t.Helper()
	var frames []protocols.SSEEvent
	for body != "" {
		block, rest, ok := strings.Cut(body, "\n\n")
		require.True(t, ok, "unterminated SSE event: %q", block)
		body = rest
		var frame protocols.SSEEvent
		var data []string
		for line := range strings.SplitSeq(block, "\n") {
			key, value, _ := strings.Cut(line, ":")
			switch key {
			case "event":
				frame.Event = strings.TrimPrefix(value, " ")
			case "data":
				data = append(data, strings.TrimPrefix(value, " "))
			}
		}
		frame.Data = strings.Join(data, "\n")
		require.True(t, json.Valid([]byte(frame.Data)), "bad event: %q", block)
		frames = append(frames, frame)
	}
	return frames
}

func TestR08NativeResponsesRecovery(t *testing.T) {
	const added = "event: response.output_item.added\n" + `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_a","call_id":"a","name":"first","arguments":""}}` + "\n\n"
	const partial = added + "event: response.function_call_arguments.delta\n" + `data: {"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_a","delta":"{\"n\":"}` + "\n\n"
	const bad = "event: response.completed\nid: 3\ndata: {vendor-marker\n\n"
	const usage = `"usage":{"input_tokens":8,"output_tokens":4,"total_tokens":12}`
	const completed = "event: response.completed\n" + `data: {"type":"response.completed","response":{"status":"completed",` + usage + `}}` + "\n\n"
	const failed = "event: response.failed\n" + `data: {"type":"response.failed","response":{"status":"failed",` + usage + `}}` + "\n\n"
	const incomplete = "event: response.incomplete\n" + `data: {"type":"response.incomplete","response":{"status":"incomplete",` + usage + `}}` + "\n\n"
	const providerError = "event: error\n" + `data: {"type":"error","message":"vendor-marker"}` + "\n\n"

	deliver := func(t *testing.T, wire string, readErr error) streamOutcome {
		t.Helper()
		resp := upstreamStream(t, wire)
		if readErr != nil {
			resp = upstreamStreamThatBreaks(t, wire, readErr)
		}
		got := runStream(t, protocols.ProtocolResponses, protocols.ProtocolResponses, true, "/v1/responses", r08Responses, resp)
		require.Equal(t, got.clientBody, got.captured)
		require.NotContains(t, got.delivery.FailReason, "vendor-marker")
		return got
	}
	for _, tc := range []struct {
		name, wire string
		readErr    error
	}{
		{"malformed", partial + bad + completed, nil},
		{"unexpected EOF", partial, io.ErrUnexpectedEOF},
		{"missing separator", strings.TrimSuffix(partial, "\n"), io.ErrUnexpectedEOF},
		{"deadline", partial, context.DeadlineExceeded},
		{"invalid completion", partial + completed, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := deliver(t, tc.wire, tc.readErr)
			require.True(t, got.delivery.Committed)
			require.False(t, got.delivery.Complete)
			require.Equal(t, fact.FaultUpstream, got.delivery.Fault)
			frames := recoveryFrames(t, got.clientBody)
			require.Len(t, frames, 3, "delivery error: %v", got.delivery.Err)
			require.Equal(t, recoveryFrames(t, partial), frames[:2])
			require.Empty(t, frames[2].Event)
			require.JSONEq(t, `{"type":"error","message":"`+streamErrorMessage(streamRequestID)+`","code":null,"param":null}`, frames[2].Data)
			switch {
			case tc.readErr != nil:
				require.ErrorIs(t, got.delivery.Err, tc.readErr)
			case tc.wire == partial+completed:
				require.Equal(t, 8, got.promptSeen)
				require.Equal(t, 4, got.completionSeen)
			default:
				require.ErrorContains(t, got.delivery.Err, "invalid JSON")
				require.Nil(t, got.delivery.Usage)
			}
		})
	}
	t.Run("before commit", func(t *testing.T) {
		got := deliver(t, bad, nil)
		require.False(t, got.delivery.Committed || got.firstByteSent || got.captureExists)
		require.Equal(t, fact.VerdictNextCandidate, got.delivery.Verdict)
		require.Empty(t, got.clientBody)
	})
	t.Run("invalid first completion", func(t *testing.T) {
		const invalid = `data: {"type":"response.completed","response":{"output":[{"type":"function_call","name":"first","call_id":"a","arguments":"{"}],` + usage + `}}` + "\n\n"
		got := deliver(t, invalid, nil)
		require.False(t, got.delivery.Committed || got.firstByteSent || got.captureExists)
		require.Equal(t, fact.VerdictNextCandidate, got.delivery.Verdict)
		require.Empty(t, got.clientBody)
		require.Equal(t, 4, got.completionSeen)
	})
	t.Run("clean EOF", func(t *testing.T) {
		got := deliver(t, partial, nil)
		require.False(t, got.delivery.Complete)
		require.ErrorIs(t, got.delivery.Err, errStreamEndedUnannounced)
		require.Equal(t, partial, got.clientBody)
	})
	t.Run("error after conflicting call", func(t *testing.T) {
		const conflict = `data: {"type":"response.function_call_arguments.delta","item_id":"other","output_index":0,"delta":"1}"}` + "\n\n"
		const failure = "event: error\n" + `data: {"type":"error","message":"vendor-marker","response":{` + usage + `}}` + "\n\n"
		got := deliver(t, partial+conflict+failure, nil)
		require.ErrorIs(t, got.delivery.Err, errNativeStreamFailure)
		require.Equal(t, partial+conflict+failure, got.clientBody)
		require.Equal(t, 8, got.promptSeen)
		require.Equal(t, 4, got.completionSeen)
	})
	t.Run("cancelled", func(t *testing.T) {
		got := deliver(t, partial, context.Canceled)
		require.Equal(t, fact.FaultClient, got.delivery.Fault)
		require.Equal(t, partial, got.clientBody)
	})
	for name, suffix := range map[string]string{"error": providerError, "failed": failed, "incomplete": incomplete} {
		t.Run(name, func(t *testing.T) {
			got := deliver(t, partial+suffix+bad, nil)
			require.Equal(t, partial+suffix, got.clientBody)
			require.Equal(t, suffix == incomplete, got.delivery.Complete)
			if suffix != incomplete {
				require.ErrorIs(t, got.delivery.Err, errNativeStreamFailure)
			}
			if suffix != providerError {
				require.Equal(t, 8, got.promptSeen)
				require.Equal(t, 4, got.completionSeen)
			}
		})
	}
}
