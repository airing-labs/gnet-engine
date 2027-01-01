package mikrotik

import (
	"net/netip"

	"context"
	"errors"
	"github.com/airing-labs/valreta/internal/egress"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func parseTestServerHostPort(t *testing.T, rawURL string) (string, int) {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	h, p, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}
	port, _ := strconv.Atoi(p)
	return h, port
}

// AT-06: Router timeout opens circuit breaker after threshold, failing fast on 4th call
// without blocking healthy routers, and recovers after cooldown.
func TestAT06_MikrotikCircuitBreaker(t *testing.T) {
	var slowCalls atomic.Int32
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowCalls.Add(1)
		time.Sleep(250 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	var patchCalled atomic.Bool
	var kickCalled atomic.Bool
	healthySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/ppp/secret":
			_, _ = w.Write([]byte(`[{".id":"*1A"}]`))
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/ppp/secret/*1A":
			patchCalled.Store(true)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/ppp/active":
			_, _ = w.Write([]byte(`[{".id":"*F1"}]`))
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/ppp/active/*F1":
			kickCalled.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer healthySrv.Close()

	slowHost, slowPort := parseTestServerHostPort(t, slowSrv.URL)
	okHost, okPort := parseTestServerHostPort(t, healthySrv.URL)

	client := &Client{
		Scheme:  "http",
		Timeout: 80 * time.Millisecond, Egress: testEgress(),
		Breaker: NewCircuitBreaker(3, 120*time.Millisecond),
	}

	slowTarget := RouterTarget{ID: "rtr_slow", Host: slowHost, APIPort: slowPort, Username: "u", Password: "p"}
	okTarget := RouterTarget{ID: "rtr_ok", Host: okHost, APIPort: okPort, Username: "u", Password: "p"}

	// 3 consecutive timeouts trip the breaker for rtr_slow.
	for i := 0; i < 3; i++ {
		if err := client.Isolate(context.Background(), slowTarget, "budi@example.net", "ISOLIR"); err == nil {
			t.Fatalf("expected timeout error on attempt %d", i+1)
		}
	}

	// 4th call must fail fast with ErrCircuitOpen (<50ms) and not hit slowSrv.
	callsBefore := slowCalls.Load()
	start := time.Now()
	err := client.Isolate(context.Background(), slowTarget, "budi@example.net", "ISOLIR")
	elapsed := time.Since(start)
	if !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected ErrCircuitOpen, got %v", err)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("expected fast fail (<50ms), took %v", elapsed)
	}
	if slowCalls.Load() != callsBefore {
		t.Fatalf("circuit open should not hit remote router")
	}

	// Healthy router rtr_ok must remain unaffected and complete patch + kick.
	if err := client.Unisolate(context.Background(), okTarget, "siti@example.net", "30M"); err != nil {
		t.Fatalf("healthy router failed: %v", err)
	}
	if !patchCalled.Load() || !kickCalled.Load() {
		t.Fatalf("expected patch (%v) and kick (%v) on healthy router", patchCalled.Load(), kickCalled.Load())
	}

	// After cooldown expires, breaker permits probe attempt again.
	time.Sleep(140 * time.Millisecond)
	_ = client.Isolate(context.Background(), slowTarget, "budi@example.net", "ISOLIR")
	if slowCalls.Load() <= callsBefore {
		t.Fatalf("expected half-open probe after cooldown")
	}
}

func testEgress() *egress.Config {
	return &egress.Config{LocalAddrs: []netip.Addr{}, TestAllow: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}
}
