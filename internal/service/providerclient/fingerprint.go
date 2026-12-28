package providerclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/claude"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
	"github.com/yolorouter/yolorouter/internal/protocols/responses"
)

// FingerprintReply is internal to the sampling pipeline. Never return the raw text to the console.
type FingerprintReply struct {
	Status int
	Finish string
	Text   string `json:"-"`
}

// FingerprintSample shares provider probes' concurrency, proxy, redirect and private-network policy.
func (c *HTTPProviderClient) FingerprintSample(ctx context.Context, proto protocols.ProtocolID, base, credential, name, prompt string) FingerprintReply {
	if !c.limiter.TryAcquire() {
		return FingerprintReply{Finish: "busy"}
	}
	defer c.limiter.Release()
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	const capTokens = 16384
	encoder := requestEncoderFor(proto)
	path := encoder.EgressPath(name, true)
	var dec protocols.StreamDecoder
	var body map[string]any
	switch proto {
	case protocols.ProtocolClaude, protocols.ProtocolOpenAI:
		if proto == protocols.ProtocolClaude {
			dec = claude.NewStreamDecoder()
		} else {
			dec = chat.NewStreamDecoder()
		}
		body = map[string]any{"model": name, "stream": true, "max_tokens": capTokens, "messages": []map[string]string{{"role": "user", "content": prompt}}}
	case protocols.ProtocolResponses:
		dec = responses.NewStreamDecoder()
		body = map[string]any{"model": name, "stream": true, "store": false, "max_output_tokens": capTokens, "input": []map[string]string{{"role": "user", "content": prompt}}}
	case protocols.ProtocolGemini:
		if name == "." || name == ".." || strings.ContainsAny(name, "/\\?#%") {
			return FingerprintReply{Finish: "invalid_model"}
		}
		path = "/models/" + url.PathEscape(name) + ":streamGenerateContent?alt=sse"
		dec = gemini.NewStreamDecoder()
		body = map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []map[string]string{{"text": prompt}}}}, "generationConfig": map[string]int{"maxOutputTokens": capTokens}}
	default:
		return FingerprintReply{Finish: "unsupported"}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return FingerprintReply{Finish: "encode_error"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, protocols.JoinUpstreamURL(base, path, proto), bytes.NewReader(data))
	if err != nil {
		return FingerprintReply{Finish: "invalid_url"}
	}
	encoder.SetupRequest(req, credential)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return FingerprintReply{Finish: "timeout"}
		}
		return FingerprintReply{Finish: "transport_error"}
	}
	// Sample validity comes from the stream's terminal event, not cleanup.
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return FingerprintReply{Status: resp.StatusCode, Finish: "http_error"}
	}
	result := readFingerprintStream(resp.Body, dec)
	result.Status = resp.StatusCode
	return result
}

func readFingerprintStream(src io.Reader, dec protocols.StreamDecoder) FingerprintReply {
	const maxBody = 2 << 20
	reader := &io.LimitedReader{R: src, N: maxBody + 1}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), maxBody)
	var text strings.Builder
	finish := ""
	consume := func(ds []protocols.IRStreamDelta) {
		for _, delta := range ds {
			switch v := delta.(type) {
			case protocols.DeltaText:
				text.WriteString(v.Text)
			case protocols.DeltaDone:
				switch v.StopReason {
				case "stop":
					if finish == "" {
						finish = "stop"
					}
				case "length":
					finish = "length"
				default:
					finish = "incomplete"
				}
			}
		}
	}
	// Frame the per-line payloads for chat/Gemini. Other codecs consume single SSE data lines.
	for scanner.Scan() {
		data, ok := protocols.SSEDataPayload(scanner.Text())
		if !ok || data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var event struct {
			Error json.RawMessage `json:"error"`
			Type  string          `json:"type"`
		}
		if json.Unmarshal([]byte(data), &event) != nil || (len(event.Error) > 0 && string(event.Error) != "null") || event.Type == "error" {
			return FingerprintReply{Finish: "stream_error"}
		}
		ds, err := dec.DecodeChunk("data: " + data + "\n\n")
		if err != nil {
			return FingerprintReply{Finish: "decode_error"}
		}
		consume(ds)
		if finish != "" {
			break
		}
	}
	// A deadline can expire after HTTP 200, while the body is still streaming.
	if errors.Is(scanner.Err(), context.DeadlineExceeded) {
		return FingerprintReply{Finish: "timeout"}
	}
	if scanner.Err() != nil || reader.N == 0 {
		return FingerprintReply{Finish: "truncated"}
	}
	ds, err := dec.Finish()
	if err != nil {
		return FingerprintReply{Finish: "stream_error"}
	}
	consume(ds)
	if finish == "" {
		finish = "incomplete"
	}
	return FingerprintReply{Finish: finish, Text: text.String()}
}
