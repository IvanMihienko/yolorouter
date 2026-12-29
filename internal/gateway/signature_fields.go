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

// turnLayout folds every block in a single message into an ordered digest.
// Only opaque members need individual entries. No ordinary payload, frame
// buffer or absolute message number is kept between observations.
type turnLayout struct {
	digest signatureDigest
	count  int
	parts  []signedPart
}

// The slot distinguishes Chat's content, tool_calls and message extensions.
// Canonical JSON preserves array order and exact numbers, not map key order.
func (t *turnLayout) appendBlock(slot byte, value any) (signatureDigest, bool) {
	data, err := json.Marshal(value)
	if err != nil {
		return signatureDigest{}, false
	}
	block := sha256.Sum256(data)
	var step [2*sha256.Size + 1]byte
	copy(step[:], t.digest[:])
	step[sha256.Size] = slot
	copy(step[sha256.Size+1:], block[:])
	t.digest = sha256.Sum256(step[:])
	t.count++
	return block, true
}

// Inspect only wire-defined slots, never function arguments, schema
// properties, tool inputs or result objects.
func (t *turnLayout) mark(node map[string]any, block signatureDigest, fields ...string) bool {
	found := false
	for _, field := range fields {
		v, exists := node[field]
		if !exists {
			continue
		}
		token, ok := v.(string)
		if !ok || strings.TrimSpace(token) == "" || found || len(t.parts) >= maxSignedParts {
			return false
		}
		found = true
		t.parts = append(t.parts, signedPart{
			token:  sha256.Sum256([]byte(token)),
			layout: partLayout{block: block, position: t.count - 1, ordinal: len(t.parts)},
		})
	}
	return true
}

func (t *turnLayout) finish() []signedPart {
	for i := range t.parts {
		t.parts[i].layout.turn = t.digest
		t.parts[i].layout.last = len(t.parts) - 1
	}
	return t.parts
}

func (t *turnLayout) gemini(m map[string]any, reply bool) bool {
	for _, v := range signatureList(m["parts"]) {
		block, ok := t.appendBlock('p', v)
		if !ok || !t.mark(signatureObject(v), block, "thoughtSignature", "thought_signature") {
			return false
		}
	}
	return len(t.parts) == 0 || m["role"] == "model" || reply && m["role"] == nil
}

func (t *turnLayout) claude(m map[string]any) bool {
	for _, v := range signatureList(m["content"]) {
		block, ok := t.appendBlock('c', v)
		if !ok {
			return false
		}
		part := signatureObject(v)
		if part["type"] == "redacted_thinking" {
			if _, ok := part["data"].(string); !ok || !t.mark(part, block, "data", "signature") {
				return false
			}
		} else if !t.mark(part, block, "signature") {
			return false
		}
	}
	return len(t.parts) == 0 || m["role"] == "assistant"
}

func (t *turnLayout) chatBlock(slot byte, value any) bool {
	block, ok := t.appendBlock(slot, value)
	if !ok {
		return false
	}
	for _, name := range []string{"extra_content", "extraContent"} {
		extra := signatureObject(signatureObject(value)[name])
		if !t.mark(signatureObject(extra["google"]), block, "thought_signature", "thoughtSignature") {
			return false
		}
	}
	return true
}

func (t *turnLayout) chat(m map[string]any) bool {
	// A message-level extension belongs to the whole message. Otherwise do
	// not include response-only metadata in the replayable content blocks.
	if (m["extra_content"] != nil || m["extraContent"] != nil) && !t.chatBlock('m', m) {
		return false
	}
	// Match the Chat decoder: nonempty assistant reasoning is an ordinary
	// thinking block before content and tool calls, even if only whitespace.
	if reasoning, _ := m["reasoning_content"].(string); m["role"] == "assistant" && reasoning != "" {
		if _, ok := t.appendBlock('r', reasoning); !ok {
			return false
		}
	}
	if content, ok := m["content"].([]any); ok {
		for _, v := range content {
			if !t.chatBlock('c', v) {
				return false
			}
		}
	} else if m["content"] != nil && !t.chatBlock('s', m["content"]) {
		return false
	}
	for _, v := range signatureList(m["tool_calls"]) {
		if !t.chatBlock('t', v) {
			return false
		}
	}
	return len(t.parts) == 0 || m["role"] == "assistant"
}

func signatureEnvelope(body []byte, reply bool) (map[string]any, bool) {
	var root map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if !utf8.Valid(body) || !decodeEnvelope(body, &root) || !uniqueSignatureJSON(dec, 0) || reply && root["error"] != nil {
		return nil, false
	}
	return root, true
}

func signedFields(proto protocols.ProtocolID, body []byte, reply bool) ([]signedPart, bool) {
	if !signatureProtocol(proto) || !signatureMarker(body) {
		return nil, true
	}
	root, valid := signatureEnvelope(body, reply)
	if !valid {
		return nil, false
	}
	var result []signedPart
	message := func(m map[string]any) {
		if !valid {
			return
		}
		var turn turnLayout
		switch proto {
		case protocols.ProtocolGemini:
			valid = turn.gemini(m, reply)
		case protocols.ProtocolOpenAI:
			valid = turn.chat(m)
		case protocols.ProtocolClaude:
			valid = turn.claude(m)
		}
		if !valid || len(result)+len(turn.parts) > maxSignedParts {
			valid = false
			return
		}
		result = append(result, turn.finish()...)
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
		// Only contents may carry a signed model turn. A role field cannot
		// turn system instructions into conversation history.
		for _, key := range []string{"systemInstruction", "system_instruction"} {
			for _, raw := range signatureList(signatureObject(root[key])["parts"]) {
				part := signatureObject(raw)
				_, camel := part["thoughtSignature"]
				_, snake := part["thought_signature"]
				if camel || snake {
					return nil, false
				}
			}
		}
		for _, v := range signatureList(root["contents"]) {
			message(signatureObject(v))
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
