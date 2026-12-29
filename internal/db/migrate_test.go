package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func versions(t *testing.T, s *Store) []int {
	t.Helper()
	rows, err := s.Reader.Query(`SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

func TestMigrateStartTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		if got := versions(t, s); len(got) != 4 || got[0] != 1 || got[3] != 4 {
			t.Fatalf("versions=%v", got)
		}
		_ = s.Close()
	}
}

func TestMigrateLegacyDBWithDataAndPartial002(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.ExecWrite(ctx, `INSERT INTO tenants (id,name,slug,created_at) VALUES ('t1','Example','example','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// Simulate v0.1.0: no schema_migrations/audit, and part of 002 missing.
	for _, q := range []string{`DROP TABLE IF EXISTS audit_logs`, `DROP TABLE IF EXISTS schema_migrations`, `DROP TABLE kml_routes`, `DROP TABLE tenant_secrets`, `ALTER TABLE acs_endpoints DROP COLUMN auth_required`} {
		if _, err := s.ExecWrite(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatalf("reopen legacy: %v", err)
	}
	defer s.Close()
	var n int
	if err := s.Reader.QueryRow(`SELECT COUNT(*) FROM tenants WHERE id='t1'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("tenant lost n=%d err=%v", n, err)
	}
	if err := s.Reader.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='kml_routes'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("kml_routes not restored n=%d err=%v", n, err)
	}
	if got := versions(t, s); len(got) != 4 {
		t.Fatalf("versions=%v", got)
	}
}

func TestMigrateChecksumChangedAndNewerVersionRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExecWrite(context.Background(), `UPDATE schema_migrations SET checksum='x' WHERE version=1`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "001") {
		t.Fatalf("expected checksum error mentioning 001, got %v", err)
	}
	// restore checksum, add newer version
	s, err = Open(path)
	if err == nil {
		_ = s.Close()
		t.Fatal("expected still failing")
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	migs, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE schema_migrations SET checksum=? WHERE version=1`, migs[0].checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO schema_migrations VALUES (99,'future','x','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "99") {
		t.Fatalf("expected newer version error, got %v", err)
	}
}

func TestMigrateFailureRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bad := migration{version: 5, name: "005_bad.sql", sql: "CREATE TABLE half_done (id TEXT); INSERT INTO missing_table VALUES (1);", checksum: checksumSQL("x")}
	if err := s.migrateWith([]migration{bad}); err == nil {
		t.Fatal("expected migration failure")
	}
	var n int
	if err := s.Reader.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='half_done'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("half_done exists n=%d err=%v", n, err)
	}
	if got := versions(t, s); len(got) != 4 {
		t.Fatalf("versions=%v", got)
	}
}

func TestMigrationChecksumsLocked(t *testing.T) {
	migs, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{
		1: "c0ac134c02b6413a3bb05a17d2a1f6101bf1cbb88e0b40e8413c6a8b0060ad3c",
		2: "3c4f4bd8be5b34da9898142afbb10c06b7793822e1fdbf4dfa536058154b0269",
		3: "4fa59c1af1e1c226adc7855335687320c8800047985e1ea71b7133f2a56aafa4",
	}
	for _, m := range migs {
		if w, ok := want[m.version]; ok && m.checksum != w {
			t.Fatalf("migration %d checksum=%s want %s", m.version, m.checksum, w)
		}
	}
	if got := checksumSQL("a\r\nb\r\n"); got != checksumSQL("a\nb\n") {
		t.Fatal("CRLF not normalized")
	}
}

func TestAuditAppendOnlyTriggers(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.ExecWrite(ctx, `INSERT INTO audit_logs (id,tenant_id,action,created_at) VALUES ('a1','t1','x','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE audit_logs SET action='y' WHERE id='a1'`,
		`DELETE FROM audit_logs WHERE id='a1'`,
		`INSERT OR REPLACE INTO audit_logs (id,tenant_id,action,created_at) VALUES ('a1','t1','z','2026-01-01T00:00:00Z')`,
	} {
		if _, err := s.ExecWrite(ctx, q); err == nil {
			t.Fatalf("expected trigger rejection: %s", q)
		}
	}
}
