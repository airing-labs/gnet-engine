package worker

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/airing-labs/valreta/internal/egress"
)

type v03Resolver struct{ err error }

func (r v03Resolver) Lookup(context.Context, string) ([]netip.Addr, error) {
	return nil, r.err
}

// Tes 13/22/23: alamat ditolak menahan pekerjaan tanpa attempts dan
// last_error alamat_ditolak; DNS gagal menambah attempts.
func TestV03DeniedHeldDNSFails(t *testing.T) {
	f := newWorkerFixture(t)
	f.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ISOLATED", "pw-router", 1)
	f.runner.Egress = egress.Config{LocalAddrs: []netip.Addr{}} // 192.0.2.1 ditolak
	f.runner.ProcessProvisioningOnce(context.Background())
	var status, lastErr string
	var attempts int
	if err := f.store.Reader.QueryRow(`SELECT status, attempts, last_error FROM provisioning_jobs WHERE id='j1'`).Scan(&status, &attempts, &lastErr); err != nil {
		t.Fatal(err)
	}
	if status != "PENDING" || attempts != 0 || lastErr != "alamat_ditolak" {
		t.Fatalf("status=%s attempts=%d last=%s", status, attempts, lastErr)
	}
	if len(f.prov.called) != 0 {
		t.Fatalf("provisioner dipanggil %d kali", len(f.prov.called))
	}

	f2 := newWorkerFixture(t)
	f2.seed(t, "t1", "r1", "c1", "j1", "ISOLATE", "ISOLATED", "pw-router", 1)
	// Host nama yang DNS-nya gagal: ubah host + bound secret tidak perlu,
	// resolusi terjadi sebelum dekripsi.
	if _, err := f2.store.ExecWrite(context.Background(), `UPDATE routers SET host='router.example.net' WHERE id='r1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f2.store.ExecWrite(context.Background(), `UPDATE tenant_secrets SET bound_address='router.example.net:8728' WHERE target_id='r1'`); err != nil {
		t.Fatal(err)
	}
	f2.runner.Egress = egress.Config{LocalAddrs: []netip.Addr{}, Resolver: v03Resolver{err: errors.New("no such host")}}
	f2.runner.ProcessProvisioningOnce(context.Background())
	if err := f2.store.Reader.QueryRow(`SELECT attempts, last_error FROM provisioning_jobs WHERE id='j1'`).Scan(&attempts, &lastErr); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 || !strings.Contains(lastErr, "dns_gagal") {
		t.Fatalf("attempts=%d last=%s", attempts, lastErr)
	}
}
