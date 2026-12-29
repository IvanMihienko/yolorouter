package gateway

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat"
	"github.com/yolorouter/yolorouter/internal/protocols/gemini"
)

// Uppercase labels designate opaque entries. Lowercase labels are ordinary
// neighbors. Each string is one message, independent of its history offset.
func labeledTurns(t *testing.T, messages ...string) []signedPart {
	t.Helper()
	var result []signedPart
	for _, message := range messages {
		var turn turnLayout
		for _, label := range message {
			block, ok := turn.appendBlock('p', string(label))
			if !ok {
				t.Fatal("cannot add label")
			}
			if label >= 'A' && label <= 'Z' && !turn.mark(map[string]any{"label": string(label)}, block, "label") {
				t.Fatal("cannot mark label")
			}
		}
		result = append(result, turn.finish()...)
	}
	return result
}

func TestTurnLayoutOrder(t *testing.T) {
	original := labeledTurns(t, "aAbBc")
	if len(original) != 2 || original[0].layout.position != 1 || original[1].layout.position != 3 {
		t.Fatal("positions must include ordinary blocks")
	}
	for _, tc := range []struct {
		name     string
		messages []string
		equal    bool
	}{
		{"same", []string{"aAbBc"}, true},
		{"unrelated messages", []string{"before", "aAbBc", "after"}, true},
		{"opaque order", []string{"aBbAc"}, false},
		{"ordinary order", []string{"cAbBa"}, false},
		{"relative position", []string{"abABc"}, false},
		{"trailing neighbor", []string{"aAbBd"}, false},
		{"missing member", []string{"aAbc"}, false},
		{"message boundary", []string{"aAb", "Bc"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := labeledTurns(t, tc.messages...)
			if !completeTurns(got) || slices.Equal(original, got) != tc.equal {
				t.Fatalf("unexpected layout for %q", tc.messages)
			}
		})
	}
	if completeTurns(original[:1]) || completeTurns(original[1:]) {
		t.Fatal("a partial group is not a complete turn")
	}
}

func TestTurnLayoutIndependentRepresentations(t *testing.T) {
	var registry signatureRegistry
	now := time.Unix(100, 0)
	ns, owner := signatureNamespace{caller: 1}, signatureOwner{key: 1}
	registry.observe(ns, owner, labeledTurns(t, "aAbB"), labeledTurns(t, "ABz"), now)
	registry.observe(ns, owner, labeledTurns(t, "C"), labeledTurns(t, "xC"), now)
	for _, tc := range []struct {
		client, upstream []string
	}{
		{[]string{"aAbB"}, []string{"ABz"}},
		{[]string{"C"}, []string{"xC"}},
		{[]string{"aAbB", "more", "C"}, []string{"ABz", "xC"}},
	} {
		_, got, ok := registry.resolve(ns, labeledTurns(t, tc.client...), now)
		if !ok || !slices.Equal(got, labeledTurns(t, tc.upstream...)) {
			t.Fatalf("did not recover the original upstream layout for %q", tc.client)
		}
	}
	for _, messages := range [][]string{{"aABb"}, {"aA", "bB"}, {"aAbBC"}} {
		if _, _, ok := registry.resolve(ns, labeledTurns(t, messages...), now); ok {
			t.Fatalf("%q differs from the observed message layout", messages)
		}
	}
}

func TestTurnLayoutGeminiFrames(t *testing.T) {
	var stream signatureStream
	for _, data := range []string{
		`{"candidates":[{"index":0,"content":{"parts":[{"text":"left"}]}}]}`,
		`{"candidates":[{"index":1,"content":{"parts":[{"thoughtSignature":"B"}]}}]}`,
		`{"candidates":[{"index":0,"content":{"parts":[{"thoughtSignature":"A"}]}}]}`,
		`{"candidates":[{"index":0,"content":{"parts":[{"text":"right"}]}}]}`,
		`{"candidates":[{"index":1,"finishReason":"STOP"},{"index":0,"finishReason":"STOP"}]}`,
		`[DONE]`,
	} {
		stream.collectGemini([]byte("data: " + data + "\n\n"))
	}
	const history = `{"contents":[
		{"role":"model","parts":[{"text":"left"},{"thoughtSignature":"A"},{"text":"right"}]},
		{"role":"model","parts":[{"thoughtSignature":"B"}]}
	]}`
	want, ok := signedFields(protocols.ProtocolGemini, []byte(history), false)
	if !ok || stream.invalid || len(want) != 2 || !slices.Equal(stream.parts, want) {
		t.Fatal("frame boundaries must not split a turn or merge candidates")
	}
}

func TestTurnLayoutTranslatedContinuation(t *testing.T) {
	const reply = `{"candidates":[{"content":{"role":"model","parts":[
		{"text":"left"},
		{"functionCall":{"id":"a","name":"lookup","args":{}},"thoughtSignature":"A"},
		{"functionCall":{"id":"b","name":"lookup","args":{}}}
	]},"finishReason":"STOP"}]}`
	response, err := (gemini.ResponseDecoder{}).DecodeResponse([]byte(reply))
	if err != nil {
		t.Fatal(err)
	}
	delivered := (chat.ResponseEncoder{}).EncodeResponse(response)
	var chatReply struct {
		Choices []struct{ Message json.RawMessage }
	}
	if err := json.Unmarshal(delivered, &chatReply); err != nil || len(chatReply.Choices) != 1 {
		t.Fatal("expected one Chat message")
	}
	history := []byte(`{"messages":[` + string(chatReply.Choices[0].Message) + `]}`)
	request, err := (chat.RequestDecoder{}).DecodeRequest(history, "local", false)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := (gemini.RequestEncoder{}).EncodeRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		proto          protocols.ProtocolID
		reply, history []byte
	}{
		{protocols.ProtocolOpenAI, delivered, history},
		{protocols.ProtocolGemini, []byte(reply), encoded},
	} {
		want, observed := signedFields(tc.proto, tc.reply, true)
		got, valid := signedFields(tc.proto, tc.history, false)
		if !observed || !valid || len(want) != 1 || !slices.Equal(got, want) {
			t.Fatalf("%s continuation differs from original turn", tc.proto)
		}
	}
}

func TestTurnLayoutMessagesContinuation(t *testing.T) {
	const content = `[{"type":"thinking","thinking":"one","signature":"A"},
		{"type":"text","text":"middle"},{"type":"redacted_thinking","data":"B"}]`
	const reply = `{"type":"message","role":"assistant","content":` + content + `,"stop_reason":"end_turn"}`
	const history = `{"messages":[{"role":"user","content":"start"},
		{"role":"assistant","content":` + content + `},{"role":"user","content":"next"}]}`
	want, observed := signedFields(protocols.ProtocolClaude, []byte(reply), true)
	got, valid := signedFields(protocols.ProtocolClaude, []byte(history), false)
	if !observed || !valid || len(want) != 2 || !slices.Equal(got, want) || got[1].layout.position != 2 {
		t.Fatal("expected one complete Messages turn, without response metadata")
	}
}

// Gemini system instructions are not assistant history, irrespective of role.
func TestTurnLayoutGeminiInstructionScope(t *testing.T) {
	const model = `{"role":"model","parts":[{"text":"example","thoughtSignature":"opaque-fixture"}]}`
	const snake = `{"role":"model","parts":[{"text":"example","thought_signature":"opaque-fixture"}]}`
	const instruction = `{"parts":[{"text":"use short sentences"}]}`
	for _, field := range []string{"systemInstruction", "system_instruction"} {
		t.Run(field, func(t *testing.T) {
			prefix := `{"` + field + `":`
			for _, tc := range []struct {
				name, body string
				valid      bool
				count      int
			}{
				{"ordinary", prefix + instruction + `,"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`, true, 0},
				{"history", prefix + instruction + `,"contents":[` + model + `]}`, true, 1},
				{"snake signature in instruction", prefix + snake + `,"contents":[]}`, false, 0},
				{"instruction", prefix + model + `,"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`, false, 0},
				{"mixed", prefix + model + `,"contents":[` + model + `]}`, false, 0},
			} {
				t.Run(tc.name, func(t *testing.T) {
					parts, ok := signedFields(protocols.ProtocolGemini, []byte(tc.body), false)
					if ok != tc.valid || (ok && len(parts) != tc.count) {
						t.Fatalf("instruction scope: valid=%t parts=%d, want valid=%t parts=%d", ok, len(parts), tc.valid, tc.count)
					}
				})
			}
		})
	}
}
