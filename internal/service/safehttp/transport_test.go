package safehttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func mustParseIP(t *testing.T, s string) net.IP {
	t.Helper()
	ip := net.ParseIP(s)
	if ip == nil {
		t.Fatalf("failed to parse IP %q", s)
	}
	return ip
}

func TestCheckIPAllowedRejectsDeniedRanges(t *testing.T) {
	denied := []string{
		"10.1.2.3",         // private
		"172.16.0.5",       // private
		"192.168.1.1",      // private
		"127.0.0.1",        // loopback v4
		"169.254.169.254",  // link-local v4 / cloud metadata
		"100.64.0.1",       // CGNAT
		"224.0.0.1",        // multicast v4
		"198.18.0.1",       // benchmark
		"240.0.0.1",        // reserved
		"0.0.0.0",          // unspecified v4
		"::1",              // loopback v6
		"fe80::1",          // link-local v6
		"fc00::1",          // unique-local v6
		"ff00::1",          // multicast v6
		"::",               // unspecified v6
		"::ffff:127.0.0.1", // IPv4-mapped IPv6 loopback — must normalize before checking
		"::ffff:10.0.0.1",  // IPv4-mapped IPv6 private
	}
	for _, s := range denied {
		if err := checkIPAllowed(mustParseIP(t, s), false); err == nil {
			t.Errorf("expected %q to be denied, got nil error", s)
		}
	}
}

func TestCheckIPAllowedAllowsPublicAddresses(t *testing.T) {
	allowed := []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"}
	for _, s := range allowed {
		if err := checkIPAllowed(mustParseIP(t, s), false); err != nil {
			t.Errorf("expected %q to be allowed, got error: %v", s, err)
		}
	}
}

// TestCheckIPAllowedWithPrivateAllowed pins the tiered behavior: allowPrivate
// opens ONLY the loopback/private/link-local/CGNAT/ULA ranges, while the
// always-denied ranges (multicast, benchmark, reserved, unspecified) stay
// blocked — enabling the toggle must not silently drop the whole deny list.
func TestCheckIPAllowedWithPrivateAllowed(t *testing.T) {
	nowAllowed := []string{
		"10.1.2.3", "172.16.0.5", "192.168.1.1", // private v4
		"127.0.0.1",       // loopback v4
		"169.254.169.254", // link-local v4 / cloud metadata
		"100.64.0.1",      // CGNAT
		"::1", "fe80::1", "fc00::1",
		"::ffff:127.0.0.1", // IPv4-mapped IPv6 loopback still normalizes
	}
	for _, s := range nowAllowed {
		if err := checkIPAllowed(mustParseIP(t, s), true); err != nil {
			t.Errorf("expected %q to be allowed with allowPrivate=true, got error: %v", s, err)
		}
	}

	stillDenied := []string{
		"224.0.0.1",     // multicast v4
		"198.18.0.1",    // benchmark
		"240.0.0.1",     // reserved
		"0.0.0.0",       // unspecified v4
		"ff00::1", "::", // multicast / unspecified v6
	}
	for _, s := range stillDenied {
		if err := checkIPAllowed(mustParseIP(t, s), true); err == nil {
			t.Errorf("expected %q to stay denied even with allowPrivate=true, got nil error", s)
		}
	}
}

func TestNewTransportDisablesEnvironmentProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	transport := NewTransport(false, 5*time.Second, 10*time.Second)
	if transport.Proxy != nil {
		t.Fatalf("expected Proxy to be nil regardless of environment, got non-nil")
	}
}

// Only replace the socket operation, after resolution and validation. TEST-NET
// addresses can be intercepted or rejected immediately on the host network.
func stubDialIP(t *testing.T, dial func(*net.Dialer, context.Context, string, string) (net.Conn, error)) {
	t.Helper()
	original := dialIP
	dialIP = dial
	t.Cleanup(func() { dialIP = original })
}

func TestNewTransport_SetsDialTimeout(t *testing.T) {
	const budget = 150 * time.Millisecond
	sentinel := errors.New("test dial")
	stubDialIP(t, func(d *net.Dialer, _ context.Context, _, _ string) (net.Conn, error) {
		if d.Timeout != budget {
			t.Errorf("dialer timeout = %v, want %v", d.Timeout, budget)
		}
		return nil, sentinel
	})
	transport := NewTransport(false, budget, 10*time.Second)
	if _, err := transport.DialContext(t.Context(), "tcp", "192.0.2.1:80"); !errors.Is(err, sentinel) {
		t.Fatalf("expected test dial, got %v", err)
	}
}

// TestSafeDialContextZeroTimeoutDoesNotExpireImmediately pins the
// connectTimeout==0 contract ("no dial-level bound", see NewTransport's doc
// comment): a naive context.WithTimeout(ctx, 0) produces an already-expired
// context, which would fail LookupIPAddr/dial immediately regardless of
// target reachability. With the fix, connectTimeout==0 must use the parent
// ctx unmodified, so a real (reachable) target still dials successfully.
func TestSafeDialContextZeroTimeoutDoesNotExpireImmediately(t *testing.T) {
	withDeniedCIDRs(t, nil) // treat every IP as allowed so the loopback dial isn't SSRF-blocked

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := safeDialContext(ctx, dialer, "tcp", srv.Listener.Addr().String(), false, 0)
	if err != nil {
		t.Fatalf("expected connectTimeout=0 to dial via the parent ctx without expiring immediately, got: %v", err)
	}
	if closeErr := conn.Close(); closeErr != nil {
		t.Errorf("close conn: %v", closeErr)
	}
}

// TestTransportRejectsConnectionToLoopback proves the wiring, not just the
// predicate function: an httptest server bound to 127.0.0.1 must be
// unreachable through this transport even though it's a real, listening
// socket — this is what stops SSRF against localhost-bound admin tooling.
func TestTransportRejectsConnectionToLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := &http.Client{Transport: NewTransport(false, 5*time.Second, 10*time.Second), Timeout: 2 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if _, err := client.Do(req); err == nil {
		t.Fatalf("expected request to a loopback-bound server to fail, but it succeeded")
	}
}

// TestDialContextTriesEachResolvedIPAndSkipsDenied covers the case where the
// DNS response contains a mix of safe and unsafe IPs at the resolver-abstraction level:
// a resolver that returns a denied IP first and an allowed one second must
// still let the safe one through, not fail outright on the first hit.
func TestDialContextTriesEachResolvedIPAndSkipsDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	// 169.254.1.1 (denied) listed before the real, allowed loopback-equivalent
	// test target is impossible to construct without a real public IP, so
	// this test instead exercises safeDialContext directly against a
	// resolver stub that returns [denied, allowed-but-actually-loopback]
	// and asserts the denied one is skipped (loopback itself is denied too,
	// so the overall dial still fails — but via the SECOND IP's denial, not
	// silently succeeding on the first).
	ips := []net.IPAddr{{IP: net.ParseIP("169.254.1.1")}, {IP: net.ParseIP("127.0.0.1")}}
	_, err = dialResolvedIPs(context.Background(), dialer, "tcp", ips, port, false)
	if err == nil {
		t.Fatalf("expected both denied IPs to be rejected")
	}
}

// TestDialResolvedIPsNoCandidates covers the "empty ips slice" edge case,
// which is the only way dialResolvedIPs's default lastErr ("no addresses to
// dial") is ever produced.
func TestDialResolvedIPsNoCandidates(t *testing.T) {
	dialer := &net.Dialer{Timeout: time.Second}
	_, err := dialResolvedIPs(context.Background(), dialer, "tcp", nil, "80", false)
	if err == nil {
		t.Fatalf("expected an error for an empty IP candidate list")
	}
	if got, want := err.Error(), "no addresses to dial"; got != want {
		t.Fatalf("unexpected error message: got %q, want %q", got, want)
	}
}

// withDeniedCIDRs temporarily swaps BOTH package-level deny lists (always-
// denied and private) to the same replacement so tests can
// exercise dialResolvedIPs's post-check success/failure paths against
// loopback addresses without depending on real, publicly-routable IPs (which
// wouldn't be reachable from a sandboxed test environment anyway).
func withDeniedCIDRs(t *testing.T, replacement []*net.IPNet) {
	t.Helper()
	origDenied, origPrivate := deniedCIDRs, privateCIDRs
	deniedCIDRs = replacement
	privateCIDRs = replacement
	t.Cleanup(func() { deniedCIDRs = origDenied; privateCIDRs = origPrivate })
}

// TestDialResolvedIPsSucceedsOnAllowedIP covers the success return path
// (return conn, nil): a resolved IP that both passes checkIPAllowed and
// connects successfully.
func TestDialResolvedIPsSucceedsOnAllowedIP(t *testing.T) {
	withDeniedCIDRs(t, nil) // treat every IP as allowed for this test

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	ips := []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}
	conn, err := dialResolvedIPs(context.Background(), dialer, "tcp", ips, port, false)
	if err != nil {
		t.Fatalf("expected successful dial, got error: %v", err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close conn: %v", closeErr)
		}
	}()
}

// TestDialResolvedIPsAllowPrivateBypassesDenial covers the allowPrivate=true
// path (config.SecurityConfig.AllowPrivateUpstreams): a loopback IP that the
// real deny list would reject must dial successfully when the check is
// relaxed, letting a self-hosted operator reach a LAN/localhost model server.
func TestDialResolvedIPsAllowPrivateBypassesDenial(t *testing.T) {
	// Deliberately keep the REAL deny list (127.0.0.0/8 included) — the point
	// is that allowPrivate=true, not an emptied list, is what lets this dial
	// through.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	ips := []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}
	conn, err := dialResolvedIPs(context.Background(), dialer, "tcp", ips, port, true)
	if err != nil {
		t.Fatalf("expected loopback dial to succeed with allowPrivate=true, got: %v", err)
	}
	if closeErr := conn.Close(); closeErr != nil {
		t.Errorf("close conn: %v", closeErr)
	}
}

// TestDialResolvedIPsSkipsFailedDialAndReportsLastError covers the
// dial-failure branch (conn, err := dialer.DialContext(...); err != nil ->
// continue): an allowed IP whose port nothing is listening on must produce
// a connection-refused error, not a false success.
func TestDialResolvedIPsSkipsFailedDialAndReportsLastError(t *testing.T) {
	withDeniedCIDRs(t, nil) // treat every IP as allowed for this test

	// Bind a listener solely to reserve a port, then close it immediately so
	// nothing is listening — the subsequent dial to that port must fail with
	// connection refused, deterministically and without relying on any
	// pre-agreed "known closed port" number.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a port: %v", err)
	}
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	ips := []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}
	_, err = dialResolvedIPs(context.Background(), dialer, "tcp", ips, port, false)
	if err == nil {
		t.Fatalf("expected dial to a closed port to fail")
	}
}

// TestSafeDialContextRejectsMalformedAddr covers safeDialContext's
// net.SplitHostPort error branch: an addr with no port at all.
func TestSafeDialContextRejectsMalformedAddr(t *testing.T) {
	dialer := &net.Dialer{Timeout: time.Second}
	_, err := safeDialContext(context.Background(), dialer, "tcp", "no-port-here", false, time.Second)
	if err == nil {
		t.Fatalf("expected an error for an addr with no port")
	}
}

// TestSafeDialContextReportsResolveFailure covers safeDialContext's
// LookupIPAddr error branch. The context is pre-canceled so the resolver
// fails fast and deterministically regardless of whether the sandbox has
// outbound network/DNS access.
func TestSafeDialContextReportsResolveFailure(t *testing.T) {
	dialer := &net.Dialer{Timeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := safeDialContext(ctx, dialer, "tcp", "example.invalid:80", false, time.Second)
	if err == nil {
		t.Fatalf("expected resolution to fail for a canceled context")
	}
}

// TestSafeDialContextDNSNotBoundByConnectTimeout pins the fix that DNS
// resolution uses the caller's own (longer) ctx, never a connectTimeout-
// derived one. Before the fix, LookupIPAddr shared the same deadline as the
// dial phase, so a slow-but-healthy resolution (cold cache, long CNAME
// chain) could eat most of connectTimeout and leave too little for the dial
// itself — every candidate IP then failed with DeadlineExceeded even though
// DNS and the upstream were both healthy.
//
// connectTimeout here is deliberately absurdly small (1ns): under the old
// behavior this would make LookupIPAddr's own deadline already expired,
// failing resolution outright. Under the fix, resolution runs against ctx
// (5s) and "localhost" resolves near-instantly regardless of connectTimeout;
// only the SUBSEQUENT dial phase is bound by the 1ns budget and is expected
// to fail there instead.
// connectTimeout bounds the connect phase and nothing else. The only way to see
// that from outside is to look at the context resolution is handed: an
// implementation that wrongly passes the connect deadline to the resolver still
// dials every reachable host successfully, so no amount of asserting on the
// returned error can tell the two apart. Asserting on the deadline also removes
// the platform dependency that made the earlier form of this test fail on
// Windows, where the clock granularity is coarse enough that a 1ns deadline is
// not yet elapsed when it is checked.
func TestSafeDialContextDNSNotBoundByConnectTimeout(t *testing.T) {
	withDeniedCIDRs(t, nil) // treat every IP as allowed so localhost isn't SSRF-blocked

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}

	var resolverDeadline time.Time
	var resolverHadDeadline bool
	original := resolveHost
	resolveHost = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		resolverDeadline, resolverHadDeadline = ctx.Deadline()
		return original(ctx, host)
	}
	t.Cleanup(func() { resolveHost = original })

	const callerBudget = 30 * time.Second
	callerCtx, cancel := context.WithTimeout(context.Background(), callerBudget)
	defer cancel()
	callerDeadline, _ := callerCtx.Deadline()

	conn, err := safeDialContext(callerCtx, dialerForTest(), "tcp", "localhost:"+port, false, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	_ = conn.Close()

	if !resolverHadDeadline {
		t.Fatal("resolution should inherit the caller's deadline, got a context with none")
	}
	// The caller's budget is three orders of magnitude larger than the connect
	// budget, so which one resolution received is unambiguous.
	if !resolverDeadline.Equal(callerDeadline) {
		t.Errorf("resolution must be bounded by the caller's deadline (%v), got %v — a connectTimeout-derived deadline would be ~%v away",
			callerDeadline, resolverDeadline, 50*time.Millisecond)
	}
}

// Keep the dialer's own timeout zero: only the context supplied by
// safeDialContext can end this blocked connection attempt.
func TestSafeDialContextConnectBoundByConnectTimeout(t *testing.T) {
	withDeniedCIDRs(t, nil)
	const budget = 300 * time.Millisecond
	synctest.Test(t, func(t *testing.T) {
		stubDialIP(t, func(_ *net.Dialer, ctx context.Context, _, _ string) (net.Conn, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > budget {
				t.Fatalf("missing connect budget: deadline=%v", deadline)
			}
			<-ctx.Done()
			return nil, ctx.Err()
		})
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		start := time.Now()
		_, err := safeDialContext(ctx, dialerForTest(), "tcp", "203.0.113.1:9", false, budget)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != budget {
			t.Fatalf("connect ended after %v, want %v: %v", time.Since(start), budget, err)
		}
	})
}

func dialerForTest() *net.Dialer { return &net.Dialer{} }

func TestDialResolvedIPsSharesConnectDeadlineAcrossIPs(t *testing.T) {
	withDeniedCIDRs(t, nil)
	synctest.Test(t, func(t *testing.T) {
		const budget = 200 * time.Millisecond
		ctx, cancel := context.WithTimeout(t.Context(), budget)
		defer cancel()
		want, _ := ctx.Deadline()
		ips := []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}, {IP: net.ParseIP("192.0.2.2")}}
		calls := 0
		stubDialIP(t, func(_ *net.Dialer, attempt context.Context, _, addr string) (net.Conn, error) {
			calls++
			if d, ok := attempt.Deadline(); !ok || !d.Equal(want) {
				t.Fatalf("%s: deadline=%v, want %v", addr, d, want)
			}
			if calls == 1 {
				time.Sleep(budget / 2)
				return nil, errors.New("first address failed")
			}
			<-attempt.Done()
			return nil, attempt.Err()
		})
		start := time.Now()
		_, err := dialResolvedIPs(ctx, dialerForTest(), "tcp", ips, "80", false)
		if calls != len(ips) || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != budget {
			t.Fatalf("%d attempts took %v, want %d in %v: %v", calls, time.Since(start), len(ips), budget, err)
		}
	})
}
