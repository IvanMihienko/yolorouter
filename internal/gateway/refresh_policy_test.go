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
	"gorm.io/gorm"

	"github.com/yolorouter/yolorouter/internal/config"
	"github.com/yolorouter/yolorouter/internal/model"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

// Inspect actual HTTP traffic, not an IR re-encoding. Count even malformed
// requests and wrong paths so neither can masquerade as a local refusal.
func policyReceiver(t *testing.T, path string, status int, reply string, check func(map[string]json.RawMessage)) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, path, r.URL.Path)
		body, err := io.ReadAll(r.Body)
		var got map[string]json.RawMessage
		if assert.NoError(t, err) && assert.NoError(t, json.Unmarshal(body, &got)) {
			check(got)
		}
		w.Header().Set("Content-Type", "application/json")
		if status == 0 {
			t.Errorf("unexpected dispatch to %s", path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(status)
		_, err = io.WriteString(w, reply)
		assert.NoError(t, err)
	}))
	t.Cleanup(up.Close)
	return up.URL, &hits
}

func policyRelay(t *testing.T, db *gorm.DB, svc *Service, grant *APIKey, id, body string, status int) (*httptest.ResponseRecorder, model.RequestLog, []AttemptRecord) {
	t.Helper()
	ctx, rec := newCtx([]byte(body))
	ctx.Set("request_id", id)
	svc.Handle(ctx, grant)
	assert.Equal(t, status, rec.Code)
	var rows []model.RequestLog
	require.NoError(t, db.Where("request_id = ?", id).Find(&rows).Error)
	require.Len(t, rows, 1)
	row := rows[0]
	assert.Equal(t, status, row.StatusCode)
	assert.Equal(t, "lab", row.ModelName)
	assert.Equal(t, "/v1/chat/completions", row.RequestPath)
	require.NotNil(t, row.AttemptsDetail)
	var attempts []AttemptRecord
	require.NoError(t, json.Unmarshal([]byte(*row.AttemptsDetail), &attempts))
	return rec, row, attempts
}

func policyChatResult(t *testing.T, rec *httptest.ResponseRecorder) (string, json.RawMessage) {
	t.Helper()
	var result struct {
		Object  string
		Model   string
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct{ Role, Content string }
		}
		Usage json.RawMessage
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	assert.Equal(t, "chat.completion", result.Object)
	assert.Equal(t, "lab", result.Model)
	require.Len(t, result.Choices, 1)
	choice := result.Choices[0]
	assert.Equal(t, "stop", choice.Finish)
	assert.Equal(t, "assistant", choice.Message.Role)
	return choice.Message.Content, result.Usage
}

func TestRefreshR06StrictSchema(t *testing.T) {
	const schema = `{
		"type":"object","additionalProperties":false,"required":["row"],
		"properties":{"row":{
			"type":"object","additionalProperties":false,"required":["label"],
			"properties":{"label":{"type":"string","enum":["","ok"]}}
		}}
	}`
	const request = `{"model":"lab","messages":[{"role":"user","content":"classify"}],
		"response_format":{"type":"json_schema","json_schema":{"name":"answer","strict":true,"schema":` + schema + `}}}`
	for _, wire := range []string{"responses", "gemini"} {
		t.Run(wire, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			provider := createResponsesProvider
			path := "/v1/responses"
			reply := `{"id":"resp_fixture","object":"response","model":"schema-model","status":"completed",
				"output":[{"id":"msg_fixture","type":"message","role":"assistant","status":"completed",
				"content":[{"type":"output_text","text":"{\"row\":{\"label\":\"\"}}","annotations":[]}]}],
				"usage":{"input_tokens":12,"output_tokens":6,"total_tokens":18}}`
			if wire == "gemini" {
				provider = createGeminiProvider
				path = "/v1beta/models/schema-model:generateContent"
				reply = `{"modelVersion":"schema-model","candidates":[{"finishReason":"STOP","content":{"role":"model",
					"parts":[{"text":"{\"row\":{\"label\":\"\"}}"}]}}],
					"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":6,"totalTokenCount":18}}`
			}
			url, hits := policyReceiver(t, path, 200, reply, func(got map[string]json.RawMessage) {
				assert.NotContains(t, got, "response_format")
				assert.NotContains(t, got, "messages")
				if wire == "responses" {
					assert.JSONEq(t, `"schema-model"`, string(got["model"]))
					assert.JSONEq(t, `[{"role":"user","content":[{"type":"input_text","text":"classify"}]}]`, string(got["input"]))
					assert.JSONEq(t, `{"format":{"type":"json_schema","name":"answer","strict":true,"schema":`+schema+`}}`, string(got["text"]))
				} else {
					assert.JSONEq(t, `[{"role":"user","parts":[{"text":"classify"}]}]`, string(got["contents"]))
					var generation map[string]json.RawMessage
					assert.NoError(t, json.Unmarshal(got["generationConfig"], &generation))
					assert.JSONEq(t, `"application/json"`, string(generation["responseMimeType"]))
					assert.JSONEq(t, schema, string(generation["responseJsonSchema"]))
					assert.NotContains(t, generation, "responseSchema")
				}
			})
			p := provider(t, db, wire, url)
			createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
			m := createModelAndCandidate(t, db, p, "lab", "schema-model", true, true, 1)
			grant := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
			rec, row, details := policyRelay(t, db, svc, grant, "schema-ok", request, 200)
			assert.Equal(t, int32(1), hits.Load())
			assert.Equal(t, 1, row.Attempts)
			assert.Equal(t, &p.ID, row.ProviderID)
			require.Len(t, details, 1)
			assert.Equal(t, "success", details[0].Outcome)
			assert.Equal(t, 12, row.InputTokens)
			assert.Equal(t, 6, row.OutputTokens)
			content, _ := policyChatResult(t, rec)
			// Exact JSON equality checks both closed objects and the required
			// empty enum value: missing, null, a different label or any extra
			// property must fail even if a typed Go string would decode to "".
			assert.JSONEq(t, `{"row":{"label":""}}`, content)

			if wire == "gemini" {
				// Same live route, but a nested constraint outside the portable subset.
				bad := strings.Replace(request, `"enum":["","ok"]`, `"pattern":"^x"`, 1)
				rec, row, details = policyRelay(t, db, svc, grant, "schema-refused", bad, 400)
				assert.Equal(t, int32(1), hits.Load(), "weakened schema reached receiver")
				var out struct {
					Error struct{ Type, Code, Message string }
				}
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
				assert.Equal(t, "invalid_request_error", out.Error.Type)
				assert.Equal(t, "no_route_supports_request", out.Error.Code)
				assert.Contains(t, out.Error.Message, "cannot represent")
				assert.Equal(t, 0, row.Attempts)
				assert.Empty(t, row.UpstreamURL)
				assert.False(t, row.CostKnown)
				assert.Zero(t, row.CostMicros)
				require.Len(t, details, 1)
				assert.Equal(t, p.ID, details[0].ProviderID)
				assert.Empty(t, details[0].UpstreamURL)
				assert.Zero(t, details[0].StatusCode)
				assert.Contains(t, details[0].FailReason, "cannot represent")
			}
		})
	}
}

func TestRefreshR11AliasSettlement(t *testing.T) {
	const text = `{"model":"lab","messages":[{"role":"user","content":"summarize"}]}`
	const file = `{"model":"lab","messages":[{"role":"user","content":[{"type":"text","text":"summarize"},
		{"type":"file","file":{"filename":"note.pdf","file_data":"data:application/pdf;base64,UERG"}}]}]}`
	const response = `{"id":"resp_first","object":"response","status":"completed","model":"text-model",
		"output":[{"id":"msg_first","type":"message","role":"assistant","status":"completed",
		"content":[{"type":"output_text","text":"first answer","annotations":[]}]}],
		"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":20,"cache_write_tokens":10},
		"output_tokens":7,"total_tokens":107}}`
	const message = `{"id":"msg_second","type":"message","role":"assistant","model":"file-model",
		"content":[{"type":"text","text":"second answer"}],"stop_reason":"end_turn",
		"usage":{"input_tokens":40,"cache_read_input_tokens":30,"cache_creation_input_tokens":8,"output_tokens":9}}`
	const unavailable = `{"error":{"type":"server_error","message":"temporarily unavailable"}}`
	const invalid = `{"error":{"type":"invalid_request_error","message":"invalid summary request"}}`
	const overloaded = `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`

	for _, tc := range []struct {
		name, body                string
		firstStatus, secondStatus int // zero means the receiver must not be reached
		wantStatus                int
	}{
		{"text_primary", text, 200, 0, 200},
		{"file_skips_text_only", file, 0, 200, 200},
		{"server_error_retries", text, 503, 200, 200},
		{"client_error_stops", text, 400, 0, 400},
		{"both_fail", text, 503, 529, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			firstReply := map[int]string{200: response, 400: invalid, 503: unavailable}
			secondReply := map[int]string{200: message, 529: overloaded}
			firstURL, firstHits := policyReceiver(t, "/v1/responses", tc.firstStatus, firstReply[tc.firstStatus], func(got map[string]json.RawMessage) {
				assert.JSONEq(t, `"text-model"`, string(got["model"]))
				assert.NotContains(t, got, "messages")
				assert.JSONEq(t, `[{"role":"user","content":[{"type":"input_text","text":"summarize"}]}]`, string(got["input"]))
			})
			secondURL, secondHits := policyReceiver(t, "/v1/messages", tc.secondStatus, secondReply[tc.secondStatus], func(got map[string]json.RawMessage) {
				assert.JSONEq(t, `"file-model"`, string(got["model"]))
				assert.NotContains(t, got, "input")
				want := `[{"role":"user","content":"summarize"}]`
				if tc.body == file {
					want = `[{"role":"user","content":[{"type":"text","text":"summarize"},
						{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"UERG"}}]}]`
				}
				assert.JSONEq(t, want, string(got["messages"]))
			})
			p := createResponsesProvider(t, db, "text-route", firstURL)
			q := createAnthropicProvider(t, db, "file-route", secondURL)
			for _, provider := range []*Provider{p, q} {
				createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", provider.Name, 1, true)
			}
			m := createModelAndCandidate(t, db, p, "lab", "text-model", true, true, 1)
			var first ModelCandidate
			require.NoError(t, db.Where("model_id = ?", m.ID).First(&first).Error)
			first.InputPrice, first.OutputPrice = 3, 11
			first.CacheReadPrice, first.CacheWritePrice = floatPtr(1), floatPtr(5)
			require.NoError(t, db.Save(&first).Error)
			second := first
			second.ID, second.SortOrder = 0, 2
			second.ProviderID, second.ProviderModelName = q.ID, "file-model"
			second.InputPrice, second.OutputPrice = 5, 17
			second.CacheReadPrice, second.CacheWritePrice = floatPtr(2), floatPtr(7)
			require.NoError(t, db.Create(&second).Error)
			svc.gateway.CandidateInputs = &map[uint]config.InputPolicy{
				first.ID:  {Modalities: []string{"text"}},
				second.ID: {Modalities: []string{"text", "file"}},
			}
			grant := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
			rec, row, details := policyRelay(t, db, svc, grant, tc.name, tc.body, tc.wantStatus)

			// A policy skip has a diagnostic but no HTTP attempt, key or URL.
			wantSends := 0
			checkAttempt := func(i int, candidate ModelCandidate, status int, hits int32, url string) {
				t.Helper()
				a := details[i]
				assert.Equal(t, candidate.ID, a.CandidateID)
				assert.Equal(t, candidate.ProviderID, a.ProviderID)
				assert.Equal(t, candidate.ProviderModelName, a.ProviderModelName)
				assert.Equal(t, status, a.StatusCode)
				if status == 0 {
					assert.Zero(t, hits)
					assert.Zero(t, a.KeyID)
					assert.Empty(t, a.UpstreamURL)
					assert.Equal(t, "bad_status", a.Outcome)
					assert.Contains(t, a.FailReason, "file input: not declared")
					return
				}
				wantSends++
				assert.Equal(t, int32(1), hits)
				assert.Equal(t, url, a.UpstreamURL)
				outcomes := map[int]string{200: "success", 400: "client_error", 503: "server_error", 529: "server_error"}
				assert.Equal(t, outcomes[status], a.Outcome)
			}
			if tc.secondStatus == 0 {
				assert.Zero(t, secondHits.Load())
				require.Len(t, details, 1)
				assert.Equal(t, &p.ID, row.ProviderID)
				assert.Equal(t, firstURL+"/v1/responses", row.UpstreamURL)
			} else {
				require.Len(t, details, 2)
				checkAttempt(1, second, tc.secondStatus, secondHits.Load(), secondURL+"/v1/messages")
				assert.Equal(t, &q.ID, row.ProviderID)
				assert.Equal(t, secondURL+"/v1/messages", row.UpstreamURL)
			}
			checkAttempt(0, first, tc.firstStatus, firstHits.Load(), firstURL+"/v1/responses")
			assert.Equal(t, wantSends, row.Attempts)
			var spent int64
			require.NoError(t, db.Table("api_keys").Where("id = ?", grant.ID).Select("budget_spent_micros").Scan(&spent).Error)
			assert.Equal(t, row.CostMicros, spent)
			if tc.wantStatus != 200 {
				var out struct {
					Error struct{ Type, Message string }
				}
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
				assert.Equal(t, map[int]string{400: "invalid_request_error", 502: "upstream_error"}[tc.wantStatus], out.Error.Type)
				assert.NotEmpty(t, out.Error.Message)
				assert.NotEmpty(t, row.FailReason)
				assert.False(t, row.CostKnown)
				assert.Zero(t, row.CostMicros)
				assert.Zero(t, [4]int{row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheWriteTokens})
				assert.Nil(t, row.SettledInputPrice)
				assert.Nil(t, row.SettledOutputPrice)
				assert.Nil(t, row.SettledCacheReadPrice)
				assert.Nil(t, row.SettledCacheWritePrice)
				return
			}

			content, usage := policyChatResult(t, rec)
			assert.True(t, row.CostKnown)
			assert.Empty(t, row.FailReason)
			// Chat reports gross input. SQLite stores net input and charges
			// each cache bucket once, at the successful candidate's own rate.
			tokens := [4]int{row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheWriteTokens}
			if tc.firstStatus == 200 {
				assert.Equal(t, "first answer", content)
				assert.JSONEq(t, `{"prompt_tokens":100,"completion_tokens":7,"total_tokens":107,"prompt_tokens_details":{"cached_tokens":20,"cache_write_tokens":10}}`, string(usage))
				assert.Equal(t, [4]int{70, 7, 20, 10}, tokens)
				assertPrice(t, "input", row.SettledInputPrice, 3)
				assertPrice(t, "output", row.SettledOutputPrice, 11)
				assertPrice(t, "read", row.SettledCacheReadPrice, 1)
				assertPrice(t, "write", row.SettledCacheWritePrice, 5)
				assert.Equal(t, int64(70*3+7*11+20*1+10*5), row.CostMicros)
				assert.Equal(t, int64(20*(3-1)), row.CacheReadSavedMicros)
				assert.Equal(t, int64(10*(5-3)), row.CacheWriteExtraMicros)
			} else {
				assert.Equal(t, "second answer", content)
				assert.JSONEq(t, `{"prompt_tokens":78,"completion_tokens":9,"total_tokens":87,"prompt_tokens_details":{"cached_tokens":30,"cache_write_tokens":8}}`, string(usage))
				assert.Equal(t, [4]int{40, 9, 30, 8}, tokens)
				assertPrice(t, "input", row.SettledInputPrice, 5)
				assertPrice(t, "output", row.SettledOutputPrice, 17)
				assertPrice(t, "read", row.SettledCacheReadPrice, 2)
				assertPrice(t, "write", row.SettledCacheWritePrice, 7)
				assert.Equal(t, int64(40*5+9*17+30*2+8*7), row.CostMicros)
				assert.Equal(t, int64(30*(5-2)), row.CacheReadSavedMicros)
				assert.Equal(t, int64(8*(7-5)), row.CacheWriteExtraMicros)
			}
		})
	}
}
