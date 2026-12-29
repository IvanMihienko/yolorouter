package protocols_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	p "github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

const (
	itemStart = `{"type":"message_start","message":{"id":"s","model":"mock","usage":{"input_tokens":8}}}`
	itemEmpty = `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","name":"lookup","id":"a","input":{}}}`
	itemStop  = `{"type":"content_block_stop","index":0}`
	itemAfter = `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}` + "\n\ndata: " +
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"after"}}` + "\n\ndata: " +
		`{"type":"content_block_stop","index":1}`
	itemFinish = `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`
	itemEnd    = `{"type":"message_stop"}`
)

func itemRelay(t *testing.T, enc p.StreamEncoder, frames ...string) (string, error) {
	t.Helper()
	var w toolStreamWriter
	body := "data: " + itemStart + "\n\ndata: " + strings.Join(frames, "\n\ndata: ") + "\n\n"
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(body))}
	finishes := 0
	_, err := p.IRStreamRelayFor(p.ProtocolClaude, &w, resp, claude.NewStreamDecoder(), enc, nil, nil, func(string, bool, bool) { finishes++ })
	if err != nil {
		require.Zero(t, finishes)
	} else {
		require.Equal(t, 1, finishes)
	}
	return w.String(), err
}

func itemArg(index int, fragment string) string {
	return fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`, index, fragment)
}

func TestStreamItemOrderMessagesGemini(t *testing.T) {
	const second = `{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","name":"lookup","id":"b","input":{}}}`
	const endSecond = `{"type":"content_block_stop","index":2}`
	for _, tc := range []struct {
		name         string
		frames, want []string
	}{
		{"empty", []string{itemEmpty, itemStop, itemAfter}, []string{"a:lookup:{}:", "false:after"}},
		{"start object", []string{strings.Replace(itemEmpty, `{}`, toolJSON, 1), itemStop, itemAfter}, []string{"a:lookup:" + toolJSON + ":", "false:after"}},
		{"fragmented", []string{itemEmpty, itemArg(0, ""), itemArg(0, toolJSON[:11]), itemArg(0, toolJSON[11:]), itemStop, itemAfter}, []string{"a:lookup:" + toolJSON + ":", "false:after"}},
		{"same name", []string{itemEmpty, itemArg(0, ""), itemStop, itemAfter, second, itemArg(2, toolJSON), endSecond}, []string{"a:lookup:{}:", "false:after", "b:lookup:" + toolJSON + ":"}},
		{"parallel reverse finish", []string{itemEmpty, second, itemArg(2, toolJSON), endSecond, itemStop, itemAfter}, []string{"a:lookup:{}:", "b:lookup:" + toolJSON + ":", "false:after"}},
		{"unrelated stop", []string{itemStop, itemAfter}, []string{"false:after"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := itemRelay(t, gemini.NewStreamEncoder(), append(tc.frames, itemFinish, itemEnd)...)
			require.NoError(t, err)
			require.Equal(t, append(tc.want, "STOP:8:5:13"), geminiOrder(t, wire))
		})
	}
}

func TestStreamItemOrderMessagesResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		frames []string
		args   string
	}{
		{"empty", []string{itemEmpty, itemStop}, "{}"},
		{"fragmented", []string{itemEmpty, itemArg(0, toolJSON[:9]), itemArg(0, toolJSON[9:]), itemStop}, toolJSON},
		{"start object", []string{strings.Replace(itemEmpty, `{}`, toolJSON, 1), itemStop}, toolJSON},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := itemRelay(t, responses.NewStreamEncoder(), append(tc.frames, itemAfter, itemFinish, itemEnd)...)
			require.NoError(t, err)
			checkResponseItems(t, wire, []string{"a:lookup:" + tc.args, "message:after"})
		})
	}
}

func TestStreamItemOrderLateArguments(t *testing.T) {
	wire, err := itemRelay(t, gemini.NewStreamEncoder(), itemEmpty, itemStop, itemArg(0, toolJSON), itemFinish, itemEnd)
	require.Error(t, err)
	require.Equal(t, []string{"a:lookup:{}:"}, geminiOrder(t, wire))
	wire, err = itemRelay(t, gemini.NewStreamEncoder(), itemEmpty, itemStop, itemEmpty, itemStop, itemFinish, itemEnd)
	require.Error(t, err)
	require.Equal(t, []string{"a:lookup:{}:"}, geminiOrder(t, wire))
}

func TestStreamItemOrderUnfinishedTool(t *testing.T) {
	for _, frames := range [][]string{
		{itemEmpty, itemFinish, itemEnd},
		{itemEmpty, itemArg(0, `{"n":`), itemStop, itemFinish, itemEnd},
		{strings.Replace(itemEmpty, `,"input":{}`, "", 1), itemStop, itemFinish, itemEnd},
	} {
		wire, err := itemRelay(t, gemini.NewStreamEncoder(), frames...)
		require.Error(t, err)
		require.Empty(t, wire)
	}
	wire, err := itemRelay(t, gemini.NewStreamEncoder(), itemEmpty, strings.Replace(itemFinish, "tool_use", "max_tokens", 1), itemEnd)
	require.NoError(t, err)
	require.Equal(t, []string{"MAX_TOKENS:8:5:13"}, geminiOrder(t, wire))
}

func TestStreamItemOrderTruncated(t *testing.T) {
	wire, err := itemRelay(t, gemini.NewStreamEncoder(), itemEmpty, itemArg(0, `{"n":`), itemStop, itemFinish)
	require.Error(t, err)
	require.Empty(t, wire)
	wire, err = itemRelay(t, gemini.NewStreamEncoder(), itemEmpty, itemStop, itemAfter, itemFinish)
	require.Error(t, err)
	require.Equal(t, []string{"a:lookup:{}:", "false:after"}, geminiOrder(t, wire))
	wire, err = itemRelay(t, responses.NewStreamEncoder(), itemEmpty, itemStop, itemAfter, itemFinish)
	require.Error(t, err)
	require.NotContains(t, wire, "response.completed")
	require.NotContains(t, wire, "response.function_call_arguments.done")
}

// Reconstruct each item from public events only. Calls can finish after later
// items, so match by the slot established on added, not by completion order.
func TestStreamItemOrderResponses(t *testing.T) {
	const parallel = `{"tool_calls":[{"index":7,"id":"a","function":{"name":"lookup","arguments":"{"}},{"index":3,"id":"b","function":{"name":"lookup","arguments":"{}"}}]}`
	tail := fmt.Sprintf(`{"tool_calls":[{"index":7,"function":{"arguments":%q}}]}`, toolJSON[1:])
	for _, tc := range []struct {
		name         string
		deltas, want []string
	}{
		{"thinking then text", []string{orderThought, orderText}, []string{"reasoning:why", "message:after"}},
		{"alternating", []string{orderText, orderThought, orderThought, orderText, orderText, orderThought}, []string{"message:after", "reasoning:whywhy", "message:afterafter", "reasoning:why"}},
		{"text to tool to thought", []string{orderText, orderTool, orderThought}, []string{"message:after", "a:first:{}", "reasoning:why"}},
		{"parallel tools", []string{orderThought, parallel, tail, orderText, orderThought, orderText}, []string{"reasoning:why", "a:lookup:" + toolJSON, "b:lookup:{}", "message:after", "reasoning:why", "message:after"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := orderRelay(t, responses.NewStreamEncoder(), tc.deltas)
			checkResponseItems(t, wire, tc.want)
		})
	}
}

func checkResponseItems(t *testing.T, wire string, want []string) {
	type part struct{ Type, Text string }
	type item struct {
		Type, ID, Name, Arguments, Status string
		CallID                            string `json:"call_id"`
		Content, Summary                  []part
	}
	type slot struct {
		start, done      item
		value            string
		closed, partOpen bool
	}
	var slots []slot
	var got []string
	seen := map[string]bool{}
	seq := 0
	completed := false
	orderData(t, wire, func(data []byte) {
		var e struct {
			Type, Delta, Text, Arguments, Name string
			Seq                                *int   `json:"sequence_number"`
			Index                              *int   `json:"output_index"`
			ItemID                             string `json:"item_id"`
			CallID                             string `json:"call_id"`
			Item                               item
			Part                               part
			Response                           struct {
				ID, Status string
				Output     []item
			}
		}
		require.NoError(t, json.Unmarshal(data, &e))
		require.False(t, completed)
		require.Equal(t, &seq, e.Seq)
		seq++
		switch e.Type {
		case "response.created", "response.in_progress":
			require.Equal(t, "s", e.Response.ID)
			return
		case "response.completed":
			completed = true
			require.Equal(t, "completed", e.Response.Status)
			require.Equal(t, "s", e.Response.ID)
			require.Len(t, e.Response.Output, len(slots))
			for i, s := range slots {
				require.NotEmpty(t, s.done.ID)
				require.Equal(t, s.done, e.Response.Output[i])
			}
			return
		case "response.output_item.added":
			require.NotNil(t, e.Index)
			require.Equal(t, len(slots), *e.Index, "added %s", data)
			require.NotEmpty(t, e.Item.ID)
			require.False(t, seen[e.Item.ID])
			seen[e.Item.ID] = true
			slots = append(slots, slot{start: e.Item})
			got = append(got, e.Item.Type+":")
			if e.Item.Type == "function_call" {
				got[*e.Index] = e.Item.CallID + ":" + e.Item.Name + ":"
			}
			return
		}
		require.NotNil(t, e.Index)
		i := *e.Index
		require.GreaterOrEqual(t, i, 0)
		require.Less(t, i, len(slots))
		s := &slots[i]
		require.Empty(t, s.done.ID)
		if e.Type == "response.output_item.done" {
			require.True(t, s.closed)
			require.False(t, s.partOpen)
			require.Equal(t, s.start.ID, e.Item.ID)
			require.Equal(t, s.start.Type, e.Item.Type)
			switch e.Item.Type {
			case "message":
				require.Equal(t, []part{{"output_text", s.value}}, e.Item.Content)
			case "reasoning":
				require.Equal(t, []part{{"summary_text", s.value}}, e.Item.Summary)
			case "function_call":
				require.Equal(t, s.start.CallID, e.Item.CallID)
				require.Equal(t, s.start.Name, e.Item.Name)
				require.Equal(t, s.value, e.Item.Arguments)
				require.Equal(t, "completed", e.Item.Status)
			}
			s.done = e.Item
			return
		}
		require.Equal(t, s.start.ID, e.ItemID)
		if s.start.Type == "function_call" {
			require.Equal(t, s.start.CallID, e.CallID)
			require.Equal(t, s.start.Name, e.Name)
		}
		switch e.Type {
		case "response.content_part.added", "response.reasoning_summary_part.added":
			require.Empty(t, s.value)
			require.False(t, s.partOpen)
			s.partOpen = true
		case "response.content_part.done", "response.reasoning_summary_part.done":
			require.True(t, s.partOpen)
			require.True(t, s.closed)
			s.partOpen = false
			require.Equal(t, s.value, e.Part.Text)
		case "response.output_text.delta", "response.reasoning_summary_text.delta", "response.function_call_arguments.delta":
			require.False(t, s.closed)
			require.Equal(t, s.start.Type != "function_call", s.partOpen)
			s.value += e.Delta
			got[i] += e.Delta
		case "response.output_text.done", "response.reasoning_summary_text.done", "response.function_call_arguments.done":
			require.False(t, s.closed)
			require.Equal(t, s.value, e.Text+e.Arguments)
			s.closed = true
		default:
			t.Fatalf("unexpected event %s", data)
		}
	})
	require.True(t, completed)
	require.Equal(t, want, got)
}
