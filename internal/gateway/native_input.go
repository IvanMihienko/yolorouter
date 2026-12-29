package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

// inputManifest holds no user bytes. Preserve attachment order across both
// rewrites and protocol conversion, including retrying a different provider.
type inputManifest []inputDescriptor
type inputDescriptor struct {
	media  protocols.BlockMedia
	digest [sha256.Size]byte
	size   int64
}

var errInputLimit = errors.New("attachment exceeds the size limit")

// SensitiveInput also runs on truncated and malformed bodies on rejection
// paths, before any decoder or payload log policy is available.
func SensitiveInput(body []byte) bool {
	for _, marker := range []string{`"attachment`, `"content":[`, `"parts":[`, `"input":[`, `"image`, `"input_image`, `"video`, `"input_video`, `"audio`, `"input_audio`, `"file`, `"input_file`, `"document`, `"inline`, `"source"`, `;base64,`, `https://`, `http://`, `\u00`} {
		if bytes.Contains(body, []byte(marker)) {
			return true
		}
	}
	return false
}

// Keep a single source of content per part. An ambiguous input must not
// be interpreted differently by the admission check and the wire codec.
func hasMediaFields(x map[string]any) bool {
	for _, k := range []string{"file_id", "fileId", "file_data", "file_url", "fileData", "inline_data", "inlineData", "video_url", "image_url", "input_audio", "input_video", "input_file", "input_image", "audio_url", "file", "attachment", "attachments"} {
		if x[k] != nil {
			return true
		}
	}
	return false
}

func conflictingMediaSources(p map[string]any) bool {
	sources := 0
	for _, k := range []string{"inlineData", "inline_data", "fileData", "file_data", "input_audio", "audio_url", "video_url", "image_url", "file_url", "file", "source"} {
		if p[k] != nil {
			sources++
		}
	}
	file, _ := p["file"].(map[string]any)
	return sources > 1 || file["file_data"] != nil && file["file_url"] != nil
}

func scanInput(proto protocols.ProtocolID, body []byte, limit int64) (inputManifest, error) {
	var root map[string]any
	if json.Unmarshal(body, &root) != nil {
		return nil, errors.New("invalid input JSON")
	}
	var out inputManifest
	var scan func(any, bool, int) error
	scan = func(v any, native bool, depth int) error {
		if depth > 32 {
			return errors.New("input nested too deeply")
		}
		switch x := v.(type) {
		case []any:
			for _, item := range x {
				if err := scan(item, native, depth+1); err != nil {
					return err
				}
			}
		case map[string]any:
			typ, _ := x["type"].(string)
			if x["file_id"] != nil || x["fileId"] != nil || typ == "file_id" {
				return errors.New("unbound provider file ID")
			}
			if conflictingMediaSources(x) {
				return errors.New("conflicting media input sources")
			}
			if m, ok := protocols.InputPart(proto, x); ok {
				for _, field := range []string{"file", "source", "image_url", "video_url"} {
					if sub, ok := x[field].(map[string]any); ok && (sub["file_id"] != nil || sub["fileId"] != nil) {
						return errors.New("unbound provider file ID")
					}
				}
				n, e := m.InlineBytes()
				if e != nil {
					return e
				}
				if limit > 0 && n > limit {
					return errInputLimit
				}
				m.NativeOnly = m.NativeOnly || native
				d := inputDescriptor{digest: sha256.Sum256([]byte(m.Data)), size: n}
				m.Data = ""
				d.media = m
				out = append(out, d)
				return nil
			}
			switch typ {
			case "", "text", "input_text", "output_text", "thinking", "redacted_thinking", "refusal", "reasoning", "tool_use", "tool_result", "server_tool_use", "web_search_tool_result", "function_call", "function_call_output", "message", "item_reference", "compaction":
			default:
				return errors.New("unsupported input content part")
			}
			if hasMediaFields(x) || x["source"] != nil {
				return errors.New("unsupported media input shape")
			}
			for _, key := range []string{"content", "output", "parts", "functionResponse", "function_response"} {
				if nested := x[key]; nested != nil {
					if err := scan(nested, true, depth+1); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	key, field := "messages", "content"
	switch proto {
	case protocols.ProtocolGemini:
		key, field = "contents", "parts"
	case protocols.ProtocolResponses:
		key = "input"
	}
	if hasMediaFields(root) {
		return nil, errors.New("media requires message content")
	}
	messages, _ := root[key].([]any)
	for _, item := range messages {
		msg, _ := item.(map[string]any)
		if hasMediaFields(msg) {
			return nil, errors.New("media requires message content")
		}
		role, _ := msg["role"].(string)
		native := role != "user" && (proto != protocols.ProtocolGemini || role != "")
		if err := scan(msg[field], native, 0); err != nil {
			return nil, err
		}
		if proto == protocols.ProtocolResponses {
			if _, ok := protocols.InputPart(proto, msg); ok {
				return nil, errors.New("media requires message content")
			}
			if err := scan(msg["output"], true, 0); err != nil {
				return nil, err
			}
		}
	}
	for _, k := range []string{"system", "systemInstruction", "system_instruction", "instructions"} {
		if err := scan(root[k], true, 0); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (list inputManifest) onlyImages() bool {
	for _, d := range list {
		if d.media.Kind != "image" {
			return false
		}
	}
	return len(list) > 0
}
func (list inputManifest) matches(proto protocols.ProtocolID, body []byte) bool {
	other, e := scanInput(proto, body, 0)
	if e != nil || len(other) != len(list) {
		return false
	}
	for i, d := range list {
		got := other[i]
		if got.digest != d.digest || got.media.Kind != d.media.Kind || d.media.URL != got.media.URL {
			return false
		}
		if !d.media.URL && strings.ReplaceAll(got.media.MIME, "audio/mp3", "audio/mpeg") != strings.ReplaceAll(d.media.MIME, "audio/mp3", "audio/mpeg") {
			return false
		}
	}
	return true
}
func (list inputManifest) supports(c Candidate) CandidateVerdict {
	for _, d := range list {
		m := d.media
		refuse := func(reason string) CandidateVerdict {
			return CandidateVerdict{LocalRefusal: true, Reason: m.Kind + " input: " + reason}
		}
		if len(c.InputModalities) > 0 && !slices.Contains(strings.Split(c.InputModalities, ","), m.Kind) {
			return refuse("not declared by this route")
		}
		if c.BlockURLFallback && m.URL {
			return refuse("URL portability not confirmed for fallback")
		}
		if c.InlineOnly && m.URL {
			return refuse("inline data required")
		}
		if len(c.InputMIME) > 0 && !slices.Contains(strings.Split(c.InputMIME, ","), m.MIME) {
			return refuse("unsupported MIME type")
		}
		if c.MaxInputBytes > 0 && d.size > c.MaxInputBytes {
			return refuse("attachment too large for candidate")
		}
		if !c.Passthrough && !m.CanEncode(c.EgressProtocol) {
			return refuse("cannot translate without data loss")
		}
	}
	return CandidateVerdict{OK: true}
}
