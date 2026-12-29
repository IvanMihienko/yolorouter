package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

// Match the selected arguments in lab/sdk/{earlier,current}.json, but drive
// Handle independently. In particular, do not let store:false mask a loss of
// storage_routing or a snake_case declaration mask an ignored allowlist.
const (
	r04Chat      = `{"model":"lab","messages":[{"role":"user","content":"ping"}]`
	r04Responses = `{"model":"lab","input":[{"role":"user","content":"ping"}],"max_output_tokens":64`
	r04Provider  = `,"provider":{"require_parameters":true}`
	r04Storage   = `,"storage_routing":{"routing_key":"lab-only"}`
	r04Gemini    = `{"contents":[{"role":"user","parts":[{"text":"choose"}]}],"tools":[{"functionDeclarations":[{"name":"a"},{"name":"b"},{"name":"excluded"}]}]`
)

func TestRefreshR04Revisions(t *testing.T) {
	for _, tc := range []struct {
		name, from, body string
		nativeOnly       bool
	}{
		{"chat_earlier", "chat", r04Chat + `,"max_tokens":64}`, false},
		{"chat_current", "chat", r04Chat + `,"max_completion_tokens":64}`, false},
		{"intermediary_earlier", "chat", r04Chat + `,"max_tokens":64` + r04Provider + `}`, true},
		{"intermediary_current", "chat", r04Chat + `,"max_completion_tokens":64` + r04Provider + `}`, true},
		{"responses_earlier", "responses", r04Responses + `,"store":false}`, true},
		{"responses_current", "responses", r04Responses + `,"store":false` + r04Storage + `}`, true},
		{"storage_alone", "responses", r04Responses + r04Storage + `}`, true},
		{"messages_speed", "messages", r04Chat + `,"max_tokens":64,"speed":"standard"}`, true},
		{"gemini_snake", "gemini", r04Gemini + `,"tool_config":{"function_calling_config":{"mode":"ANY","allowed_function_names":["a","b"]}}}`, true},
		{"gemini_outer", "gemini", r04Gemini + `,"tool_config":{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["a","b"]}}}`, true},
		{"gemini_middle", "gemini", r04Gemini + `,"toolConfig":{"function_calling_config":{"mode":"ANY","allowedFunctionNames":["a","b"]}}}`, true},
		{"gemini_inner", "gemini", r04Gemini + `,"toolConfig":{"functionCallingConfig":{"mode":"ANY","allowed_function_names":["a","b"]}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			send := newMediaReceiver(t, tc.from)
			rec, got, n := send(tc.from, false, []byte(tc.body))
			require.Equal(t, int32(1), n)
			require.Equal(t, 200, rec.Code)
			require.NotNil(t, got)
			require.Equal(t, mediaPath(tc.from, "actual", false), got.path)
			require.JSONEq(t, strings.Replace(tc.body, `"model":"lab"`, `"model":"actual"`, 1), string(got.body))
			checkMediaReply(t, tc.from, false, rec)
			if !tc.nativeOnly {
				converted := newMediaReceiver(t, "responses")
				rec, got, n = converted(tc.from, false, []byte(tc.body))
				require.Equal(t, int32(1), n)
				require.Equal(t, 200, rec.Code)
				require.NotNil(t, got)
				require.Equal(t, "/v1/responses", got.path)
				var raw map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(got.body, &raw))
				require.Equal(t, `"actual"`, string(raw["model"]))
				require.Equal(t, "64", string(raw["max_output_tokens"]))
				require.Equal(t, "false", string(raw["store"]))
				require.JSONEq(t, `[{"role":"user","content":[{"type":"input_text","text":"ping"}]}]`, string(raw["input"]))
				checkMediaReply(t, tc.from, false, rec)
				return
			}
			for _, to := range []string{"chat", "responses", "messages", "gemini"} {
				if to == tc.from {
					continue
				}
				t.Run("refuse_"+to, func(t *testing.T) {
					converted := newMediaReceiver(t, to)
					control := mediaRequest(t, tc.from, false, nil)
					if tc.from == "gemini" {
						// Same declarations (including excluded), no restriction.
						control = []byte(r04Gemini + `}`)
					}
					rec, got, n := converted(tc.from, false, control)
					require.Equal(t, 200, rec.Code)
					require.Equal(t, int32(1), n)
					require.NotNil(t, got)
					require.Equal(t, mediaPath(to, "actual", false), got.path)
					checkMediaReply(t, tc.from, false, rec)
					rec, got, n = converted(tc.from, false, []byte(tc.body))
					if got != nil {
						t.Fatalf("unexpected sends=%d status=%d body=%s", n, rec.Code, got.body)
					}
					require.Zero(t, n)
					require.Equal(t, 400, rec.Code)
					var failure struct {
						Error struct{ Message, Status, Type string }
					}
					require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &failure))
					require.Contains(t, failure.Error.Message, "no enabled route for this model supports the request")
					if tc.from == "gemini" {
						require.Equal(t, "INVALID_ARGUMENT", failure.Error.Status)
					} else {
						require.Equal(t, "invalid_request_error", failure.Error.Type)
					}
				})
			}
		})
	}
}

// Opaque routing instructions are envelope fields, not a recursive key ban.
func TestRefreshR04SchemaNames(t *testing.T) {
	const schema = `{"type":"object","properties":{"provider":{"type":"string"},"storage_routing":{"type":"string"},"tool_config":{"type":"boolean"}}}`
	req := r04Chat + `,"tools":[{"type":"function","function":{"name":"inspect","parameters":` + schema + `}}]}`
	send := newMediaReceiver(t, "messages")
	rec, got, n := send("chat", false, []byte(req))
	require.Equal(t, int32(1), n)
	require.Equal(t, 200, rec.Code)
	require.NotNil(t, got)
	require.Equal(t, "/v1/messages", got.path)
	var upstream struct {
		Tools []struct {
			Schema json.RawMessage `json:"input_schema"`
		}
	}
	require.NoError(t, json.Unmarshal(got.body, &upstream))
	require.Len(t, upstream.Tools, 1)
	require.JSONEq(t, schema, string(upstream.Tools[0].Schema))
	checkMediaReply(t, "chat", false, rec)
}

func TestRefreshR04Repair(t *testing.T) {
	for _, tc := range []struct{ name, wire, prefix, control, changed string }{
		{"intermediary", "chat", r04Chat, r04Provider, `,"provider":{"require_parameters":false}`},
		{"storage", "responses", r04Responses, r04Storage, `,"storage_routing":{"routing_key":"other"}`},
	} {
		for _, edit := range []struct {
			name, before, after string
			sends               int32
		}{
			{"drop", tc.control, "", 1}, {"change", tc.control, tc.changed, 1}, {"inject", "", tc.control, 1}, {"retain", tc.control, tc.control, 2},
		} {
			t.Run(tc.name+"/"+edit.name, func(t *testing.T) {
				db := testutil.NewSQLiteDB(t)
				svc := newSvc(t, db)
				seed := createProvider
				if tc.wire == "responses" {
					seed = createResponsesProvider
				}
				path := mediaPath(tc.wire, "actual", false)
				mapped := strings.Replace(tc.prefix, `"model":"lab"`, `"model":"actual"`, 1)
				var hits atomic.Int32
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					i := hits.Add(1)
					b, err := io.ReadAll(r.Body)
					assert.NoError(t, err)
					assert.Equal(t, http.MethodPost, r.Method)
					assert.Equal(t, path, r.URL.RequestURI())
					want := mapped + edit.before
					if i > 1 {
						want += `,"temperature":0.2`
					}
					assert.JSONEq(t, want+`}`, string(b))
					w.WriteHeader(http.StatusBadRequest)
				}))
				defer up.Close()
				registerRepairer(svc, []byte(mapped+edit.after+`,"temperature":0.2}`))
				p := seed(t, db, "local", up.URL)
				createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
				m := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
				ctx, rec := newCtxPath(path, []byte(tc.prefix+edit.before+`}`))
				svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
				require.Equal(t, 400, rec.Code)
				require.Equal(t, edit.sends, hits.Load())
			})
		}
	}
}

func TestRefreshR04NativeEvents(t *testing.T) {
	const future = "event: future_update\ndata: " + `{"type":"future_update","opaque":{"value":[false,"β",7]}}` + "\n\n"
	for _, tc := range []struct {
		version, field string
		extra          bool
	}{
		{"2023-06-01", `,"temperature":0.25`, false},
		{"2026-10-21", `,"speed":"standard","future_option":{"enabled":false}`, true},
	} {
		t.Run(tc.version, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			req := r04Chat + `,"max_tokens":64,"stream":true` + tc.field + `}`
			var hits atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/v1/messages", r.URL.RequestURI())
				assert.Equal(t, tc.version, r.Header.Get("anthropic-version"))
				assert.JSONEq(t, strings.Replace(req, `"model":"lab"`, `"model":"actual"`, 1), string(body))
				reply := httptest.NewRecorder()
				mediaReply(t, reply, "messages", true)
				stream := reply.Body.String()
				if tc.extra {
					stream = strings.Replace(stream, "event: content_block_start", future+"event: content_block_start", 1)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, err = io.WriteString(w, stream)
				assert.NoError(t, err)
			}))
			defer up.Close()
			p := createAnthropicProvider(t, db, "local", up.URL)
			createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
			m := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
			ctx, rec := newCtxPath("/v1/messages", []byte(req))
			ctx.Request.Header.Set("anthropic-version", tc.version)
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
			require.Equal(t, int32(1), hits.Load())
			require.Equal(t, 200, rec.Code)
			checkMediaReply(t, "messages", true, rec)
			body := strings.ReplaceAll(rec.Body.String(), "\r\n", "\n")
			require.NotContains(t, body, "actual")
			require.Contains(t, body, `"model":"lab"`)
			require.Equal(t, 1, strings.Count(body, "event: message_stop"))
			if tc.extra {
				require.Equal(t, 1, strings.Count(body, future))
				require.Contains(t, body, "\n\n"+future+"event: content_block_start")
				require.True(t, strings.HasPrefix(body, "event: message_start\n"))
			} else {
				require.NotContains(t, body, "future_update")
			}
		})
	}
}
