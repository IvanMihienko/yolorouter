package gateway

import (
	"github.com/yolorouter/yolorouter/internal/protocols"
	"strings"
	"testing"
)

const mixedParts = `{"type":"text","text":"FIRST"},{"type":"video_url","video_url":{"url":"data:video/mp4;base64,VklE"}},{"type":"file","file":{"filename":"note.pdf","file_data":"data:application/pdf;base64,UERG"}},{"type":"input_audio","input_audio":{"data":"V0FW","format":"wav"}},{"type":"text","text":"LAST"}`

func chatInput(parts string) string {
	return `{"model":"lab","messages":[{"role":"user","content":[` + parts + `]}]}`
}
func admitInput(t *testing.T, proto protocols.ProtocolID, body string) Payload {
	t.Helper()
	p, rej := NewTextModality().Admit(t.Context(), Ingress{Protocol: proto, Path: "/v1beta/models/lab:generateContent", ContentType: "application/json", Body: []byte(body)})
	if rej != nil {
		t.Fatal(rej.Message)
	}
	return p
}
func TestNativeInputTranslation(t *testing.T) {
	for _, tc := range []struct {
		from, to protocols.ProtocolID
		body     string
		ordered  []string
	}{
		{protocols.ProtocolOpenAI, protocols.ProtocolGemini, chatInput(mixedParts), []string{"FIRST", "VklE", "video/mp4", "UERG", "application/pdf", "V0FW", "audio/wav", "LAST"}},
		{protocols.ProtocolOpenAI, protocols.ProtocolResponses, chatInput(mixedParts), []string{"FIRST", "VklE", "input_file", "input_audio", "LAST"}},
		{protocols.ProtocolResponses, protocols.ProtocolOpenAI, `{"model":"lab","input":[{"role":"user","content":[{"type":"input_text","text":"FIRST"},{"type":"input_file","filename":"a.pdf","file_data":"data:application/pdf;base64,UERG"},{"type":"input_video","video_url":"data:video/mp4;base64,VklE"}]}]}`, []string{"FIRST", "UERG", "VklE"}},
		{protocols.ProtocolClaude, protocols.ProtocolGemini, `{"model":"lab","max_tokens":50,"messages":[{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"UERG"}}]}]}`, []string{"UERG", "application/pdf"}},
		{protocols.ProtocolGemini, protocols.ProtocolOpenAI, `{"contents":[{"role":"user","parts":[{"inline_data":{"mime_type":"video/mp4","data":"VklE"}},{"inlineData":{"mimeType":"audio/wav","data":"V0FW"}},{"inlineData":{"mimeType":"application/pdf","data":"UERG"}}]}]}`, []string{"video_url", "VklE", "input_audio", "V0FW", "UERG"}},
	} {
		t.Run(string(tc.from)+"-"+string(tc.to), func(t *testing.T) {
			p := admitInput(t, tc.from, tc.body)
			c := Candidate{EgressProtocol: tc.to, ProviderModelName: "test"}
			if v := p.Supports(c); !v.OK {
				t.Fatal(v.Reason)
			}
			call, e := p.PrepareUpstream(c)
			if e != nil {
				t.Fatal(e)
			}
			s := string(call.Body)
			for _, v := range tc.ordered {
				_, rest, ok := strings.Cut(s, v)
				if !ok {
					t.Fatalf("missing or reordered %s in %s", v, call.Body)
				}
				s = rest
			}
		})
	}
}
func TestNativeInputNoPartial(t *testing.T) {
	p := admitInput(t, protocols.ProtocolOpenAI, chatInput(mixedParts))
	c := Candidate{EgressProtocol: protocols.ProtocolClaude}
	if v := p.Supports(c); v.OK || !v.LocalRefusal {
		t.Fatalf("would send partial message: %+v", v)
	}
	if p.LogPolicy().Storage(BodyClientRequest) != BodyDropped {
		t.Error("raw attachment retained")
	}
}
