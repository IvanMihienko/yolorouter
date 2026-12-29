// Package agent carries codec-only state not represented in the common IR.
package agent

import (
	"bytes"
	"encoding/json"
	"fmt"

	p "github.com/yolorouter/yolorouter/internal/protocols"
)

// Keep opaque history in its own dialect. Restore only fields explicitly
// selected by a decoder, never the whole request (model, stream, policy).
func Bind(r *p.IRRequest, fields ...string) {
	var src map[string]json.RawMessage
	if json.Unmarshal(r.RawBody, &src) != nil {
		return
	}
	retained := map[string]json.RawMessage{}
	for _, k := range fields {
		if v, ok := src[k]; ok {
			retained[k] = v
		}
	}
	r.Vendor.Set("agent.native", retained)
}

// Signatures are opaque, attached to a call, and never synthesized.
const Signatures = "agent.googleSignatures"

type SignatureDelta struct {
	p.DeltaUnknown // sealed delta; never pass through as an unknown wire event
	Index          int
	Signature      string
}

func GoogleExtra(s string) map[string]any {
	return map[string]any{"google": map[string]string{"thought_signature": s}}
}
func Signature(tc map[string]any) string {
	extra, _ := tc["extra_content"].(map[string]any)
	google, _ := extra["google"].(map[string]any)
	sig, _ := google["thought_signature"].(string)
	return sig
}
func ReadSignatures(b p.IRVendorBag) map[string]string {
	var m map[string]string
	_ = json.Unmarshal(b[Signatures], &m)
	return m
}

// Apply restores native state and checks constraints before serialization.
func Apply(r *p.IRRequest, target p.ProtocolID, out map[string]any) error {
	if err := apply(r, target, out); err != nil {
		return fmt.Errorf("%w: %w", p.ErrIncompatibleRequest, err)
	}
	return nil
}

func apply(r *p.IRRequest, target p.ProtocolID, out map[string]any) error {
	if r.SourceProtocol == string(p.ProtocolOpenAI) {
		store := r.Vendor["chat.store"]
		switch {
		case target == p.ProtocolOpenAI:
			if store != nil {
				out["store"] = store
			}
		case target == p.ProtocolResponses && (store == nil || string(store) == "false"):
			// Responses defaults to storing results. A Chat request that
			// didn't opt in must not acquire that default in translation.
			out["store"] = false
		case store != nil:
			return fmt.Errorf("cannot preserve Chat store on %s", target)
		}
	}
	if r.Vendor["gemini.responseSchema"] != nil && target != p.ProtocolGemini {
		return fmt.Errorf("gemini responseSchema is not JSON Schema")
	}
	if raw := r.Vendor["agent.native"]; raw != nil {
		if r.SourceProtocol != string(target) {
			return fmt.Errorf("agent state requires native %s route", r.SourceProtocol)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		for k, v := range fields {
			out[k] = v
		}
	}
	if r.Vendor[Signatures] != nil && target != p.ProtocolOpenAI && target != p.ProtocolGemini {
		return fmt.Errorf("cannot replay Gemini signatures on %s", target)
	}
	if raw := r.Vendor["parallel_tool_calls"]; raw != nil {
		var parallel bool
		if err := json.Unmarshal(raw, &parallel); err != nil {
			return err
		}
		switch target {
		case p.ProtocolClaude:
			if r.ToolChoice != p.ToolChoiceNone {
				tc, _ := out["tool_choice"].(map[string]any)
				if tc == nil {
					tc = map[string]any{"type": "auto"}
					out["tool_choice"] = tc
				}
				tc["disable_parallel_tool_use"] = !parallel
			}
		case p.ProtocolGemini:
			if !parallel {
				return fmt.Errorf("gemini cannot disable parallel calls")
			}
		default:
			out["parallel_tool_calls"] = parallel
		}
	}
	f := r.ResponseFormat
	if f == nil || f.Type == "text" {
		return nil
	}
	if f.Type != "json_schema" && f.Type != "json_object" {
		return fmt.Errorf("unsupported response format")
	}
	schema := f.Type == "json_schema"
	if schema && (!json.Valid(f.Schema) || !bytes.HasPrefix(bytes.TrimSpace(f.Schema), []byte("{"))) {
		return fmt.Errorf("missing or invalid output schema")
	}
	if !schema && len(f.Schema) > 0 {
		return fmt.Errorf("unexpected schema in JSON mode")
	}
	if schema && (target == p.ProtocolClaude || target == p.ProtocolGemini) && r.SourceProtocol != string(target) {
		if !f.Strict {
			return fmt.Errorf("cannot preserve non-strict schema on %s", target)
		}
		if err := PortableSchema(f.Schema); err != nil {
			return err
		}
	}
	format := map[string]any{"type": f.Type}
	switch target {
	case p.ProtocolOpenAI, p.ProtocolResponses:
		if schema {
			name := f.Name
			if name == "" {
				name = "response"
			}
			spec := map[string]any{"name": name, "schema": f.Schema, "strict": f.Strict}
			if d := r.Vendor["agent.description"]; d != nil {
				spec["description"] = d
			}
			if target == p.ProtocolOpenAI {
				format["json_schema"] = spec
			} else {
				spec["type"] = f.Type
				format = spec
			}
		}
		if target == p.ProtocolOpenAI {
			out["response_format"] = format
		} else {
			out["text"] = map[string]any{"format": format}
		}
	case p.ProtocolClaude:
		if !schema {
			return fmt.Errorf("claude requires an output schema")
		}
		oc, _ := out["output_config"].(map[string]any)
		if oc == nil {
			oc = map[string]any{}
			out["output_config"] = oc
		}
		format["schema"] = f.Schema
		oc["format"] = format
	case p.ProtocolGemini:
		gc, _ := out["generationConfig"].(map[string]any)
		if gc == nil {
			gc = map[string]any{}
			out["generationConfig"] = gc
		}
		gc["responseMimeType"] = "application/json"
		if schema {
			if r.Vendor["gemini.responseSchema"] != nil {
				gc["responseSchema"] = f.Schema
			} else {
				gc["responseJsonSchema"] = f.Schema
			}
		}
	}
	return nil
}

// PortableSchema is deliberately conservative. Never strip keywords a
// destination may silently ignore. Property names are not schema keywords.
func PortableSchema(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return fmt.Errorf("unsupported schema node")
	}
	for key, v := range fields {
		switch key {
		case "type", "description", "title", "enum", "required":
		case "properties":
			var props map[string]json.RawMessage
			if err := json.Unmarshal(v, &props); err != nil {
				return err
			}
			for _, child := range props {
				if err := PortableSchema(child); err != nil {
					return err
				}
			}
		case "items":
			if err := PortableSchema(v); err != nil {
				return err
			}
		case "additionalProperties":
			if string(v) != "false" {
				return fmt.Errorf("unsupported additionalProperties")
			}
		default:
			return fmt.Errorf("unsupported schema constraint %q", key)
		}
	}
	return nil
}
