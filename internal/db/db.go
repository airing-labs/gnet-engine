package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store separates a single-writer SQLite pool from a concurrent reader pool
// to eliminate SQLITE_BUSY under WAL mode.
type Store struct {
	Writer  *sql.DB
	Reader  *sql.DB
	writeMu sync.Mutex
}

// Open initializes SQLite WAL connections and runs embedded migrations.
func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_txlock=immediate", path)

	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	writer.SetMaxOpenConns(1)

	reader, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("open reader: %w", err)
	}
	reader.SetMaxOpenConns(4)

	s := &Store{Writer: writer, Reader: reader}
	if err := s.applyPragmas(writer); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.applyPragmas(reader); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.migrate(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) applyPragmas(conn *sql.DB) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			return fmt.Errorf("exec %q: %w", p, err)
		}
	}
	return nil
}

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

func checksumSQL(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations dir: %w", err)
	}
	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		version, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0])
		if err != nil {
			return nil, fmt.Errorf("migration %s: bad version prefix", e.Name())
		}
		raw, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", e.Name(), err)
		}
		out = append(out, migration{version: version, name: e.Name(), sql: string(raw), checksum: checksumSQL(string(raw))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

func (s *Store) migrate() error {
	migs, err := loadMigrations()
	if err != nil {
		return err
	}
	return s.migrateWith(migs)
}

// migrateWith applies pending migrations, one write transaction each. The
// status read and the apply share that transaction. A legacy database
// (tenants present, schema_migrations absent) re-runs the idempotent 001
// and 002 before recording them, restoring any missing tables.
func (s *Store) migrateWith(migs []migration) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	ctx := context.Background()
	maxKnown := 0
	for _, m := range migs {
		if m.version > maxKnown {
			maxKnown = m.version
		}
	}
	for {
		done, err := s.migrateStep(ctx, migs, maxKnown)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

func (s *Store) migrateStep(ctx context.Context, migs []migration, maxKnown int) (bool, error) {
	tx, err := s.Writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	tableExists := func(name string) (bool, error) {
		var n int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
		return n > 0, err
	}
	hasTenants, err := tableExists("tenants")
	if err != nil {
		return false, err
	}
	hasMigrations, err := tableExists("schema_migrations")
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		return false, fmt.Errorf("create schema_migrations: %w", err)
	}
	legacy := hasTenants && !hasMigrations

	applied := map[int]string{}
	rows, err := tx.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var v int
		var c string
		if err := rows.Scan(&v, &c); err != nil {
			_ = rows.Close()
			return false, err
		}
		applied[v] = c
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for v := range applied {
		if v > maxKnown {
			return false, fmt.Errorf("database schema version %d is newer than this binary (max %d); refusing to start", v, maxKnown)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, m := range migs {
		if c, ok := applied[m.version]; ok {
			if c != m.checksum {
				return false, fmt.Errorf("migration %s checksum changed; refusing to start", m.name)
			}
			continue
		}
		// First pending migration: apply and record in this transaction.
		// Legacy databases re-run 001/002 (idempotent) in the same step so
		// partially missing tables are restored before recording.
		toApply := []migration{m}
		if legacy {
			// Re-run idempotent 001+002 and record both in this transaction.
			toApply = nil
			for _, lm := range migs {
				if lm.version <= 2 {
					if _, done := applied[lm.version]; !done {
						toApply = append(toApply, lm)
					}
				}
			}
		}
		for _, am := range toApply {
			if _, err := tx.ExecContext(ctx, am.sql); err != nil {
				return false, fmt.Errorf("apply migration %s: %w", am.name, err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)`,
				am.version, am.name, am.checksum, now); err != nil {
				return false, fmt.Errorf("record migration %s: %w", am.name, err)
			}
		}
		return false, tx.Commit()
	}
	return true, tx.Commit()
}

// WithWriteTx serializes writes in-process and acquires an immediate SQLite write lock.
func (s *Store) WithWriteTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ExecWrite serializes a single write statement through the single-writer mutex.
func (s *Store) ExecWrite(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.Writer.ExecContext(ctx, query, args...)
}

// Close closes both reader and writer pools.
func (s *Store) Close() error {
	errR := s.Reader.Close()
	errW := s.Writer.Close()
	if errW != nil {
		return errW
	}
	return errR
}
