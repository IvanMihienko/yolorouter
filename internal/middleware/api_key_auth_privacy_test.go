package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yolorouter/yolorouter/internal/repository"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

func TestAuthRejectionBodyPrivacy(t *testing.T) {
	const (
		chat     = "/v1/chat/completions"
		messages = "/v1/messages"
		text     = `{"model":"example","messages":[{"role":"user","content":"hello"}]}`
	)
	atCap := text + strings.Repeat(" ", authRejectionBodyCap-len(text))
	// Use spaces before arrays so the compact media markers alone cannot
	// hide a missing signed-history check.
	cases := []struct {
		name, path, body string
		keep             bool
	}{
		{"gemini camel", geminiIngressPath, `{"contents":[{"role":"model","parts": [{"text":"a","thoughtSignature":"opaque"}]}]}`, false},
		{"gemini snake", geminiIngressPath, `{"contents":[{"role":"model","parts": [{"text":"a","thought_signature":"opaque"}]}]}`, false},
		{"gemini escaped", geminiIngressPath, `{"contents":[{"role":"model","parts": [{"thoughtSi\u0067nature":"opaque"}]}]}`, false},
		{"chat extra_content", chat, `{"messages":[{"role":"assistant","tool_calls":[{"extra_content":{"google":{"thought_signature":"opaque"}}}]}]}`, false},
		{"chat escaped", chat, `{"messages":[{"role":"assistant","extra_content":{"google":{"thought_sig\u006eature":"opaque"}}}]}`, false},
		{"thinking", messages, `{"messages":[{"role":"assistant","content": [{"type":"thinking","thinking":"a","signature":"opaque"}]}]}`, false},
		{"thinking escaped", messages, `{"messages":[{"role":"assistant","content": [{"type":"thinking","thinking":"a","sig\u006eature":"opaque"}]}]}`, false},
		{"redacted", messages, `{"messages":[{"role":"assistant","content": [{"type":"redacted_thinking","data":"opaque"}]}]}`, false},
		{"redacted escaped", messages, `{"messages":[{"role":"assistant","content": [{"type":"redacted_\u0074hinking","data":"opaque"}]}]}`, false},
		{"malformed signed", messages, `{"messages":[{"role":"assistant","content": [{"signature":"opaque`, false},
		{"late marker", messages, `{"messages":[{"role":"assistant","content": [{"data":"` + strings.Repeat("a", authRejectionBodyCap) + `","type":"redacted_thinking"}]}]}`, false},
		{"inline media", geminiIngressPath, `{"contents":[{"parts": [{"inlineData":{"mimeType":"image/png","data":"YQ=="}}]}]}`, false},
		{"remote media", chat, `{"messages":[{"role":"user","content": [{"type":"image_url","image_url":{"url":"https://example.invalid/a"}}]}]}`, false},
		{"plain text", chat, text, true},
		{"plain text at cap", chat, atCap, true},
	}
	db := testutil.NewSQLiteDB(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			newAuthRouter(db, tc.path).ServeHTTP(w, req)
			id := w.Header().Get("X-Request-Id")
			if w.Code != http.StatusUnauthorized || id == "" {
				t.Fatalf("expected 401 with request ID, got status %d, ID present: %t", w.Code, id != "")
			}
			log, err := repository.GetRequestLogByRequestID(db, id)
			if err != nil {
				t.Fatalf("read rejection audit: %v", err)
			}
			if log.StatusCode != w.Code || log.FailReason == nil || *log.FailReason != "missing API key" || log.APIKeyID != nil || log.UserID != nil {
				t.Error("unexpected rejection metadata")
			}
			row, err := repository.GetRequestLogBodyByRequestID(db, id)
			if err != nil || row == nil {
				t.Fatalf("expected a persisted audit body row: %v", err)
			}
			if !strings.Contains(row.RequestHeaders, "application/json") || row.ResponseBody == "" || row.ResponseBody != w.Body.String() {
				t.Error("request headers or local rejection response not preserved")
			}
			if row.CompressedRequestBody != "" || row.UpstreamRequestBody != "" || row.UpstreamResponseBody != "" || row.StreamBodyPath != "" {
				t.Error("unexpected secondary capture on early rejection")
			}
			if tc.keep {
				if row.RequestBody != tc.body {
					t.Error("permitted text was not retained intact")
				}
			} else if row.RequestBody != "" {
				t.Errorf("unexpectedly retained %d request bytes", len(row.RequestBody))
			}
		})
	}
}
