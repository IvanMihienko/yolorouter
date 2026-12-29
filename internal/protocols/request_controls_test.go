package protocols_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	p "github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

func TestRequestChatStorage(t *testing.T) {
	for _, value := range []string{"false", "true", "null", ""} {
		t.Run("store="+value, func(t *testing.T) {
			body := `{"messages":[{"role":"user","content":"hello"}]`
			if value != "" {
				body += `,"store":` + value
			}
			r := agentDecode(t, chat.RequestDecoder{}, body+`}`)
			for _, c := range agentCodecs {
				wire, err := c.enc.EncodeRequest(r)
				want := value
				switch {
				case c.name == "chat":
				case c.name == "responses" && (value == "false" || value == ""):
					want = "false"
				case value != "":
					require.ErrorIs(t, err, p.ErrIncompatibleRequest, c.name)
					continue
				}
				require.NoError(t, err)
				var got map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(wire, &got))
				require.Equal(t, want, string(got["store"]), c.name)
			}
		})
	}
}

func TestRequestResponsesFunctionStrict(t *testing.T) {
	for _, value := range []string{"", "null", "false", "true"} {
		t.Run("strict="+value, func(t *testing.T) {
			fn := `{"type":"function","name":"find","parameters":` + agentSchema
			if value != "" {
				fn += `,"strict":` + value
			}
			tools := `[{"type":"function","name":"other","parameters":` + agentSchema + `,"strict":false},` + fn + `}]`
			r := agentDecode(t, responses.RequestDecoder{}, `{"input":"hi","tools":`+tools+`}`)
			for _, c := range agentCodecs {
				wire, err := c.enc.EncodeRequest(r)
				if c.name != "responses" && (value == "" || value == "null" || value == "true" && c.name == "gemini") {
					require.ErrorIs(t, err, p.ErrIncompatibleRequest, c.name)
					continue
				}
				require.NoError(t, err)
				var got struct{ Tools []map[string]json.RawMessage }
				require.NoError(t, json.Unmarshal(wire, &got))
				if c.name == "gemini" {
					require.Len(t, got.Tools, 1)
					var declarations []map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(got.Tools[0]["functionDeclarations"], &declarations))
					require.Len(t, declarations, 2)
					require.JSONEq(t, agentSchema, string(declarations[1]["parametersJsonSchema"]))
					continue
				}
				require.Len(t, got.Tools, 2)
				spec := got.Tools[1]
				key := "parameters"
				switch c.name {
				case "chat":
					var fn map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(spec["function"], &fn))
					spec = fn
				case "claude":
					key = "input_schema"
				}
				require.Equal(t, value, string(spec["strict"]), c.name)
				require.JSONEq(t, agentSchema, string(spec[key]))
			}
		})
	}
}

func TestRequestGeminiAllowedFunctions(t *testing.T) {
	const config = `{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["a","b"]}}`
	const tools = `[{"functionDeclarations":[{"name":"a"},{"name":"b"},{"name":"excluded"}]}]`
	r := agentDecode(t, gemini.RequestDecoder{}, `{"contents":[{"role":"user","parts":[{"text":"choose"}]}],"tools":`+tools+`,"toolConfig":`+config+`}`)
	for _, c := range agentCodecs {
		t.Run(c.name, func(t *testing.T) {
			wire, err := c.enc.EncodeRequest(r)
			if c.name != "gemini" {
				require.ErrorIs(t, err, p.ErrIncompatibleRequest)
				return
			}
			require.NoError(t, err)
			var got struct{ ToolConfig, Tools json.RawMessage }
			require.NoError(t, json.Unmarshal(wire, &got))
			require.JSONEq(t, config, string(got.ToolConfig))
			require.JSONEq(t, tools, string(got.Tools))
		})
	}
}
