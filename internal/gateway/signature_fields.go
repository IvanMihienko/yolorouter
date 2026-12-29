package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

func signatureProtocol(p protocols.ProtocolID) bool {
	return p == protocols.ProtocolGemini || p == protocols.ProtocolOpenAI || p == protocols.ProtocolClaude
}

// Cheap negative check only. Escaped names still go through the JSON parser.
func signatureMarker(body []byte) bool {
	return bytes.Contains(body, []byte("ignature")) || bytes.Contains(body, []byte("redacted_thinking")) || bytes.Contains(body, []byte(`\u`))
}

// Reject duplicate members before relying on a map view of a signed envelope.
// A passthrough recipient need not choose the same duplicate as encoding/json.
func uniqueSignatureJSON(d *json.Decoder, depth int) bool {
	if depth > 128 {
		return false
	}
	t, err := d.Token()
	if err != nil {
		return false
	}
	switch t {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for d.More() {
			k, err := d.Token()
			name, ok := k.(string)
			if err != nil || !ok || seen[name] || !uniqueSignatureJSON(d, depth+1) {
				return false
			}
			seen[name] = true
		}
	case json.Delim('['):
		for d.More() {
			if !uniqueSignatureJSON(d, depth+1) {
				return false
			}
		}
	default:
		return true
	}
	_, err = d.Token()
	return err == nil
}

func signatureObject(v any) map[string]any { obj, _ := v.(map[string]any); return obj }
func signatureList(v any) []any            { list, _ := v.([]any); return list }

// Inspect only wire-defined slots, never function arguments, schema
// properties, tool inputs or result objects. Digest the complete signed
// block, retaining exact JSON numbers and ignoring object member order.
func signedFields(proto protocols.ProtocolID, body []byte, reply bool) ([]signedPart, bool) {
	if !signatureProtocol(proto) || !signatureMarker(body) {
		return nil, true
	}
	var root map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if !utf8.Valid(body) || !decodeEnvelope(body, &root) || !uniqueSignatureJSON(dec, 0) || reply && root["error"] != nil {
		return nil, false
	}
	var result []signedPart
	valid := true
	add := func(node, block map[string]any, fields ...string) {
		found := false
		for _, field := range fields {
			v, exists := node[field]
			if !exists {
				continue
			}
			token, ok := v.(string)
			if !ok || strings.TrimSpace(token) == "" || found || len(result) >= maxSignedParts {
				valid = false
				return
			}
			found = true
			data, err := json.Marshal(block)
			if err != nil {
				valid = false
				return
			}
			result = append(result, signedPart{sha256.Sum256([]byte(token)), sha256.Sum256(data)})
		}
	}
	google := func(block map[string]any) {
		for _, name := range []string{"extra_content", "extraContent"} {
			extra := signatureObject(block[name])
			add(signatureObject(extra["google"]), block, "thought_signature", "thoughtSignature")
		}
	}
	message := func(m map[string]any) {
		before := len(result)
		switch proto {
		case protocols.ProtocolGemini:
			for _, v := range signatureList(m["parts"]) {
				part := signatureObject(v)
				add(part, part, "thoughtSignature", "thought_signature")
			}
			if len(result) > before && m["role"] != "model" && (!reply || m["role"] != nil) {
				valid = false
			}
			return
		case protocols.ProtocolOpenAI:
			google(m)
			for _, v := range signatureList(m["tool_calls"]) {
				google(signatureObject(v))
			}
			for _, v := range signatureList(m["content"]) {
				google(signatureObject(v))
			}
		case protocols.ProtocolClaude:
			for _, v := range signatureList(m["content"]) {
				block := signatureObject(v)
				if block["type"] == "redacted_thinking" {
					if _, ok := block["data"].(string); !ok {
						valid = false
					}
					add(block, block, "data", "signature")
				} else {
					add(block, block, "signature")
				}
			}
		}
		if len(result) > before && m["role"] != "assistant" {
			valid = false
		}
	}
	switch {
	case reply && proto == protocols.ProtocolGemini:
		for _, v := range signatureList(root["candidates"]) {
			message(signatureObject(signatureObject(v)["content"]))
		}
	case reply && proto == protocols.ProtocolOpenAI:
		for _, v := range signatureList(root["choices"]) {
			message(signatureObject(signatureObject(v)["message"]))
		}
	case reply:
		message(root)
	case proto == protocols.ProtocolGemini:
		for _, v := range signatureList(root["contents"]) {
			message(signatureObject(v))
		}
		for _, key := range []string{"systemInstruction", "system_instruction"} {
			message(signatureObject(root[key]))
		}
	default:
		for _, v := range signatureList(root["messages"]) {
			message(signatureObject(v))
		}
		if proto == protocols.ProtocolClaude {
			message(map[string]any{"content": root["system"]})
		}
	}
	return result, valid
}
