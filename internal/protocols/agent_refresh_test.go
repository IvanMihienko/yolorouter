package protocols_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	p "github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

const agentArgs = `{"n":900719925474099312345,"nested":[1.2300e-25,false,null,"東京"]}`
const agentSchema = `{"type":"object","properties":{"row":{"type":"object","properties":{"label":{"type":"string","enum":["","ok"]}},"required":["label"],"additionalProperties":false}},"required":["row"],"additionalProperties":false}`

var agentCodecs = []struct {
	name   string
	dec    p.RequestDecoder
	enc    p.RequestEncoder
	resp   p.ResponseEncoder
	parse  p.ResponseDecoder
	stream func() p.StreamEncoder
	read   func() p.StreamDecoder
}{
	{"chat", chat.RequestDecoder{}, chat.RequestEncoder{}, chat.ResponseEncoder{}, chat.ResponseDecoder{}, func() p.StreamEncoder { return chat.NewStreamEncoder() }, func() p.StreamDecoder { return chat.NewStreamDecoder() }},
	{"responses", responses.RequestDecoder{}, responses.RequestEncoder{}, responses.ResponseEncoder{}, responses.ResponseDecoder{}, func() p.StreamEncoder { return responses.NewStreamEncoder() }, func() p.StreamDecoder { return responses.NewStreamDecoder() }},
	{"claude", claude.RequestDecoder{}, claude.RequestEncoder{}, claude.ResponseEncoder{}, claude.ResponseDecoder{}, func() p.StreamEncoder { return claude.NewStreamEncoder() }, func() p.StreamDecoder { return claude.NewStreamDecoder() }},
	{"gemini", gemini.RequestDecoder{}, gemini.RequestEncoder{}, gemini.ResponseEncoder{}, gemini.ResponseDecoder{}, func() p.StreamEncoder { return gemini.NewStreamEncoder() }, func() p.StreamDecoder { return gemini.NewStreamDecoder() }},
}

func agentDecode(t *testing.T, d p.RequestDecoder, body string) *p.IRRequest {
	t.Helper()
	r, err := d.DecodeRequest([]byte(body), "local", false)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func agentEncode(t *testing.T, e p.RequestEncoder, r *p.IRRequest) string {
	t.Helper()
	b, err := e.EncodeRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAgentRefreshR01History(t *testing.T) {
	bodies := []string{
		fmt.Sprintf(`{"messages":[{"role":"assistant","tool_calls":[{"type":"function","id":"a","function":{"name":"find","arguments":%q}},{"type":"function","id":"b","function":{"name":"find","arguments":"{}"}}]},{"role":"tool","tool_call_id":"b","content":"second"},{"role":"tool","tool_call_id":"a","content":"first"}]}`, agentArgs),
		fmt.Sprintf(`{"input":[{"type":"function_call","id":"fc_1","call_id":"a","name":"find","arguments":%q},{"type":"function_call","call_id":"b","name":"find","arguments":"{}"},{"type":"function_call_output","call_id":"b","output":"second"},{"type":"function_call_output","call_id":"a","output":"first"}]}`, agentArgs),
		`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"find","input":` + agentArgs + `},{"type":"tool_use","id":"b","name":"find","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"second"},{"type":"tool_result","tool_use_id":"a","content":"first"}]}]}`,
		`{"contents":[{"role":"model","parts":[{"functionCall":{"id":"a","name":"find","args":` + agentArgs + `}},{"functionCall":{"id":"b","name":"find","args":{}}}]},{"role":"user","parts":[{"functionResponse":{"id":"b","name":"find","response":{"result":"second"}}},{"functionResponse":{"id":"a","name":"find","response":{"result":"first"}}}]}]}`,
	}
	for i, from := range agentCodecs {
		for _, to := range agentCodecs {
			t.Run(from.name+"-"+to.name, func(t *testing.T) {
				r := agentDecode(t, from.dec, bodies[i])
				wire := agentEncode(t, to.enc, r)
				if to.name == "gemini" && (strings.Count(wire, `"functionCall"`) != 2 || strings.Count(wire, `"name":"find"`) != 4 || strings.Count(wire, `"parts"`) != 2 || strings.Contains(wire, `"result":{"result"`)) {
					t.Fatalf("bad function parts: %s", wire)
				}
				got := agentDecode(t, to.dec, wire)
				var calls []p.IRToolCall
				var results []string
				for _, m := range got.Messages {
					calls = append(calls, m.ToolCalls...)
					for _, b := range m.Content {
						if tr, ok := b.(p.BlockToolResult); ok {
							results = append(results, tr.ToolUseID)
							if !strings.Contains(string(tr.Content), map[string]string{"b": "second", "a": "first"}[tr.ToolUseID]) {
								t.Errorf("wrong result: %s", tr.Content)
							}
						}
					}
				}
				if !reflect.DeepEqual(calls, agentCalls()) || strings.Join(results, ",") != "b,a" {
					t.Fatalf("corrupt history: %s", wire)
				}
			})
		}
	}
}
func agentCalls() []p.IRToolCall {
	return []p.IRToolCall{{ID: "a", Name: "find", Arguments: agentArgs}, {ID: "b", Name: "find", Arguments: "{}"}}
}

func TestAgentRefreshR01Response(t *testing.T) {
	for _, c := range agentCodecs {
		t.Run(c.name, func(t *testing.T) {
			r := p.NewIRResponse("local", "mock")
			r.StopReason = "tool_calls"
			r.ToolCalls = agentCalls()
			wire := c.resp.EncodeResponse(r)
			got, err := c.parse.DecodeResponse(wire)
			if err != nil || !reflect.DeepEqual(got.ToolCalls, r.ToolCalls) {
				t.Fatalf("%v: %s", err, wire)
			}
		})
	}
}

func TestAgentRefreshR01Stream(t *testing.T) {
	for _, src := range agentCodecs {
		for _, c := range agentCodecs {
			t.Run(src.name+"-"+c.name, func(t *testing.T) {
				enc, dec := src.stream(), c.read()
				var events []p.SSEEvent
				for _, d := range []p.IRStreamDelta{p.DeltaMessageStart{ID: "id", Model: "mock"},
					p.DeltaToolCallStart{Index: 0, ID: "a", Name: "find"},
					p.DeltaToolCallArgs{Index: 0, Arguments: agentArgs[:10]},
					p.DeltaToolCallStart{Index: 1, ID: "b", Name: "find"},
					p.DeltaToolCallArgs{Index: 1, Arguments: "{}"},
					p.DeltaToolCallArgs{Index: 0, Arguments: agentArgs[10:]},
					p.DeltaToolCallArgs{Index: 0, Arguments: ""},
					p.DeltaDone{StopReason: "tool_calls"},
				} {
					events = append(events, enc.EncodeDeltas([]p.IRStreamDelta{d})...)
				}
				events = append(events, enc.EncodeDone()...)
				var calls []p.IRToolCall
				sourceDecoder, targetEncoder := src.read(), c.stream()
				var translated []p.SSEEvent
				for _, e := range events {
					ds, err := sourceDecoder.DecodeChunk("data: " + e.Data + "\n\n")
					if err != nil {
						t.Fatal(err)
					}
					translated = append(translated, targetEncoder.EncodeDeltas(ds)...)
				}
				events = append(translated, targetEncoder.EncodeDone()...)
				var terminal bool
				for _, e := range events {
					if c.name == "responses" && strings.Contains(e.Data, `"response.completed"`) && strings.Count(e.Data, `"type":"function_call"`) != 2 {
						t.Errorf("terminal output missing: %s", e.Data)
					}
					ds, err := dec.DecodeChunk("data: " + e.Data + "\n\n")
					if err != nil {
						t.Fatal(err)
					}
					for _, d := range ds {
						switch v := d.(type) {
						case p.DeltaDone:
							terminal = true
						case p.DeltaToolCallStart:
							if v.Index != len(calls) {
								t.Fatalf("start index %d", v.Index)
							}
							calls = append(calls, p.IRToolCall{ID: v.ID, Name: v.Name})
						case p.DeltaToolCallArgs:
							if v.Index < 0 || v.Index >= len(calls) {
								t.Fatalf("orphan: %+v", v)
							}
							calls[v.Index].Arguments += v.Arguments
						}
					}
				}
				if !terminal || !reflect.DeepEqual(calls, agentCalls()) {
					t.Fatalf("bad stream calls: %+v", calls)
				}
			})
		}
	}

}
func TestAgentRefreshR05Signature(t *testing.T) {
	const parts = `[{"text":"before"},{"thoughtSignature":"c2ln","functionCall":{"id":"a","name":"find","args":{}}},{"functionCall":{"id":"b","name":"find","args":{}}}]`
	const body = `{"candidates":[{"content":{"role":"model","parts":` + parts + `},"finishReason":"STOP"}]}`
	r, err := (gemini.ResponseDecoder{}).DecodeResponse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	chatWire := (chat.ResponseEncoder{}).EncodeResponse(r)
	if strings.Count(string(chatWire), `"thought_signature":"c2ln"`) != 1 {
		t.Errorf("missing compatible signature: %s", chatWire)
	}
	var out struct {
		Choices []struct{ Message json.RawMessage }
	}
	if err := json.Unmarshal(chatWire, &out); err != nil {
		t.Fatal(err)
	}
	for _, req := range []*p.IRRequest{agentDecode(t, gemini.RequestDecoder{}, `{"contents":[{"role":"model","parts":`+parts+`}]}`), agentDecode(t, chat.RequestDecoder{}, `{"messages":[`+string(out.Choices[0].Message)+`]}`)} {
		wire := agentEncode(t, gemini.RequestEncoder{}, req)
		var decoded struct {
			Contents []struct {
				Parts []struct {
					ThoughtSignature string
					FunctionCall     struct{ ID string }
				}
			}
		}
		if err := json.Unmarshal([]byte(wire), &decoded); err != nil {
			t.Fatal(err)
		}
		ps := decoded.Contents[0].Parts
		if len(ps) != 3 || ps[1].FunctionCall.ID != "a" || ps[1].ThoughtSignature != "c2ln" || ps[2].ThoughtSignature != "" {
			t.Errorf("signature moved or lost: %s", wire)
		}
		if _, err := (claude.RequestEncoder{}).EncodeRequest(req); err == nil {
			t.Error("Claude accepted signed Gemini history")
		}
	}
}
func TestAgentRefreshR05Bound(t *testing.T) {
	for _, tc := range []struct {
		src          int
		body, marker string
	}{
		{2, `{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"opaque"},{"type":"tool_use","id":"t","name":"f","input":{}}]},{"role":"user","content":[{"type":"tool_result","status":"running","tool_use_id":"t"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"finished"}]}]}`, `"status":"running"`},
		{2, `{"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`, `"web_search_20250305"`},
		{1, `{"input":"more","previous_response_id":"resp_bound"}`, `"resp_bound"`},
		{1, `{"input":"more","tools":[{"type":"web_search"}]}`, `"web_search"`},
		{3, `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"tools":[{"googleSearch":{}}]}`, `"googleSearch"`},
	} {
		src := agentCodecs[tc.src]
		r := agentDecode(t, src.dec, tc.body)
		wire := agentEncode(t, src.enc, r)
		if !strings.Contains(wire, tc.marker) || strings.Contains(tc.body, "opaque") && (!strings.Contains(wire, "opaque") || !strings.Contains(wire, "finished")) {
			t.Errorf("native loss: %s", wire)
		}
		for i, c := range agentCodecs {
			if i != tc.src {
				if _, err := c.enc.EncodeRequest(r); err == nil {
					t.Errorf("%s -> %s dropped %s", src.name, c.name, tc.marker)
				}
			}
		}
	}
}

// Independent oracle for agentSchema: both objects are closed, both keys
// required, and label must be a string from the original two-value enum.
func matchesAgentSchema(raw string) bool {
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) != nil || len(obj) != 1 {
		return false
	}
	row, ok := obj["row"].(map[string]any)
	if !ok || len(row) != 1 {
		return false
	}
	label, ok := row["label"].(string)
	return ok && (label == "" || label == "ok")
}

func TestAgentRefreshR06Schema(t *testing.T) {
	for _, invalid := range []string{`{}`, `{"row":{}}`, `{"row":{"label":"wrong"}}`, `{"row":{"label":null}}`, `{"row":{"label":"","extra":0}}`, `{"row":{"label":"ok"},"extra":0}`} {
		if matchesAgentSchema(invalid) {
			t.Fatalf("oracle accepted %s", invalid)
		}
	}
	bodies := []string{
		`{"messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json_schema","json_schema":{"name":"answer","strict":true,"schema":` + agentSchema + `}}}`,
		`{"input":"hi","text":{"format":{"type":"json_schema","name":"answer","strict":true,"schema":` + agentSchema + `}}}`,
		`{"messages":[{"role":"user","content":"hi"}],"output_config":{"format":{"type":"json_schema","schema":` + agentSchema + `}}}`,
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"responseMimeType":"application/json","responseJsonSchema":` + agentSchema + `}}`,
	}
	for i, from := range agentCodecs {
		for j, to := range agentCodecs {
			t.Run(from.name+"-"+to.name, func(t *testing.T) {
				r := agentDecode(t, from.dec, bodies[i])
				wire := agentEncode(t, to.enc, r)
				if !strings.Contains(wire, agentSchema) || !strings.Contains(wire, []string{`"response_format"`, `"format"`, `"output_config"`, `"responseJsonSchema"`}[j]) || j < 2 && !strings.Contains(wire, `"strict":true`) {
					t.Fatalf("weakened output: %s", wire)
				}
				resp := p.NewIRResponse("id", "local")
				resp.Content = `{"row":{"label":""}}`
				resp.StopReason = "stop"
				got, err := to.parse.DecodeResponse(to.resp.EncodeResponse(resp))
				if err != nil || got.Content != resp.Content || !matchesAgentSchema(got.Content) {
					t.Fatalf("empty enum value lost: %v %+v", err, got)
				}
			})
		}
	}
	bad := agentDecode(t, chat.RequestDecoder{}, strings.Replace(bodies[0], `"enum":["","ok"]`, `"pattern":"^x"`, 1))
	if _, err := (gemini.RequestEncoder{}).EncodeRequest(bad); err == nil {
		t.Error("unsupported Gemini constraint silently accepted")
	}
}

func TestAgentRefreshR01Controls(t *testing.T) {
	r := agentDecode(t, chat.RequestDecoder{}, `{"messages":[{"role":"user","content":"hi"}],"parallel_tool_calls":false,"tools":[{"type":"function","function":{"name":"find","strict":true,"parameters":`+agentSchema+`}}]}`)
	for _, c := range agentCodecs[:3] {
		wire := agentEncode(t, c.enc, r)
		if !strings.Contains(wire, `"strict":true`) || (!strings.Contains(wire, `"parallel_tool_calls":false`) && !strings.Contains(wire, `"disable_parallel_tool_use":true`)) {
			t.Errorf("controls lost: %s", wire)
		}
	}
	if _, err := (gemini.RequestEncoder{}).EncodeRequest(r); err == nil {
		t.Error("unsupported serial-only strict tool silently allowed")
	}
}

func TestAgentRefreshR05StreamSignature(t *testing.T) {
	const frame = `data: {"candidates":[{"content":{"parts":[{"thoughtSignature":"c2ln","functionCall":{"name":"f","args":{},"id":"x"}},{"functionCall":{"name":"g","args":{},"id":"y"}}]}}]}`
	ds, err := gemini.NewStreamDecoder().DecodeChunk(frame + "\n\n")
	if err != nil {
		t.Fatal(err)
	}
	events := chat.NewStreamEncoder().EncodeDeltas(ds)
	var signed int
	for _, e := range events {
		if strings.Contains(e.Data, `"thought_signature":"c2ln"`) {
			signed++
			if !strings.Contains(e.Data, `"id":"x"`) {
				t.Error("signature moved to a different part")
			}
		}
	}
	if signed != 1 {
		t.Errorf("signed calls: %d", signed)
	}
}
func TestAgentRefreshR05NativeResponse(t *testing.T) {
	for _, tc := range []struct {
		i    int
		body string
	}{
		{2, `{"content":[{"type":"thinking","thinking":"","signature":"sig1"},{"type":"tool_use","id":"a","name":"f","input":{}}],"stop_reason":"tool_use"}`},
		{3, `{"candidates":[{"content":{"role":"model","parts":[{"text":"one","thoughtSignature":"sig1"},{"text":"two"},{"functionCall":{"name":"f","args":{}},"thoughtSignature":"sig2"}]},"finishReason":"STOP"}]}`},
	} {
		c := agentCodecs[tc.i]
		r, err := c.parse.DecodeResponse([]byte(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		wire := string(c.resp.EncodeResponse(r))
		if !strings.Contains(wire, "sig1") || tc.i == 3 && !strings.Contains(wire, "sig2") {
			t.Errorf("lost native parts: %s", wire)
		}
	}
}
func TestAgentRefreshR06Legacy(t *testing.T) {
	r := agentDecode(t, gemini.RequestDecoder{}, `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"responseMimeType":"application/json","responseSchema":{"type":"OBJECT","properties":{"label":{"type":"STRING"}}}}}`)
	wire := agentEncode(t, gemini.RequestEncoder{}, r)
	if !strings.Contains(wire, `"responseMimeType":"application/json"`) || !strings.Contains(wire, `"responseSchema"`) {
		t.Errorf("lost Gemini schema: %s", wire)
	}
	if _, err := (chat.RequestEncoder{}).EncodeRequest(r); err == nil {
		t.Error("legacy Gemini schema exported as JSON Schema")
	}
	r = agentDecode(t, responses.RequestDecoder{}, `{"input":"hi","text":{"format":{"type":"json_schema","name":"a","description":"label","strict":false,"schema":`+agentSchema+`}}}`)
	wire = agentEncode(t, chat.RequestEncoder{}, r)
	if !strings.Contains(wire, `"description":"label"`) || !strings.Contains(wire, `"strict":false`) {
		t.Errorf("lost format metadata: %s", wire)
	}
}
func TestAgentRefreshR01ResponsesIndex(t *testing.T) {
	d := responses.NewStreamDecoder()
	var calls []p.IRToolCall
	for _, data := range []string{
		`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_a","name":"find","call_id":"a"}}`,
		`{"type":"response.output_item.added","output_index":3,"item":{"type":"function_call","id":"fc_b","name":"find","call_id":"b"}}`,
		`{"type":"response.function_call_arguments.delta","output_index":3,"item_id":"fc_b","delta":"{}"}`,
		`{"type":"response.function_call_arguments.done","output_index":3,"item_id":"fc_b","arguments":"{}"}`,
		fmt.Sprintf(`{"type":"response.function_call_arguments.done","output_index":2,"item_id":"fc_a","arguments":%q}`, agentArgs),
	} {
		ds, err := d.DecodeChunk(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, delta := range ds {
			switch v := delta.(type) {
			case p.DeltaToolCallStart:
				if v.Index != len(calls) {
					t.Fatalf("output_index used as call index: %d", v.Index)
				}
				calls = append(calls, p.IRToolCall{ID: v.ID, Name: v.Name})
			case p.DeltaToolCallArgs:
				calls[v.Index].Arguments += v.Arguments
			}
		}
	}
	if !reflect.DeepEqual(calls, agentCalls()) {
		t.Errorf("bad done: %+v", calls)
	}
}
func TestAgentRefreshR05Storage(t *testing.T) {
	// Omitted function strictness independently requires native Responses.
	// Prove the target accepts the same request without the storage control.
	t.Run("storage_only", func(t *testing.T) {
		const prefix = `{"input":"hello"`
		base := agentDecode(t, responses.RequestDecoder{}, prefix+`}`)
		agentEncode(t, claude.RequestEncoder{}, base)
		for _, control := range []string{`"include":["reasoning.encrypted_content"]`, `"store":true`, `"store":false`} {
			req := agentDecode(t, responses.RequestDecoder{}, prefix+`,`+control+`}`)
			if !strings.Contains(agentEncode(t, responses.RequestEncoder{}, req), control) {
				t.Errorf("lost %s without tools", control)
			}
			if _, err := (claude.RequestEncoder{}).EncodeRequest(req); err == nil {
				t.Errorf("silently discarded %s without tools", control)
			}
		}
	})
	for _, control := range []string{`"include":["reasoning.encrypted_content"]`, `"store":true`, `"store":false`} {
		body := `{"input":"hello","tools":[{"type":"function","name":"foo","parameters":{"type":"object"}}],` + control + `}`
		req, err := (responses.RequestDecoder{}).DecodeRequest([]byte(body), "lab", false)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := (responses.RequestEncoder{}).EncodeRequest(req)
		if err != nil || !strings.Contains(string(wire), control) {
			t.Errorf("lost %s: %v", control, err)
		}
		if _, err := (claude.RequestEncoder{}).EncodeRequest(req); err == nil {
			t.Error("nonportable control silently discarded")
		}
	}
}
func TestAgentRefreshR01PartialArguments(t *testing.T) {
	for _, tc := range []struct {
		name, partial, final string
		conflict             bool
	}{
		{"partial", `{"n":`, agentArgs, false}, {"repeated", agentArgs, agentArgs, false}, {"conflict", `{"n":1}`, agentArgs, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := responses.NewStreamDecoder()
			var got strings.Builder
			for _, frame := range []string{
				`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_a","name":"find","call_id":"a"}}`,
				fmt.Sprintf(`{"type":"response.function_call_arguments.delta","output_index":2,"item_id":"fc_a","delta":%q}`, tc.partial),
				fmt.Sprintf(`{"type":"response.function_call_arguments.done","output_index":2,"item_id":"fc_a","arguments":%q}`, tc.final),
				fmt.Sprintf(`{"type":"response.function_call_arguments.done","output_index":2,"item_id":"fc_a","arguments":%q}`, tc.final),
			} {
				ds, err := d.DecodeChunk(frame)
				if err != nil {
					t.Fatal(err)
				}
				for _, delta := range ds {
					if a, ok := delta.(p.DeltaToolCallArgs); ok {
						got.WriteString(a.Arguments)
					}
				}
			}
			_, err := d.Finish()
			if (err != nil) != tc.conflict || !tc.conflict && got.String() != tc.final {
				t.Errorf("argument finalization mismatch: length=%d conflict=%v", got.Len(), err != nil)
			}
		})
	}
}
func TestAgentRefreshMessagesStart(t *testing.T) {
	for _, first := range []p.IRStreamDelta{p.DeltaText{Text: "ok"}, p.DeltaThinking{Text: "reason"}, p.DeltaToolCallStart{Index: 0, ID: "call_a", Name: "find"}} {
		e := claude.NewStreamEncoder()
		got := e.EncodeDeltas([]p.IRStreamDelta{first, p.DeltaMessageStart{ID: "late", Model: "private"}})
		if len(got) < 2 || got[0].Event != "message_start" || got[1].Event != "content_block_start" {
			t.Errorf("%T: missing start", first)
			continue
		}
		for _, event := range got[1:] {
			if event.Event == "message_start" {
				t.Errorf("%T: duplicate start", first)
			}
		}
	}
}
