package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/yolorouter/yolorouter/internal/fact"
	"github.com/yolorouter/yolorouter/internal/model"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/testutil"
)

const (
	r05Start = `{"contents":[{"role":"user","parts":[{"text":"lookup"}]}]}`
	r05Part  = `{"thoughtSignature":"c2ln","functionCall":{"id":"a","name":"lookup","args":{}}}`
	r05Turn  = `{"role":"model","parts":[` + r05Part + `]}`
	r05Reply = `{"modelVersion":"actual","candidates":[{"index":0,"content":` + r05Turn + `,"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3,"totalTokenCount":10}}`
	r05Next  = `{"contents":[{"role":"user","parts":[{"text":"lookup"}]},` + r05Turn + `,{"role":"user","parts":[{"functionResponse":{"id":"a","name":"lookup","response":{"value":1}}}]}]}`
)

type r05Receiver struct {
	t      *testing.T
	db     *gorm.DB
	svc    *Service
	grant  *APIKey
	owner  uint
	alias  string
	mu     sync.Mutex
	hits   []string
	bodies [][]byte
	status int
	reply  string
}

// Count every POST at both independent HTTP destinations before interpreting
// the payload. Keep only the synthetic account label, not authentication data.
func newR05Receiver(t *testing.T, wire string) *r05Receiver {
	t.Helper()
	db := testutil.NewSQLiteDB(t)
	h := &r05Receiver{t: t, db: db, svc: newSvc(t, db), alias: "lab"}
	var m *Model
	for i, name := range []string{"first", "second"} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.mu.Lock()
			defer h.mu.Unlock()
			account := "unknown"
			for _, id := range []string{"A", "B"} {
				token := "fixture-" + name + id
				if r.Header.Get("x-goog-api-key") == token || r.Header.Get("x-api-key") == token || r.Header.Get("Authorization") == "Bearer "+token {
					account = id
				}
			}
			h.hits = append(h.hits, name+account)
			body, err := io.ReadAll(r.Body)
			h.bodies = append(h.bodies, body)
			if err != nil || r.Method != "POST" || r.URL.RequestURI() != mediaPath(wire, "actual", strings.HasPrefix(h.reply, "data:")) || account == "unknown" {
				t.Error("unexpected upstream request")
			}
			w.Header().Set("Content-Type", "application/json")
			if strings.HasPrefix(h.reply, "data:") {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			w.WriteHeader(h.status)
			_, _ = io.WriteString(w, h.reply)
		}))
		t.Cleanup(up.Close)
		seed := createGeminiProvider
		switch wire {
		case "chat":
			seed = createProvider
		case "messages":
			seed = createAnthropicProvider
		}
		p := seed(t, db, name, up.URL)
		for j, id := range []string{"A", "B"} {
			encrypted, err := h.svc.secrets.Encrypt("fixture-" + name + id)
			require.NoError(t, err)
			require.NoError(t, db.Create(&ProviderKey{
				ProviderID: p.ID, Label: id, EncryptedKey: encrypted, KeyPrefix: "fixture", SortOrder: j + 1,
				ManagementStatus: ProviderKeyStatusEnabled, VerificationStatus: VerificationStatusPassed,
				AuthorizedDestinationVersion: 1, ConfigVersion: 1, TestGeneration: 1,
			}).Error)
		}
		if i == 0 {
			h.owner = p.ID
			m = createModelAndCandidate(t, db, p, "lab", "actual", true, true, 1)
		} else {
			addCandidateToModel(t, db, m, p, "actual", 2)
			require.NoError(t, db.Model(&ModelCandidate{}).Where("provider_id = ?", p.ID).Updates(map[string]any{"supports_function_calling": true, "supports_streaming": true}).Error)
		}
	}
	h.grant = createAPIKey(t, db, APIKeyStatusActive, []uint{m.ID})
	return h
}

func (h *r05Receiver) send(wire, body string, status int, reply string, want ...string) *httptest.ResponseRecorder {
	h.t.Helper()
	h.mu.Lock()
	h.hits, h.bodies, h.status, h.reply = nil, nil, status, reply
	h.mu.Unlock()
	c, rec := newCtxPath(mediaPath(wire, h.alias, strings.HasPrefix(reply, "data:")), []byte(body))
	if wire == "messages" {
		c.Request.Header.Set("anthropic-version", "2023-06-01")
	}
	dir := h.t.TempDir()
	c.Set(BodiesDirContextKey, dir)
	h.svc.Handle(c, h.grant)
	files, err := os.ReadDir(dir)
	require.NoError(h.t, err)
	require.Empty(h.t, files)
	h.mu.Lock()
	defer h.mu.Unlock()
	require.Equal(h.t, want, h.hits, "upstream sends (gateway status %d)", rec.Code)
	if len(want) == 0 {
		require.Equal(h.t, 400, rec.Code)
	} else if status == 200 {
		require.Equal(h.t, 200, rec.Code)
	} else {
		require.GreaterOrEqual(h.t, rec.Code, 400)
	}
	return rec
}

func (h *r05Receiver) issue() {
	h.t.Helper()
	rec := h.send("gemini", r05Start, 200, r05Reply, "firstA")
	var got struct {
		Candidates []struct{ Content json.RawMessage }
	}
	require.NoError(h.t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Len(h.t, got.Candidates, 1)
	require.JSONEq(h.t, r05Turn, string(got.Candidates[0].Content))
}

func TestRefreshR05SignatureUnknown(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	disableProvider(t, h.db, h.owner)
	h.send("gemini", r05Start, 200, r01Answer["gemini"], "secondA")
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureSameOwner(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	rec := h.send("gemini", r05Next, 200, r01Answer["gemini"], "firstA")
	require.JSONEq(t, r05Next, string(h.bodies[0]))
	r01CheckAnswer(t, "gemini", rec.Body.Bytes())
}

func TestRefreshR05SignatureFailover(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	disableProvider(t, h.db, h.owner)
	h.send("gemini", r05Start, 200, r01Answer["gemini"], "secondA")
	h.send("gemini", r05Start, 200, r01Answer["gemini"], "secondB")
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureTwoAccounts(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	require.NoError(t, h.db.Model(&ProviderKey{}).Where("provider_id = ? AND label = ?", h.owner, "A").Update("management_status", ProviderKeyStatusDisabled).Error)
	h.send("gemini", r05Start, 200, r01Answer["gemini"], "firstB")
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureOtherCaller(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	h.grant = &APIKey{ID: h.grant.ID + 1, Status: APIKeyStatusActive, AllowAllModels: true}
	h.send("gemini", r05Start, 200, r01Answer["gemini"], "firstB")
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
	h.send("gemini", strings.ReplaceAll(r05Next, "thoughtSignature", "thought_signature"), 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureChat(t *testing.T) {
	const start = `{"model":"lab","messages":[{"role":"user","content":"lookup"}]}`
	const call = `{"id":"a","type":"function","function":{"name":"lookup","arguments":"{}"},"extra_content":{"google":{"thought_signature":"c2ln"}}}`
	const reply = `{"id":"chatcmpl_1","object":"chat.completion","model":"actual","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[` + call + `]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`
	for _, wire := range []string{"chat", "gemini"} {
		t.Run(wire, func(t *testing.T) {
			h := newR05Receiver(t, wire)
			response := reply
			if wire == "gemini" {
				response = r05Reply
			}
			first := h.send("chat", start, 200, response, "firstA")
			var chat struct {
				Choices []struct{ Message json.RawMessage }
			}
			require.NoError(t, json.Unmarshal(first.Body.Bytes(), &chat))
			require.Len(t, chat.Choices, 1)
			msg := string(chat.Choices[0].Message)
			require.Contains(t, msg, `"thought_signature":"c2ln"`)
			next := strings.TrimSuffix(start, `]}`) + `,` + msg + `,{"role":"tool","tool_call_id":"a","content":"1"}]}`
			h.send("chat", strings.ReplaceAll(next, "c2ln", "other"), 200, r01Answer[wire])
			rec := h.send("chat", next, 200, r01Answer[wire], "firstA")
			r01CheckAnswer(t, "chat", rec.Body.Bytes())
			if wire == "gemini" {
				var got struct {
					Contents []struct {
						Role  string
						Parts []json.RawMessage
					}
				}
				require.NoError(t, json.Unmarshal(h.bodies[0], &got))
				require.Len(t, got.Contents, 3)
				require.Equal(t, "model", got.Contents[1].Role)
				require.Len(t, got.Contents[1].Parts, 1)
				require.JSONEq(t, r05Part, string(got.Contents[1].Parts[0]))
			} else {
				require.JSONEq(t, strings.Replace(next, `"lab"`, `"actual"`, 1), string(h.bodies[0]))
			}
			disableProvider(t, h.db, h.owner)
			h.send("chat", next, 200, r01Answer[wire])
		})
	}
}

func TestRefreshR05SignatureMessages(t *testing.T) {
	const start = `{"model":"lab","max_tokens":256,"messages":[{"role":"user","content":"lookup"}]}`
	const blocks = `[{"type":"thinking","thinking":"checking","signature":"fixture-only"},{"type":"text","text":"hi"}]`
	const reply = `{"id":"msg_1","type":"message","model":"actual","role":"assistant","content":` + blocks + `,"stop_reason":"end_turn","usage":{"input_tokens":7,"output_tokens":3}}`
	h := newR05Receiver(t, "messages")
	first := h.send("messages", start, 200, reply, "firstA")
	var got struct{ Content json.RawMessage }
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &got))
	require.JSONEq(t, blocks, string(got.Content))
	next := strings.TrimSuffix(start, `]}`) + `,{"role":"assistant","content":` + string(got.Content) + `},{"role":"user","content":"more"}]}`
	h.send("messages", strings.ReplaceAll(next, "checking", "rewritten"), 200, r01Answer["messages"])
	h.send("messages", next, 200, r01Answer["messages"], "firstA")
	require.JSONEq(t, strings.Replace(next, `"lab"`, `"actual"`, 1), string(h.bodies[0]))
	disableProvider(t, h.db, h.owner)
	h.send("messages", next, 200, r01Answer["messages"])
}

func TestRefreshR05SignatureScope(t *testing.T) {
	for _, name := range []string{"ambiguous", "key-replaced", "project", "destination-version", "model", "alias", "expiry", "restart", "edited", "duplicate", "escaped"} {
		t.Run(name, func(t *testing.T) {
			h := newR05Receiver(t, "gemini")
			h.issue()
			body := r05Next
			switch name {
			case "ambiguous":
				h.send("gemini", r05Start, 200, r05Reply, "firstB")
			case "project":
				body = strings.Replace(r05Next, `{"contents":`, `{"project":"other","contents":`, 1)
			case "key-replaced":
				enc, err := h.svc.secrets.Encrypt("fixture-firstB")
				require.NoError(t, err)
				require.NoError(t, h.db.Model(&ProviderKey{}).Where("provider_id = ? AND label = ?", h.owner, "A").Update("encrypted_key", enc).Error)
			case "destination-version":
				require.NoError(t, h.db.Model(&Provider{}).Where("id = ?", h.owner).Update("destination_version", 2).Error)
				require.NoError(t, h.db.Model(&ProviderKey{}).Where("provider_id = ?", h.owner).Update("authorized_destination_version", 2).Error)
			case "model":
				require.NoError(t, h.db.Model(&ModelCandidate{}).Where("provider_id = ?", h.owner).Update("provider_model_name", "other").Error)
			case "alias":
				require.NoError(t, h.db.Model(&Model{}).Where("name = ?", "lab").Update("name", "other").Error)
				h.alias = "other"
			case "expiry":
				r := &h.svc.signatures
				r.mu.Lock()
				for key, v := range r.entries {
					v.until = time.Now().Add(-time.Second)
					r.entries[key] = v
				}
				r.mu.Unlock()
			case "restart":
				h.svc = newSvc(t, h.db)
			case "edited":
				body = strings.ReplaceAll(body, `"args":{}`, `"args":{"a":2}`)
			case "duplicate":
				body = strings.ReplaceAll(body, `"thoughtSignature":`, `"thoughtSignature":"other","thoughtSignature":`)
			case "escaped":
				body = strings.ReplaceAll(body, `"thoughtSignature":"c2ln"`, `"thought\u0053ignature":"other"`)
			}
			h.send("gemini", body, 200, r01Answer["gemini"])
		})
	}
}

func TestRefreshR05SignatureRetry(t *testing.T) {
	for _, status := range []int{401, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h := newR05Receiver(t, "gemini")
			h.issue()
			h.send("gemini", r05Next, status, `{"error":{"message":"not available"}}`, "firstA")
			require.JSONEq(t, r05Next, string(h.bodies[0]))
		})
	}
}

func TestRefreshR05SignatureArguments(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	body := strings.ReplaceAll(r05Next, `"thoughtSignature":"c2ln",`, ``)
	body = strings.ReplaceAll(body, `"args":{}`, `"args":{"thoughtSignature":"not-a-token","signature":1,"extra_content":{"google":{"thought_signature":"data"}}}`)
	h.send("gemini", body, 200, r01Answer["gemini"], "firstA")
	require.JSONEq(t, body, string(h.bodies[0]))
}

type r05Rewrite struct{}

func (r05Rewrite) Name() string { return "fixture" }
func (r05Rewrite) RewriteEgress(_ context.Context, _ *Exchange, _ protocols.ProtocolID, body []byte, _ fact.Sink) ([]byte, error) {
	return bytes.ReplaceAll(body, []byte("c2ln"), []byte("other")), nil
}

func TestRefreshR05SignatureRewrite(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	RegisterEgressRewriter(h.svc, r05Rewrite{}, 99, func(e *Exchange) *Exchange { return e })
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureStream(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	rec := h.send("gemini", r05Start, 200, "data: "+r05Reply+"\n\n", "firstA")
	require.Contains(t, rec.Body.String(), `"thoughtSignature":"c2ln"`)
	h.send("gemini", r05Next, 200, r01Answer["gemini"], "firstA")
	require.JSONEq(t, r05Next, string(h.bodies[0]))
}

func TestRefreshR05SignatureRepair(t *testing.T) {
	for _, tc := range []struct {
		name, repair string
		want         []string
	}{
		{"retain", strings.Replace(r05Next, `"value":1`, `"value":2`, 1), []string{"firstA", "firstA"}},
		{"drop", r05Start, []string{"firstA"}},
		{"change", strings.ReplaceAll(r05Next, "c2ln", "other"), []string{"firstA"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newR05Receiver(t, "gemini")
			h.issue()
			registerRepairer(h.svc, []byte(tc.repair))
			h.send("gemini", r05Next, 400, `{"error":{"message":"invalid"}}`, tc.want...)
		})
	}
}

func TestRefreshR05SignatureIngressRewrite(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	RegisterIngressRewriter(h.svc, scriptedIngress{name: "fixture", on: func([]byte) ([]byte, error) { return []byte(r05Start), nil }}, 99, noView)
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureNoPersistence(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.issue()
	h.send("gemini", r05Next, 200, r01Answer["gemini"], "firstA")
	h.send("gemini", strings.ReplaceAll(r05Next, "c2ln", "unknown"), 200, r01Answer["gemini"])
	var count int64
	require.NoError(t, h.db.Table("request_logs").Count(&count).Error)
	require.Equal(t, int64(3), count)
	var rows []model.RequestLogBody
	require.NoError(t, h.db.Find(&rows).Error)
	for _, row := range rows {
		require.True(t, row.RequestBody == "" && row.CompressedRequestBody == "" && row.UpstreamRequestBody == "" && row.ResponseBody == "" && row.UpstreamResponseBody == "" && row.StreamBodyPath == "", "signed exchange persisted body data")
	}
}

func TestRefreshR05SignatureUnsuccessful(t *testing.T) {
	h := newR05Receiver(t, "gemini")
	h.send("gemini", r05Start, 400, r05Reply, "firstA")
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
	partial := strings.ReplaceAll(r05Reply, `,"finishReason":"STOP"`, ``)
	h.send("gemini", r05Start, 200, "data: "+partial+"\n\n", "firstB")
	h.send("gemini", r05Next, 200, r01Answer["gemini"])
}

func TestRefreshR05SignatureRegistry(t *testing.T) {
	var registry signatureRegistry
	now := time.Now()
	ns := signatureNamespace{caller: 1}
	one, two := signatureOwner{key: 1}, signatureOwner{key: 2}
	parts := []signedPart{{token: signatureDigest{1}}}
	var wg sync.WaitGroup
	for _, owner := range []signatureOwner{one, two} {
		wg.Go(func() {
			registry.observe(ns, owner, parts, parts, now)
			registry.resolve(ns, parts, now)
		})
	}
	wg.Wait()
	_, _, ok := registry.resolve(ns, parts, now)
	require.False(t, ok)
	for caller := uint(2); caller <= signatureCapacity+1; caller++ {
		registry.observe(signatureNamespace{caller: caller}, one, parts, parts, now)
	}
	require.Len(t, registry.entries, signatureCapacity)
	_, _, ok = registry.resolve(signatureNamespace{caller: signatureCapacity + 1}, parts, now)
	require.False(t, ok)
	later := now.Add(signatureTTL)
	registry.observe(ns, one, parts, parts, later)
	require.Len(t, registry.entries, 1)
	_, _, ok = registry.resolve(ns, parts, later)
	require.True(t, ok)
}
