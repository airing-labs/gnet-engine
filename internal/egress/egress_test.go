package egress_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/airing-labs/valreta/internal/egress"
)

type fakeResolver struct {
	answers [][]netip.Addr
	err     error
	calls   int
}

func (f *fakeResolver) Lookup(_ context.Context, _ string) ([]netip.Addr, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	i := f.calls - 1
	if i >= len(f.answers) {
		i = len(f.answers) - 1
	}
	return f.answers[i], nil
}

func ips(s ...string) []netip.Addr {
	out := make([]netip.Addr, len(s))
	for i, v := range s {
		out[i] = netip.MustParseAddr(v)
	}
	return out
}

func policy(cfg egress.Config, tenant string) egress.Policy {
	if cfg.LocalAddrs == nil {
		cfg.LocalAddrs = []netip.Addr{}
	}
	return cfg.Policy(tenant)
}

func TestMixedDNSDeniedAndResolveOnce(t *testing.T) {
	r := &fakeResolver{answers: [][]netip.Addr{ips("1.2.3.4", "10.0.0.5"), ips("1.2.3.4")}}
	p := policy(egress.Config{Resolver: r}, "t1")
	if _, err := p.Resolve(context.Background(), "router.example.net", egress.Options{}); !errors.Is(err, egress.ErrDenied) {
		t.Fatalf("mixed err=%v", err)
	}
	r2 := &fakeResolver{answers: [][]netip.Addr{ips("1.2.3.4"), ips("127.0.0.1")}}
	p2 := policy(egress.Config{Resolver: r2}, "t1")
	tgt, err := p2.Resolve(context.Background(), "router.example.net", egress.Options{})
	if err != nil || r2.calls != 1 || tgt.IPs[0].String() != "1.2.3.4" {
		t.Fatalf("tgt=%v err=%v calls=%d", tgt, err, r2.calls)
	}
}

func TestNeverRangesAndEmbedded(t *testing.T) {
	p := policy(egress.Config{}, "t1")
	for _, h := range []string{"127.0.0.1", "169.254.169.254", "192.0.2.1", "224.0.0.1", "::1", "fe80::1", "2001:db8::1", "2001::1", "::ffff:127.0.0.1", "2002:7f00:1::1", "64:ff9b::7f00:1", "::127.0.0.1", "fec0::1", "ff02::1", "4000::1", "fd20:ce::254", "100.100.100.200", "168.63.129.16"} {
		if _, err := p.Resolve(context.Background(), h, egress.Options{}); !errors.Is(err, egress.ErrDenied) {
			t.Errorf("%s err=%v want denied", h, err)
		}
	}
	if _, err := p.Resolve(context.Background(), "2606:4700:4700::1111", egress.Options{}); err != nil {
		t.Errorf("public v6 err=%v", err)
	}
}

func TestPrivateAllowPerTenantAndMetadataUnderAllow(t *testing.T) {
	allow, err := egress.ParseAllow("t1=10.20.30.0/24,100.64.0.0/10,fc00::/7")
	if err != nil {
		t.Fatal(err)
	}
	cfg := egress.Config{Allow: allow}
	if _, err := policy(cfg, "t1").Resolve(context.Background(), "10.20.30.5", egress.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := policy(cfg, "t2").Resolve(context.Background(), "10.20.30.5", egress.Options{}); !errors.Is(err, egress.ErrDenied) {
		t.Fatalf("tenant lain err=%v", err)
	}
	for _, h := range []string{"100.100.100.200", "fd00:ec2::254", "fd20:ce::254"} {
		if _, err := policy(cfg, "t1").Resolve(context.Background(), h, egress.Options{}); !errors.Is(err, egress.ErrDenied) {
			t.Errorf("metadata %s err=%v", h, err)
		}
	}
	if _, err := egress.ParseAllow("t1=127.0.0.0/8"); err == nil {
		t.Fatal("overlap never harus gagal")
	}
	if _, err := egress.ParseAllow("*=10.0.0.0/8"); err == nil {
		t.Fatal("wildcard harus gagal")
	}
	if _, err := egress.ParseAllow("t1=10.20.30.0/24"); err != nil {
		t.Fatal(err)
	}
}

func TestOwnAddressExactOnly(t *testing.T) {
	allow, _ := egress.ParseAllow("t1=1.2.3.0/24")
	cfg := egress.Config{Allow: allow, LocalAddrs: ips("1.2.3.4")}
	if _, err := cfg.Policy("t1").Resolve(context.Background(), "1.2.3.4", egress.Options{}); !errors.Is(err, egress.ErrDenied) {
		t.Fatalf("izin lebar err=%v", err)
	}
	allow2, _ := egress.ParseAllow("t1=1.2.3.4/32")
	cfg.Allow = allow2
	if _, err := cfg.Policy("t1").Resolve(context.Background(), "1.2.3.4", egress.Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestPlainProductionRules(t *testing.T) {
	cfg := egress.Config{Production: true}
	if _, err := policy(cfg, "t1").Resolve(context.Background(), "1.2.3.4", egress.Options{Plain: true, PlainKind: "acs"}); !errors.Is(err, egress.ErrDenied) {
		t.Fatalf("acs polos publik err=%v", err)
	}
	cfg.AllowPlainMikrotik = true
	if _, err := policy(cfg, "t1").Resolve(context.Background(), "1.2.3.4", egress.Options{Plain: true, PlainKind: "mikrotik"}); !errors.Is(err, egress.ErrDenied) {
		t.Fatalf("mikrotik flag tanpa izin err=%v", err)
	}
	allow, _ := egress.ParseAllow("t1=1.2.3.4/32")
	cfg.Allow = allow
	if _, err := policy(cfg, "t1").Resolve(context.Background(), "1.2.3.4", egress.Options{Plain: true, PlainKind: "mikrotik"}); err != nil {
		t.Fatal(err)
	}
}

func TestNoProxyNoRedirectAndTenantIsolation(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "/ok", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, "127.0.0.1:"+port)
	}
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	allow, _ := egress.ParseAllow("tA=10.20.30.0/24")
	cfg := egress.Config{Allow: allow, Dial: dial, LocalAddrs: []netip.Addr{}}
	tgt, err := cfg.Policy("tA").Resolve(context.Background(), "10.20.30.5", egress.Options{})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tgt.HTTPClient(0).Get("http://10.20.30.5:" + port + "/redir")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	tgt.Close()
	if resp.StatusCode != http.StatusFound || hits != 1 {
		t.Fatalf("redirect diikuti status=%d hits=%d", resp.StatusCode, hits)
	}
	if _, err := cfg.Policy("tB").Resolve(context.Background(), "10.20.30.5", egress.Options{}); !errors.Is(err, egress.ErrDenied) {
		t.Fatalf("tenant B sesudah A err=%v", err)
	}
}

func TestErrorCodesNoIPAndListStatusNoDNS(t *testing.T) {
	r := &fakeResolver{err: errors.New("dial udp 10.9.9.9:53 refused")}
	p := policy(egress.Config{Resolver: r}, "t1")
	_, err := p.Resolve(context.Background(), "router.example.net", egress.Options{})
	if !errors.Is(err, egress.ErrDNS) || strings.Contains(err.Error(), "10.9.9.9") {
		t.Fatalf("dns err=%v", err)
	}
	if got := p.ListStatus("router.example.net", egress.Options{}, false); got != "diperiksa_saat_menyambung" || r.calls != 1 {
		t.Fatalf("list=%s calls=%d", got, r.calls)
	}
	if got := p.ListStatus("10.0.0.5", egress.Options{}, false); got != "alamat_ditolak" {
		t.Fatalf("list literal=%s", got)
	}
	if got := p.ListStatus("1.2.3.4", egress.Options{}, false); got != "siap" {
		t.Fatalf("list publik=%s", got)
	}
}
