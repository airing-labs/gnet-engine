// Package egress is the single outbound gate to tenant devices
// (SPEC V0.3): one DNS resolution per operation, every resolved IP
// checked against the tenant policy, connections only to checked IPs,
// per-operation HTTP transport, and fixed error codes that never carry
// resolved IPs.
package egress

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Fixed error codes. Their text is safe for tenant responses and
// last_error: no resolved IP, no DNS server address, no allow contents.
var (
	ErrDenied  = errors.New("alamat_ditolak")
	ErrDNS     = errors.New("dns_gagal")
	ErrConnect = errors.New("koneksi_gagal")
	ErrTLS     = errors.New("tls_gagal")
	ErrTimeout = errors.New("waktu_habis")
)

// Code returns the fixed code for an egress error, or "".
func Code(err error) string {
	for _, e := range []error{ErrDenied, ErrDNS, ErrConnect, ErrTLS, ErrTimeout} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return ""
}

// Sanitize maps a transport error to a fixed code, dropping the
// original text (which carries destination and DNS server IPs).
func Sanitize(err error) error {
	if err == nil {
		return nil
	}
	if Code(err) != "" {
		return err
	}
	var certErr *tls.CertificateVerificationError
	var x509Err x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	if errors.As(err, &certErr) || errors.As(err, &x509Err) || errors.As(err, &hostErr) {
		return ErrTLS
	}
	if strings.Contains(err.Error(), "tls:") || strings.Contains(err.Error(), "certificate") {
		return ErrTLS
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.Timeout() {
			return ErrTimeout
		}
		return ErrDNS
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrTimeout
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	return ErrConnect
}

// Resolver resolves a hostname to IPs. Injected in tests.
type Resolver interface {
	Lookup(ctx context.Context, host string) ([]netip.Addr, error)
}

type systemResolver struct{}

func (systemResolver) Lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if ip, ok := netip.AddrFromSlice(a.IP); ok {
			out = append(out, ip)
		}
	}
	return out, nil
}

// DialFunc opens one TCP connection. Injected in tests.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Config is the server-operator egress configuration shared by all
// tenants; Allow entries are per tenant. TestAllow, Resolver, Dial and
// LocalAddrs are code-injected for tests and never read from the
// environment.
type Config struct {
	Allow              map[string][]netip.Prefix
	Production         bool
	AllowPlainMikrotik bool
	Resolver           Resolver
	Dial               DialFunc
	LocalAddrs         []netip.Addr // nil = read host interfaces
	TestAllow          []netip.Prefix
}

// Policy returns the egress policy for one tenant.
func (c Config) Policy(tenantID string) Policy { return Policy{cfg: c, TenantID: tenantID} }

// Policy is one tenant's egress policy.
type Policy struct {
	cfg      Config
	TenantID string
}

// Options describes the connection being resolved.
type Options struct {
	Plain     bool   // credentials would travel without TLS
	PlainKind string // "mikrotik" | "acs" | "telnet"
}

var neverPrefixes = mustPrefixes(
	"0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "192.0.0.0/24",
	"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "198.18.0.0/15",
	"224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "64:ff9b:1::/48", "100::/64", "2001::/32",
	"2001:db8::/32", "2001:2::/48", "2001:20::/28", "3fff::/20",
	"fec0::/10", "fe80::/10", "ff00::/8",
)

var privatePrefixes = mustPrefixes(
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "fc00::/7",
)

// Single metadata addresses are denied even when an operator allow
// entry covers their parent range.
var metadataAddrs = map[netip.Addr]bool{}

func init() {
	for _, s := range []string{"169.254.169.254", "169.254.170.2", "100.100.100.200", "168.63.129.16", "fd00:ec2::254", "fd20:ce::254"} {
		metadataAddrs[netip.MustParseAddr(s)] = true
	}
}

func mustPrefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// ParseAllow parses VALRETA_EGRESS_ALLOW:
// tenant=prefix[,prefix...][;tenant=prefix...]. Wildcards and entries
// overlapping the never-allowed table are refused.
func ParseAllow(s string) (map[string][]netip.Prefix, error) {
	out := map[string][]netip.Prefix{}
	s = strings.TrimSpace(s)
	if s == "" {
		return out, nil
	}
	for _, entry := range strings.Split(s, ";") {
		tenant, list, ok := strings.Cut(strings.TrimSpace(entry), "=")
		tenant = strings.TrimSpace(tenant)
		if !ok || tenant == "" || tenant == "*" || strings.ContainsAny(tenant, "* \t") {
			return nil, fmt.Errorf("VALRETA_EGRESS_ALLOW: entri tenant tidak sah %q", entry)
		}
		for _, p := range strings.Split(list, ",") {
			prefix, err := netip.ParsePrefix(strings.TrimSpace(p))
			if err != nil {
				return nil, fmt.Errorf("VALRETA_EGRESS_ALLOW: prefix tidak sah %q", p)
			}
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()).Masked()
			for _, never := range neverPrefixes {
				if prefixesOverlap(prefix, never) {
					return nil, fmt.Errorf("VALRETA_EGRESS_ALLOW: %s tumpang tindih rentang yang tidak pernah diizinkan", prefix)
				}
			}
			out[tenant] = append(out[tenant], prefix)
		}
	}
	return out, nil
}

func prefixesOverlap(a, b netip.Prefix) bool {
	if a.Addr().Is4() != b.Addr().Is4() {
		return false
	}
	return a.Contains(b.Addr()) || b.Contains(a.Addr())
}

// effective returns the address policy is judged on: IPv4-mapped,
// 6to4, NAT64 and IPv4-compatible forms are judged by the embedded
// IPv4 address.
func effective(ip netip.Addr) netip.Addr {
	ip = ip.Unmap()
	if ip.Is4() {
		return ip
	}
	b := ip.As16()
	switch {
	case b[0] == 0x20 && b[1] == 0x02: // 6to4 2002::/16
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]})
	case ip.Is6() && netip.MustParsePrefix("64:ff9b::/96").Contains(ip),
		ip.Is6() && netip.MustParsePrefix("64:ff9b:1::/48").Contains(ip):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
	case netip.MustParsePrefix("::/96").Contains(ip):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
	}
	return ip
}

func (p Policy) allowPrefixes() []netip.Prefix { return p.cfg.Allow[p.TenantID] }

func (p Policy) covered(ip netip.Addr) bool {
	for _, prefix := range p.allowPrefixes() {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (p Policy) coveredExact(ip netip.Addr) bool {
	for _, prefix := range p.allowPrefixes() {
		if prefix.Bits() == ip.BitLen() && prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (p Policy) localAddrs() []netip.Addr {
	if p.cfg.LocalAddrs != nil {
		return p.cfg.LocalAddrs
	}
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, a := range ifaces {
		if ipnet, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(ipnet.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out
}

// check judges one resolved IP. It returns ErrDenied or nil.
func (p Policy) check(raw netip.Addr, opt Options) error {
	ip := effective(raw)
	for _, prefix := range p.cfg.TestAllow {
		if prefix.Contains(ip) {
			return nil
		}
	}
	if metadataAddrs[ip] || metadataAddrs[raw.Unmap()] {
		return ErrDenied
	}
	for _, never := range neverPrefixes {
		if never.Contains(ip) || never.Contains(raw.Unmap()) {
			return ErrDenied
		}
	}
	// IPv6 is inverted: only 2000::/3 (minus the table above) and
	// NAT64 with a passing embedded address are public; fc00::/7 is
	// allow-only; everything else is denied.
	if raw.Is6() && !raw.Is4In6() {
		inGlobal := netip.MustParsePrefix("2000::/3").Contains(raw)
		isNAT64 := netip.MustParsePrefix("64:ff9b::/96").Contains(raw)
		isULA := netip.MustParsePrefix("fc00::/7").Contains(raw)
		if !inGlobal && !isNAT64 && !isULA {
			return ErrDenied
		}
	}
	isPrivate := false
	for _, priv := range privatePrefixes {
		if priv.Contains(ip) {
			isPrivate = true
			break
		}
	}
	if isPrivate && !p.covered(ip) {
		return ErrDenied
	}
	// The server's own interface addresses need an exact entry.
	for _, local := range p.localAddrs() {
		if local == ip && !p.coveredExact(ip) {
			return ErrDenied
		}
	}
	if opt.Plain && p.cfg.Production {
		if opt.PlainKind == "mikrotik" && !p.cfg.AllowPlainMikrotik {
			return ErrDenied
		}
		if !p.covered(ip) {
			return ErrDenied
		}
	}
	return nil
}

// Target is one operation's checked destination.
type Target struct {
	Host string
	IPs  []netip.Addr

	cfg       Config
	transport *http.Transport
}

// Resolve resolves host once (3s DNS bound), checks every IP, and
// returns the target all connections of this operation must use.
func (p Policy) Resolve(ctx context.Context, host string, opt Options) (*Target, error) {
	host = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(host), "."))
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if host == "" || strings.Contains(host, "%") {
		return nil, ErrDenied
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		resolver := p.cfg.Resolver
		if resolver == nil {
			resolver = systemResolver{}
		}
		dnsCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		resolved, err := resolver.Lookup(dnsCtx, host)
		cancel()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(dnsCtx.Err(), context.DeadlineExceeded) {
				return nil, ErrTimeout
			}
			return nil, ErrDNS
		}
		if len(resolved) == 0 {
			return nil, ErrDNS
		}
		ips = resolved
	}
	for _, ip := range ips {
		if err := p.check(ip, opt); err != nil {
			return nil, err
		}
	}
	if len(ips) > 4 {
		ips = ips[:4]
	}
	return &Target{Host: host, IPs: ips, cfg: p.cfg}, nil
}

// ListStatus reports egress_status for device lists without DNS:
// literals are judged directly, names are checked when connecting
// (or alamat_ditolak when a held job already proved denial).
func (p Policy) ListStatus(host string, opt Options, held bool) string {
	host = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(host), "."))
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if ip, err := netip.ParseAddr(host); err == nil {
		if p.check(ip, opt) != nil {
			return "alamat_ditolak"
		}
		return "siap"
	}
	if held {
		return "alamat_ditolak"
	}
	return "diperiksa_saat_menyambung"
}

// DialContext connects only to the checked IPs, trying at most the
// first four, with sanitized errors.
func (t *Target) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrConnect
	}
	dial := t.cfg.Dial
	if dial == nil {
		d := &net.Dialer{Timeout: 5 * time.Second}
		dial = d.DialContext
	}
	var lastErr error
	for _, ip := range t.IPs {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, Sanitize(lastErr)
}

// HTTPClient returns a per-operation client: no proxy, no redirect,
// dialing only the checked IPs. TLS still verifies the URL hostname.
func (t *Target) HTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	t.transport = &http.Transport{
		Proxy:                 nil,
		DialContext:           t.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: t.transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Close closes this operation's transport connections so they are
// never reused by another operation or tenant.
func (t *Target) Close() {
	if t != nil && t.transport != nil {
		t.transport.CloseIdleConnections()
	}
}
