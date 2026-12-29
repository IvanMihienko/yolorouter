package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/yolorouter/yolorouter/internal/fact"
	"github.com/yolorouter/yolorouter/internal/model"
	"github.com/yolorouter/yolorouter/internal/protocols/images"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

type createTransport func(*http.Request) (*http.Response, error)

func (f createTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer func() { _ = req.Body.Close() }()
	_, _ = io.Copy(io.Discard, req.Body)
	return f(req)
}

// Exercise the whole candidate walk without a listener. The HTTP 500 controls
// prove the second candidate is actually reachable for each modality.
func TestMediaCreateRouting(t *testing.T) {
	const accepted = `{"output":{"task_id":"synthetic-task"}}`
	const refused = `{"code":"InvalidParameter","message":"bad prompt"}`
	for _, tc := range []struct {
		name, kind string
		status     int
		body       string
		storeErr   error
		wantStatus int
		wantCalls  int
	}{
		{"video transport", "video", 0, "", nil, 502, 1},
		{"video read", "video", 201, "partial", nil, 502, 1},
		{"video malformed", "video", 200, "{", nil, 502, 1},
		{"video missing id", "video", 202, `{}`, nil, 502, 1},
		{"video persistence", "video", 200, accepted, errors.New("private storage detail"), 500, 1},
		{"video budget", "video", 200, accepted, &BudgetExceededError{}, 429, 1},
		{"video overflow", "video", 200, accepted, &PricingOverflowError{}, 400, 1},
		{"video business refusal", "video", 200, refused, nil, 422, 1},
		{"video HTTP refusal", "video", 400, refused, nil, 400, 1},
		{"video HTTP failover", "video", 500, refused, nil, 200, 2},
		{"image transport", "image", 0, "", nil, 502, 1},
		{"image read", "image", 200, "partial", nil, 502, 1},
		{"image empty", "image", 200, `{"data":[]}`, nil, 502, 1},
		{"image malformed", "image", 200, "{", nil, 502, 1},
		{"image HTTP failover", "image", 500, refused, nil, 200, 2},
		{"image stream read", "stream", 200, "partial", nil, 502, 1},
		{"image stream empty", "stream", 200, "", nil, 502, 1},
		{"image dash decode", "dash", 200, "{", nil, 502, 1},
		{"image dash refusal", "dash", 200, refused, nil, 422, 1},
		{"image Kling decode", "kling", 200, `{}`, nil, 502, 1},
		{"image Kling refusal", "kling", 200, `{"code":1102,"message":"rejected"}`, nil, 422, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewSQLiteDB(t)
			prevTasks, prevPoll, prevBudget := videoTasks, klingImagePoll, audioBudgetPrecheck
			prevDash, prevKling := isDashScopeBase, isKlingBase
			t.Cleanup(func() {
				videoTasks, klingImagePoll, audioBudgetPrecheck = prevTasks, prevPoll, prevBudget
				isDashScopeBase, isKlingBase = prevDash, prevKling
			})
			svc := newSvc(t, db)
			isDashScopeBase = func(string) bool { return tc.kind == "video" || tc.kind == "dash" }
			isKlingBase = func(string) bool { return tc.kind == "kling" }
			path, alias, upstream := "/v1/images/generations", "gpt-image-1", "gpt-image-1"
			switch tc.kind {
			case "video":
				path, alias, upstream = "/v1/videos", "video-model", "wan2.7-t2v"
				if tc.storeErr != nil {
					withVideoStore(t, &stubVideoStore{createErr: tc.storeErr})
				}
			case "dash":
				upstream = "qwen-image-2.0-pro"
			case "kling":
				upstream = "kling-v3"
			}
			first := createProvider(t, db, "first", "https://first.invalid")
			second := createProvider(t, db, "second", "https://second.invalid")
			for _, p := range []*Provider{first, second} {
				createProviderKey(t, db, svc.secrets, p.ID, "synthetic", "test", 1, true)
			}
			m := createModelAndCandidate(t, db, first, alias, upstream, false, false, 1)
			addCandidateToModel(t, db, m, second, upstream, 2)
			if tc.kind == "video" {
				setOutputModalities(t, db, m.ID, `["video"]`)
				if err := db.Model(&ModelCandidate{}).Where("model_id = ?", m.ID).Update("billing_mode", BillingModeVideo).Error; err != nil {
					t.Fatal(err)
				}
			} else {
				setOutputModalities(t, db, m.ID, `["image"]`)
			}
			key := createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
			var hosts []string
			svc.client.httpClient.Transport = createTransport(func(req *http.Request) (*http.Response, error) {
				hosts = append(hosts, req.URL.Host)
				status, body := tc.status, tc.body
				if len(hosts) > 1 {
					status, body = 200, imageUpstreamBody
					if tc.kind == "video" {
						body = accepted
					}
				}
				if status == 0 {
					return nil, context.DeadlineExceeded
				}
				var r io.Reader = strings.NewReader(body)
				if body == "partial" {
					r = io.MultiReader(strings.NewReader("{"), iotest.ErrReader(io.ErrUnexpectedEOF))
				}
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(r)}, nil
			})
			c, w := newCtxPath(path, videoJSON(t, map[string]any{"model": alias, "prompt": "cat", "stream": tc.kind == "stream"}))
			c.Set("request_id", "req-create")
			c.Set(BodiesDirContextKey, t.TempDir())
			svc.Handle(c, key)
			if len(hosts) != tc.wantCalls || hosts[0] != "first.invalid" || (tc.wantCalls == 2 && hosts[1] != "second.invalid") {
				t.Errorf("dispatches = %v, want %d", hosts, tc.wantCalls)
			}
			if w.Code != tc.wantStatus {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body.String(), tc.wantStatus)
			}
			if tc.wantStatus >= 500 {
				var result struct{ Error struct{ Message string } }
				if json.Unmarshal(w.Body.Bytes(), &result) != nil || !strings.Contains(result.Error.Message, "do not retry") || strings.Contains(w.Body.String(), "private") {
					t.Errorf("expected safe guidance on uncertain create, got %s", w.Body.String())
				}
				if w.Header().Get("X-Should-Retry") != "false" {
					t.Error("missing retry suppression hint")
				}
			}
			var row model.RequestLog
			if err := db.Where("request_id = ?", "req-create").First(&row).Error; err != nil {
				t.Fatal(err)
			}
			if row.StatusCode != w.Code || (tc.wantStatus != 200 && (row.CostMicros != 0 || row.FailReason == nil)) {
				t.Errorf("settlement: status=%d cost=%d reason=%v", row.StatusCode, row.CostMicros, row.FailReason)
			}
			if tc.kind == "video" {
				var tasks []VideoTask
				if err := db.Find(&tasks).Error; err != nil {
					t.Fatal(err)
				}
				wantTasks := 0
				if tc.wantStatus == 200 {
					wantTasks = 1
				}
				if len(tasks) != wantTasks || row.CostMicros != 0 {
					t.Errorf("video submit: tasks=%d cost=%d", len(tasks), row.CostMicros)
				}
			} else if tc.wantStatus == 200 && (!row.CostKnown || row.CostMicros != 2050) {
				t.Errorf("image success: cost=%d, want 2050", row.CostMicros)
			}
		})
	}
}

func TestMediaCreateMissingVideoStore(t *testing.T) {
	withVideoStore(t, nil)
	client := &stubClient{}
	p := &videoPayload{cand: &Candidate{}}
	d := p.Deliver(DeliveryTools{Client: client, Limits: TransferLimits{MaxResponseBytes: 1024}},
		&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"accepted"}}`))})
	if d.Verdict != fact.VerdictSettled || !d.Committed || d.Fault != fact.FaultGateway || client.CommittedStatus() != 500 {
		t.Errorf("missing store not settled: %+v", d)
	}
}

func TestMediaCreateOversized(t *testing.T) {
	for _, p := range []Payload{&videoPayload{cand: &Candidate{}}, &imagePayload{req: &images.Request{}}} {
		client := &stubClient{}
		d := p.Deliver(DeliveryTools{Client: client, Limits: TransferLimits{MaxResponseBytes: 1}},
			&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))})
		if d.Verdict != fact.VerdictSettled || !d.Committed || d.Fault != fact.FaultUpstream || client.CommittedStatus() != 502 {
			t.Errorf("%T: oversized create not settled: %+v", p, d)
		}
	}
}
