package genieacs

import (
	"net/netip"

	"context"
	"errors"
	"github.com/airing-labs/valreta/internal/egress"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airing-labs/valreta/internal/circuit"
)

// AT-09 (client): projection query, singleflight dedup, 30s TTL cache, and circuit breaker.
func TestAT09_ClientProjectionSingleflightAndBreaker(t *testing.T) {
	var hits atomic.Int32
	var gotProjection string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotProjection = r.URL.Query().Get("projection")
		// Small delay so concurrent callers hit singleflight simultaneously.
		time.Sleep(40 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{
			"_id":"dev_001",
			"_lastInform":"` + time.Now().UTC().Format(time.RFC3339) + `",
			"_deviceId":{"SerialNumber":"ZTEGC12345","ProductClass":"F609"},
			"VirtualParameters":{
				"pppoeUsername":{"_value":"budi@example.net"},
				"RXPower":{"_value":-19.45},
				"TXPower":{"_value":2.1},
				"temperature":{"_value":44.5}
			},
			"InternetGatewayDevice":{
				"DeviceInfo":{"UpTime":{"_value":3600}},
				"LANDevice":{"1":{"WLANConfiguration":{"1":{"SSID":{"_value":"EXAMPLE-BUDI"}}}}}
			}
		}]`))
	}))
	defer srv.Close()

	client := NewClient()
	client.Egress = testEgress()
	client.CacheTTL = 5 * time.Second
	ep := Endpoint{ID: "acs_1", BaseURL: srv.URL}

	// 8 concurrent calls without prior cache -> singleflight must collapse into 1 HTTP hit.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := client.GetCPEByPPPoE(context.Background(), ep, "budi@example.net")
			if err != nil {
				errs <- err
				return
			}
			if st.DeviceID != "dev_001" || st.RxPowerDBM == nil || *st.RxPowerDBM != -19.45 || st.SSID != "EXAMPLE-BUDI" {
				errs <- errors.New("unexpected parsed CPEStatus")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected singleflight 1 HTTP hit, got %d", hits.Load())
	}
	if !strings.Contains(gotProjection, "_lastInform") || !strings.Contains(gotProjection, "VirtualParameters") {
		t.Fatalf("expected projection query param, got %q", gotProjection)
	}

	// Next call hits TTL cache (still 1 HTTP hit, Cached=true).
	cached, err := client.GetCPEByPPPoE(context.Background(), ep, "budi@example.net")
	if err != nil || !cached.Cached || hits.Load() != 1 {
		t.Fatalf("expected cached hit without upstream call, err=%v cached=%v hits=%d", err, cached.Cached, hits.Load())
	}

	// Circuit breaker on slow/broken endpoint.
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	slowClient := &Client{
		Timeout: 40 * time.Millisecond, Egress: testEgress(),
		Breaker:  circuit.NewBreaker(3, 5*time.Second),
		CacheTTL: 0,
		cache:    make(map[string]cacheEntry),
	}
	slowEP := Endpoint{ID: "acs_slow", BaseURL: slowSrv.URL}
	for i := 0; i < 3; i++ {
		if _, err := slowClient.GetCPEByPPPoE(context.Background(), slowEP, "user@example.net"); err == nil {
			t.Fatalf("expected timeout error on attempt %d", i+1)
		}
	}
	start := time.Now()
	_, err = slowClient.GetCPEByPPPoE(context.Background(), slowEP, "user@example.net")
	if !errors.Is(err, ErrCircuitOpen) || time.Since(start) > 30*time.Millisecond {
		t.Fatalf("expected fast ErrCircuitOpen, got err=%v elapsed=%v", err, time.Since(start))
	}
}

func testEgress() *egress.Config {
	return &egress.Config{LocalAddrs: []netip.Addr{}, TestAllow: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}
}
