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

// Read the client wire independently of the gateway scanner. Two consecutive
// data fields are one payload, not two events, until a blank line arrives.
func chatCompletionFrames(t *testing.T, body string) []string {
	t.Helper()
	var frames []string
	for body != "" {
		block, rest, ok := strings.Cut(body, "\n\n")
		require.True(t, ok, "unterminated event: %q", block)
		body = rest
		var data []string
		for line := range strings.SplitSeq(block, "\n") {
			field, value, _ := strings.Cut(line, ":")
			switch field {
			case "event":
				require.Empty(t, strings.TrimPrefix(value, " "), "unexpected event name")
			case "data":
				data = append(data, strings.TrimPrefix(value, " "))
			}
		}
		if len(data) != 0 {
			payload := strings.Join(data, "\n")
			require.True(t, payload == "[DONE]" || json.Valid([]byte(payload)), "bad Chat event: %q", block)
			frames = append(frames, payload)
		}
	}
	return frames
}

func TestR08NativeChatCompletionFraming(t *testing.T) {
	const done = "data: [DONE]\n"
	const usage = `{"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":4,"total_tokens":12}}`
	const usageLine = "data: " + usage + "\n"
	const first = `{"id":"c","model":"ext","choices":[{"delta":{"content":"first"}}]}`
	const second = `{"choices":[{"delta":{"content":"second"}}]}`
	const secondLine = "data: " + second + "\n"

	deliver := func(t *testing.T, wire string, readErr error) streamOutcome {
		t.Helper()
		resp := upstreamStream(t, wire)
		if readErr != nil {
			resp = upstreamStreamThatBreaks(t, wire, readErr)
		}
		got := runStream(t, protocols.ProtocolOpenAI, protocols.ProtocolOpenAI, true, "/v1/chat/completions", streamCaller(true), resp)
		require.Equal(t, got.clientBody, got.captured)
		return got
	}
	for _, tc := range []struct {
		name, tail, extra string
		readErr           error
	}{
		{"deadline after DONE", done, "", context.DeadlineExceeded},
		{"deadline after named DONE with usage", usageLine + "\nevent: vendor\n" + done, usage, context.DeadlineExceeded},
		{"unexpected EOF without usage", done, "", io.ErrUnexpectedEOF},
		{"deadline after ordinary data", secondLine, second, context.DeadlineExceeded},
		{"deadline after usage", usageLine, usage, context.DeadlineExceeded},
		{"deadline inside JSON", `data: {"choices":`, "", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := deliver(t, sseFirst+tc.tail, tc.readErr)
			require.True(t, got.delivery.Committed)
			require.False(t, got.delivery.Complete)
			require.Equal(t, fact.FaultUpstream, got.delivery.Fault)
			require.ErrorIs(t, got.delivery.Err, tc.readErr)
			if tc.extra == usage {
				require.Equal(t, 8, got.promptSeen)
				require.Equal(t, 4, got.completionSeen)
			} else {
				require.Nil(t, got.delivery.Usage)
			}
			frames := chatCompletionFrames(t, got.clientBody)
			if tc.extra != "" {
				require.Len(t, frames, 4)
				require.JSONEq(t, tc.extra, frames[1])
			} else {
				require.Len(t, frames, 3)
			}
			require.JSONEq(t, first, frames[0])
			require.JSONEq(t, `{"error":{"type":"upstream_error","message":"`+streamErrorMessage(streamRequestID)+`"}}`, frames[len(frames)-2])
			require.Equal(t, "[DONE]", frames[len(frames)-1])
		})
	}
	for _, tc := range []struct{ name, line string }{{"DONE", done}, {"ordinary data", secondLine}, {"usage", usageLine}} {
		t.Run("deadline on first "+tc.name, func(t *testing.T) {
			got := deliver(t, ": waiting\n\n"+tc.line, context.DeadlineExceeded)
			require.ErrorIs(t, got.delivery.Err, context.DeadlineExceeded)
			require.False(t, got.delivery.Committed || got.firstByteSent || got.captureExists)
			require.Equal(t, fact.VerdictNextCandidate, got.delivery.Verdict)
			require.Empty(t, got.clientBody)
			if tc.line == usageLine {
				require.Equal(t, 8, got.promptSeen)
				require.Equal(t, 4, got.completionSeen)
			}
		})
	}
	t.Run("fully framed without another read", func(t *testing.T) {
		tail := new(afterTerminal)
		resp := upstreamStream(t, "")
		resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(sseFirst+done+"\n"), tail))
		got := runStream(t, protocols.ProtocolOpenAI, protocols.ProtocolOpenAI, true, "/v1/chat/completions", streamCaller(true), resp)
		require.False(t, tail.read)
		require.True(t, got.delivery.Complete)
		frames := chatCompletionFrames(t, got.clientBody)
		require.Len(t, frames, 2)
		require.JSONEq(t, first, frames[0])
		require.Equal(t, "[DONE]", frames[1])
	})
	t.Run("benign end after usage and DONE", func(t *testing.T) {
		got := deliver(t, r08Chat+done, io.ErrUnexpectedEOF)
		require.True(t, got.delivery.Complete)
		require.Equal(t, 8, got.promptSeen)
		require.Equal(t, 4, got.completionSeen)
		require.True(t, strings.HasSuffix(got.clientBody, done))
		require.Equal(t, 1, strings.Count(got.clientBody, "[DONE]"))
		require.NotContains(t, got.clientBody, `"error"`)
	})
	t.Run("cancellation before DONE", func(t *testing.T) {
		got := deliver(t, r08Chat, context.Canceled)
		require.Equal(t, fact.FaultClient, got.delivery.Fault)
		require.Equal(t, 499, got.delivery.BillingStatus)
		require.Len(t, chatCompletionFrames(t, got.clientBody), 3)
		require.Equal(t, 4, got.completionSeen)
	})
	t.Run("missing DONE", func(t *testing.T) {
		got := deliver(t, r08Chat, nil)
		require.False(t, got.delivery.Complete)
		require.Equal(t, "stream_no_done", got.delivery.FailReason)
		require.Len(t, chatCompletionFrames(t, got.clientBody), 3)
		require.Equal(t, 4, got.completionSeen)
	})
}
