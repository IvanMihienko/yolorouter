package protocols_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	p "github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

func TestMessagesArgumentValidation(t *testing.T) {
	const partial = `{"n":`
	const missing = `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"lookup"}}`
	for _, tc := range []struct {
		name   string
		frames []string
	}{
		{"missing", []string{missing, itemStop}},
		{"missing and empty delta", []string{missing, itemArg(0, ""), itemStop}},
		{"null", []string{strings.Replace(itemEmpty, "{}", "null", 1), itemStop}},
		{"non-object start", []string{strings.Replace(itemEmpty, "{}", "[]", 1), itemStop}},
		{"conflicting sources", []string{strings.Replace(itemEmpty, "{}", `{"n":3}`, 1), itemArg(0, `{"n":4}`), itemStop}},
		{"array", []string{itemEmpty, itemArg(0, `[{}]`), itemStop}},
		{"scalar", []string{itemEmpty, itemArg(0, `true`), itemStop}},
		{"whitespace", []string{itemEmpty, itemArg(0, " \t"), itemStop}},
		{"malformed", []string{itemEmpty, itemArg(0, `{"n":}`), itemStop}},
		{"duplicate object", []string{itemEmpty, itemArg(0, "{}"), itemArg(0, "{}"), itemStop}},
		{"junk", []string{itemEmpty, itemArg(0, "{}"), itemArg(0, "x"), itemStop}},
		{"duplicate index", []string{itemEmpty, itemEmpty, itemStop}},
		{"reused index", []string{itemEmpty, itemStop, itemEmpty, itemStop}},
		{"duplicate stop", []string{itemEmpty, itemStop, itemStop}},
		{"orphan", []string{itemEmpty, itemArg(1, "{}"), itemStop}},
		{"late", []string{itemEmpty, itemStop, itemArg(0, "{}")}},
		{"invalid delta", []string{itemEmpty, strings.Replace(itemArg(0, "{}"), `"{}"`, `null`, 1), itemStop}},
		{"wrong type", []string{itemEmpty, strings.Replace(itemArg(0, "{}"), `"{}"`, `123`, 1), itemStop}},
		{"missing index", []string{itemEmpty, strings.Replace(itemArg(0, "{}"), `"index":0,`, "", 1), itemStop}},
		{"unclosed", []string{itemEmpty, itemArg(0, `{"n":1}`)}},
		{"partial", []string{itemEmpty, itemArg(0, partial), itemStop}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, end := range [][]string{{itemFinish, itemEnd}, {itemEnd}} {
				d := claude.NewStreamDecoder()
				for _, frame := range append(append([]string{itemStart}, tc.frames...), end...) {
					ds, err := d.DecodeChunk("data: " + frame)
					require.NoError(t, err)
					for _, delta := range ds {
						_, done := delta.(p.DeltaDone)
						require.False(t, done)
					}
				}
				tail, err := d.Finish()
				require.ErrorContains(t, err, "malformed upstream function call")
				require.Len(t, tail, 1)
				require.IsType(t, p.DeltaUsage{}, tail[0])
				usage := tail[0].(p.DeltaUsage).Usage
				require.Equal(t, 8, usage.PromptTokens)
				if len(end) == 2 {
					require.Equal(t, 5, usage.CompletionTokens)
				}
			}
		})
	}
}

func TestMessagesArgumentFragments(t *testing.T) {
	const first, last = ` {"n":9007199`, `254740993,"city":"東京🧭","s":"\\"} `
	const second = `{"type":"content_block_start","index":9,"content_block":{"type":"tool_use","name":"lookup","id":"b"}}`
	const secondEnd = `{"type":"content_block_stop","index":9}`
	const server = `{"type":"content_block_start","index":4,"content_block":{"type":"server_tool_use","name":"web_search","id":"srv","input":{}}}`
	wire, err := itemRelay(t, responses.NewStreamEncoder(),
		server, itemArg(4, `{"query":"search"}`), `{"type":"content_block_stop","index":4}`,
		strings.Replace(itemEmpty, "{}", "{ }", 1), itemArg(0, ""), itemArg(0, first), second,
		itemArg(9, `{"d":`), itemArg(9, `1.234567890123456789e+40}`), secondEnd, itemArg(0, last), itemStop, itemFinish, itemEnd)
	require.NoError(t, err)
	checkResponseItems(t, wire, []string{"a:lookup:" + first + last, `b:lookup:{"d":1.234567890123456789e+40}`})
	var fragments []string
	orderData(t, wire, func(data []byte) {
		var e struct {
			Type, Delta string
			CallID      string `json:"call_id"`
		}
		require.NoError(t, json.Unmarshal(data, &e))
		if e.Type == "response.function_call_arguments.delta" {
			fragments = append(fragments, e.CallID+":"+e.Delta)
		}
	})
	require.Equal(t, []string{"a:" + first, `b:{"d":`, `b:1.234567890123456789e+40}`, "a:" + last}, fragments)
}

func TestMessagesArgumentTruncation(t *testing.T) {
	for _, reason := range []string{"max_tokens", "model_context_window_exceeded", "refusal"} {
		t.Run(reason, func(t *testing.T) {
			for _, tc := range []struct {
				blocks []string
				args   string
			}{
				{[]string{itemEmpty}, ""},
				{[]string{itemEmpty, itemArg(0, `{"n":`), itemStop}, `{"n":`},
			} {
				wire, err := itemRelay(t, responses.NewStreamEncoder(), append(tc.blocks, strings.Replace(itemFinish, "tool_use", reason, 1), itemEnd)...)
				require.NoError(t, err)
				require.Contains(t, wire, `"type":"response.incomplete"`)
				require.NotContains(t, wire, `"status":"completed"`)
				// Responses still pairs delta/done on an incomplete item.
				require.Equal(t, 1, strings.Count(wire, `"type":"response.function_call_arguments.done"`))
				require.Equal(t, 3, strings.Count(wire, fmt.Sprintf(`"arguments":%q`, tc.args)))
			}
		})
	}
}

func TestMessagesArgumentLimits(t *testing.T) {
	// Use valid calls and sub-limit SSE lines. Only the aggregate budget
	// should distinguish the exact limit from one additional byte or call.
	for _, extra := range []int{0, 1} {
		for _, many := range []bool{false, true} {
			d := claude.NewStreamDecoder()
			feed := func(frame string) {
				_, err := d.DecodeChunk("data: " + frame)
				require.NoError(t, err)
			}
			feed(itemStart)
			if many {
				for i := 0; i < 1024+extra; i++ {
					feed(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"t%d","name":"lookup","input":{}}}`, i, i))
					feed(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
				}
			} else {
				feed(itemEmpty)
				const chunkSize = 1 << 19
				fragment := itemArg(0, strings.Repeat(" ", chunkSize))
				for range 7 {
					feed(fragment)
				}
				// Count both the start placeholder and the final object.
				feed(itemArg(0, "{}"+strings.Repeat(" ", chunkSize-4+extra)))
				feed(itemStop)
			}
			feed(itemFinish)
			feed(itemEnd)
			_, err := d.Finish()
			if extra == 0 {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "malformed upstream function call")
			}
		}
	}
}
