package gemini

import (
	"cmp"
	"encoding/json"
	"fmt"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat/agent"
	"strings"
)

// RequestDecoder decodes Gemini generateContent requests into IR.
type RequestDecoder struct{}

func (RequestDecoder) Protocol() protocols.ProtocolID { return protocols.ProtocolGemini }

func (d RequestDecoder) DecodeRequest(body json.RawMessage, model string, isStream bool) (*protocols.IRRequest, error) {
	// Shadow just the config so snake_case aliases cannot silently turn a
	// restricted choice into unrestricted ANY or the default AUTO. Retain
	// those configs verbatim instead of merging alternative spellings.
	var req struct {
		geminiChatRequest
		SnakeConfig json.RawMessage `json:"tool_config"`
		ToolConfig  *struct {
			SnakeCalling          json.RawMessage `json:"function_calling_config,omitempty"`
			FunctionCallingConfig *struct {
				geminiFunctionCallingConfig
				SnakeNames json.RawMessage `json:"allowed_function_names,omitempty"`
			} `json:"functionCallingConfig,omitempty"`
		} `json:"toolConfig"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("parse gemini request: %w", err)
	}

	irReq := &protocols.IRRequest{
		Model:          model,
		Stream:         protocols.IRStreamConfig{Enabled: isStream, IncludeUsage: true},
		Vendor:         protocols.NewVendorBag(),
		SourceProtocol: string(protocols.ProtocolGemini),
		RawBody:        body,
	}

	// System instruction
	if req.SystemInstruction != nil {
		irReq.System = extractGeminiText(req.SystemInstruction.Parts)
	}

	// Messages with tool call ID tracking
	nameToID := make(map[string][]string)
	bound := req.CachedContent != ""
	for _, raw := range req.Tools {
		var tool map[string]json.RawMessage
		_ = json.Unmarshal(raw, &tool)
		for key := range tool {
			if key != "functionDeclarations" {
				bound = true
			}
		}
	}
	var messages []protocols.IRMessage
	for _, content := range req.Contents {
		msg := decodeGeminiContent(content, nameToID)
		for _, part := range content.Parts {
			if part.ThoughtSignature != "" || part.SignatureSnake != "" {
				if part.FunctionCall == nil {
					bound = true
				} else {
					irReq.Vendor.Set(agent.Signatures, true)
				}
			}
			if part.FunctionResp != nil && part.FunctionResp.WillContinue {
				bound = true
			}
		}
		if msg != nil {
			messages = append(messages, *msg)
		}
	}
	irReq.Messages = messages
	snake := req.SnakeConfig != nil
	if tc := req.ToolConfig; tc != nil {
		snake = snake || tc.SnakeCalling != nil || tc.FunctionCallingConfig != nil && tc.FunctionCallingConfig.SnakeNames != nil
	}
	if bound {
		agent.Bind(irReq, "cachedContent", "tools", "toolConfig", "tool_config", "contents")
	} else if snake {
		agent.Bind(irReq, "tools", "toolConfig", "tool_config")
	}

	// Tools
	if len(req.Tools) > 0 {
		irReq.Tools = decodeGeminiTools(req.Tools)
	}

	// Tool config
	if !snake && req.ToolConfig != nil && req.ToolConfig.FunctionCallingConfig != nil {
		cfg := req.ToolConfig.FunctionCallingConfig
		// Required alone would allow every declaration, including excluded
		// functions. Only ANY with a single name has a named IR equivalent.
		if !bound && len(cfg.AllowedFunctionNames) > 0 && (cfg.Mode != "ANY" || len(cfg.AllowedFunctionNames) != 1) {
			agent.Bind(irReq, "tools", "toolConfig")
		}
		switch cfg.Mode {
		case "NONE":
			irReq.ToolChoice = protocols.ToolChoiceNone
		case "ANY":
			if len(cfg.AllowedFunctionNames) == 1 {
				irReq.ToolChoice = protocols.ToolChoiceNamed
				irReq.ToolChoiceName = cfg.AllowedFunctionNames[0]
			} else {
				irReq.ToolChoice = protocols.ToolChoiceRequired
			}
		default:
			irReq.ToolChoice = protocols.ToolChoiceAuto
		}
	}

	// Generation config
	if req.GenerationConfig != nil {
		gc := req.GenerationConfig
		irReq.Generation = protocols.IRGenerationConfig{
			Temperature:   gc.Temperature,
			MaxTokens:     gc.MaxOutputTokens,
			TopP:          gc.TopP,
			TopK:          gc.TopK,
			Seed:          gc.Seed,
			StopSequences: gc.StopSequences,
		}

		if gc.ThinkingConfig != nil && gc.ThinkingConfig.ThinkingBudget != nil {
			budget := *gc.ThinkingConfig.ThinkingBudget
			irReq.Reasoning = protocols.IRReasoningConfig{
				Enabled:         budget > 0,
				BudgetTokens:    &budget,
				IncludeThoughts: gc.ThinkingConfig.IncludeThoughts != nil && *gc.ThinkingConfig.IncludeThoughts,
			}
		}

		if gc.ResponseSchema != nil || gc.ResponseJSONSchema != nil || gc.ResponseMimeType == "application/json" {
			f := &protocols.IRResponseFormat{Type: "json_object"}
			if gc.ResponseJSONSchema != nil || gc.ResponseSchema != nil {
				f.Type = "json_schema"
				f.Strict = true
				f.Schema = gc.ResponseJSONSchema
			}
			if gc.ResponseSchema != nil {
				f.Schema = gc.ResponseSchema
				irReq.Vendor.Set("gemini.responseSchema", true)
			}
			irReq.ResponseFormat = f
		}
	}

	// Safety settings
	for _, ss := range req.SafetySettings {
		irReq.SafetySettings = append(irReq.SafetySettings, protocols.IRSafetySetting{
			Category:  ss.Category,
			Threshold: ss.Threshold,
		})
	}

	// Vendor bag
	if req.CachedContent != "" {
		irReq.Vendor.Set("cachedContent", req.CachedContent)
	}
	if req.GenerationConfig != nil {
		irReq.Vendor.Set("generationConfig", req.GenerationConfig)
	}
	if len(req.SafetySettings) > 0 {
		irReq.Vendor.Set("safetySettings", req.SafetySettings)
	}
	if req.ToolConfig != nil {
		irReq.Vendor.Set("toolConfig", req.ToolConfig)
	}

	return irReq, nil
}

func decodeGeminiContent(content geminiContent, nameToID map[string][]string) *protocols.IRMessage {
	role := protocols.RoleUser
	switch content.Role {
	case "model":
		role = protocols.RoleAssistant
	case "":
		role = protocols.RoleUser
	}

	var blocks []protocols.IRContentBlock
	var toolCalls []protocols.IRToolCall
	hasFunctionResponse := false
	sigs := map[string]string{}

	for _, part := range content.Parts {
		switch {
		case part.FunctionCall != nil:
			fc := part.FunctionCall
			id := fc.ID
			if id == "" {
				id = "call_" + protocols.RandomString(12)
			}
			nameToID[fc.Name] = append(nameToID[fc.Name], id)
			if sig := cmp.Or(part.ThoughtSignature, part.SignatureSnake); sig != "" {
				sigs[id] = sig
			}
			args := fc.Args
			if len(args) == 0 {
				args = json.RawMessage("{}")
			}
			blocks = append(blocks, protocols.BlockToolUse{ID: id, Name: fc.Name, Input: args})
			toolCalls = append(toolCalls, protocols.IRToolCall{ID: id, Name: fc.Name, Arguments: string(args)})

		case part.FunctionResp != nil:
			hasFunctionResponse = true
			fr := part.FunctionResp
			ids := nameToID[fr.Name]
			toolUseID := fr.ID
			if toolUseID == "" {
				toolUseID = fr.Name
				if len(ids) > 0 {
					toolUseID = ids[0]
				}
			}
			for i, id := range ids {
				if id == toolUseID && !fr.WillContinue {
					nameToID[fr.Name] = append(ids[:i], ids[i+1:]...)
					break
				}
			}
			blocks = append(blocks, protocols.BlockToolResult{
				ToolUseID: toolUseID,
				Content:   fr.Response,
			})

		case part.InlineData != nil || part.InlineSnake != nil || part.FileData != nil || part.FileSnake != nil:
			wire := map[string]any{}
			if f := cmp.Or(part.FileData, part.FileSnake); f != nil {
				wire["fileData"] = map[string]any{"mimeType": cmp.Or(f.MimeType, f.MimeSnake), "fileUri": cmp.Or(f.FileURI, f.FileSnake)}
			} else {
				b := cmp.Or(part.InlineData, part.InlineSnake)
				wire["inlineData"] = map[string]any{"mimeType": cmp.Or(b.MimeType, b.MimeSnake), "data": b.Data}
			}
			m, _ := protocols.InputPart(protocols.ProtocolGemini, wire)
			if m.Kind == "image" {
				blocks = append(blocks, protocols.BlockImage{MediaType: m.MIME, Data: m.Data, IsURL: m.URL})
			} else {
				blocks = append(blocks, m)
			}

		case part.Text != "":
			if part.Thought != nil && *part.Thought {
				blocks = append(blocks, protocols.BlockThinking{Thinking: part.Text})
			} else {
				blocks = append(blocks, protocols.BlockText{Text: part.Text})
			}
		}
	}

	if hasFunctionResponse {
		role = protocols.RoleTool
	}

	if len(blocks) == 0 && len(toolCalls) == 0 {
		return nil
	}

	var meta json.RawMessage
	if len(sigs) > 0 {
		meta, _ = json.Marshal(sigs)
	}
	return &protocols.IRMessage{Meta: meta,
		Role:      role,
		Content:   blocks,
		ToolCalls: toolCalls,
	}
}

func decodeGeminiTools(rawTools []json.RawMessage) []protocols.IRToolSpec {
	var specs []protocols.IRToolSpec
	for _, raw := range rawTools {
		var tool geminiTool
		if err := json.Unmarshal(raw, &tool); err != nil {
			continue
		}
		for _, fd := range tool.FunctionDeclarations {
			params := fd.Parameters
			if params == nil {
				params = fd.ParametersJsonSchema
			}
			if params == nil {
				params = json.RawMessage("{}")
			}
			specs = append(specs, protocols.IRToolSpec{
				Name:        fd.Name,
				Description: fd.Description,
				Parameters:  params,
			})
		}
	}
	return specs
}

func extractGeminiText(parts []geminiPart) string {
	var texts []string
	for _, p := range parts {
		if p.Text != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}
