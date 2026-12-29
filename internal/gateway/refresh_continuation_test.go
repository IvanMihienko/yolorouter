package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yolorouter/yolorouter/internal/testutil"
)

// newMediaReceiver counts all requests before parsing and returns the raw
// POST captured at a single forced egress, not the gateway's outbound IR.
func continuationRefusal(t *testing.T, from, to string, bodies ...string) {
	t.Helper()
	send := newMediaReceiver(t, to)
	rec, got, n := send(from, false, mediaRequest(t, from, false, nil))
	require.Equal(t, 200, rec.Code)
	require.Equal(t, int32(1), n)
	require.NotNil(t, got)
	require.Equal(t, mediaPath(to, "actual", false), got.path)
	var control struct {
		Model    string
		Messages json.RawMessage
	}
	require.NoError(t, json.Unmarshal(got.body, &control))
	require.Equal(t, "actual", control.Model)
	require.Contains(t, string(control.Messages), "marker-0")
	checkMediaReply(t, from, false, rec)
	for i, body := range bodies {
		rec, got, n := send(from, false, []byte(body))
		require.Zero(t, n, "case %d reached %s", i, to)
		require.Nil(t, got)
		require.Equal(t, 400, rec.Code)
		var failure struct{ Error struct{ Message string } }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &failure))
		require.Contains(t, failure.Error.Message, "no enabled route for this model supports the request")
	}
}

func TestRefreshRequestControls(t *testing.T) {
	t.Run("chat_store_false", func(t *testing.T) {
		const request = `{"model":"lab","messages":[{"role":"user","content":"hello"}],"store":false}`
		send := newMediaReceiver(t, "responses")
		rec, got, n := send("chat", false, []byte(request))
		require.Equal(t, 200, rec.Code)
		require.Equal(t, int32(1), n)
		require.NotNil(t, got)
		require.Equal(t, "/v1/responses", got.path)
		var upstream struct {
			Model        string
			Store, Input json.RawMessage
		}
		require.NoError(t, json.Unmarshal(got.body, &upstream))
		require.Equal(t, "actual", upstream.Model)
		require.JSONEq(t, `[{"role":"user","content":[{"type":"input_text","text":"hello"}]}]`, string(upstream.Input))
		require.Equal(t, "false", string(upstream.Store))
		checkMediaReply(t, "chat", false, rec)
	})
	t.Run("responses_function_strict", func(t *testing.T) {
		const schema = `{"type":"object","properties":{"color":{"type":"string","enum":["red",""]}}}`
		const prefix = `{"model":"lab","input":"choose","tools":[{"type":"function","name":"pick","parameters":` + schema
		send := newMediaReceiver(t, "chat")
		rec, got, n := send("responses", false, []byte(prefix+`,"strict":false}]}`))
		require.Equal(t, 200, rec.Code)
		require.Equal(t, int32(1), n)
		require.NotNil(t, got)
		require.Equal(t, "/v1/chat/completions", got.path)
		var upstream struct {
			Model string
			Tools json.RawMessage
		}
		require.NoError(t, json.Unmarshal(got.body, &upstream))
		require.Equal(t, "actual", upstream.Model)
		require.JSONEq(t, `[{"type":"function","function":{"name":"pick","strict":false,"parameters":`+schema+`}}]`, string(upstream.Tools))
		checkMediaReply(t, "responses", false, rec)
		omitted := prefix + `}]}`
		native := nativeContinuation(t, "responses", r01Answer["responses"])
		last, _ := native(omitted)
		r01CheckAnswer(t, "responses", last)
		rec, got, n = send("responses", false, []byte(omitted))
		require.Zero(t, n)
		require.Nil(t, got)
		require.Equal(t, 400, rec.Code)
		require.Contains(t, rec.Body.String(), "no_route_supports_request")
	})
	t.Run("gemini_allowlist", func(t *testing.T) {
		const request = `{"contents":[{"role":"user","parts":[{"text":"choose"}]}],
			"tools":[{"functionDeclarations":[{"name":"a"},{"name":"b"},{"name":"excluded"}]}],
			"toolConfig":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["a","b"]}}}`
		native := nativeContinuation(t, "gemini", r01Answer["gemini"])
		last, _ := native(request)
		r01CheckAnswer(t, "gemini", last)
		continuationRefusal(t, "gemini", "chat", request)
	})
}

// The only provider speaks the ingress dialect. Keep all fatal assertions
// on the test goroutine and bound the receiver queue even on unexpected retries.
func nativeContinuation(t *testing.T, wire string, replies ...string) func(string) ([]byte, []byte) {
	t.Helper()
	db := testutil.NewSQLiteDB(t)
	svc := newSvc(t, db)
	var hits atomic.Int32
	received := make(chan []byte, len(replies))
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(hits.Add(1)) - 1
		body, err := io.ReadAll(r.Body)
		if err != nil || i >= len(replies) || r.Method != http.MethodPost || r.URL.RequestURI() != mediaPath(wire, "actual", false) {
			t.Errorf("unexpected turn %d: %s %s, read error %v", i, r.Method, r.URL.Path, err)
			w.WriteHeader(400)
			return
		}
		received <- body
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, replies[i]); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(up.Close)
	seed := createResponsesProvider
	switch wire {
	case "messages":
		seed = createAnthropicProvider
	case "gemini":
		seed = createGeminiProvider
	}
	p := seed(t, db, "local", up.URL)
	createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
	model := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
	grant := createAPIKey(t, db, APIKeyStatusActive, []uint{model.ID})
	return func(request string) ([]byte, []byte) {
		t.Helper()
		ctx, rec := newCtxPath(mediaPath(wire, "lab", false), []byte(request))
		if wire == "messages" {
			ctx.Request.Header.Set("anthropic-version", "2023-06-01")
		}
		before := hits.Load()
		svc.Handle(ctx, grant)
		require.Equal(t, 200, rec.Code, "%s", rec.Body.String())
		require.Equal(t, int32(1), hits.Load()-before)
		require.Len(t, received, 1)
		body := <-received
		// Check the complete ordered request, including declarations and
		// opaque parts. Only the public alias changes on this native route.
		require.JSONEq(t, strings.Replace(request, `"model":"lab"`, `"model":"actual"`, 1), string(body))
		return rec.Body.Bytes(), body
	}
}

func TestRefreshR05ClientVideo(t *testing.T) {
	const call = `{"type":"video_read_call","id":"item_read","call_id":"call_read","execution":"client","video_id":"clip","start_seconds":1,"end_seconds":3,"status":"completed"}`
	const reply = `{"id":"resp_read","object":"response","model":"actual","status":"completed","output":[` + call + `],"usage":{"input_tokens":8,"output_tokens":2,"total_tokens":10}}`
	send := nativeContinuation(t, "responses", reply, r01Answer["responses"])
	first, _ := send(videoStart)
	var response struct {
		Status string
		Output []json.RawMessage
	}
	require.NoError(t, json.Unmarshal(first, &response))
	require.Equal(t, "completed", response.Status)
	require.Len(t, response.Output, 1)
	require.JSONEq(t, call, string(response.Output[0]))
	var turn struct {
		CallID string `json:"call_id"`
	}
	require.NoError(t, json.Unmarshal(response.Output[0], &turn))
	require.Equal(t, "call_read", turn.CallID)

	// Use distinct real synthetic samples. Compare the decoded receiver bytes
	// directly with the files, independent of the router's manifest parser.
	jpeg, err := os.ReadFile("../../lab/fixtures/red.jpg")
	require.NoError(t, err)
	png, err := os.ReadFile("../../lab/fixtures/red.png")
	require.NoError(t, err)
	wav, err := os.ReadFile("../service/providerclient/media/check.wav")
	require.NoError(t, err)
	encode := base64.StdEncoding.EncodeToString
	result := fmt.Sprintf(`{"type":"video_read_call_output","call_id":%q,"execution":"client","status":"completed","output":{
		"frames":[{"timestamp_seconds":1.25,"image_url":"data:image/jpeg;base64,%s"},{"timestamp_seconds":2.5,"image_url":"data:image/png;base64,%s"}],
		"audio":{"start_seconds":1,"audio_url":"data:audio/wav;base64,%s"}}}`, turn.CallID, encode(jpeg), encode(png), encode(wav))
	next := strings.TrimSuffix(videoStart, `]}`) + `,` + string(response.Output[0]) + `,` + result + `]}`
	last, body := send(next)
	r01CheckAnswer(t, "responses", last)
	var got struct {
		Input []struct {
			CallID string `json:"call_id"`
			Output struct {
				Frames []struct {
					Time float64 `json:"timestamp_seconds"`
					URI  string  `json:"image_url"`
				}
				Audio struct {
					Start float64 `json:"start_seconds"`
					URI   string  `json:"audio_url"`
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal(body, &got))
	require.Len(t, got.Input, 3)
	require.Equal(t, turn.CallID, got.Input[1].CallID)
	require.Equal(t, turn.CallID, got.Input[2].CallID)
	out := got.Input[2].Output
	require.Len(t, out.Frames, 2)
	check := func(uri, mime string, want []byte) {
		t.Helper()
		raw, ok := strings.CutPrefix(uri, "data:"+mime+";base64,")
		require.True(t, ok)
		b, err := base64.StdEncoding.Strict().DecodeString(raw)
		require.NoError(t, err)
		require.NotEmpty(t, b)
		require.Equal(t, sha256.Sum256(want), sha256.Sum256(b))
	}
	require.Equal(t, 1.25, out.Frames[0].Time)
	check(out.Frames[0].URI, "image/jpeg", jpeg)
	require.Equal(t, 2.5, out.Frames[1].Time)
	check(out.Frames[1].URI, "image/png", png)
	require.Equal(t, 1.0, out.Audio.Start)
	check(out.Audio.URI, "audio/wav", wav)
	continuationRefusal(t, "responses", "chat", next)
}

func TestRefreshR05SignedHistory(t *testing.T) {
	const start = `{"tools":[{"functionDeclarations":[{"name":"lookup"}]}],"contents":[{"role":"user","parts":[{"text":"lookup twice"}]}`
	const signed = `{"role":"model","parts":[{"text":"checking"},{"thoughtSignature":"c2ln","functionCall":{"id":"a","name":"lookup","args":{}}},{"functionCall":{"id":"b","name":"lookup","args":{}}}]}`
	const reply = `{"modelVersion":"actual","candidates":[{"index":0,"content":` + signed + `,"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3,"totalTokenCount":10}}`
	send := nativeContinuation(t, "gemini", reply, r01Answer["gemini"])
	first, _ := send(start + `]}`)
	var response struct {
		Candidates []struct {
			Content      json.RawMessage
			FinishReason string
		}
	}
	require.NoError(t, json.Unmarshal(first, &response))
	require.Len(t, response.Candidates, 1)
	choice := response.Candidates[0]
	require.Equal(t, "STOP", choice.FinishReason)
	require.JSONEq(t, signed, string(choice.Content))
	next := start + `,` + string(choice.Content) + `,{"role":"user","parts":[
		{"functionResponse":{"id":"a","name":"lookup","response":{"value":1}}},
		{"functionResponse":{"id":"b","name":"lookup","response":{"value":2}}}]}]}`
	last, _ := send(next)
	r01CheckAnswer(t, "gemini", last)
	// Chat has a compatible signature extension; Messages does not.
	continuationRefusal(t, "gemini", "messages", next)
}

func TestRefreshR05AsyncTool(t *testing.T) {
	const start = `{"model":"lab","max_tokens":256,"tools":[{"name":"build","input_schema":{"type":"object","properties":{}}},{"type":"wait_20261101","name":"wait"}],"messages":[{"role":"user","content":"build"}`
	const blocks = `[{"type":"thinking","thinking":"","signature":"opaque-fixture"},{"type":"tool_use","id":"tool_build","name":"build","input":{}}]`
	const call = `{"id":"msg_build","type":"message","model":"actual","role":"assistant","content":` + blocks + `,"stop_reason":"tool_use","usage":{"input_tokens":7,"output_tokens":3}}`
	const interim = `{"id":"msg_progress","type":"message","model":"actual","role":"assistant","content":[{"type":"text","text":"Still working"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`
	send := nativeContinuation(t, "messages", call, interim, r01Answer["messages"])
	assistant := func(reply []byte, stop, want string) string {
		t.Helper()
		var msg struct {
			Role    string
			Stop    string `json:"stop_reason"`
			Content json.RawMessage
		}
		require.NoError(t, json.Unmarshal(reply, &msg))
		require.Equal(t, "assistant", msg.Role)
		require.Equal(t, stop, msg.Stop)
		require.JSONEq(t, want, string(msg.Content))
		return `,{"role":"assistant","content":` + string(msg.Content) + `}`
	}
	first, _ := send(start + `]}`)
	history := start + assistant(first, "tool_use", blocks) + `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_build","status":"running","content":"compiled 2 of 5"}]}`
	progress, _ := send(history + `]}`)
	next := history + assistant(progress, "end_turn", `[{"type":"text","text":"Still working"}]`) + `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_build","status":"completed","content":"artifact ready"}]}]}`
	last, _ := send(next)
	r01CheckAnswer(t, "messages", last)
	continuationRefusal(t, "messages", "chat", history+`]}`, next)
}
