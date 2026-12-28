package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yolorouter/yolorouter/internal/gateway"
	"github.com/yolorouter/yolorouter/internal/model"
	"github.com/yolorouter/yolorouter/internal/service/providerclient"
)

func TestFingerprintEndpoint(t *testing.T) {
	if os.Getenv("YOLOROUTER_FINGERPRINT_BANK") == "" {
		t.Skip("requires offline Dubias cache")
	}
	const alias = "opus-5.6[1m]"
	var hits, proxies atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var req map[string]any
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["model"] != alias || req["max_tokens"] != float64(16384) || req["stream"] != true || r.URL.Path != "/custom/v1/chat/completions" || r.Header.Get("Authorization") == "" {
			t.Error("bad sample request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if _, err := fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", strings.Repeat("43 15 9 147 32 70 11 64 37 19 ", 31)); err != nil {
			t.Errorf("write fixture: %v", err)
		}
	}))
	defer server.Close()
	c := providerclient.NewHTTPProviderClient(true, func(r *http.Request) (*url.URL, error) {
		if _, ok := gateway.UpstreamProxyStanceFrom(r); ok {
			proxies.Add(1)
		}
		return nil, nil
	})
	router, db, id := probeEndpointFixture(t, c)
	if err := db.Model(&model.Provider{}).Where("id = ?", id).Updates(map[string]any{"base_url": server.URL + "/wrong", "protocol_endpoints": fmt.Sprintf(`{"openai":"%s/custom/v1"}`, server.URL), "provider_type": "openai"}).Error; err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/admin/providers/%d/models/fingerprint", id)
	w, _ := doJSON(t, router, http.MethodPost, path, map[string]any{}, nil)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	app := httptest.NewServer(router)
	defer app.Close()
	resp, err := http.Post(app.URL+path, "application/json", strings.NewReader(fmt.Sprintf(`{"provider_model_name":%q}`, alias)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close fixture: %v", err)
		}
	}()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("bad SSE response: %d, %v", resp.StatusCode, err)
	}
	var data json.RawMessage
	states := map[string]int{}
	for _, frame := range strings.Split(string(body), "\n\n") {
		if frame == "" || strings.HasPrefix(frame, ":") {
			continue
		}
		header, payload, ok := strings.Cut(frame, "\ndata:")
		if !ok || data != nil {
			t.Fatal("unexpected or late event")
		}
		switch strings.TrimSpace(strings.TrimPrefix(header, "event:")) {
		case "progress":
			var change struct {
				Sample struct {
					State string `json:"state"`
				} `json:"sample"`
			}
			if json.Unmarshal([]byte(payload), &change) != nil {
				t.Fatal("bad progress")
			}
			states[change.Sample.State]++
		case "result":
			data = json.RawMessage(payload)
		default:
			t.Fatal("unexpected event type")
		}
	}
	if states["pending"] != 6 || states["running"] != 6 || states["done"] != 6 {
		t.Fatalf("progress: %v", states)
	}
	t.Logf("progress before result: %v", states)
	if resp.StatusCode != 200 || hits.Load() != 6 || proxies.Load() != 6 {
		t.Fatalf("status=%d hits=%d proxy checks=%d", resp.StatusCode, hits.Load(), proxies.Load())
	}
	var res struct {
		Model  string
		Bank   string `json:"bank_built_at"`
		Rounds []struct {
			Decision   string
			Prediction string
			Samples    []struct {
				Accepted bool
				Parsed   int `json:"parsed_numbers"`
			}
		}
	}
	if json.Unmarshal(data, &res) != nil || res.Bank == "" || res.Model != alias || len(res.Rounds) != 2 || strings.Contains(string(data), "raw_text") || strings.Contains(string(data), `"results"`) {
		t.Fatal("bad report shape")
	}
	for _, r := range res.Rounds {
		if len(r.Samples) != 3 || r.Decision == "" {
			t.Fatal("missing samples")
		}
		for _, s := range r.Samples {
			if !s.Accepted || s.Parsed != 310 {
				t.Fatalf("bad diagnostics: %+v", s)
			}
		}
		t.Logf("decision=%s samples=%d", r.Decision, len(r.Samples))
	}
}
