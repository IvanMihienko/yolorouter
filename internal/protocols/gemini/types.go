package gemini

import "encoding/json"

// Gemini request/response types used internally by the IR Gemini codec.
// These are independent copies to avoid import cycles with the relay package.

type geminiChatRequest struct {
	Contents          []geminiContent         `json:"contents"`
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
	Tools             []json.RawMessage       `json:"tools,omitempty"`
	ToolConfig        *geminiToolConfig       `json:"toolConfig,omitempty"`
	SafetySettings    []geminiSafetySetting   `json:"safetySettings,omitempty"`
	CachedContent     string                  `json:"cachedContent,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	InlineSnake      *geminiInlineData       `json:"inline_data,omitempty"`
	FileData         *geminiFileData         `json:"fileData,omitempty"`
	FileSnake        *geminiFileData         `json:"file_data,omitempty"`
	Text             string                  `json:"text,omitempty"`
	InlineData       *geminiInlineData       `json:"inlineData,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
	SignatureSnake   string                  `json:"thought_signature,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResp     *geminiFunctionResponse `json:"functionResponse,omitempty"`
	Thought          *bool                   `json:"thought,omitempty"`
}

type geminiFileData struct {
	FileURI   string `json:"fileUri"`
	FileSnake string `json:"file_uri"`
	MimeType  string `json:"mimeType"`
	MimeSnake string `json:"mime_type"`
}
type geminiInlineData struct {
	MimeSnake string `json:"mime_type,omitempty"`
	MimeType  string `json:"mimeType"`
	Data      string `json:"data"`
}

type geminiFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type geminiFunctionResponse struct {
	ID           string          `json:"id,omitempty"`
	WillContinue bool            `json:"willContinue,omitempty"`
	Name         string          `json:"name"`
	Response     json.RawMessage `json:"response"`
}

type geminiGenerationConfig struct {
	Temperature        *float64              `json:"temperature,omitempty"`
	TopP               *float64              `json:"topP,omitempty"`
	TopK               *int                  `json:"topK,omitempty"`
	MaxOutputTokens    *int                  `json:"maxOutputTokens,omitempty"`
	Seed               *int64                `json:"seed,omitempty"`
	ResponseMimeType   string                `json:"responseMimeType,omitempty"`
	ResponseJSONSchema json.RawMessage       `json:"responseJsonSchema,omitempty"`
	ResponseSchema     json.RawMessage       `json:"responseSchema,omitempty"`
	StopSequences      []string              `json:"stopSequences,omitempty"`
	ThinkingConfig     *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type geminiThinkingConfig struct {
	ThinkingBudget  *int  `json:"thinkingBudget,omitempty"`
	IncludeThoughts *bool `json:"includeThoughts,omitempty"`
}

type geminiToolConfig struct {
	FunctionCallingConfig *geminiFunctionCallingConfig `json:"functionCallingConfig,omitempty"`
}

type geminiFunctionCallingConfig struct {
	AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
	Mode                 string   `json:"mode,omitempty"`
}

type geminiSafetySetting struct {
	Category  string `json:"category"`
	Threshold string `json:"threshold"`
}

type geminiFunctionDeclaration struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description,omitempty"`
	Parameters           json.RawMessage `json:"parameters,omitempty"`
	ParametersJsonSchema json.RawMessage `json:"parametersJsonSchema,omitempty"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFunctionDeclaration `json:"functionDeclarations,omitempty"`
	GoogleSearch         interface{}                 `json:"googleSearch,omitempty"`
	CodeExecution        interface{}                 `json:"codeExecution,omitempty"`
}
