package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yolorouter/yolorouter/internal/config"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

// R02 exercises Handle, not the individual codecs. Each receiver speaks just
// one protocol and counts every request, even one stripped down to plain text.
func TestRefreshMedia(t *testing.T) {
	load := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || len(b) == 0 {
			t.Fatalf("fixture %s: empty or unreadable: %v", path, err)
		}
		return b
	}
	common := []mediaSample{
		{"image/png", "", load("../../lab/fixtures/red.png")},
		{"application/pdf", "report.pdf", load("../service/providerclient/media/check.pdf")},
		{"text/plain", "notes.txt", load("../../lab/fixtures/note.txt")},
		{"image/jpeg", "", load("../../lab/fixtures/red.jpg")},
	}
	mixed := append(common,
		mediaSample{"audio/mpeg", "", load("../../lab/fixtures/voice.mp3")},
		mediaSample{"video/mp4", "", load("../service/providerclient/media/check.mp4")},
		mediaSample{"audio/wav", "", load("../service/providerclient/media/check.wav")},
		mediaSample{"video/webm", "", load("../../lab/fixtures/clip.webm")},
	)
	for _, to := range []string{"chat", "responses", "gemini", "messages", "responses-legacy"} {
		t.Run("to-"+to, func(t *testing.T) {
			send := newMediaReceiver(t, to)
			for _, from := range []string{"chat", "responses", "gemini", "messages", "responses-legacy"} {
				for _, mode := range []string{"json", "sse"} {
					t.Run("from-"+from+"/"+mode, func(t *testing.T) {
						checkMediaRoute(t, send, from, to, mode == "sse", common, mixed)
					})
				}
			}
		})
	}
}

type mediaSender func(source string, stream bool, body []byte) (*httptest.ResponseRecorder, *mediaReceipt, int32)

func newMediaReceiver(t *testing.T, to string) mediaSender {
	t.Helper()
	target := strings.TrimSuffix(to, "-legacy")
	db := testutil.NewSQLiteDB(t)
	svc := newSvc(t, db)
	var hits atomic.Int32
	var seen atomic.Pointer[mediaReceipt]
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost {
			t.Error("expected readable POST")
		}
		stream := strings.Contains(r.URL.Path, ":streamGenerateContent")
		var envelope struct{ Stream bool }
		if json.Unmarshal(body, &envelope) != nil {
			t.Error("invalid upstream JSON")
		}
		seen.Store(&mediaReceipt{r.URL.RequestURI(), body})
		mediaReply(t, w, target, stream || envelope.Stream)
	}))
	t.Cleanup(up.Close)
	provider := createProvider
	switch target {
	case "gemini":
		provider = createGeminiProvider
	case "messages":
		provider = createAnthropicProvider
	case "responses":
		provider = createResponsesProvider
	}
	p := provider(t, db, "receiver", up.URL)
	createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
	m := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
	if to == "responses-legacy" {
		// Distinguish candidate lookup from accidental model/provider lookup.
		const mappingID = 42
		if err := db.Model(&ModelCandidate{}).Where("model_id = ?", m.ID).Update("id", mappingID).Error; err != nil {
			t.Fatal(err)
		}
		svc.gateway.CandidateInputs = &map[uint]config.InputPolicy{
			mappingID: {LegacyResponsesAudio: true},
		}
	}
	grant := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})

	return func(source string, stream bool, body []byte) (*httptest.ResponseRecorder, *mediaReceipt, int32) {
		ctx, rec := newCtxPath(mediaPath(source, "lab", stream), body)
		if source == "messages" {
			ctx.Request.Header.Set("anthropic-version", "2023-06-01")
		}
		before := hits.Load()
		seen.Store(nil)
		svc.Handle(ctx, grant)
		return rec, seen.Load(), hits.Load() - before
	}
}

func checkMediaRoute(t *testing.T, send mediaSender, from, to string, stream bool, common, mixed []mediaSample) {
	t.Helper()
	source, target := strings.TrimSuffix(from, "-legacy"), strings.TrimSuffix(to, "-legacy")
	samples := mixed
	if source == "messages" || target == "messages" {
		samples = common
	}
	body := mediaRequest(t, from, stream, samples)
	rec, receipt, n := send(source, stream, body)
	if rec.Code != 200 || n != 1 || receipt == nil {
		t.Fatalf("positive: status=%d sends=%d, want 200/1", rec.Code, n)
	}
	// Native Responses retains the caller's audio shape regardless of mapping.
	dialect := to
	if source == "responses" && target == source {
		dialect = from
	}
	receipt.check(t, source, dialect, stream, samples)
	checkMediaReply(t, source, stream, rec)

	// A stripped prompt would still reach this counter.
	if from == to {
		control, _, n := send(source, stream, mediaRequest(t, from, stream, nil))
		if control.Code != 200 || n != 1 {
			t.Fatalf("text control: status=%d sends=%d", control.Code, n)
		}
	}
	reject := func(label string, bad []byte) {
		t.Helper()
		res, _, n := send(source, stream, bad)
		var failure struct{ Error struct{ Message string } }
		if res.Code != 400 || n != 0 || json.Unmarshal(res.Body.Bytes(), &failure) != nil || failure.Error.Message == "" {
			t.Errorf("%s: expected local JSON error 400/0, got %d/%d", label, res.Code, n)
		}
	}
	// Break just the PDF in an otherwise portable prompt.
	pdf := base64.StdEncoding.EncodeToString(common[1].data)
	reject("invalid PDF base64", bytes.Replace(body, []byte(pdf), []byte("!"), 1))
	if target == "messages" && source != "messages" {
		for _, extra := range mixed[len(common):] {
			reject("unsupported "+extra.mime, mediaRequest(t, from, stream, []mediaSample{common[1], extra}))
		}
	}
	if source == "responses" && target != "messages" {
		reject("unbound audio", bytes.Replace(body, []byte(`"type":"input_audio"`), []byte(`"type":"input_audio","file_id":"unbound"`), 1))
	}
}

type mediaSample struct {
	mime, name string
	data       []byte
}

func mediaPath(proto, model string, stream bool) string {
	switch proto {
	case "chat":
		return "/v1/chat/completions"
	case "responses":
		return "/v1/responses"
	case "messages":
		return "/v1/messages"
	default:
		action := "generateContent"
		if stream {
			action = "streamGenerateContent?alt=sse"
		}
		return "/v1beta/models/" + model + ":" + action
	}
}

// Handwritten client shapes, including text between every two attachments.
func mediaRequest(t *testing.T, from string, stream bool, samples []mediaSample) []byte {
	t.Helper()
	type obj = map[string]any
	var parts []obj
	for i := 0; i <= len(samples); i++ {
		text := obj{"text": fmt.Sprintf("marker-%d", i)}
		switch from {
		case "responses", "responses-legacy":
			text["type"] = "input_text"
		case "messages", "chat":
			text["type"] = "text"
		}
		parts = append(parts, text)
		if i == len(samples) {
			break
		}
		s := samples[i]
		b64 := base64.StdEncoding.EncodeToString(s.data)
		uri := "data:" + s.mime + ";base64," + b64
		kind, _, _ := strings.Cut(s.mime, "/")
		var part obj
		switch {
		case from == "gemini":
			part = obj{"inlineData": obj{"mimeType": s.mime, "data": b64}}
		case from == "messages":
			typ, encoding, data := "document", "base64", b64
			if kind == "image" {
				typ = "image"
			}
			if s.mime == "text/plain" {
				encoding, data = "text", string(s.data)
			}
			part = obj{"type": typ, "source": obj{"type": encoding, "media_type": s.mime, "data": data}}
		case kind == "audio" && from == "responses":
			part = obj{"type": "input_audio", "audio_url": uri}
		case kind == "audio":
			format := "mp3"
			if s.mime == "audio/wav" {
				format = "wav"
			}
			part = obj{"type": "input_audio", "input_audio": obj{"format": format, "data": b64}}
		case s.name != "" && from == "chat":
			part = obj{"type": "file", "file": obj{"file_data": uri, "filename": s.name}}
		case s.name != "":
			part = obj{"type": "input_file", "file_data": uri, "filename": s.name}
		case from == "chat":
			part = obj{"type": kind + "_url", kind + "_url": obj{"url": uri}}
		default:
			part = obj{"type": "input_" + kind, kind + "_url": uri}
		}
		parts = append(parts, part)
	}
	body := obj{"model": "lab", "stream": stream}
	history := []obj{{"role": "user", "content": parts}}
	switch from {
	case "gemini":
		body = obj{"contents": []obj{{"role": "user", "parts": parts}}}
	case "responses", "responses-legacy":
		body["input"] = history
	default:
		body["messages"] = history
	}
	if from == "messages" {
		body["max_tokens"] = 128
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type mediaReceipt struct {
	path string
	body []byte
}

// Inspect only wire fields at the receiver. Never call InputPart, scanInput,
// or an IR decoder: the reference digest comes directly from the fixture.
func (r mediaReceipt) check(t *testing.T, source, to string, stream bool, samples []mediaSample) {
	t.Helper()
	proto := strings.TrimSuffix(to, "-legacy")
	if r.path != mediaPath(proto, "actual", stream) {
		t.Error("wrong receiver path, model or streaming action")
	}
	type turn struct {
		Role           string
		Content, Parts []map[string]any
	}
	var req struct {
		Model                     string
		Stream                    bool
		Messages, Input, Contents []turn
	}
	if err := json.Unmarshal(r.body, &req); err != nil {
		t.Fatal(err)
	}
	turns, textType := req.Messages, "text"
	switch proto {
	case "responses":
		turns, textType = req.Input, "input_text"
	case "gemini":
		turns, textType = req.Contents, ""
	}
	if proto != "gemini" && (req.Model != "actual" || req.Stream != stream) {
		t.Error("wrong receiver model or stream flag")
	}
	if len(turns) != 1 || turns[0].Role != "user" || len(req.Messages)+len(req.Input)+len(req.Contents) != 1 {
		t.Fatal("expected one user turn on the target wire")
	}
	parts := turns[0].Content
	if proto == "gemini" {
		parts = turns[0].Parts
	}
	if want := 2*len(samples) + 1; len(parts) != want {
		t.Fatalf("got %d parts, want %d", len(parts), want)
	}
	for i, part := range parts {
		typ, _ := part["type"].(string)
		if i%2 == 0 {
			if typ != textType || part["text"] != fmt.Sprintf("marker-%d", i/2) {
				t.Errorf("part %d: missing or reordered text", i)
			}
			continue
		}
		want := samples[i/2]
		var data string
		var plain bool
		switch proto {
		case "gemini":
			blob, _ := part["inlineData"].(map[string]any)
			if len(part) != 1 || blob["mimeType"] != want.mime {
				t.Errorf("part %d: expected inlineData %s", i, want.mime)
			}
			data, _ = blob["data"].(string)
		case "messages":
			block, encoding := "document", "base64"
			if strings.HasPrefix(want.mime, "image/") {
				block = "image"
			}
			if want.mime == "text/plain" {
				encoding, plain = "text", true
			}
			src, _ := part["source"].(map[string]any)
			if typ != block || src["type"] != encoding || src["media_type"] != want.mime {
				t.Errorf("part %d: expected %s %s %s", i, block, encoding, want.mime)
			}
			data, _ = src["data"].(string)
		default:
			var uri string
			switch {
			case strings.HasPrefix(want.mime, "audio/"):
				if typ != "input_audio" || len(part) != 2 {
					t.Errorf("part %d: expected one audio source", i)
				}
				if to == "responses" {
					uri, _ = part["audio_url"].(string)
				} else {
					audio, _ := part["input_audio"].(map[string]any)
					format := map[string]string{"audio/wav": "wav", "audio/mpeg": "mp3"}[want.mime]
					if audio["format"] != format {
						t.Errorf("part %d: expected nested %s", i, format)
					}
					data, _ = audio["data"].(string)
				}
			case want.name != "":
				file, kind := part, "input_file"
				if proto == "chat" {
					file, _ = part["file"].(map[string]any)
					kind = "file"
				}
				name := want.name
				if source == "messages" || source == "gemini" {
					name = "attachment.pdf"
					if want.mime == "text/plain" {
						name = "attachment.txt"
					}
				}
				if typ != kind || file["filename"] != name {
					t.Errorf("part %d: expected %s named %s", i, kind, name)
				}
				uri, _ = file["file_data"].(string)
			default:
				kind := "image"
				if strings.HasPrefix(want.mime, "video/") {
					kind = "video"
				}
				expected := "input_" + kind
				if proto == "chat" {
					expected = kind + "_url"
					ref, _ := part[expected].(map[string]any)
					uri, _ = ref["url"].(string)
				} else {
					uri, _ = part[kind+"_url"].(string)
				}
				if typ != expected {
					t.Errorf("part %d: expected %s", i, expected)
				}
			}
			if uri != "" {
				var ok bool
				data, ok = strings.CutPrefix(uri, "data:"+want.mime+";base64,")
				if !ok {
					t.Errorf("part %d: expected %s data URI", i, want.mime)
					continue
				}
			}
		}
		decoded := []byte(data)
		if !plain {
			var err error
			decoded, err = base64.StdEncoding.Strict().DecodeString(data)
			if err != nil {
				t.Errorf("part %d: invalid base64", i)
				continue
			}
		}
		if len(decoded) != len(want.data) || sha256.Sum256(decoded) != sha256.Sum256(want.data) {
			t.Errorf("part %d: %s decoded length or digest changed", i, want.mime)
		}
	}
}

func mediaReply(t *testing.T, w http.ResponseWriter, target string, stream bool) {
	const chat = `{"id":"chatcmpl_fixture","model":"actual","choices":[{"index":0,"message":{"role":"assistant","content":"accepted"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`
	const responses = `{"id":"resp_fixture","model":"actual","object":"response","status":"completed","output":[{"type":"message","id":"msg_fixture","role":"assistant","status":"completed","content":[{"type":"output_text","text":"accepted"}]}],"usage":{"input_tokens":5,"output_tokens":1,"total_tokens":6}}`
	const messages = `{"id":"msg_fixture","type":"message","role":"assistant","model":"actual","content":[{"type":"text","text":"accepted"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":1}}`
	const gemini = `{"modelVersion":"actual","candidates":[{"index":0,"content":{"role":"model","parts":[{"text":"accepted"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6}}`
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, map[string]string{"chat": chat, "responses": responses, "messages": messages, "gemini": gemini}[target])
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	emit := func(event, data string) {
		if event != "" {
			if _, err := fmt.Fprintf(w, "event: %s\n", event); err != nil {
				t.Errorf("write fixture: %v", err)
				return
			}
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			t.Errorf("write fixture: %v", err)
			return
		}
		w.(http.Flusher).Flush()
	}
	switch target {
	case "chat":
		emit("", `{"id":"chatcmpl_fixture","model":"actual","choices":[{"index":0,"delta":{"role":"assistant","content":"accepted"},"finish_reason":null}]}`)
		emit("", `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`)
		emit("", "[DONE]")
	case "gemini":
		emit("", gemini)
	case "messages":
		emit("message_start", `{"type":"message_start","message":{"id":"msg_fixture","type":"message","role":"assistant","model":"actual","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`)
		emit("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		emit("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"accepted"}}`)
		emit("content_block_stop", `{"type":"content_block_stop","index":0}`)
		emit("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`)
		emit("message_stop", `{"type":"message_stop"}`)
	case "responses":
		emit("response.created", `{"type":"response.created","response":{"id":"resp_fixture","object":"response","model":"actual","status":"in_progress","output":[]}}`)
		emit("response.output_text.delta", `{"type":"response.output_text.delta","item_id":"msg_fixture","output_index":0,"content_index":0,"delta":"accepted"}`)
		emit("response.completed", `{"type":"response.completed","response":`+responses+`}`)
	}
}

func checkMediaReply(t *testing.T, proto string, stream bool, rec *httptest.ResponseRecorder) {
	t.Helper()
	wantType := "application/json"
	records := []string{rec.Body.String()}
	if stream {
		wantType = "text/event-stream"
		body := strings.ReplaceAll(records[0], "\r\n", "\n")
		if !strings.HasSuffix(body, "\n\n") {
			t.Fatal("unterminated SSE event")
		}
		records = strings.Split(strings.TrimSuffix(body, "\n\n"), "\n\n")
	}
	if got, _, _ := mime.ParseMediaType(rec.Header().Get("Content-Type")); got != wantType {
		t.Errorf("expected %s", wantType)
	}
	type block struct{ Type, Text string }
	type response struct {
		Status string
		Output []struct {
			Role    string
			Content []block
		}
		Error any
	}
	var text string
	var stop, terminal bool
	for _, record := range records {
		if terminal {
			t.Fatal("extra record after terminal")
		}
		event, data := "", record
		if stream {
			var fields []string
			for _, line := range strings.Split(record, "\n") {
				key, value, _ := strings.Cut(line, ":")
				switch key {
				case "event":
					event = strings.TrimSpace(value)
				case "data":
					fields = append(fields, strings.TrimPrefix(value, " "))
				}
			}
			if len(fields) == 0 {
				continue
			}
			data = strings.Join(fields, "\n")
			if proto == "chat" && data == "[DONE]" {
				terminal = true
				continue
			}
		}
		var f struct {
			Type, Role string
			Error      any
			Choices    []struct {
				Message, Delta struct{ Content string }
				Finish         string `json:"finish_reason"`
			}
			Candidates []struct {
				Content      struct{ Parts []block }
				FinishReason string
			}
			Content    []block
			StopReason string `json:"stop_reason"`
			Delta      json.RawMessage
			Response   response
		}
		if json.Unmarshal([]byte(data), &f) != nil || f.Error != nil || event != "" && event != f.Type {
			t.Fatal("invalid or error reply frame")
		}
		switch proto {
		case "chat":
			for _, c := range f.Choices {
				if stream {
					text += c.Delta.Content
				} else {
					text += c.Message.Content
				}
				if c.Finish != "" {
					stop = c.Finish == "stop"
				}
			}
			if !stream {
				terminal = stop
			}
		case "gemini":
			for _, c := range f.Candidates {
				for _, p := range c.Content.Parts {
					text += p.Text
				}
				if c.FinishReason != "" {
					terminal = c.FinishReason == "STOP"
					stop = terminal
				}
			}
		case "messages":
			if !stream {
				if f.Role != "assistant" || len(f.Content) != 1 || f.Content[0].Type != "text" {
					t.Fatal("invalid assistant message")
				}
				text = f.Content[0].Text
				stop = f.StopReason == "end_turn"
				terminal = stop
			} else {
				var d struct {
					Type, Text string
					Stop       string `json:"stop_reason"`
				}
				switch f.Type {
				case "content_block_delta":
					if json.Unmarshal(f.Delta, &d) != nil || d.Type != "text_delta" {
						t.Fatal("invalid text delta")
					}
					text += d.Text
				case "message_delta":
					stop = json.Unmarshal(f.Delta, &d) == nil && d.Stop == "end_turn"
				case "message_stop":
					terminal = true
				}
			}
		case "responses":
			if stream && f.Type == "response.output_text.delta" {
				var d string
				if json.Unmarshal(f.Delta, &d) != nil {
					t.Fatal("invalid Responses delta")
				}
				text += d
			}
			if !stream || f.Type == "response.completed" {
				res := f.Response
				if !stream && json.Unmarshal([]byte(data), &res) != nil {
					t.Fatal("invalid response")
				}
				if res.Error != nil || res.Status != "completed" || len(res.Output) != 1 || res.Output[0].Role != "assistant" || len(res.Output[0].Content) != 1 || res.Output[0].Content[0] != (block{"output_text", "accepted"}) {
					t.Fatal("invalid completed response")
				}
				if !stream {
					text = res.Output[0].Content[0].Text
				}
				terminal, stop = true, true
			}
		}
	}
	if text != "accepted" || !stop || !terminal {
		t.Fatalf("reply: text match=%t stop=%t terminal=%t", text == "accepted", stop, terminal)
	}
}
