package main

import (
	"net/http"
	"strings"
)

// Parse the observed JSON without importing gateway codecs. The success marker
// depends on the destination path, upstream model, mode and three ordered turns.
type gridTurn struct {
	Role  string `json:"role"`
	Parts any    `json:"parts"`
}

func gridText(v any, kind string) string {
	if s, ok := v.(string); ok && kind == "text" {
		return s
	}
	parts, ok := v.([]any)
	if !ok || len(parts) != 1 {
		return ""
	}
	part, ok := parts[0].(obj)
	if !ok {
		return ""
	}
	if kind != "" && part["type"] != kind {
		return ""
	}
	text, _ := part["text"].(string)
	return text
}

func gridEvidence(r *http.Request, model string, stream bool, messages []chatTurn, input any, contents []gridTurn, maxTokens int) (string, bool) {
	proto, path, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/grid/"), "/")
	if !ok || model != "lab-grid-"+proto {
		return "", false
	}
	roles := []string{"user", "assistant", "user"}
	texts := []string{"first", "ready", "last"}
	switch proto {
	case "openai", "anthropic":
		if proto == "openai" && path != "v1/chat/completions" || proto == "anthropic" && path != "v1/messages" || input != nil || contents != nil {
			return "", false
		}
		if proto == "anthropic" {
			if versions := r.Header.Values("Anthropic-Version"); len(versions) != 1 || versions[0] != "2023-06-01" {
				return "", false
			}
			// The handler decodes max_tokens as an int (missing/null becomes zero).
			if maxTokens <= 0 {
				return "", false
			}
		}
		if len(messages) != 3 {
			return "PONG", len(messages) == 1
		}
		for i, m := range messages {
			if m.Role != roles[i] || gridText(m.Content, "text") != texts[i] {
				return "", false
			}
		}
	case "responses":
		if path != "v1/responses" || messages != nil || contents != nil {
			return "", false
		}
		if _, ok := input.(string); ok {
			return "PONG", true
		}
		items, ok := input.([]any)
		if !ok || len(items) != 3 {
			return "PONG", ok && len(items) == 1
		}
		for i, item := range items {
			m, ok := item.(obj)
			if !ok || m["role"] != roles[i] {
				return "", false
			}
			kind := "input_text"
			if i == 1 {
				kind = "output_text"
			}
			if s, ok := m["content"].(string); ok {
				if s != texts[i] {
					return "", false
				}
			} else if gridText(m["content"], kind) != texts[i] {
				return "", false
			}
		}
	case "gemini":
		action := "generateContent"
		if stream {
			action = "streamGenerateContent"
			if r.URL.Query().Get("alt") != "sse" {
				return "", false
			}
		}
		if path != "v1beta/models/"+model+":"+action || messages != nil || input != nil {
			return "", false
		}
		if len(contents) != 3 {
			return "PONG", len(contents) == 1
		}
		roles[1] = "model"
		for i, m := range contents {
			if m.Role != roles[i] || gridText(m.Parts, "") != texts[i] {
				return "", false
			}
		}
	default:
		return "", false
	}
	mode := "json"
	if stream {
		mode = "sse"
	}
	return model + ":" + mode + ":ordered", true
}
