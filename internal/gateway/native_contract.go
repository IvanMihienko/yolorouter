package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

// Check only protocol nodes. Tool arguments and JSON schemas can have arbitrary keys.
func requiresNativeContract(proto protocols.ProtocolID, body []byte) bool {
	if proto != protocols.ProtocolClaude && proto != protocols.ProtocolResponses {
		return false
	}
	var req struct {
		StorageRouting json.RawMessage `json:"storage_routing"`
		Provider       json.RawMessage `json:"provider"`
		Speed          json.RawMessage `json:"speed"`
		Messages       []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Type string `json:"type"`
		} `json:"tools"`
	}
	if json.Unmarshal(body, &req) != nil {
		return true
	}
	// No equivalent in the other wire contracts. Presence matters even
	// without a separate store flag or a hosted tool.
	if req.Provider != nil || req.StorageRouting != nil || proto == protocols.ProtocolClaude && req.Speed != nil {
		return true
	}
	for _, tool := range req.Tools {
		if tool.Type == "video_read" || tool.Type == "wait" {
			return true
		}
	}
	for _, msg := range req.Messages {
		var parts []struct{ Type, Status string }
		if json.Unmarshal(msg.Content, &parts) != nil {
			continue
		}
		for _, part := range parts {
			if part.Type == "tool_result" && part.Status == "running" {
				return true
			}
		}
	}
	return false
}

// A client-side video read is a single native operation. Count decoded bytes
// independently; bind its ID, timestamps and samples to the same manifest entry.
func clientVideo(item map[string]any, limit int64) (inputDescriptor, error) {
	var d inputDescriptor
	bad := errors.New("invalid client video reference or result")
	if item["execution"] != "client" || hasMediaFields(item) {
		return d, bad
	}
	kind, _ := item["type"].(string)
	id, _ := item["call_id"].(string)
	if kind == "input_video_reference" {
		id, _ = item["video_id"].(string)
	}
	if strings.TrimSpace(id) == "" {
		return d, bad
	}
	if kind == "video_read_call_output" || kind == "video_metadata_call_output" {
		out, ok := item["output"].(map[string]any)
		if !ok || hasMediaFields(out) {
			return d, bad
		}
		check := func(raw any, field, stamp, mime string) error {
			sample, ok := raw.(map[string]any)
			if !ok || conflictingMediaSources(sample) || sample["file_id"] != nil || sample["fileId"] != nil {
				return bad
			}
			t, ok := sample[stamp].(json.Number)
			if !ok {
				return bad
			}
			n, err := t.Float64()
			if err != nil || n < 0 {
				return bad
			}
			uri, _ := sample[field].(string)
			if !strings.HasPrefix(uri, "data:"+mime+"/") {
				return bad
			}
			m, ok := protocols.InputPart(protocols.ProtocolResponses, map[string]any{"type": "input_" + mime, field: uri})
			if !ok || m.URL {
				return bad
			}
			size, err := m.InlineBytes()
			if err != nil {
				return err
			}
			d.size += size
			if limit > 0 && d.size > limit {
				return errInputLimit
			}
			return nil
		}
		if raw, exists := out["frames"]; exists {
			frames, ok := raw.([]any)
			if !ok {
				return d, bad
			}
			for _, frame := range frames {
				if err := check(frame, "image_url", "timestamp_seconds", "image"); err != nil {
					return d, err
				}
			}
		}
		if audio, exists := out["audio"]; exists {
			if err := check(audio, "audio_url", "start_seconds", "audio"); err != nil {
				return d, err
			}
		}
		if kind == "video_read_call_output" && d.size == 0 {
			return d, bad
		}
	}
	data, err := json.Marshal(item)
	if err != nil {
		return d, bad
	}
	d.digest = sha256.Sum256(data)
	d.media = protocols.BlockMedia{Kind: "video", NativeOnly: true}
	return d, nil
}

// A wire protocol does not identify an upstream account. Until we have an
// owner-scoped resource registry, only inline history can be routed safely.
// Inspect envelope fields, never client function arguments or JSON schemas.
func unboundResource(proto protocols.ProtocolID, root map[string]any) bool {
	switch proto {
	case protocols.ProtocolGemini:
		return root["cachedContent"] != nil || root["cached_content"] != nil
	case protocols.ProtocolClaude:
		return root["container"] != nil
	case protocols.ProtocolResponses:
		if root["previous_response_id"] != nil || root["conversation"] != nil || root["prompt"] != nil {
			return true
		}
		input, _ := root["input"].([]any)
		for _, raw := range input {
			item, _ := raw.(map[string]any)
			if item["type"] == "item_reference" || item["type"] == "mcp_approval_response" {
				return true
			}
		}
		tools, _ := root["tools"].([]any)
		for _, raw := range tools {
			tool, _ := raw.(map[string]any)
			switch tool["type"] {
			case "file_search":
				return true
			case "code_interpreter":
				if _, ok := tool["container"].(string); ok {
					return true
				}
				container, _ := tool["container"].(map[string]any)
				if container["file_ids"] != nil {
					return true
				}
			}
		}
	}
	return false
}

// Rewriters run on a single wire dialect. They may edit the prompt, but
// must not opt into storage, introduce resource IDs or weaken a tool/schema.
func preservesContract(proto protocols.ProtocolID, before, after []byte) bool {
	switch proto {
	case protocols.ProtocolOpenAI, protocols.ProtocolClaude, protocols.ProtocolResponses, protocols.ProtocolGemini:
	default:
		return true
	}
	if bytes.Equal(before, after) {
		return true
	}
	var a, b map[string]any
	if !decodeEnvelope(before, &a) || !decodeEnvelope(after, &b) || unboundResource(proto, b) {
		return false
	}
	same := func(x, y map[string]any, fields ...string) bool {
		for _, field := range fields {
			v, ok := x[field]
			w, present := y[field]
			if ok != present || !reflect.DeepEqual(v, w) {
				return false
			}
		}
		return true
	}
	if !same(a, b, "provider", "storage_routing", "speed", "store", "include",
		"tools", "tool_choice", "parallel_tool_calls", "response_format",
		"toolConfig", "tool_config", "functions", "function_call") {
		return false
	}
	for _, key := range []string{"text", "output_config", "generationConfig", "generation_config"} {
		x, _ := a[key].(map[string]any)
		y, _ := b[key].(map[string]any)
		if !same(x, y, "format", "responseSchema", "responseJsonSchema", "responseMimeType", "response_schema", "response_json_schema", "response_mime_type") {
			return false
		}
	}
	return true
}
