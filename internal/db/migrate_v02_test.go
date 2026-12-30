package db

import (
	"context"
	"path/filepath"
	"testing"
)

// Tes 13/20: start di database V0.1 berisi data memasang 004 sekali,
// data lama utuh, ACS lama tanpa rujukan menjadi auth_required=0.
func TestV02MigrateFromV01WithData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v01.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Roll the fresh DB back to the V0.1 shape, then seed V0.1 data.
	for _, q := range []string{
		`DROP TABLE tenant_secrets`,
		`ALTER TABLE acs_endpoints DROP COLUMN auth_required`,
		`DELETE FROM schema_migrations WHERE version = 4`,
		`INSERT INTO tenants (id,name,slug,created_at) VALUES ('t1','Example','example','2026-01-01T00:00:00Z')`,
		`INSERT INTO routers (id,tenant_id,name,host,api_port,username,secret_ref,created_at) VALUES ('r1','t1','R1','EXAMPLE.Net.',8728,'u','OLD_REF','2026-01-01T00:00:00Z')`,
		`INSERT INTO acs_endpoints (id,tenant_id,name,base_url,secret_ref,created_at) VALUES ('a1','t1','ACS-noauth','http://192.0.2.1:7557','','2026-01-01T00:00:00Z')`,
		`INSERT INTO acs_endpoints (id,tenant_id,name,base_url,secret_ref,created_at) VALUES ('a2','t1','ACS-auth','http://192.0.2.2:7557','OLD_REF','2026-01-01T00:00:00Z')`,
		`INSERT INTO acs_endpoints (id,tenant_id,name,base_url,secret_ref,created_at) VALUES ('a3','t1','ACS-userinfo','http://user:pass@192.0.2.3:7557','','2026-01-01T00:00:00Z')`,
	} {
		if _, err := s.ExecWrite(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	_ = s.Close()

	for i := 0; i < 2; i++ {
		s, err = Open(path)
		if err != nil {
			t.Fatalf("reopen %d: %v", i, err)
		}
		if got := versions(t, s); len(got) != 4 || got[3] != 4 {
			t.Fatalf("versions=%v", got)
		}
		var authNo, authYes, authUserinfo int
		_ = s.Reader.QueryRow(`SELECT auth_required FROM acs_endpoints WHERE id='a1'`).Scan(&authNo)
		_ = s.Reader.QueryRow(`SELECT auth_required FROM acs_endpoints WHERE id='a2'`).Scan(&authYes)
		_ = s.Reader.QueryRow(`SELECT auth_required FROM acs_endpoints WHERE id='a3'`).Scan(&authUserinfo)
		if authNo != 0 || authYes != 1 || authUserinfo != 1 {
			t.Fatalf("auth_required a1=%d a2=%d a3(userinfo)=%d want 0/1/1", authNo, authYes, authUserinfo)
		}
		var host string
		_ = s.Reader.QueryRow(`SELECT host FROM routers WHERE id='r1'`).Scan(&host)
		if host != "example.net" {
			t.Fatalf("host lama ternormalisasi=%q want example.net", host)
		}
		var n int
		_ = s.Reader.QueryRow(`SELECT COUNT(*) FROM tenant_secrets`).Scan(&n)
		if n != 0 {
			t.Fatalf("tenant_secrets harus kosong sesudah migrasi, n=%d", n)
		}
		// No secret_id column on device tables.
		for _, table := range []string{"routers", "olt_devices", "acs_endpoints"} {
			var c int
			_ = s.Reader.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name='secret_id'`, table).Scan(&c)
			if c != 0 {
				t.Fatalf("%s tidak boleh punya secret_id", table)
			}
		}
		_ = s.Close()
	}
}
