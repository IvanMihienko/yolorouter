package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yolorouter/yolorouter/internal/config"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

func TestNativeInputRepairRetainsMedia(t *testing.T) {
	for _, tc := range []struct {
		name, parts string
		attempts    int32
	}{
		{"dropped", `{"type":"text","text":"FIRST"}`, 1},
		{"replaced", strings.Replace(mixedParts, "VklE", "QUJD", 1), 1},
		{"retained", mixedParts, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			var hits atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				var got, want struct{ Messages []any }
				if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(chatInput(mixedParts)), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Error("receiver lost or altered the ordered original parts")
				}
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer up.Close()
			svc := newSvc(t, db)
			registerRepairer(svc, []byte(strings.Replace(chatInput(tc.parts), `"model":"lab"`, `"model":"actual","temperature":0.2`, 1)))
			p := createProvider(t, db, "one", up.URL)
			createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
			m := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
			ctx, rec := newCtx([]byte(chatInput(mixedParts)))
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
			if rec.Code != 400 || hits.Load() != tc.attempts {
				t.Fatalf("status=%d attempts=%d want 400/%d", rec.Code, hits.Load(), tc.attempts)
			}
		})
	}
}

func TestNativeInputRefusalDialect(t *testing.T) {
	for _, tc := range []struct{ path, body, marker string }{
		{"/v1beta/models/lab:generateContent", `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"application/pdf","data":"UERG"}}]}]}`, `"status":"INVALID_ARGUMENT"`},
		{"/v1/messages", `{"model":"lab","max_tokens":10,"messages":[{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"UERG"}}]}]}`, `"type":"error"`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			var hits atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(500) }))
			defer up.Close()
			svc := newSvc(t, db)
			p := createProvider(t, db, "one", up.URL)
			createProviderKey(t, db, svc.secrets, p.ID, "fixture-only", "lab", 1, true)
			m := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
			var c ModelCandidate
			if err := db.Where("model_id = ?", m.ID).First(&c).Error; err != nil {
				t.Fatal(err)
			}
			svc.gateway.CandidateInputs = &map[uint]config.InputPolicy{c.ID: {Modalities: []string{"text"}}}
			ctx, rec := newCtxPath(tc.path, []byte(tc.body))
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
			if rec.Code != 400 || hits.Load() != 0 || !strings.Contains(rec.Body.String(), tc.marker) || !strings.Contains(rec.Body.String(), "file input") {
				t.Fatalf("status=%d hits=%d body=%s", rec.Code, hits.Load(), rec.Body.String())
			}
		})
	}
}

func TestNativeInputURLFailover(t *testing.T) {
	for _, tc := range []struct {
		name     string
		policy   config.InputPolicy
		attempts int32
	}{
		{"unknown", config.InputPolicy{}, 1},
		{"confirmed", config.InputPolicy{AllowURLFallback: true}, 2},
		{"inline-only", config.InputPolicy{AllowURLFallback: true, InlineOnly: true}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			var hits atomic.Int32
			const ref = "https://example.invalid/clip.mp4?test=opaque"
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(body), ref) {
					t.Error("missing original URL")
				}
				w.WriteHeader(502)
			}))
			defer up.Close()
			svc := newSvc(t, db)
			p := createProvider(t, db, "one", up.URL)
			q := createProvider(t, db, "two", up.URL)
			for _, v := range []*Provider{p, q} {
				createProviderKey(t, db, svc.secrets, v.ID, "fixture-only", "lab", 1, true)
			}
			m := createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
			var c ModelCandidate
			if err := db.Where("model_id = ?", m.ID).First(&c).Error; err != nil {
				t.Fatal(err)
			}
			c.ID = 0
			c.ProviderID = q.ID
			c.SortOrder = 2
			c.ProviderModelName = "fallback"
			if err := db.Create(&c).Error; err != nil {
				t.Fatal(err)
			}
			svc.gateway.CandidateInputs = &map[uint]config.InputPolicy{c.ID: tc.policy}
			ctx, rec := newCtx([]byte(chatInput(`{"type":"video_url","video_url":{"url":"` + ref + `"}}`)))
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
			if rec.Code != 502 || hits.Load() != tc.attempts {
				t.Fatalf("status=%d URL dispatched %d times; want 502/%d", rec.Code, hits.Load(), tc.attempts)
			}
		})
	}
}
func TestRefreshRepairContract(t *testing.T) {
	const ordinary = `{"model":"lab","store":false,"input":"hello"}`
	for _, tc := range []struct {
		name, body, from, to string
		sends                int32
	}{
		{"time", videoResult, "1.5", "1.6", 1}, {"audio", videoResult, "V0FW", "QUJD", 1}, {"call", videoResult, "call_a", "call_b", 1},
		{"resource", ordinary, `"store":false`, `"store":false,"previous_response_id":"resp_other"`, 1},
		{"storage", ordinary, `"store":false`, `"store":true`, 1},
		{"retained", videoResult, `"model":"lab"`, `"model":"lab","temperature":0.2`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			var calls atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var got, want struct {
					Input any
					Store *bool
				}
				if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(tc.body), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Error("unexpected changed read or controls")
				}
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer up.Close()
			replacement := strings.Replace(strings.Replace(tc.body, tc.from, tc.to, 1), `"model":"lab"`, `"model":"actual"`, 1)
			registerRepairer(svc, []byte(replacement))
			provider := createResponsesProvider(t, db, "fixture", up.URL)
			createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", "lab", 1, true)
			m := createModelAndCandidate(t, db, provider, "lab", "actual", true, true, 1)
			ctx, rec := newCtxPath("/v1/responses", []byte(tc.body))
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
			if rec.Code != 400 || calls.Load() != tc.sends {
				t.Errorf("status %d sends %d want %d", rec.Code, calls.Load(), tc.sends)
			}
		})
	}
}
