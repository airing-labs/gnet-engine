package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/airing-labs/valreta/internal/egress"
)

var errAlamatDitolak = errors.New("alamat_ditolak")

const alamatDitolakMsg = "alamat_ditolak: alamat perangkat tidak diizinkan kebijakan koneksi keluar; hubungi operator server atau perbaiki alamat perangkat"

func (s *Server) egressPolicy(tenantID string) egress.Policy {
	return s.cfg.EgressConfig().Policy(tenantID)
}

// resolveEgress resolves and checks a device address before any secret
// is decrypted. Denial maps to errAlamatDitolak (422); DNS/timeout stay
// ordinary egress errors.
func (s *Server) resolveEgress(ctx context.Context, tenantID, host string, opt egress.Options) (*egress.Target, error) {
	tgt, err := s.egressPolicy(tenantID).Resolve(ctx, host, opt)
	if errors.Is(err, egress.ErrDenied) {
		if s.logger != nil {
			s.logger.Warn("egress.alamat_ditolak", "tenant_id", tenantID, "host", host)
		}
		return nil, errAlamatDitolak
	}
	return tgt, err
}

func writeEgressError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, errAlamatDitolak) || errors.Is(err, egress.ErrDenied) {
		writeError(w, http.StatusUnprocessableEntity, alamatDitolakMsg)
		return true
	}
	if code := egress.Code(err); code != "" {
		writeError(w, http.StatusBadGateway, code)
		return true
	}
	return false
}

// routerHeldDenied reports whether a router has a held provisioning
// job proving its address was denied (list status without DNS).
func (s *Server) routerHeldDenied(ctx context.Context, tenantID, routerID string) bool {
	var one int
	err := s.store.Reader.QueryRowContext(ctx, `
		SELECT 1 FROM provisioning_jobs
		WHERE tenant_id = ? AND router_id = ? AND status = 'PENDING' AND last_error = 'alamat_ditolak'
		LIMIT 1`, tenantID, routerID).Scan(&one)
	return err == nil
}

func acsEgressOptions(baseURL string) (host string, opt egress.Options, ok bool) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" {
		return "", egress.Options{}, false
	}
	return u.Hostname(), egress.Options{Plain: u.Scheme == "http", PlainKind: "acs"}, true
}

func egressOptionsMikrotik(scheme string) egress.Options {
	return egress.Options{Plain: scheme == "http", PlainKind: "mikrotik"}
}
