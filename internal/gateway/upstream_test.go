package gateway

import (
	"net/http"
	"testing"
	"time"

	"github.com/yolorouter/yolorouter/internal/config"
	"github.com/yolorouter/yolorouter/internal/service/safehttp"
)

// testGatewayConfig returns the production gateway defaults via the exported
// constructor, so a test-built Service behaves the same as a
// production-wired one; individual tests can override fields on the returned
// struct as needed.
func testGatewayConfig() config.GatewayConfig {
	return config.DefaultGatewayConfig()
}

// TestNewUpstreamClient_SetsResponseHeaderTimeout verifies the headerTimeout
// argument lands on the SSRF-safe transport's ResponseHeaderTimeout, bounding
// the wait for the first byte of an upstream response (the reasoning-model
// "thinking" phase) independently of the per-attempt context that later bounds
// the body.
func TestNewUpstreamClient_SetsResponseHeaderTimeout(t *testing.T) {
	c := NewUpstreamClient(false, 600*time.Second, 5*time.Second, 10*time.Second, nil)
	tr, ok := c.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport", c.httpClient.Transport)
	}
	if got := tr.ResponseHeaderTimeout; got != 600*time.Second {
		t.Errorf("ResponseHeaderTimeout = %v, want 600s", got)
	}
}

// TestNewUpstreamClient_ZeroHeaderTimeout keeps the zero-value path explicit:
// a caller passing 0 must produce a transport whose ResponseHeaderTimeout is
// also 0 (no header-phase bound), rather than silently substituting a default.
func TestNewUpstreamClient_ZeroHeaderTimeout(t *testing.T) {
	c := NewUpstreamClient(false, 0, 5*time.Second, 10*time.Second, nil)
	tr, ok := c.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport", c.httpClient.Transport)
	}
	if got := tr.ResponseHeaderTimeout; got != 0 {
		t.Errorf("ResponseHeaderTimeout = %v, want 0", got)
	}
}

// TestNewUpstreamClient_SetsTLSHandshakeTimeout verifies the tlsHandshake
// argument lands on the SSRF-safe transport's TLSHandshakeTimeout, bounding
// the TLS handshake independently of the TCP dial and per-attempt context.
func TestNewUpstreamClient_SetsTLSHandshakeTimeout(t *testing.T) {
	c := NewUpstreamClient(false, 0, 5*time.Second, 10*time.Second, nil)
	tr, ok := c.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport", c.httpClient.Transport)
	}
	if got := tr.TLSHandshakeTimeout; got != 10*time.Second {
		t.Errorf("TLSHandshakeTimeout = %v, want 10s", got)
	}
}

// Check gateway wiring here; safehttp tests the actual connection deadlines.
func TestNewUpstreamClient_ForwardsConnectTimeout(t *testing.T) {
	const budget = 150 * time.Millisecond
	var observed time.Duration
	tr := &http.Transport{}
	c := newUpstreamClient(false, 0, budget, 10*time.Second, nil,
		func(_ bool, connect, _ time.Duration, _ safehttp.ProxyResolver) *http.Transport {
			observed = connect
			return tr
		})
	if c.httpClient.Transport != tr || observed != budget {
		t.Fatalf("upstream transport must receive the connect timeout: got %v, want %v", observed, budget)
	}
}
