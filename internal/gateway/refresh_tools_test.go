package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

// R01: the upstream speaks only its own wire. The second request is built
// from the public stream, not from the fixture or a gateway codec round trip.
func TestRefreshR01Tools(t *testing.T) {
	wires := []string{"chat", "responses", "messages", "gemini"}
	for _, in := range wires {
		for _, out := range wires {
			t.Run(in+"_to_"+out, func(t *testing.T) {
				db := testutil.NewSQLiteDB(t)
				svc := newSvc(t, db)
				var hits atomic.Int32
				received := make(chan []byte, 2)
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					turn := hits.Add(1)
					body, err := io.ReadAll(r.Body)
					if err != nil || turn > 2 {
						t.Errorf("unexpected dispatch %d or read failure: %v", turn, err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					received <- body
					path := r01Path(out, "actual", turn == 1)
					if r.Method != http.MethodPost || r.URL.Path != path || (out == "gemini" && turn == 1 && r.URL.Query().Get("alt") != "sse") {
						t.Errorf("turn %d: got %s %s, want POST %s", turn, r.Method, r.URL.Path, path)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if turn == 1 {
						r01Stream(t, w, out)
					} else {
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, r01Answer[out])
					}
				}))
				defer up.Close()

				seed := createProvider
				switch out {
				case "responses":
					seed = createResponsesProvider
				case "messages":
					seed = createAnthropicProvider
				case "gemini":
					seed = createGeminiProvider
				}
				p := seed(t, db, "local", up.URL)
				createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
				model := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
				grant := createAPIKey(t, db, APIKeyStatusActive, []uint{model.ID})
				send := func(calls []r01Call) []byte {
					t.Helper()
					stream := calls == nil
					ctx, rec := newCtxPath(r01Path(in, "lab", stream), r01Request(t, in, calls))
					if in == "messages" {
						ctx.Request.Header.Set("anthropic-version", "2023-06-01")
					}
					svc.Handle(ctx, grant)
					require.Equal(t, http.StatusOK, rec.Code, "stream=%v, dispatches=%d", stream, hits.Load())
					require.Len(t, received, 1, "expected exactly one upstream request this turn")
					r01Receiver(t, in, out, <-received, stream)
					if stream {
						require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
					}
					return rec.Body.Bytes()
				}
				calls := r01ReadStream(t, in, out, send(nil))
				r01CheckCalls(t, "client", calls)
				r01CheckAnswer(t, in, send(calls))
				require.Equal(t, int32(2), hits.Load())
			})
		}
	}
}

func r01Path(wire, model string, stream bool) string {
	switch wire {
	case "chat":
		return "/v1/chat/completions"
	case "responses":
		return "/v1/responses"
	case "messages":
		return "/v1/messages"
	default:
		if stream {
			return "/v1beta/models/" + model + ":streamGenerateContent"
		}
		return "/v1beta/models/" + model + ":generateContent"
	}
}

type r01Call struct{ id, name, args string }

// Same tool twice: neither name nor arrival order can identify a result.
// Both integers are beyond float64's exact range and differ by just one.
var r01Want = []r01Call{
	{"call_A", "lookup", `{"n":900719925474099312345,"row":[1.234567890123456789e-25,false,null,"東京"]}`},
	{"call_B", "lookup", `{"n":900719925474099312346,"row":[-2.75,true,null,"B"]}`},
}

var r01Results = []string{"north", "south"}

func r01Stream(t *testing.T, w http.ResponseWriter, wire string) {
	w.Header().Set("Content-Type", "text/event-stream")
	seq := 0
	emit := func(event, data string, args ...any) {
		if event != "" {
			if _, err := fmt.Fprintf(w, "event: %s\n", event); err != nil {
				t.Errorf("write fixture: %v", err)
				return
			}
			prefix := fmt.Sprintf(`{"type":%q`, event)
			if wire == "responses" {
				prefix += fmt.Sprintf(`,"sequence_number":%d`, seq)
				seq++
			}
			if data != "{}" {
				prefix += ","
			}
			data = prefix + data[1:]
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", fmt.Sprintf(data, args...)); err != nil {
			t.Errorf("write fixture: %v", err)
			return
		}
		w.(http.Flusher).Flush()
	}
	// Split at different digits so even a swap of the prefixes is observable.
	// Chat and Responses can interleave calls;
	// Messages streams one block at a time, Gemini sends whole Part objects.
	cuts := [...]int{11, 19}
	fragments := func(delta func(int, string)) {
		for i, c := range r01Want {
			delta(i, c.args[:cuts[i]])
		}
		for i := len(r01Want) - 1; i >= 0; i-- {
			delta(i, r01Want[i].args[cuts[i]:])
		}
	}
	switch wire {
	case "chat":
		const chunk = `{"id":"chatcmpl_r01","object":"chat.completion.chunk","model":"actual","created":1,"choices":[{"index":0,"delta":%s,"finish_reason":%s}]}`
		emit("", chunk, `{"role":"assistant"}`, `null`)
		for i, c := range r01Want {
			emit("", chunk, fmt.Sprintf(`{"tool_calls":[{"index":%d,"id":%q,"type":"function","function":{"name":%q,"arguments":""}}]}`, i, c.id, c.name), `null`)
		}
		fragments(func(i int, part string) {
			emit("", chunk, fmt.Sprintf(`{"tool_calls":[{"index":%d,"function":{"arguments":%q}}]}`, i, part), `null`)
		})
		emit("", chunk, `{}`, `"tool_calls"`)
		emit("", `{"id":"chatcmpl_r01","object":"chat.completion.chunk","model":"actual","created":1,"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":40,"total_tokens":48}}`)
		emit("", "[DONE]")
	case "responses":
		emit("response.created", `{"response":{"id":"resp_r01","object":"response","model":"actual","status":"in_progress","output":[]}}`)
		var items []string
		for i, c := range r01Want {
			const item = `{"type":"function_call","id":"fc_%d","call_id":%q,"name":%q,"arguments":%q,"status":%q}`
			emit("response.output_item.added", `{"output_index":%d,"item":%s}`, i, fmt.Sprintf(item, i, c.id, c.name, "", "in_progress"))
			items = append(items, fmt.Sprintf(item, i, c.id, c.name, c.args, "completed"))
		}
		fragments(func(i int, part string) {
			emit("response.function_call_arguments.delta", `{"output_index":%d,"item_id":"fc_%d","delta":%q}`, i, i, part)
		})
		for i, c := range r01Want {
			emit("response.function_call_arguments.done", `{"output_index":%d,"item_id":"fc_%d","name":%q,"arguments":%q}`, i, i, c.name, c.args)
			emit("response.output_item.done", `{"output_index":%d,"item":%s}`, i, items[i])
		}
		emit("response.completed", `{"response":{"id":"resp_r01","object":"response","model":"actual","status":"completed","output":[%s],"usage":{"input_tokens":8,"output_tokens":40,"total_tokens":48}}}`, strings.Join(items, ","))
	case "messages":
		emit("message_start", `{"message":{"id":"msg_r01","type":"message","role":"assistant","model":"actual","content":[],"stop_reason":null,"usage":{"input_tokens":8,"output_tokens":0}}}`)
		for i, c := range r01Want {
			emit("content_block_start", `{"index":%d,"content_block":{"type":"tool_use","id":%q,"name":%q,"input":{}}}`, i, c.id, c.name)
			for _, part := range []string{c.args[:cuts[i]], c.args[cuts[i]:]} {
				emit("content_block_delta", `{"index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`, i, part)
			}
			emit("content_block_stop", `{"index":%d}`, i)
		}
		emit("message_delta", `{"delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":40}}`)
		emit("message_stop", `{}`)
	case "gemini":
		var parts []string
		for _, c := range r01Want {
			parts = append(parts, fmt.Sprintf(`{"functionCall":{"id":%q,"name":%q,"args":%s}}`, c.id, c.name, c.args))
		}
		emit("", `{"modelVersion":"actual","candidates":[{"index":0,"content":{"role":"model","parts":[%s]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":40,"totalTokenCount":48}}`, strings.Join(parts, ","))
	}
}

// Decode client-visible argument deltas independently. In particular, never
// append Responses done snapshots to the deltas or use item IDs as call IDs.
func r01ReadStream(t *testing.T, wire, upstream string, body []byte) []r01Call {
	var calls []r01Call
	fragments := make(map[int]int)
	add := func(i int, part string) {
		if part != "" {
			fragments[i]++
			calls[i].args += part
		}
	}
	var itemIDs []string
	var argsDone, itemsDone [2]bool
	var terminal, finished bool
	var blocks int
	var event string
	for _, line := range strings.Split(string(body), "\n") {
		if name, ok := strings.CutPrefix(line, "event:"); ok {
			event = strings.TrimSpace(name)
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		require.False(t, terminal, "data after terminal event")
		data = strings.TrimSpace(data)
		if wire == "chat" && data == "[DONE]" {
			assert.True(t, finished, "missing tool_calls before [DONE]")
			terminal = true
			continue
		}
		var e struct {
			Type    string
			Index   *int
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Tools []struct {
						Index    *int
						ID, Type string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
			}
			OutputIndex *int   `json:"output_index"`
			ItemID      string `json:"item_id"`
			Item        r01Item
			Arguments   string
			Response    struct {
				Status string
				Output []r01Item
			}
			Block      r01Item `json:"content_block"`
			Delta      json.RawMessage
			Candidates []struct {
				FinishReason string
				Content      struct {
					Parts []struct{ FunctionCall *r01Item }
				}
			}
		}
		require.NoError(t, json.Unmarshal([]byte(data), &e))
		// Responses can use data-only SSE with the event type in JSON.
		if wire == "messages" || event != "" {
			assert.Equal(t, e.Type, event, "SSE event name")
			event = ""
		}
		switch wire {
		case "chat":
			for _, choice := range e.Choices {
				for _, tool := range choice.Delta.Tools {
					require.NotNil(t, tool.Index)
					i := *tool.Index
					if tool.ID != "" {
						require.Equal(t, len(calls), i)
						assert.Equal(t, "function", tool.Type)
						calls = append(calls, r01Call{tool.ID, tool.Function.Name, ""})
					}
					require.True(t, i >= 0 && i < len(calls), "unknown tool index %d", i)
					add(i, tool.Function.Arguments)
				}
				if choice.Finish != "" {
					assert.Equal(t, "tool_calls", choice.Finish)
					finished = true
				}
			}
		case "responses":
			switch e.Type {
			case "response.output_item.added":
				require.NotNil(t, e.OutputIndex)
				require.Equal(t, len(calls), *e.OutputIndex)
				require.Less(t, len(calls), len(itemsDone))
				assert.NotEmpty(t, e.Item.ID)
				assert.NotContains(t, itemIDs, e.Item.ID)
				itemIDs = append(itemIDs, e.Item.ID)
				calls = append(calls, e.Item.responseCall(t))
			case "response.function_call_arguments.delta", "response.function_call_arguments.done", "response.output_item.done":
				require.NotNil(t, e.OutputIndex)
				i := *e.OutputIndex
				require.True(t, i >= 0 && i < len(calls), "unknown output index %d", i)
				if e.Type == "response.output_item.done" {
					assert.True(t, argsDone[i])
					assert.False(t, itemsDone[i])
					itemsDone[i] = true
					assert.Equal(t, itemIDs[i], e.Item.ID)
					assert.Equal(t, calls[i], e.Item.responseCall(t))
					continue
				}
				assert.False(t, argsDone[i], "arguments after done")
				assert.Equal(t, itemIDs[i], e.ItemID)
				if e.Type == "response.function_call_arguments.delta" {
					var part string
					require.NoError(t, json.Unmarshal(e.Delta, &part))
					add(i, part)
				} else {
					argsDone[i] = true
					assert.Equal(t, calls[i].args, e.Arguments)
				}
			case "response.completed":
				assert.Equal(t, "completed", e.Response.Status)
				require.Len(t, e.Response.Output, len(calls))
				for i, item := range e.Response.Output {
					assert.True(t, itemsDone[i], "missing item.done")
					assert.Equal(t, itemIDs[i], item.ID)
					assert.Equal(t, calls[i], item.responseCall(t))
				}
				terminal, finished = true, true
			}
		case "messages":
			switch e.Type {
			case "content_block_start":
				require.NotNil(t, e.Index)
				require.Equal(t, len(calls), *e.Index)
				assert.Equal(t, blocks, *e.Index, "overlapping Messages blocks")
				assert.Equal(t, "tool_use", e.Block.Type)
				calls = append(calls, r01Call{e.Block.ID, e.Block.Name, ""})
			case "content_block_delta", "content_block_stop":
				require.NotNil(t, e.Index)
				i := *e.Index
				require.True(t, i == blocks && i < len(calls), "unexpected block %d", i)
				if e.Type == "content_block_stop" {
					blocks++
					continue
				}
				var d struct {
					Type string
					Part string `json:"partial_json"`
				}
				require.NoError(t, json.Unmarshal(e.Delta, &d))
				assert.Equal(t, "input_json_delta", d.Type)
				add(i, d.Part)
			case "message_delta":
				var d struct {
					Stop string `json:"stop_reason"`
				}
				require.NoError(t, json.Unmarshal(e.Delta, &d))
				finished = d.Stop == "tool_use"
			case "message_stop":
				assert.Equal(t, len(calls), blocks)
				terminal = true
			}
		case "gemini":
			for _, c := range e.Candidates {
				for _, part := range c.Content.Parts {
					if f := part.FunctionCall; f != nil {
						calls = append(calls, r01Call{f.ID, f.Name, string(f.Args)})
					}
				}
				if c.FinishReason != "" {
					assert.Equal(t, "STOP", c.FinishReason)
					terminal, finished = true, true
				}
			}
		}
	}
	assert.True(t, terminal && finished, "missing tool finish or terminal event")
	if wire != "gemini" && upstream != "gemini" {
		for i := range calls {
			assert.GreaterOrEqual(t, fragments[i], 2, "call %d: expected fragmented arguments", i)
		}
	}
	return calls
}

type r01Item struct {
	Type, ID, Name, Arguments string
	CallID                    string `json:"call_id"`
	Args                      json.RawMessage
}

func (item r01Item) responseCall(t *testing.T) r01Call {
	t.Helper()
	assert.Equal(t, "function_call", item.Type)
	return r01Call{item.CallID, item.Name, item.Arguments}
}

func r01CheckCalls(t *testing.T, stage string, calls []r01Call) {
	t.Helper()
	require.Len(t, calls, len(r01Want), stage)
	for i, want := range r01Want {
		got := calls[i]
		assert.Equal(t, want.id, got.id, "%s call %d", stage, i)
		assert.Equal(t, want.name, got.name, "%s call %d", stage, i)
		// JSONEq decodes numbers through float64, masking precision loss.
		decode := func(s string) map[string]any {
			require.True(t, json.Valid([]byte(s)), "%s invalid arguments for call %d", stage, i)
			d := json.NewDecoder(strings.NewReader(s))
			d.UseNumber()
			var v map[string]any
			require.NoError(t, d.Decode(&v))
			return v
		}
		assert.Equal(t, decode(want.args), decode(got.args), "%s arguments for call %d", stage, i)
	}
}
func r01Request(t *testing.T, wire string, calls []r01Call) []byte {
	t.Helper()
	type obj = map[string]any
	schema := obj{
		"type": "object", "required": []string{"n", "row"},
		"properties": obj{
			"n":   obj{"type": "integer"},
			"row": obj{"type": "array", "items": obj{}},
		},
	}
	fn := obj{"name": "lookup", "parameters": schema}
	body := obj{"model": "lab", "stream": calls == nil}
	history := []obj{{"role": "user", "content": "lookup both"}}
	key := "messages"
	switch wire {
	case "chat":
		body["tools"] = []obj{{"type": "function", "function": fn}}
		if calls != nil {
			var tools []obj
			for _, c := range calls {
				tools = append(tools, obj{"id": c.id, "type": "function", "function": obj{"name": c.name, "arguments": c.args}})
			}
			history = append(history, obj{"role": "assistant", "tool_calls": tools})
			for i := len(calls) - 1; i >= 0; i-- {
				history = append(history, obj{"role": "tool", "tool_call_id": calls[i].id, "content": r01Results[i]})
			}
		}
	case "responses":
		key = "input"
		fn["type"] = "function"
		fn["strict"] = false
		body["tools"] = []obj{fn}
		for _, c := range calls {
			history = append(history, obj{"type": "function_call", "call_id": c.id, "name": c.name, "arguments": c.args})
		}
		for i := len(calls) - 1; i >= 0; i-- {
			history = append(history, obj{"type": "function_call_output", "call_id": calls[i].id, "output": r01Results[i]})
		}
	case "messages":
		body["max_tokens"] = 256
		body["tools"] = []obj{{"name": "lookup", "input_schema": schema}}
		if calls != nil {
			var tools, results []obj
			for _, c := range calls {
				tools = append(tools, obj{"type": "tool_use", "id": c.id, "name": c.name, "input": json.RawMessage(c.args)})
			}
			for i := len(calls) - 1; i >= 0; i-- {
				results = append(results, obj{"type": "tool_result", "tool_use_id": calls[i].id, "content": r01Results[i]})
			}
			history = append(history, obj{"role": "assistant", "content": tools}, obj{"role": "user", "content": results})
		}
	case "gemini":
		key = "contents"
		body = obj{"tools": []obj{{"functionDeclarations": []obj{fn}}}}
		history = []obj{{"role": "user", "parts": []obj{{"text": "lookup both"}}}}
		if calls != nil {
			var tools, results []obj
			for _, c := range calls {
				tools = append(tools, obj{"functionCall": obj{"id": c.id, "name": c.name, "args": json.RawMessage(c.args)}})
			}
			for i := len(calls) - 1; i >= 0; i-- {
				c := calls[i]
				results = append(results, obj{"functionResponse": obj{"id": c.id, "name": c.name, "response": obj{"result": r01Results[i]}}})
			}
			history = append(history, obj{"role": "model", "parts": tools}, obj{"role": "user", "parts": results})
		}
	}
	body[key] = history
	b, err := json.Marshal(body)
	require.NoError(t, err)
	return b
}

// Inspect the bytes read by the HTTP server, including the number and
// positions of calls and results. Do not sort or index results by name.
func r01Receiver(t *testing.T, in, out string, body []byte, stream bool) {
	t.Helper()
	type block struct {
		r01Item
		Input     json.RawMessage
		ToolUseID string `json:"tool_use_id"`
		Content   string
	}
	var req struct {
		Model  string
		Stream bool
		Tools  []struct {
			Name, Type           string
			Function             struct{ Name string }
			FunctionDeclarations []struct{ Name string }
		}
		Messages []struct {
			Role       string
			Content    json.RawMessage
			ToolCallID string `json:"tool_call_id"`
			Calls      []struct {
				ID, Type string
				Function struct{ Name, Arguments string }
			} `json:"tool_calls"`
		}
		Input []struct {
			r01Item
			Role, Output string
		}
		Contents []struct {
			Role  string
			Parts []struct {
				FunctionCall     *r01Item
				FunctionResponse *struct {
					ID, Name string
					Response map[string]any
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal(body, &req))
	if out != "gemini" {
		assert.Equal(t, "actual", req.Model)
		assert.Equal(t, stream, req.Stream)
	}
	require.Len(t, req.Tools, 1)
	tool := req.Tools[0]
	var calls []r01Call
	checkResult := func(pos int, id, text string) {
		i := len(r01Want) - 1 - pos
		assert.Equal(t, r01Want[i].id, id, "receiver result %d", pos)
		want := r01Results[i]
		if in == "gemini" && out != "gemini" && text != want {
			// A structured Gemini response may travel as a JSON string.
			assert.JSONEq(t, fmt.Sprintf(`{"result":%q}`, want), text)
		} else {
			assert.Equal(t, want, text, "receiver result %d", pos)
		}
	}
	switch out {
	case "chat", "messages":
		if out == "chat" {
			assert.Equal(t, "function", tool.Type)
			assert.Equal(t, "lookup", tool.Function.Name)
		} else {
			assert.Equal(t, "lookup", tool.Name)
		}
		m := req.Messages
		require.NotEmpty(t, m)
		assert.Equal(t, "user", m[0].Role)
		if stream {
			assert.Len(t, m, 1)
			return
		}
		require.GreaterOrEqual(t, len(m), 2)
		assert.Equal(t, "assistant", m[1].Role)
		if out == "chat" {
			require.Len(t, m, 4)
			for _, c := range m[1].Calls {
				assert.Equal(t, "function", c.Type)
				calls = append(calls, r01Call{c.ID, c.Function.Name, c.Function.Arguments})
			}
			for i, r := range m[2:] {
				assert.Equal(t, "tool", r.Role)
				var text string
				require.NoError(t, json.Unmarshal(r.Content, &text))
				checkResult(i, r.ToolCallID, text)
			}
		} else {
			require.Len(t, m, 3)
			assert.Equal(t, "user", m[2].Role)
			var tools, results []block
			require.NoError(t, json.Unmarshal(m[1].Content, &tools))
			require.NoError(t, json.Unmarshal(m[2].Content, &results))
			for _, b := range tools {
				assert.Equal(t, "tool_use", b.Type)
				calls = append(calls, r01Call{b.ID, b.Name, string(b.Input)})
			}
			require.Len(t, results, 2)
			for i, b := range results {
				assert.Equal(t, "tool_result", b.Type)
				checkResult(i, b.ToolUseID, b.Content)
			}
		}
	case "responses":
		assert.Equal(t, "function", tool.Type)
		assert.Equal(t, "lookup", tool.Name)
		items := req.Input
		require.NotEmpty(t, items)
		assert.Equal(t, "user", items[0].Role)
		if stream {
			assert.Len(t, items, 1)
			return
		}
		require.Len(t, items, 5)
		for _, item := range items[1:3] {
			calls = append(calls, item.responseCall(t))
		}
		for i, item := range items[3:] {
			assert.Equal(t, "function_call_output", item.Type)
			checkResult(i, item.CallID, item.Output)
		}
	case "gemini":
		require.Len(t, tool.FunctionDeclarations, 1)
		assert.Equal(t, "lookup", tool.FunctionDeclarations[0].Name)
		m := req.Contents
		require.NotEmpty(t, m)
		assert.Equal(t, "user", m[0].Role)
		if stream {
			assert.Len(t, m, 1)
			return
		}
		require.Len(t, m, 3)
		assert.Equal(t, "model", m[1].Role)
		assert.Equal(t, "user", m[2].Role)
		for _, part := range m[1].Parts {
			f := part.FunctionCall
			require.NotNil(t, f)
			calls = append(calls, r01Call{f.ID, f.Name, string(f.Args)})
		}
		require.Len(t, m[2].Parts, 2)
		for i, part := range m[2].Parts {
			f := part.FunctionResponse
			require.NotNil(t, f)
			assert.Equal(t, "lookup", f.Name)
			require.Len(t, f.Response, 1)
			result, ok := f.Response["result"].(string)
			require.True(t, ok, "expected a single string result")
			checkResult(i, f.ID, result)
		}
	}
	r01CheckCalls(t, "receiver", calls)
}

var r01Answer = map[string]string{
	"chat":      `{"id":"chatcmpl_2","object":"chat.completion","model":"actual","choices":[{"index":0,"message":{"role":"assistant","content":"joined"},"finish_reason":"stop"}],"usage":{"prompt_tokens":60,"completion_tokens":1,"total_tokens":61}}`,
	"responses": `{"id":"resp_2","object":"response","model":"actual","status":"completed","output":[{"type":"message","role":"assistant","id":"msg_2","status":"completed","content":[{"type":"output_text","text":"joined","annotations":[]}]}],"usage":{"input_tokens":60,"output_tokens":1,"total_tokens":61}}`,
	"messages":  `{"id":"msg_2","type":"message","model":"actual","role":"assistant","content":[{"type":"text","text":"joined"}],"stop_reason":"end_turn","usage":{"input_tokens":60,"output_tokens":1}}`,
	"gemini":    `{"modelVersion":"actual","candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"joined"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":60,"candidatesTokenCount":1,"totalTokenCount":61}}`,
}

func r01CheckAnswer(t *testing.T, wire string, body []byte) {
	t.Helper()
	type part struct{ Text string }
	var reply struct {
		Choices []struct {
			Message struct{ Content string }
			Finish  string `json:"finish_reason"`
		}
		Status     string
		Output     []struct{ Content []part }
		Stop       string `json:"stop_reason"`
		Content    []part
		Candidates []struct {
			Content      struct{ Parts []part }
			FinishReason string
		}
	}
	require.NoError(t, json.Unmarshal(body, &reply))
	want := []part{{"joined"}}
	switch wire {
	case "chat":
		require.Len(t, reply.Choices, 1)
		assert.Equal(t, "stop", reply.Choices[0].Finish)
		assert.Equal(t, "joined", reply.Choices[0].Message.Content)
	case "responses":
		require.Len(t, reply.Output, 1)
		assert.Equal(t, "completed", reply.Status)
		assert.Equal(t, want, reply.Output[0].Content)
	case "messages":
		assert.Equal(t, "end_turn", reply.Stop)
		assert.Equal(t, want, reply.Content)
	case "gemini":
		require.Len(t, reply.Candidates, 1)
		assert.Equal(t, "STOP", reply.Candidates[0].FinishReason)
		assert.Equal(t, want, reply.Candidates[0].Content.Parts)
	}
}
