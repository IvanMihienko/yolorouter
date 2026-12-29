package gateway

import "testing"

// A rejection before admission has no payload policy to suppress captures.
func TestRejectedInputBodyPrivacy(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		keep       bool
	}{
		{"signed", `{"contents":[{"role":"model","parts": [{"thoughtSignature":"opaque"}]}]}`, false},
		{"redacted", `{"messages":[{"role":"assistant","content": [{"type":"redacted_thinking","data":"opaque"}]}]}`, false},
		{"truncated", `{"messages":[{"content": [{"signature":"opaque`, false},
		{"media", `{"input_file":"opaque"}`, false},
		{"text", `{"messages":[{"role":"user","content":"hello"}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var exchange Exchange
			exchange.bodies.SetRequest([]byte(tc.body))
			exchange.bodies.SetCompressedRequest([]byte(tc.body))
			exchange.applyBodyLogPolicy()
			want := ""
			if tc.keep {
				want = tc.body
			}
			if string(exchange.bodies.Request()) != want || string(exchange.bodies.CompressedRequest()) != want {
				t.Error("unexpected request body retention before admission")
			}
		})
	}
}
