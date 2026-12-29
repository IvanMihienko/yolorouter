package gateway

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

func geminiTurnStream(events ...string) *signatureStream {
	var stream signatureStream
	for _, event := range events {
		stream.collectGemini([]byte("data: " + event + "\n\n"))
	}
	return &stream
}

func TestTurnLayoutGeminiIncomplete(t *testing.T) {
	const (
		open  = `{"candidates":[{"index":0,"content":` + r05Turn + `}]}`
		stop  = `{"candidates":[{"index":0,"finishReason":"STOP"}]}`
		other = `{"candidates":[{"index":1,"content":{"parts":[{"text":"other"}]},"finishReason":"STOP"}]}`
		usage = `{"usageMetadata":{"totalTokenCount":10}}`
	)
	for _, tc := range []struct {
		name   string
		events []string
	}{
		{"EOF", []string{open}},
		{"generic done", []string{open, usage, `[DONE]`}},
		{"sibling finishes last", []string{open, other, usage}},
		{"sibling finishes first", []string{other, open, `[DONE]`}},
		{"both signed only one finished", []string{r05Reply, `{"candidates":[{"index":1,"content":{"parts":[{"thoughtSignature":"B"}]}}]}`}},
		{"content after stop", []string{r05Reply, `{"candidates":[{"index":0,"content":{"parts":[{"text":"late"}]}}]}`}},
		{"unsigned candidate still open", []string{r05Reply, `{"candidates":[{"index":1,"content":{"parts":[{"text":"other"}]}}]}`}},
		{"stop before signature", []string{stop, open}},
		{"stop after done", []string{open, `[DONE]`, stop}},
		{"duplicate stop", []string{r05Reply, stop}},
		{"truncated", []string{open, `{"candidates":[{"index":0,"finishReason":"MAX_TOKENS"}]}`}},
		{"blocked", []string{open, `{"candidates":[{"index":0,"finishReason":"SAFETY"}]}`}},
		{"unknown reason", []string{open, `{"candidates":[{"index":0,"finishReason":"UNKNOWN"}]}`}},
		{"malformed reason", []string{open, `{"candidates":[{"index":0,"finishReason":true}]}`, stop}},
		{"duplicate index", []string{open, `{"candidates":[{"index":0,"content":{"parts":[{"text":"x"}]}},{"index":0,"finishReason":"STOP"}]}`}},
		{"missing indices", []string{`{"candidates":[{"content":` + r05Turn + `,"finishReason":"STOP"},{"finishReason":"STOP"}]}`}},
		{"missing index after sibling", []string{open, other, `{"candidates":[{"finishReason":"STOP"}]}`}},
		{"implicit then multiple", []string{`{"candidates":[{"content":` + r05Turn + `}]}`, other, stop}},
		{"fractional index", []string{open, `{"candidates":[{"index":0.5,"finishReason":"STOP"}]}`}},
		{"negative index", []string{open, `{"candidates":[{"index":-1,"finishReason":"STOP"}]}`}},
		{"string index", []string{open, `{"candidates":[{"index":"0","finishReason":"STOP"}]}`}},
		{"null index", []string{open, `{"candidates":[{"index":null,"finishReason":"STOP"}]}`}},
		{"index limit", []string{open, fmt.Sprintf(`{"candidates":[{"index":%d,"finishReason":"STOP"}]}`, maxSignedParts)}},
		{"wrong early role", []string{`{"candidates":[{"index":0,"content":{"role":"user","parts":[{"text":"left"}]}}]}`, r05Reply}},
		{"null role", []string{`{"candidates":[{"index":0,"content":{"role":null,"parts":[` + r05Part + `]},"finishReason":"STOP"}]}`}},
		{"invalid parts", []string{open, `{"candidates":[{"index":0,"content":{"parts":{}},"finishReason":"STOP"}]}`}},
		{"invalid part", []string{open, `{"candidates":[{"index":0,"content":{"parts":[null]},"finishReason":"STOP"}]}`}},
		{"invalid candidate", []string{open, `{"candidates":[null]}`, stop}},
		{"invalid candidates", []string{open, `{"candidates":{}}`, stop}},
		{"upstream error", []string{r05Reply, `{"error":{"code":500}}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := geminiTurnStream(tc.events...)
			if !stream.invalid && len(stream.parts) != 0 {
				t.Fatalf("%d signed parts eligible for publication", len(stream.parts))
			}
		})
	}
}

func TestTurnLayoutGeminiComplete(t *testing.T) {
	const usage = `{"candidates":[],"usageMetadata":{"totalTokenCount":10}}`
	const second = `{"role":"model","parts":[{"text":"left"},{"thoughtSignature":"B"},{"text":"right"},{"thoughtSignature":"C"}]}`
	for _, tc := range []struct {
		name   string
		events []string
		turns  string
		count  int
	}{
		{"single", []string{r05Reply, usage}, r05Turn, 1},
		{"implicit zero", []string{`{"candidates":[{"content":` + r05Turn + `}]}`, `{"candidates":[{"finishReason":"STOP"}]}`, `[DONE]`}, r05Turn, 1},
		{"reordered sparse candidates", []string{
			`{"candidates":[{"index":3,"content":{"role":"model","parts":[{"text":"left"},{"thoughtSignature":"B"}]}},{"index":0,"content":` + r05Turn + `}]}`,
			`{"candidates":[{"index":0,"finishReason":"STOP"},{"index":3,"content":{"parts":[{"text":"right"}]}}]}`,
			`{"candidates":[{"index":3,"content":{"parts":[{"thoughtSignature":"C"}]},"finishReason":"STOP"}]}`,
			usage, `[DONE]`,
		}, r05Turn + `,` + second, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := geminiTurnStream(tc.events...)
			want, ok := signedFields(protocols.ProtocolGemini, []byte(`{"contents":[`+tc.turns+`]}`), false)
			if !ok || len(want) != tc.count || stream.invalid || !completeTurns(stream.parts) || !slices.Equal(stream.parts, want) {
				t.Fatal("did not retain complete turns in candidate index order")
			}
		})
	}
}

func TestTurnLayoutGeminiStreamBound(t *testing.T) {
	parts := make([]string, maxSignedParts)
	for i := range parts {
		parts[i] = fmt.Sprintf(`{"thoughtSignature":"part-%d"}`, i)
	}
	first := `{"candidates":[{"index":0,"content":{"parts":[` + strings.Join(parts, ",") + `]}}]}`
	const stop = `{"candidates":[{"index":0,"finishReason":"STOP"}]}`
	if stream := geminiTurnStream(first, stop); stream.invalid || len(stream.parts) != maxSignedParts || !completeTurns(stream.parts) {
		t.Fatal("expected a full turn at the signed part limit")
	}
	extra := `{"candidates":[{"index":1,"content":` + r05Turn + `,"finishReason":"STOP"}]}`
	if stream := geminiTurnStream(first, extra, stop); !stream.invalid {
		t.Fatal("signed part limit must apply across unfinished candidates")
	}
}

func TestRefreshR05GeminiStreamCompletion(t *testing.T) {
	const open = `{"candidates":[{"index":0,"content":` + r05Turn + `}]}`
	const sibling = `{"candidates":[{"index":1,"content":{"parts":[{"text":"other"}]},"finishReason":"STOP"}]}`
	t.Run("both stopped with late usage", func(t *testing.T) {
		h := newR05Receiver(t, "gemini")
		reply := "data: " + open + "\n\ndata: " + sibling + "\n\n" +
			"data: " + `{"candidates":[{"index":0,"finishReason":"STOP"}]}` + "\n\n" +
			"data: " + `{"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3,"totalTokenCount":10}}` + "\n\n"
		h.send("gemini", r05Start, 200, reply, "firstA")
		h.send("gemini", r05Next, 200, r01Answer["gemini"], "firstA")
	})
	for _, tc := range []struct{ name, first, last string }{
		{"only sibling stopped", open, sibling},
		{"generic done", open, `[DONE]`},
		{"failure after stop", r05Reply, `{"error":{"code":500,"message":"fixture"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newR05Receiver(t, "gemini")
			rec := h.send("gemini", r05Start, 200, "data: "+tc.first+"\n\ndata: "+tc.last+"\n\n", "firstA")
			if !strings.Contains(rec.Body.String(), `"thoughtSignature":"c2ln"`) {
				t.Fatal("expected the signed part to reach the caller")
			}
			h.send("gemini", r05Next, 200, r01Answer["gemini"])
		})
	}
}
