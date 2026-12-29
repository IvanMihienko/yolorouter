package protocols_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	p "github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
)

const (
	orderTool      = `{"tool_calls":[{"index":0,"id":"a","function":{"name":"first","arguments":"{}"}}]}`
	orderHeader    = `{"tool_calls":[{"index":0,"id":"a","function":{"name":"first","arguments":""}}]}`
	orderSignature = `{"tool_calls":[{"index":0,"extra_content":{"google":{"thought_signature":"c2ln"}}}]}`
	orderText      = `{"content":"after"}`
	orderThought   = `{"reasoning_content":"why"}`
)

func orderPayload(delta string) string {
	return `{"id":"s","model":"mock","choices":[{"delta":` + delta + `}]}`
}

func orderFrame(delta string) string { return "data: " + orderPayload(delta) + "\n\n" }

// Feed literal provider frames through the scanner and relay. Read each client
// wire independently, not with a decoder that could repeat the ordering bug.
func orderRelay(t *testing.T, enc p.StreamEncoder, deltas []string) string {
	t.Helper()
	var body strings.Builder
	for _, delta := range deltas {
		body.WriteString(orderFrame(delta))
	}
	body.WriteString(`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n")
	body.WriteString(`data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":5,"total_tokens":13}}` + "\n\ndata: [DONE]\n\n")
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(body.String()))}
	usage, err := p.IRStreamRelayFor(p.ProtocolOpenAI, p.NewGinClientWriter(ctx), resp, chat.NewStreamDecoder(), enc, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
	require.Equal(t, []int{8, 5, 13}, []int{usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens})
	return w.Body.String()
}

func orderData(t *testing.T, wire string, read func([]byte)) {
	t.Helper()
	for _, frame := range strings.Split(strings.TrimSuffix(wire, "\n\n"), "\n\n") {
		_, data, ok := strings.Cut(frame, "data: ")
		require.True(t, ok, frame)
		read([]byte(data))
	}
}

func geminiOrder(t *testing.T, wire string) []string {
	var got []string
	orderData(t, wire, func(data []byte) {
		var chunk struct {
			ModelVersion string
			Candidates   []struct {
				FinishReason string
				Content      struct {
					Parts []struct {
						Text, ThoughtSignature string
						Thought                bool
						FunctionCall           *struct {
							ID, Name string
							Args     json.RawMessage
						}
					}
				}
			}
			UsageMetadata struct{ PromptTokenCount, CandidatesTokenCount, TotalTokenCount int }
		}
		require.NoError(t, json.Unmarshal(data, &chunk))
		require.Len(t, chunk.Candidates, 1)
		c := chunk.Candidates[0]
		for _, part := range c.Content.Parts {
			require.Equal(t, "mock", chunk.ModelVersion)
			if f := part.FunctionCall; f != nil {
				got = append(got, f.ID+":"+f.Name+":"+string(f.Args)+":"+part.ThoughtSignature)
			} else {
				require.Empty(t, part.ThoughtSignature)
				got = append(got, fmt.Sprintf("%t:%s", part.Thought, part.Text))
			}
		}
		if c.FinishReason != "" {
			u := chunk.UsageMetadata
			got = append(got, fmt.Sprintf("%s:%d:%d:%d", c.FinishReason, u.PromptTokenCount, u.CandidatesTokenCount, u.TotalTokenCount))
		}
	})
	return got
}

func messagesOrder(t *testing.T, wire string) []string {
	var got []string
	index, open := 0, false
	orderData(t, wire, func(data []byte) {
		var e struct {
			Type    string
			Index   *int
			Message struct{ ID, Model string }
			Block   struct{ Type, ID, Name string } `json:"content_block"`
			Delta   struct {
				Type, Text, Thinking string
				Partial              string `json:"partial_json"`
				Stop                 string `json:"stop_reason"`
			}
			Usage struct {
				Input  int `json:"input_tokens"`
				Output int `json:"output_tokens"`
			}
		}
		require.NoError(t, json.Unmarshal(data, &e))
		if strings.HasPrefix(e.Type, "content_block_") {
			require.Equal(t, &index, e.Index)
		}
		switch e.Type {
		case "message_start":
			got = append(got, e.Message.ID+":"+e.Message.Model)
		case "content_block_start":
			require.False(t, open)
			open = true
			if e.Block.Type == "tool_use" {
				got = append(got, e.Block.ID+":"+e.Block.Name)
			} else {
				got = append(got, e.Block.Type)
			}
		case "content_block_delta":
			require.True(t, open)
			got = append(got, e.Delta.Type+":"+e.Delta.Text+e.Delta.Thinking+e.Delta.Partial)
		case "content_block_stop":
			require.True(t, open)
			open = false
			index++
		case "message_delta":
			require.False(t, open)
			got = append(got, fmt.Sprintf("%s:%d:%d", e.Delta.Stop, e.Usage.Input, e.Usage.Output))
		case "message_stop":
			got = append(got, e.Type)
		default:
			t.Fatalf("unexpected event: %s", data)
		}
	})
	return got
}

func TestStreamBlockOrder(t *testing.T) {
	const first = `{"n":9007199254740993,"x":[{"s":"}\""}`
	const last = `,1.2300e-25]}`
	for _, tc := range []struct {
		name                     string
		deltas, gemini, messages []string
	}{
		{
			"unsigned", []string{orderTool, orderText},
			[]string{"a:first:{}:", "false:after"},
			[]string{"a:first", "input_json_delta:{}", "text", "text_delta:after"},
		},
		{
			"late-signature", []string{orderText, orderTool, orderThought, orderText, orderSignature},
			[]string{"false:after", "a:first:{}:c2ln", "true:why", "false:after"},
			[]string{"text", "text_delta:after", "a:first", "input_json_delta:{}", "thinking", "thinking_delta:why", "text", "text_delta:after"},
		},
		{
			"parallel-split", []string{
				`{"tool_calls":[{"index":0,"function":{"name":"first"}},{"index":1,"id":"b","function":{"name":"second","arguments":"{"}}]}`,
				fmt.Sprintf(`{"tool_calls":[{"index":0,"function":{"arguments":%q}}]}`, first),
				orderThought,
				`{"tool_calls":[{"index":1,"function":{"arguments":"}"}}]}`,
				orderText,
				fmt.Sprintf(`{"tool_calls":[{"index":0,"function":{"arguments":%q}}]}`, last),
				`{"tool_calls":[{"index":0,"id":"a"}]}`, orderSignature,
			},
			[]string{"a:first:" + first + last + ":c2ln", "b:second:{}:", "true:why", "false:after"},
			[]string{"a:first", "input_json_delta:" + first, "input_json_delta:" + last, "b:second", "input_json_delta:{", "input_json_delta:}",
				"thinking", "thinking_delta:why", "text", "text_delta:after"},
		},
		{
			"separate-blocks", []string{
				orderHeader, orderText,
				`{"tool_calls":[{"index":1,"id":"b","function":{"name":"second","arguments":"{}"}}]}`,
				orderThought, `{"tool_calls":[{"index":0,"function":{"arguments":"{}"}}]}`,
			},
			[]string{"a:first:{}:", "false:after", "b:second:{}:", "true:why"},
			[]string{"a:first", "input_json_delta:{}", "text", "text_delta:after", "b:second", "input_json_delta:{}", "thinking", "thinking_delta:why"},
		},
	} {
		t.Run(tc.name+"/Gemini", func(t *testing.T) {
			got := geminiOrder(t, orderRelay(t, gemini.NewStreamEncoder(), tc.deltas))
			require.Equal(t, append(tc.gemini, "STOP:8:5:13"), got)
		})
		t.Run(tc.name+"/Messages", func(t *testing.T) {
			got := messagesOrder(t, orderRelay(t, claude.NewStreamEncoder(), tc.deltas))
			want := append([]string{"s:mock"}, tc.messages...)
			require.Equal(t, append(want, "tool_use:8:5", "message_stop"), got)
		})
	}
}

// A conventional header must produce a complete call before finish (also
// TestRoundTrip_StreamingToolCall and TestStreamToolsChatInterleavedFragments).
// Gemini cannot retrospectively attach a signature to that emitted part.
func TestStreamBlockOrderCommittedUnsigned(t *testing.T) {
	const args = `{"tool_calls":[{"index":0,"function":{"arguments":"{}"}}]}`
	d, e := chat.NewStreamDecoder(), gemini.NewStreamEncoder()
	ds, err := d.DecodeChunk(orderFrame(orderHeader) + orderFrame(args))
	require.NoError(t, err)
	events := e.EncodeDeltas(ds)
	require.Len(t, events, 1)
	require.Equal(t, []string{"a:first:{}:"}, geminiOrder(t, events[0].String()))
	frames := []string{
		orderPayload(orderHeader),
		orderPayload(args),
		orderPayload(orderSignature),
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "[DONE]",
	}
	wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
	require.ErrorContains(t, err, "signature")
	require.Equal(t, []string{"a:first:{}:"}, geminiOrder(t, wire))
}

func TestStreamBlockOrderLimits(t *testing.T) {
	for _, tc := range []struct {
		name, delta string
		count       int
	}{
		{"fragments", orderThought, 1 << 16},
		{"bytes", `{"content":"` + strings.Repeat("a", 512<<10) + `"}`, 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := chat.NewStreamDecoder()
			_, err := d.DecodeChunk(orderFrame(orderTool))
			require.NoError(t, err)
			frame := orderFrame(tc.delta)
			var leaked bool
			for range tc.count {
				ds, err := d.DecodeChunk(frame)
				if err != nil {
					t.Fatal(err)
				}
				leaked = leaked || len(ds) != 0
			}
			ds, err := d.DecodeChunk("data: [DONE]\n\n")
			require.NoError(t, err)
			_, err = d.Finish()
			require.ErrorContains(t, err, "limit")
			require.False(t, leaked)
			require.Empty(t, ds)
		})
	}
}

func TestStreamBlockOrderNoInventedArguments(t *testing.T) {
	frames := []string{orderPayload(orderHeader), orderPayload(orderText), `[DONE]`}
	wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
	require.Error(t, err)
	require.Empty(t, wire)
}

func TestStreamBlockOrderEscapedClosure(t *testing.T) {
	d := chat.NewStreamDecoder()
	ds, err := d.DecodeChunk(orderFrame(orderHeader) + orderFrame(orderThought))
	require.NoError(t, err)
	require.Equal(t, []p.IRStreamDelta{p.DeltaMessageStart{ID: "s", Model: "mock"}}, ds)
	const a = `{"s":"\`
	const b = `"}","n":{}`
	for _, part := range []string{a, b, "}"} {
		ds, err = d.DecodeChunk(orderFrame(fmt.Sprintf(`{"tool_calls":[{"index":0,"function":{"arguments":%q}}]}`, part)))
		require.NoError(t, err)
		if part != "}" {
			require.Empty(t, ds)
		}
	}
	require.Equal(t, []p.IRStreamDelta{
		p.DeltaToolCallStart{ID: "a", Name: "first"},
		p.DeltaToolCallArgs{Arguments: a}, p.DeltaToolCallArgs{Arguments: b}, p.DeltaToolCallArgs{Arguments: "}"},
		p.DeltaThinking{Text: "why"},
	}, ds)
}

func TestStreamBlockOrderDistinctIndices(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("indices require 64-bit int")
	}
	// Adjacent integers above float64's exact range must not merge their metadata.
	const delta = `{"tool_calls":[{"index":9007199254740992,"id":"a","function":{"name":"first","arguments":"{}"}},{"index":9007199254740993,"id":"b","function":{"name":"second","arguments":"{}"}}]}`
	wire := orderRelay(t, gemini.NewStreamEncoder(), []string{delta, orderText})
	require.Equal(t, []string{"a:first:{}:", "b:second:{}:", "false:after", "STOP:8:5:13"}, geminiOrder(t, wire))
}
