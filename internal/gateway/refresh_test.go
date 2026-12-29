package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

const videoStart = `{"model":"lab","tools":[{"type":"video_read","execution":"client"}],"input":[{"role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"},{"type":"input_text","text":"inspect"}]}]}`
const videoResult = `{"model":"lab","input":[{"type":"video_read_call_output","call_id":"call_a","execution":"client","status":"completed","output":{"frames":[{"timestamp_seconds":1.5,"image_url":"data:image/jpeg;base64,QUJD"}],"audio":{"start_seconds":1,"audio_url":"data:audio/wav;base64,V0FW"}}}]}`

func TestRefreshResponsesAudio(t *testing.T) {
	p := admitInput(t, protocols.ProtocolOpenAI, chatInput(`{"type":"input_audio","input_audio":{"format":"mp3","data":"QUJD"}}`))
	call, err := p.PrepareUpstream(Candidate{EgressProtocol: protocols.ProtocolResponses, ProviderModelName: "lab"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(call.Body), `"audio_url":"data:audio/mpeg;base64,QUJD"`) {
		t.Errorf("wrong Responses shape: %s", call.Body)
	}
	legacy, err := p.PrepareUpstream(Candidate{EgressProtocol: protocols.ProtocolResponses, ProviderModelName: "lab", LegacyResponsesAudio: true})
	if err != nil || !strings.Contains(string(legacy.Body), `"format":"mp3"`) {
		t.Fatal("legacy profile lost", err)
	}
	for _, part := range []string{`"audio_url":"data:audio/mpeg;base64,QUJD"`, `"input_audio":{"data":"QUJD","format":"mp3"}`} {
		body := `{"model":"lab","input":[{"role":"user","content":[{"type":"input_audio",` + part + `}]}]}`
		q := admitInput(t, protocols.ProtocolResponses, body)
		for _, proto := range []protocols.ProtocolID{protocols.ProtocolOpenAI, protocols.ProtocolResponses} {
			native := proto == protocols.ProtocolResponses
			out, e := q.PrepareUpstream(Candidate{EgressProtocol: proto, ProviderModelName: "actual", Passthrough: native})
			if e != nil {
				t.Fatal(e)
			}
			if native && !strings.Contains(string(out.Body), strings.Split(part, ":")[0]) || !native && !strings.Contains(string(out.Body), `"format":"mp3"`) {
				t.Errorf("wrong egress: %s", out.Body)
			}
		}
	}
}
func TestRefreshVideo(t *testing.T) {
	for _, body := range []string{videoStart, videoResult} {
		p := admitInput(t, protocols.ProtocolResponses, body)
		if p.LogPolicy().Storage(BodyClientRequest) != BodyDropped || p.Supports(Candidate{EgressProtocol: protocols.ProtocolOpenAI}).OK {
			t.Error("client video is sensitive and native only")
		}
		out, e := p.PrepareUpstream(Candidate{EgressProtocol: protocols.ProtocolResponses, ProviderModelName: "actual", Passthrough: true})
		if e != nil {
			t.Fatal(e)
		}
		if !strings.Contains(string(out.Body), `"execution":"client"`) {
			t.Error("missing client execution")
		}
	}
}
func TestRefreshVideoIntegrity(t *testing.T) {
	for _, limit := range []int64{3, 5} {
		if _, err := scanInput(protocols.ProtocolResponses, []byte(videoResult), limit); err != errInputLimit {
			t.Errorf("aggregate cap %d: %v", limit, err)
		}
	}
	m, e := scanInput(protocols.ProtocolResponses, []byte(videoResult), 6)
	if e != nil || len(m) == 0 {
		t.Fatalf("video output not tracked: %v", e)
	}
	for _, k := range []string{"1.5", "call_a", "QUJD"} {
		if m.matches(protocols.ProtocolResponses, []byte(strings.Replace(videoResult, k, "1111", 1))) {
			t.Errorf("changed %s accepted", k)
		}
	}
	for _, s := range []string{strings.Replace(videoStart, `"video_id"`, `"file_id"`, 1), strings.Replace(videoResult, "QUJD", "!", 1), strings.Replace(videoResult, "call_a", "", 1), strings.Replace(videoResult, "QUJD", "QUJDRA==", 1)} {
		if _, err := scanInput(protocols.ProtocolResponses, []byte(s), 3); err == nil {
			t.Error("invalid video allowed")
		}
	}
}
func TestRefreshLimits(t *testing.T) {
	p := admitInput(t, protocols.ProtocolOpenAI, chatInput(mixedParts))
	for _, tc := range []struct {
		count int
		total int64
		ok    bool
	}{{2, 9, false}, {3, 8, false}, {3, 9, true}, {4, 10, true}, {0, 0, true}} {
		v := p.Supports(Candidate{Passthrough: true, EgressProtocol: protocols.ProtocolOpenAI, MaxInputParts: tc.count, MaxTotalInputBytes: tc.total})
		if v.OK != tc.ok {
			t.Errorf("limits %+v: %+v", tc, v)
		}
	}
}
func TestRefreshMetadata(t *testing.T) {
	m, err := scanInput(protocols.ProtocolOpenAI, []byte(chatInput(mixedParts)), 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []string{strings.Replace(chatInput(mixedParts), "note.pdf", "new.pdf", 1), strings.Replace(chatInput(mixedParts), "user", "assistant", 1)} {
		if m.matches(protocols.ProtocolOpenAI, []byte(changed)) {
			t.Error("metadata mutation allowed")
		}
	}
}
func TestRefreshRunningTool(t *testing.T) {
	body := `{"model":"lab","max_tokens":128,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"tool_1","name":"build","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_1","status":"running","content":"waiting"}]}]}`
	p := admitInput(t, protocols.ProtocolClaude, body)
	if p.Supports(Candidate{EgressProtocol: protocols.ProtocolOpenAI}).OK {
		t.Error("running tool looks final on translation")
	}
	out, e := p.PrepareUpstream(Candidate{EgressProtocol: protocols.ProtocolClaude, ProviderModelName: "actual", Passthrough: true})
	if e != nil || !strings.Contains(string(out.Body), `"running"`) {
		t.Fatal("native async result lost", e)
	}
}
func TestRefreshEnvelopePrecision(t *testing.T) {
	for _, body := range []string{`{"v":9007199254740993}`, `{"name":"a\"b","v":9007199254740993}`, `{"name":"b\\","v":9007199254740993}`} {
		var obj map[string]any
		if !decodeEnvelope([]byte(body), &obj) || obj["v"] != json.Number("9007199254740993") {
			t.Error("lost exact metadata")
		}
	}
	for _, body := range []string{`{} {}`, `{"v":1} {}`, `{"v":"`, `null`} {
		var obj map[string]any
		if decodeEnvelope([]byte(body), &obj) {
			t.Error("accepted invalid envelope")
		}
	}
	if needsExactNumbers([]byte(`{"input_audio":{"data":"M0123456","format":"mp3"}}`)) {
		t.Error("digits inside strings should not require a second buffer")
	}
}
