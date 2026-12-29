package gemini

import (
	"encoding/json"
	"fmt"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat/agent"
	"net/http"
	"strings"
)

// RequestEncoder encodes IR into Gemini generateContent request format.
type RequestEncoder struct{}

func (RequestEncoder) Protocol() protocols.ProtocolID { return protocols.ProtocolGemini }

func (RequestEncoder) EgressPath(model string, stream bool) string {
	clean := strings.TrimSuffix(model, "-thinking")
	return fmt.Sprintf("/models/%s:generateContent", clean)
}

func (RequestEncoder) SetupRequest(req *http.Request, apiKey string) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)
}

func (RequestEncoder) EncodeRequest(ir *protocols.IRRequest) (json.RawMessage, error) {
	if err := protocols.ValidateMediaEncoding(ir, protocols.ProtocolGemini); err != nil {
		return nil, err
	}
	// System instruction
	geminiReq := map[string]interface{}{}
	if ir.System != "" {
		geminiReq["systemInstruction"] = map[string]interface{}{
			"parts": []interface{}{map[string]interface{}{"text": ir.System}},
		}
	}

	// Contents
	contents, err := encodeGeminiMessages(ir.Messages)
	if err != nil {
		return nil, err
	}
	if len(contents) > 0 {
		geminiReq["contents"] = contents
	}

	// Generation config
	gc := map[string]interface{}{}
	if ir.Generation.Temperature != nil {
		gc["temperature"] = *ir.Generation.Temperature
	}
	if ir.Generation.MaxTokens != nil && *ir.Generation.MaxTokens > 0 {
		gc["maxOutputTokens"] = *ir.Generation.MaxTokens
	}
	if ir.Generation.TopP != nil {
		gc["topP"] = *ir.Generation.TopP
	}
	if ir.Generation.TopK != nil {
		gc["topK"] = *ir.Generation.TopK
	}
	if len(ir.Generation.StopSequences) > 0 {
		gc["stopSequences"] = ir.Generation.StopSequences
	}
	if ir.Generation.Seed != nil {
		gc["seed"] = *ir.Generation.Seed
	}
	if ir.Reasoning.Enabled {
		thinkConfig := map[string]interface{}{
			"includeThoughts": true,
		}
		if ir.Reasoning.BudgetTokens != nil {
			thinkConfig["thinkingBudget"] = *ir.Reasoning.BudgetTokens
		}
		gc["thinkingConfig"] = thinkConfig
	}
	if len(gc) > 0 {
		geminiReq["generationConfig"] = gc
	}

	// Tools
	if len(ir.Tools) > 0 {
		functions := make([]interface{}, 0, len(ir.Tools))
		for _, t := range ir.Tools {
			if t.Strict {
				return nil, fmt.Errorf("%w: gemini cannot enforce strict function declarations", protocols.ErrIncompatibleRequest)
			}
			fn := map[string]any{"name": t.Name}
			if len(t.Parameters) > 0 && string(t.Parameters) != "null" {
				fn["parametersJsonSchema"] = t.Parameters
			}
			if t.Description != "" {
				fn["description"] = t.Description
			}
			functions = append(functions, fn)
		}
		geminiReq["tools"] = []interface{}{
			map[string]interface{}{"functionDeclarations": functions},
		}
	}

	// Tool choice
	if ir.ToolChoice == protocols.ToolChoiceNone || ir.ToolChoice == protocols.ToolChoiceRequired || ir.ToolChoice == protocols.ToolChoiceNamed {
		tc := map[string]interface{}{}
		switch ir.ToolChoice {
		case protocols.ToolChoiceNone:
			tc["mode"] = "NONE"
		case protocols.ToolChoiceRequired:
			tc["mode"] = "ANY"
		case protocols.ToolChoiceNamed:
			tc["mode"] = "ANY"
			tc["allowedFunctionNames"] = []string{ir.ToolChoiceName}
		}
		geminiReq["toolConfig"] = map[string]interface{}{
			"functionCallingConfig": tc,
		}
	}

	// Safety settings
	if len(ir.SafetySettings) > 0 {
		var settings []interface{}
		for _, ss := range ir.SafetySettings {
			settings = append(settings, map[string]interface{}{
				"category":  ss.Category,
				"threshold": ss.Threshold,
			})
		}
		geminiReq["safetySettings"] = settings
	}

	if err := agent.Apply(ir, protocols.ProtocolGemini, geminiReq); err != nil {
		return nil, err
	}
	data, err := json.Marshal(geminiReq)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini request: %w", err)
	}
	return data, nil
}

func encodeGeminiMessages(messages []protocols.IRMessage) ([]interface{}, error) {
	var result []interface{}
	names := map[string]string{}
	var previousTool bool
	for _, msg := range messages {
		role := "user"
		if msg.Role == protocols.RoleAssistant {
			role = "model"
		}
		parts, err := encodeGeminiParts(msg, names)
		if err != nil {
			return nil, err
		}
		if len(parts) == 0 {
			continue
		}
		if msg.Role == protocols.RoleTool && previousTool {
			last := result[len(result)-1].(map[string]any)
			last["parts"] = append(last["parts"].([]any), parts...)
		} else {
			result = append(result, map[string]any{"role": role, "parts": parts})
		}
		previousTool = msg.Role == protocols.RoleTool
	}
	return result, nil
}

func functionPart(id, name string, args json.RawMessage, sig string) map[string]any {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	fc := map[string]any{"name": name, "args": args}
	if id != "" {
		fc["id"] = id
	}
	part := map[string]any{"functionCall": fc}
	if sig != "" {
		part["thoughtSignature"] = sig
	}
	return part
}

func encodeGeminiParts(msg protocols.IRMessage, names map[string]string) ([]interface{}, error) {
	var parts []interface{}
	var sigs map[string]string
	if len(msg.Meta) > 0 {
		_ = json.Unmarshal(msg.Meta, &sigs)
	}
	seen := map[string]bool{}

	for _, b := range msg.Content {
		switch v := b.(type) {
		case protocols.BlockText:
			parts = append(parts, map[string]interface{}{"text": v.Text})
		case protocols.BlockThinking:
			parts = append(parts, map[string]interface{}{"text": v.Thinking, "thought": true})
		case protocols.BlockMedia:
			parts = append(parts, v.WirePart(protocols.ProtocolGemini))
		case protocols.BlockImage:
			if v.IsURL {
				parts = append(parts, map[string]interface{}{
					"fileData": map[string]interface{}{
						"mimeType": v.MediaType,
						"fileUri":  v.Data,
					},
				})
			} else {
				parts = append(parts, map[string]interface{}{
					"inlineData": map[string]interface{}{
						"mimeType": v.MediaType,
						"data":     v.Data,
					},
				})
			}
		case protocols.BlockToolUse:
			names[v.ID] = v.Name
			seen[v.ID] = true
			parts = append(parts, functionPart(v.ID, v.Name, v.Input, sigs[v.ID]))
		case protocols.BlockToolResult:
			id := v.ToolUseID
			if id == "" {
				id = msg.ToolCallID
			}
			name := names[id]
			if name == "" {
				return nil, fmt.Errorf("%w: missing Gemini function name for tool result", protocols.ErrIncompatibleRequest)
			}
			var response any = v.Content
			if len(v.Content) == 0 {
				response = map[string]any{"result": ""}
			} else if v.Content[0] != '{' {
				key := "result"
				if v.IsError {
					key = "error"
				}
				response = map[string]any{key: v.Content}
			}
			parts = append(parts, map[string]any{"functionResponse": map[string]any{"id": id, "name": name, "response": response}})
		}
	}
	for _, tc := range msg.ToolCalls {
		if seen[tc.ID] {
			continue
		}
		names[tc.ID] = tc.Name
		args := strings.TrimSpace(tc.Arguments)
		if args != "" && (!json.Valid([]byte(args)) || args[0] != '{') {
			return nil, fmt.Errorf("%w: gemini requires object function arguments", protocols.ErrIncompatibleRequest)
		}
		parts = append(parts, functionPart(tc.ID, tc.Name, json.RawMessage(args), sigs[tc.ID]))
	}
	return parts, nil
}
