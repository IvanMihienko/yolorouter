// Command mock is a deterministic local provider, not a proxy. No outbound calls.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

type obj = map[string]any

var catalog = []string{"lab-chat", "lab-quota", "lab-broken", "lab-slow", "lab-401", "lab-402", "lab-429", "lab-500", "lab-503"}

func main() {
	addr := flag.String("listen", "127.0.0.1:8091", "lab address")
	flag.Parse()
	server := &http.Server{Addr: *addr, Handler: http.HandlerFunc(handle), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	// Stop writing as soon as the client disconnects, including during SSE.
	var writeErr error
	write := func(format string, args ...any) {
		if writeErr == nil {
			_, writeErr = fmt.Fprintf(w, format, args...)
		}
	}
	send := func(v any) {
		if writeErr == nil {
			writeErr = json.NewEncoder(w).Encode(v)
		}
	}
	event := func(name string, v obj) {
		if name != "" {
			v["type"] = name
			write("event: %s\n", name)
		}
		write("data: ")
		send(v)
		write("\n")
		if writeErr == nil {
			writeErr = http.NewResponseController(w).Flush()
		}
	}
	path := r.URL.Path
	if path == "/lab/observed" && r.Method == "GET" {
		send(obj{"count": observed.Load()})
		return
	}
	if path == "/healthz" {
		send(obj{"status": "ok", "service": "lab-mock"})
		return
	}
	if strings.HasSuffix(path, "/models") && r.Method == "GET" {
		var models []obj
		for _, name := range catalog {
			models = append(models, obj{"id": name, "object": "model", "name": "models/" + name, "displayName": name, "supportedGenerationMethods": []string{"generateContent"}})
		}
		send(obj{"object": "list", "data": models, "models": models})
		return
	}
	var in struct {
		Model    string            `json:"model"`
		Stream   bool              `json:"stream"`
		Max      int               `json:"max_tokens"`
		Tools    []json.RawMessage `json:"tools"`
		Messages []chatTurn        `json:"messages"`
		Input    any               `json:"input"`
		Contents []gridTurn        `json:"contents"`
	}
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in) != nil {
		http.Error(w, "expected JSON POST", 400)
		return
	}
	model := in.Model
	if strings.Contains(path, "/models/") {
		_, suffix, _ := strings.Cut(path, "/models/")
		model, _, _ = strings.Cut(suffix, ":")
	}
	numeric := in.Max == 16384
	for _, status := range []int{401, 402, 429, 500, 503} {
		if model == fmt.Sprintf("lab-%d", status) || (model == "lab-quota" && numeric && status == 429) {
			w.WriteHeader(status)
			send(obj{"error": obj{"message": http.StatusText(status), "code": status}})
			return
		}
	}
	if model == "lab-slow" {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(125 * time.Second):
		}
	}
	text := "PONG"
	if len(in.Messages) > 0 {
		if _, ok := in.Messages[0].Content.([]any); ok {
			text = fixtureAnswer(in.Messages)
		}
	}
	// Count even empty or text-only requests: a lost attachment must not
	// make a dispatch invisible to negative tests.
	if model == "lab-observe" {
		observed.Add(1)
		if n := len(in.Messages); n > 0 {
			if _, ok := in.Messages[n-1].Content.([]any); ok {
				text = wireEvidence(in.Messages)
			}
		}
	}
	if numeric {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
		text = strings.Repeat("43 15 9 147 32 70 11 64 37 19 ", 31)
	}
	stream := in.Stream || strings.Contains(path, ":streamGenerateContent")
	grid := strings.HasPrefix(path, "/grid/")
	if grid {
		var ok bool
		text, ok = gridEvidence(r, model, stream, in.Messages, in.Input, in.Contents, in.Max)
		if !ok {
			http.Error(w, "unexpected lab wire contract", 400)
			return
		}
	}
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
	}
	if stream && model == "lab-broken" && numeric {
		event("", obj{"choices": []obj{{"index": 0, "delta": obj{"content": "42"}}}})
		return
	}
	usage := obj{"input_tokens": 4, "output_tokens": 2}
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		reply := obj{"role": "assistant", "content": text}
		reason := "stop"
		if len(in.Tools) > 0 {
			reply = obj{"role": "assistant", "tool_calls": []obj{{"id": "call_lab", "type": "function", "function": obj{"name": "get_weather", "arguments": `{"location":"Beijing"}`}}}}
			reason = "tool_calls"
		}
		if stream {
			for _, choice := range []obj{{"index": 0, "delta": reply, "finish_reason": nil}, {"index": 0, "delta": obj{}, "finish_reason": reason}} {
				event("", obj{"id": "chatcmpl-lab", "object": "chat.completion.chunk", "model": model, "choices": []obj{choice}})
			}
			if grid {
				event("", obj{"id": "chatcmpl-lab", "object": "chat.completion.chunk", "model": model, "choices": []obj{}, "usage": obj{"prompt_tokens": 4, "completion_tokens": 2, "total_tokens": 6}})
			}
			write("data: [DONE]\n\n")
			return
		}
		send(obj{"id": "chatcmpl-lab", "object": "chat.completion", "model": model, "choices": []obj{{"index": 0, "message": reply, "finish_reason": reason}}, "usage": obj{"prompt_tokens": 4, "completion_tokens": 2, "total_tokens": 6}})
	case strings.HasSuffix(path, "/messages"):
		msg := obj{"id": "msg_lab", "type": "message", "role": "assistant", "model": model, "usage": usage, "content": []obj{}}
		if !stream {
			msg["content"] = []obj{{"type": "text", "text": text}}
			msg["stop_reason"] = "end_turn"
			send(msg)
			return
		}
		event("message_start", obj{"message": msg})
		event("content_block_start", obj{"index": 0, "content_block": obj{"type": "text", "text": ""}})
		event("content_block_delta", obj{"index": 0, "delta": obj{"type": "text_delta", "text": text}})
		event("content_block_stop", obj{"index": 0})
		event("message_delta", obj{"delta": obj{"stop_reason": "end_turn"}, "usage": usage})
		event("message_stop", obj{})
	case strings.HasSuffix(path, "/responses"):
		res := obj{"id": "resp_lab", "object": "response", "model": model, "status": "completed", "usage": usage, "output": []obj{{"type": "message", "role": "assistant", "content": []obj{{"type": "output_text", "text": text}}}}}
		if !stream {
			send(res)
			return
		}
		event("response.output_text.delta", obj{"delta": text, "output_index": 0, "content_index": 0})
		event("response.completed", obj{"response": res})
	case strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent"):
		res := obj{"candidates": []obj{{"index": 0, "content": obj{"role": "model", "parts": []obj{{"text": text}}}, "finishReason": "STOP"}}, "usageMetadata": obj{"promptTokenCount": 4, "candidatesTokenCount": 2, "totalTokenCount": 6}}
		if stream {
			event("", res)
		} else {
			send(res)
		}
	default:
		http.NotFound(w, r)
	}
}
