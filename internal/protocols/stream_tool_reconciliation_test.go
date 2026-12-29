package protocols_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	p "github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/chat/agent"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

type toolStreamWriter struct{ strings.Builder }

func (*toolStreamWriter) Inject(http.Header) {}
func (*toolStreamWriter) Commit(int) error   { return nil }
func (*toolStreamWriter) Flush() error       { return nil }

// Use the real scanner and relay, but no sockets or upstream services.
func relayTools(dec p.StreamDecoder, enc p.StreamEncoder, frames ...string) (string, error) {
	var w toolStreamWriter
	body := "data: " + strings.Join(frames, "\n\ndata: ") + "\n\n"
	_, err := p.IRStreamRelay(&w, &http.Response{Body: io.NopCloser(strings.NewReader(body))}, dec, enc, nil, nil, nil)
	return w.String(), err
}

func chatToolFrames(calls ...string) []string {
	var frames []string
	for _, c := range calls {
		frames = append(frames, `{"id":"s","choices":[{"delta":{"tool_calls":[`+c+`]}}]}`)
	}
	return append(frames, `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, `[DONE]`)
}

const toolJSON = `{"n":900719925474099312345,"x":[1.2300e-25,"東京"]}`

func TestStreamToolsChatInterleavedFragments(t *testing.T) {
	// Both calls have the same name. B closes first; neither its fragments
	// nor its metadata may overtake A while the decoder reconciles headers.
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("splitID=%t", split), func(t *testing.T) {
			first := `{"index":0,"id":"a","function":{"name":"lookup","arguments":""}}`
			if split {
				first = `{"index":0,"function":{"name":"lookup"}}`
			}
			calls := []string{
				first,
				`{"index":1,"id":"b","function":{"name":"lookup","arguments":""}}`,
				fmt.Sprintf(`{"index":0,"function":{"arguments":%q}}`, toolJSON[:11]),
				`{"index":1,"function":{"arguments":"{\"n\":-2.7"}}`,
				`{"index":1,"function":{"arguments":"5}"}}`,
				fmt.Sprintf(`{"index":0,"function":{"arguments":%q}}`, toolJSON[11:]),
			}
			want := []p.IRStreamDelta{p.DeltaMessageStart{ID: "s"}}
			if split {
				calls = append(calls, `{"index":0,"id":"a"}`, `{"index":0,"extra_content":{"google":{"thought_signature":"c2ln"}}}`)
				want = append(want, agent.SignatureDelta{Index: 0, Signature: "c2ln"})
			}
			want = append(want,
				p.DeltaToolCallStart{Index: 0, ID: "a", Name: "lookup"},
				p.DeltaToolCallStart{Index: 1, ID: "b", Name: "lookup"},
				p.DeltaToolCallArgs{Index: 0, Arguments: toolJSON[:11]},
				p.DeltaToolCallArgs{Index: 1, Arguments: `{"n":-2.7`},
				p.DeltaToolCallArgs{Index: 1, Arguments: `5}`},
				p.DeltaToolCallArgs{Index: 0, Arguments: toolJSON[11:]},
			)
			d := chat.NewStreamDecoder()
			var got []p.IRStreamDelta
			for i, frame := range chatToolFrames(calls...) {
				ds, err := d.DecodeChunk("data: " + frame + "\n\n")
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, ds...)
				if i == len(calls)-1 && !reflect.DeepEqual(got, want) {
					t.Fatalf("before finish: got %+v, want %+v", got, want)
				}
			}
			tail, err := d.Finish()
			want = append(want, p.DeltaDone{StopReason: "tool_calls"})
			if err != nil || !reflect.DeepEqual(append(got, tail...), want) {
				t.Fatalf("finish: got %+v tail %+v err %v", got, tail, err)
			}
		})
	}
}

func TestStreamToolsChatSplitMetadata(t *testing.T) {
	frames := chatToolFrames(
		`{"index":0,"id":"a","function":{}}`,
		`{"index":1,"id":"b","function":{"name":"second","arguments":"{}"}}`,
		`{"index":0,"function":{"arguments":"{\"n\":"}}`,
		fmt.Sprintf(`{"index":0,"function":{"name":"first","arguments":%q}}`, toolJSON[5:]),
		`{"index":0,"extra_content":{"google":{"thought_signature":"c2ln"}}}`,
		`{"index":0,"id":"a","function":{"name":"first"},"extra_content":{"google":{"thought_signature":"c2ln"}}}`,
	)
	wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, line := range strings.Split(wire, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var chunk struct {
			Candidates []struct {
				FinishReason string
				Content      struct {
					Parts []struct {
						ThoughtSignature string
						FunctionCall     struct {
							ID, Name string
							Args     json.RawMessage
						}
					}
				}
			}
		}
		if err := json.Unmarshal([]byte(line[6:]), &chunk); err != nil {
			t.Fatal(err)
		}
		for _, c := range chunk.Candidates {
			for _, part := range c.Content.Parts {
				f := part.FunctionCall
				got = append(got, f.ID+":"+f.Name+":"+string(f.Args)+":"+part.ThoughtSignature)
			}
			if c.FinishReason != "" {
				got = append(got, c.FinishReason)
			}
		}
	}
	if strings.Join(got, "|") != "a:first:"+toolJSON+":c2ln|b:second:{}:|STOP" {
		t.Fatalf("client parts: %v", got)
	}
}

func TestStreamToolsChatRejectLateConflict(t *testing.T) {
	for name, late := range map[string]string{"id": `"id":"other"`, "name": `"function":{"name":"other"}`, "signature": `"extra_content":{"google":{"thought_signature":"other"}}`} {
		t.Run(name, func(t *testing.T) {
			frames := chatToolFrames(`{"index":0,"id":"a","function":{"name":"first","arguments":"{}"},"extra_content":{"google":{"thought_signature":"c2ln"}}}`, `{"index":0,`+late+`}`)
			wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
			if err == nil || strings.Contains(wire, `"STOP"`) {
				t.Fatalf("conflict: err=%v wire=%s", err, wire)
			}
		})
	}
}

func TestStreamToolsGeminiBlockedQueue(t *testing.T) {
	for name, args := range map[string]string{"malformed": `{"x":bad}`, "partial": `{"x":`, "nonobject": `[]`} {
		t.Run(name, func(t *testing.T) {
			e := gemini.NewStreamEncoder()
			events := e.EncodeDeltas([]p.IRStreamDelta{p.DeltaToolCallStart{ID: "a", Name: "first"}, p.DeltaToolCallArgs{Arguments: args}, p.DeltaToolCallStart{Index: 1, ID: "b", Name: "second"}, p.DeltaToolCallArgs{Index: 1, Arguments: "{}"}, p.DeltaDone{StopReason: "tool_calls"}})
			events = append(events, e.EncodeDone()...)
			if len(events) != 1 || !strings.Contains(events[0].Data, `"finishReason":"MALFORMED_FUNCTION_CALL"`) {
				t.Fatalf("expected explicit failure, got %+v", events)
			}
		})
	}
}

func TestStreamToolsChatInvalidToGemini(t *testing.T) {
	for name, args := range map[string]string{"malformed": `{"x":bad}`, "partial": `{"x":`, "trailing": `{}broken`} {
		t.Run(name, func(t *testing.T) {
			frames := chatToolFrames(fmt.Sprintf(`{"index":0,"id":"a","function":{"name":"first","arguments":%q}}`, args), `{"index":1,"id":"b","function":{"name":"second","arguments":"{}"}}`)
			wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
			if err == nil || strings.Contains(wire, `"STOP"`) {
				t.Fatalf("invalid tool: err=%v wire=%s", err, wire)
			}
		})
	}
}

const addedTool = `{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_a","call_id":"a","name":"first","arguments":""}}`
const partialTool = `{"type":"response.function_call_arguments.delta","output_index":2,"delta":"{\"n\":"}`
const completedTools = `{"type":"response.completed","response":{"status":"completed"}}`

func toolItem(args string) string {
	return fmt.Sprintf(`{"type":"function_call","id":"fc_a","call_id":"a","name":"first","arguments":%q}`, args)
}
func doneTool(args string) string {
	return `{"type":"response.output_item.done","item":` + toolItem(args) + `}`
}
func terminalTool(args string) string {
	return `{"type":"response.completed","response":{"output":[` + toolItem(args) + `]}}`
}

// Read the Chat wire independently of the Chat decoder under test.
func checkChatTools(t *testing.T, wire string, want string) {
	t.Helper()
	var calls []string
	var finish, done int
	for _, line := range strings.Split(wire, "\n") {
		if line == "data: [DONE]" {
			done++
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var chunk struct {
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Calls []struct {
						Index    int
						ID       string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
			}
		}
		if err := json.Unmarshal([]byte(line[6:]), &chunk); err != nil {
			t.Fatal(err)
		}
		for _, c := range chunk.Choices {
			for _, f := range c.Delta.Calls {
				if finish != 0 || done != 0 {
					t.Fatal("tool after terminal")
				}
				if f.ID != "" || f.Function.Name != "" {
					if f.Index != len(calls) {
						t.Fatalf("duplicate or unordered start: %s", wire)
					}
					calls = append(calls, f.ID+":"+f.Function.Name+":")
				}
				if f.Index < 0 || f.Index >= len(calls) {
					t.Fatalf("orphan argument: %s", wire)
				}
				calls[f.Index] += f.Function.Arguments
			}
			if c.Finish == "tool_calls" {
				finish++
			}
		}
	}
	if got := strings.Join(calls, "|"); got != want || finish != 1 || done != 1 {
		t.Fatalf("calls=%s finish=%d done=%d", got, finish, done)
	}
}

func TestStreamToolsResponsesSnapshots(t *testing.T) {
	final := fmt.Sprintf(`{"type":"response.function_call_arguments.done","output_index":2,"arguments":%q}`, toolJSON)
	for name, frames := range map[string][]string{
		"outerID":        {addedTool, partialTool, fmt.Sprintf(`{"type":"response.output_item.done","item_id":"fc_a","item":{"type":"function_call","arguments":%q}}`, toolJSON), completedTools},
		"itemPrefix":     {addedTool, partialTool, doneTool(toolJSON), completedTools},
		"terminalPrefix": {addedTool, partialTool, terminalTool(toolJSON)},
		"itemOnly":       {doneTool(toolJSON), completedTools},
		"terminalOnly":   {terminalTool(toolJSON)},
		"repeated":       {addedTool, partialTool, final, doneTool(toolJSON), terminalTool(toolJSON)},
		"itemID":         {addedTool, `{"type":"response.function_call_arguments.delta","item_id":"fc_a","delta":"{}"}`, completedTools},
		"callID":         {addedTool, `{"type":"response.function_call_arguments.done","call_id":"a","arguments":"{}"}`, completedTools},
	} {
		t.Run(name, func(t *testing.T) {
			wire, err := relayTools(responses.NewStreamDecoder(), chat.NewStreamEncoder(), frames...)
			if err != nil {
				t.Fatal(err)
			}
			want := toolJSON
			if name == "itemID" || name == "callID" {
				want = "{}"
			}
			checkChatTools(t, wire, "a:first:"+want)
		})
	}
}

func TestStreamToolsResponsesParallelNoIndex(t *testing.T) {
	a := strings.Replace(addedTool, `"output_index":2,`, "", 1)
	b := `{"type":"response.output_item.added","item":{"type":"function_call","id":"fc_b","call_id":"b","name":"second"}}`
	wire, err := relayTools(responses.NewStreamDecoder(), chat.NewStreamEncoder(), a, b,
		`{"type":"response.output_item.done","item":{"type":"function_call","call_id":"b","arguments":"{}"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_a","delta":"{\"n\":"}`, terminalTool(toolJSON))
	if err != nil {
		t.Fatal(err)
	}
	checkChatTools(t, wire, "a:first:"+toolJSON+"|b:second:{}")
}

func TestStreamToolsResponsesRejectConflict(t *testing.T) {
	for name, frames := range map[string][]string{
		"item":             {partialTool, doneTool(`{"m":1}`), completedTools},
		"terminal":         {partialTool, terminalTool(`{"m":1}`)},
		"afterDone":        {`{"type":"response.function_call_arguments.done","output_index":2,"arguments":"{}"}`, terminalTool(toolJSON)},
		"afterItem":        {doneTool(toolJSON), terminalTool(`{}`)},
		"identity":         {strings.Replace(doneTool(toolJSON), `"call_id":"a"`, `"call_id":"b"`, 1), completedTools},
		"incompleteStatus": {strings.Replace(doneTool(toolJSON), `"name":"first"`, `"name":"first","status":"incomplete"`, 1), completedTools},
		"incomplete":       {partialTool, completedTools},
		"malformed":        {terminalTool(`{"n":bad}`)},
	} {
		t.Run(name, func(t *testing.T) {
			wire, err := relayTools(responses.NewStreamDecoder(), chat.NewStreamEncoder(), append([]string{addedTool}, frames...)...)
			if err == nil || strings.Contains(wire, "[DONE]") || strings.Contains(wire, `"finish_reason":"tool_calls"`) {
				t.Fatalf("conflict: err=%v wire=%s", err, wire)
			}
		})
	}
}

func TestStreamToolsChatLateSignature(t *testing.T) {
	frames := chatToolFrames(`{"index":0,"id":"a","function":{"name":"first","arguments":"{}"}}`,
		`{"index":0,"function":{},"extra_content":{"google":{"thought_signature":"c2ln"}}}`)
	wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
	if err != nil || strings.Count(wire, `"thoughtSignature":"c2ln"`) != 1 || strings.Count(wire, `"functionCall"`) != 1 || !strings.Contains(wire, `"STOP"`) {
		t.Fatalf("late signature: err=%v wire=%s", err, wire)
	}
}

func TestStreamToolsChatSplitIndices(t *testing.T) {
	frames := chatToolFrames(`{"index":0,"id":"a","function":{}}`,
		`{"index":1,"id":"b","function":{"name":"second","arguments":"{}"}}`,
		fmt.Sprintf(`{"index":0,"function":{"name":"first","arguments":%q}}`, toolJSON))
	wire, err := relayTools(chat.NewStreamDecoder(), chat.NewStreamEncoder(), frames...)
	if err != nil {
		t.Fatal(err)
	}
	checkChatTools(t, wire, "a:first:"+toolJSON+"|b:second:{}")
}
func TestStreamToolsResponsesInvalidAtEOF(t *testing.T) {
	d := responses.NewStreamDecoder()
	for _, frame := range []string{addedTool, partialTool, doneTool(`{"n":`)} {
		if _, err := d.DecodeChunk(frame); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Finish(); err == nil {
		t.Fatal("incomplete function call accepted at EOF")
	}
}

func TestStreamToolsChatSignatureDuringArguments(t *testing.T) {
	frames := chatToolFrames(`{"index":0,"id":"a","function":{"name":"first","arguments":""}}`,
		`{"index":0,"function":{"arguments":"{"}}`,
		`{"index":0,"function":{"arguments":"}"},"extra_content":{"google":{"thought_signature":"c2ln"}}}`)
	wire, err := relayTools(chat.NewStreamDecoder(), gemini.NewStreamEncoder(), frames...)
	if err != nil || strings.Count(wire, `"thoughtSignature":"c2ln"`) != 1 || strings.Count(wire, `"functionCall"`) != 1 || !strings.Contains(wire, `"STOP"`) {
		t.Fatalf("signature during arguments: err=%v wire=%s", err, wire)
	}
}
