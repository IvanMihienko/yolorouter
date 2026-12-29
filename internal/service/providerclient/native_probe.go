package providerclient

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

// The answers are in the fixture content, never in the prompt or filename.
//
//go:embed media/check.wav
var audioCheck []byte

//go:embed media/check.mp4
var videoCheck []byte

//go:embed media/check.pdf
var fileCheck []byte

type InputVerdict struct {
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
}

func inputFixture(kind string) (protocols.BlockMedia, string) {
	var raw []byte
	var mime, answer string
	switch kind {
	case "audio":
		raw, mime, answer = audioCheck, "audio/wav", "7429"
	case "video":
		raw, mime, answer = videoCheck, "video/mp4", "3856"
	case "file":
		raw, mime, answer = fileCheck, "application/pdf", "6193"
	}
	return protocols.BlockMedia{Kind: kind, MIME: mime, Data: base64.StdEncoding.EncodeToString(raw)}, answer
}

func inputRequest(proto protocols.ProtocolID, model string, m protocols.BlockMedia) map[string]any {
	const prompt = "What four digits are shown or spoken in the attachment? Reply with only the four digits."
	part := m.WirePart(proto)
	if proto == protocols.ProtocolGemini {
		return map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]string{"text": prompt}, part}}}, "generationConfig": map[string]int{"maxOutputTokens": 128}}
	}
	key, text, budget := "messages", "text", "max_tokens"
	if proto == protocols.ProtocolResponses {
		key, text, budget = "input", "input_text", "max_output_tokens"
	}
	return map[string]any{"model": model, budget: 128, key: []any{map[string]any{"role": "user", "content": []any{map[string]string{"type": text, "text": prompt}, part}}}}
}

// Only inspect the answer field for the selected dialect, not echoed input,
// debug metadata, tool arguments, or hidden reasoning.
func inputAnswer(proto protocols.ProtocolID, b []byte) string {
	type piece struct {
		Type    string
		Text    string
		Thought bool
	}
	var result struct {
		Choices    []struct{ Message struct{ Content string } }
		Candidates []struct{ Content struct{ Parts []piece } }
		Content    []piece
		Output     []struct {
			Type    string
			Content []piece
		}
	}
	if json.Unmarshal(b, &result) != nil {
		return ""
	}
	var answer strings.Builder
	switch proto {
	case protocols.ProtocolOpenAI:
		if len(result.Choices) > 0 {
			return result.Choices[0].Message.Content
		}
	case protocols.ProtocolClaude:
		for _, p := range result.Content {
			if p.Type == "text" {
				answer.WriteString(p.Text)
			}
		}
	case protocols.ProtocolGemini:
		if len(result.Candidates) > 0 {
			for _, p := range result.Candidates[0].Content.Parts {
				if !p.Thought {
					answer.WriteString(p.Text)
				}
			}
		}
	case protocols.ProtocolResponses:
		for _, item := range result.Output {
			if item.Type == "message" {
				for _, p := range item.Content {
					if p.Type == "output_text" {
						answer.WriteString(p.Text)
					}
				}
			}
		}
	}
	return answer.String()
}

func inputStatus(status int, body []byte, proto protocols.ProtocolID, answer string) string {
	switch status {
	case 200:
		if strings.TrimSpace(inputAnswer(proto, body)) == answer && answer != "" {
			return "supported"
		}
		return "unconfirmed"
	case 402, 429:
		return "quota"
	case 408, 504:
		return "timeout"
	case 413:
		return "too_large"
	case 415:
		return "invalid_format"
	case 400, 422:
		var errBody struct {
			Error struct {
				Code    string
				Message string
			}
		}
		_ = json.Unmarshal(body, &errBody)
		msg := strings.ToLower(errBody.Error.Message)
		if errBody.Error.Code == "unsupported_modality" || strings.Contains(msg, "does not support audio input") || strings.Contains(msg, "does not support video input") || strings.Contains(msg, "does not support file input") {
			return "unsupported"
		}
		if strings.Contains(msg, "invalid format") || strings.Contains(msg, "unsupported format") || strings.Contains(msg, "mime type") {
			return "invalid_format"
		}
		return "unconfirmed"
	default:
		return "provider"
	}
}

// ProbeInput uses the same safe transport, proxy, concurrency gate and timeout
// as the other pre-import tests. No provider text is included in the verdict.
func (c *HTTPProviderClient) ProbeInput(ctx context.Context, proto protocols.ProtocolID, base, credential, model, kind string) InputVerdict {
	m, answer := inputFixture(kind)
	if answer == "" || !m.CanEncode(proto) {
		return InputVerdict{Status: "unsupported"}
	}
	start := time.Now()
	status := "transport"
	res, e := c.runTestRequest(ctx, proto, base, credential, model, inputRequest(proto, model, m), func(resp *http.Response, _ int64) (TestResult, error) {
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return TestResult{Outcome: TestUpstreamError}, err
		}
		status = inputStatus(resp.StatusCode, b, proto, answer)
		return TestResult{Outcome: TestSuccess}, nil
	})
	if res.Outcome == TestTimeout || errors.Is(e, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		status = "timeout"
	} else if e != nil || res.Outcome == TestUnreachable {
		status = "transport"
	}
	return InputVerdict{Status: status, DurationMS: time.Since(start).Milliseconds()}
}
