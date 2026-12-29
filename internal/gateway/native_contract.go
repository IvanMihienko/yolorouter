package gateway

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

// Check only protocol nodes. Tool arguments and JSON schemas can have arbitrary keys.
func requiresNativeContract(proto protocols.ProtocolID, body []byte) bool {
	if proto != protocols.ProtocolClaude && proto != protocols.ProtocolResponses {
		return false
	}
	var req struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Type string `json:"type"`
		} `json:"tools"`
	}
	if json.Unmarshal(body, &req) != nil {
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
			if limit > 0 && size > limit {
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
