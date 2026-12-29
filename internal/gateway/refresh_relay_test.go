package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yolorouter/yolorouter/internal/config"
	"github.com/yolorouter/yolorouter/internal/repository"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

type cancelOnDelta struct {
	gin.ResponseWriter
	cancel context.CancelFunc
}

func (w *cancelOnDelta) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	if strings.Contains(string(b), "accepted") {
		w.cancel()
	}
	return n, err
}

func TestRefreshCancelWithMedia(t *testing.T) {
	for _, phase := range []string{"before_headers", "mid_stream"} {
		t.Run(phase, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			var calls atomic.Int32
			stopped := make(chan struct{}, 1)
			ctx, rec := newCtx([]byte(strings.Replace(chatInput(mixedParts), `"model":"lab"`, `"model":"lab","stream":true`, 1)))
			reqCtx, cancel := context.WithTimeout(ctx.Request.Context(), 5*time.Second)
			defer cancel()
			ctx.Request = ctx.Request.WithContext(reqCtx)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(body), "VklE") {
					t.Error("missing payload")
				}
				if phase == "mid_stream" {
					w.Header().Set("Content-Type", "text/event-stream")
					if _, err := io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"accepted\"}}]}\n\n"); err != nil {
						t.Error(err)
						return
					}
					w.(http.Flusher).Flush()
				} else {
					cancel()
				}
				select {
				case <-r.Context().Done():
					stopped <- struct{}{}
				case <-time.After(6 * time.Second):
					t.Error("mock did not observe cancellation")
				}
			}))
			defer up.Close()
			provider := createProvider(t, db, "local", up.URL)
			createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", "lab", 1, true)
			model := createModelAndCandidate(t, db, provider, "lab", "actual", true, true, 1)
			var captured *Exchange
			testHookHandleDone = func(rc *Exchange) { captured = rc }
			defer func() { testHookHandleDone = nil }()
			if phase == "mid_stream" {
				ctx.Writer = &cancelOnDelta{ResponseWriter: ctx.Writer, cancel: cancel}
			}
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{model.ID}))
			select {
			case <-stopped:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream still running")
			}
			if reqCtx.Err() != context.Canceled || calls.Load() != 1 || captured == nil {
				t.Fatalf("cancel=%v attempts=%d", reqCtx.Err(), calls.Load())
			}
			if phase == "mid_stream" && !strings.Contains(rec.Body.String(), "accepted") {
				t.Fatal("no delta")
			}
			row, err := repository.GetRequestLogByRequestID(db, captured.requestID)
			if err != nil || row == nil || row.StatusCode != 499 {
				t.Fatalf("expected persisted cancellation, status %d err %v", captured.statusCode, err)
			}
			var count int64
			if err := db.Table("request_log_bodies").Where("request_body LIKE ? OR upstream_request_body LIKE ?", "%VklE%", "%VklE%").Count(&count).Error; err != nil || count != 0 {
				t.Errorf("unexpected capture: %d %v", count, err)
			}
		})
	}
}

func TestRefreshSkipIncompatibleMapping(t *testing.T) {
	db := testutil.NewSQLiteDB(t)
	svc := newSvc(t, db)
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "compatible-only") || !strings.Contains(string(body), "VklE") {
			t.Error("wrong candidate or attachment")
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"model":"compatible-only","choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":1}}`); err != nil {
			t.Error(err)
		}
	}))
	defer up.Close()
	p := createProvider(t, db, "first", up.URL)
	q := createProvider(t, db, "second", up.URL)
	for _, v := range []*Provider{p, q} {
		createProviderKey(t, db, svc.secrets, v.ID, "fixture-only", "lab", 1, true)
	}
	m := createModelAndCandidate(t, db, p, "lab", "first-only", true, true, 1)
	var c ModelCandidate
	if err := db.Where("model_id = ?", m.ID).First(&c).Error; err != nil {
		t.Fatal(err)
	}
	first := c.ID
	c.ID = 0
	c.ProviderID = q.ID
	c.SortOrder = 2
	c.ProviderModelName = "compatible-only"
	if err := db.Create(&c).Error; err != nil {
		t.Fatal(err)
	}
	svc.gateway.CandidateInputs = &map[uint]config.InputPolicy{first: {Modalities: []string{"text"}}, c.ID: {Modalities: []string{"text", "video", "file", "audio"}}}
	ctx, rec := newCtx([]byte(chatInput(mixedParts)))
	svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID}))
	if rec.Code != 200 || hits.Load() != 1 || !strings.Contains(rec.Body.String(), "OK") {
		t.Errorf("status %d sends %d", rec.Code, hits.Load())
	}
}
func TestRefreshMessagesVersion(t *testing.T) {
	for _, version := range []string{"", "2023-06-01", "2026-10-21"} {
		t.Run("request-"+version, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			svc := newSvc(t, db)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := version
				if want == "" {
					want = "2023-06-01"
				}
				if got := r.Header.Get("anthropic-version"); got != want {
					t.Errorf("version %q want %q", got, want)
				}
				if r.Header.Get("X-Unrelated") != "" {
					t.Error("unexpected client header")
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := io.WriteString(w, `{"type":"message","model":"actual","role":"assistant","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":4,"output_tokens":2}}`); err != nil {
					t.Error(err)
				}
			}))
			defer up.Close()
			provider := createAnthropicProvider(t, db, "local", up.URL)
			createProviderKey(t, db, svc.secrets, provider.ID, "fixture-only", "lab", 1, true)
			model := createModelAndCandidate(t, db, provider, "lab", "actual", true, true, 1)
			ctx, rec := newCtxPath("/v1/messages", []byte(`{"model":"lab","max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`))
			if version != "" {
				ctx.Request.Header.Set("anthropic-version", version)
			}
			ctx.Request.Header.Set("X-Unrelated", "ignore")
			svc.Handle(ctx, createAPIKey(t, db, APIKeyStatusActive, []uint{model.ID}))
			if rec.Code != 200 {
				t.Errorf("status %d", rec.Code)
			}
		})
	}
}
