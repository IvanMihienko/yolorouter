package providerclient

import (
	"github.com/yolorouter/yolorouter/internal/protocols"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeProbeRequiresContent(t *testing.T) {
	for _, tc := range []struct {
		status       int
		answer, want string
	}{{200, "PONG", "unconfirmed"}, {200, "7429", "supported"}, {200, "7429 or 1234", "unconfirmed"}, {413, "", "too_large"}, {415, "", "invalid_format"}, {429, "", "quota"}, {503, "", "provider"}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, e := io.ReadAll(r.Body)
			if e != nil || !strings.Contains(string(b), `"input_audio"`) || strings.Contains(string(b), `"text":"7429"`) {
				t.Error("missing native audio or leaked answer")
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"`+tc.answer+`"}}]}`)
		}))
		got := NewHTTPProviderClient(true, nil).ProbeInput(t.Context(), protocols.ProtocolOpenAI, s.URL, "fixture-only", "lab", "audio")
		s.Close()
		if got.Status != tc.want {
			t.Errorf("%d: got %s want %s", tc.status, got.Status, tc.want)
		}
	}
}
