package gateway

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yolorouter/yolorouter/internal/config"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/testutil"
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
func TestNativeInputLocalGuards(t *testing.T) {
	for _, part := range []string{`{"type":"file","file":{"file_id":"unbound"}}`, `{"type":"input_audio","input_audio":{"format":"wav","data":"!bad"}}`, `{"type":"video_url","video_url":{"url":"file:///not-remote"}}`, `{"type":"file_data","file_data":"unrecognized"}`, `{"type":"future_media"}`} {
		b := []byte(chatInput(part))
		_, rej := NewTextModality().Admit(t.Context(), Ingress{Protocol: protocols.ProtocolOpenAI, Body: b})
		if rej == nil || rej.Status != 400 {
			t.Fatalf("expected local refusal for %s", part)
		}
	}
	b := []byte(chatInput(mixedParts))
	_, rej := NewTextModality().Admit(t.Context(), Ingress{Protocol: protocols.ProtocolOpenAI, Body: b, MaxAttachmentBytes: 2})
	if rej == nil || rej.Status != 413 {
		t.Fatal("missing 413")
	}
	p := admitInput(t, protocols.ProtocolOpenAI, string(b))
	for _, c := range []Candidate{{InputModalities: "video,audio"}, {MaxInputBytes: 2}, {InputMIME: "video/mp4"}} {
		c.Passthrough = true
		c.EgressProtocol = protocols.ProtocolOpenAI
		if v := p.Supports(c); v.OK || !v.LocalRefusal {
			t.Fatalf("policy ignored: %+v", v)
		}
	}
	for _, tc := range []struct {
		proto protocols.ProtocolID
		body  string
	}{
		{protocols.ProtocolGemini, `{"contents":[{"parts":[{"fileData":{"mimeType":"video/mp4","fileUri":"https://generativelanguage.googleapis.com/v1beta/files/unbound"}}]}]}`},
		{protocols.ProtocolResponses, `{"model":"lab","input":[{"type":"message","role":"user","content":[{"type":"input_file","file_id":"unbound"}]}]}`},
	} {
		if _, err := scanInput(tc.proto, []byte(tc.body), 0); err == nil {
			t.Error("accepted provider-bound reference")
		}
	}
}

func TestNativeInputRetryAndRefusal(t *testing.T) {
	for _, mode := range []string{"retry", "skip", "reject"} {
		t.Run(mode, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			var hits atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				for _, v := range []string{"VklE", "V0FW", "UERG"} {
					if !bytes.Contains(body, []byte(v)) {
						t.Errorf("missing %s", v)
					}
				}
				if bytes.Contains(body, []byte("first-model")) {
					w.WriteHeader(502)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"model":"second-model","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
			}))
			defer upstream.Close()
			svc := newSvc(t, db)
			policies := map[uint]config.InputPolicy{}
			svc.gateway.CandidateInputs = &policies
			first := createProvider(t, db, "first", upstream.URL)
			second := createProvider(t, db, "second", upstream.URL)
			for _, provider := range []*Provider{first, second} {
				createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", "lab", 1, true)
			}
			m := createModelAndCandidate(t, db, first, "lab", "first-model", true, true, 1)
			var c ModelCandidate
			if err := db.Where("model_id = ?", m.ID).First(&c).Error; err != nil {
				t.Fatal(err)
			}
			if mode != "retry" {
				policies[c.ID] = config.InputPolicy{Modalities: []string{"text"}}
			}
			c.ID = 0
			c.ProviderID = second.ID
			c.ProviderModelName = "second-model"
			c.SortOrder = 2
			if err := db.Create(&c).Error; err != nil {
				t.Fatal(err)
			}
			if mode == "reject" {
				policies[c.ID] = config.InputPolicy{MaxBytes: 2}
			}
			client := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
			ctx, rec := newCtx([]byte(chatInput(mixedParts)))
			svc.Handle(ctx, client)
			want, n := 200, int32(2)
			if mode == "skip" {
				n = 1
			}
			if mode == "reject" {
				want, n = 400, 0
			}
			if rec.Code != want || hits.Load() != n {
				t.Fatalf("status=%d attempts=%d expected %d/%d", rec.Code, hits.Load(), want, n)
			}
			var count int64
			if err := db.Table("request_log_bodies").Where("request_body LIKE ? OR upstream_request_body LIKE ?", "%VklE%", "%VklE%").Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("media capture: count=%d err=%v", count, err)
			}
		})
	}
}
func TestNativeInputDiscovery(t *testing.T) {
	m := Model{InputModalities: `["text","audio","video","file"]`}
	want := []string{"text", "audio", "video", "file"}
	if !equalStringSlice(openAIModelObject(m)["input_modalities"], want) || !equalStringSlice(anthropicModelObject(m)["input_modalities"], want) {
		t.Fatal("missing input declarations")
	}
	if _, exists := openAIModelObject(Model{})["input_modalities"]; exists {
		t.Fatal("advertised unknown input")
	}
}
func TestNativeInputReviewGuards(t *testing.T) {
	for _, tc := range []struct {
		name  string
		proto protocols.ProtocolID
		body  string
	}{
		{"conflicting file sources", protocols.ProtocolResponses, `{"input":[{"role":"user","content":[{"type":"input_file","file_url":"https://example.invalid/test.pdf","file_data":"data:application/pdf;base64,UERG"}]}]}`},
		{"misplaced message attachment", protocols.ProtocolOpenAI, `{"messages":[{"role":"user","content":"hello","attachments":[{"file_id":"unbound"}]}]}`},
		{"untyped media", protocols.ProtocolOpenAI, chatInput(`{"type":"text","text":"hi"},{"input_video":{"data":"VklE"}}`)},
		{"ambiguous audio", protocols.ProtocolResponses, `{"input":[{"role":"user","content":[{"type":"input_audio","input_audio":{"format":"wav","data":"V0FW"},"audio_url":"https://example.invalid/clip.wav"}]}]}`},
		{"ambiguous gemini part", protocols.ProtocolGemini, `{"contents":[{"parts":[{"inlineData":{"mimeType":"video/mp4","data":"VklE"},"fileData":{"mimeType":"video/mp4","fileUri":"https://example.invalid/clip.mp4"}}]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := scanInput(tc.proto, []byte(tc.body), 0); err == nil {
				t.Error("ambiguous or misplaced media was accepted")
			}
		})
	}
}
