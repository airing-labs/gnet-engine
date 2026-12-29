# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

### Upgrade notes
- Back up the database before upgrading. V0.1 adds versioned migrations (`schema_migrations`) and an append-only `audit_logs` table; there is no automatic downgrade.
- `OPERATOR` accounts lose access to ADMIN-only endpoints: creating routers, OLTs, ACS endpoints, and plans, rebooting CPE, and issuing credit notes.

### Changed
- **Breaking:** project renamed from `gnet-engine` to `valreta`: Go module path, binary, systemd unit, and `/opt`, `/etc`, `/var/lib` directories.
- **Breaking:** environment variables renamed from `GNET_*` to `VALRETA_*`. Startup fails if a `GNET_*` variable is still set.
- **Breaking:** default database file is now `valreta.db`. To upgrade, stop the service and move `gnet.db` together with its `-wal` and `-shm` files. Browser sessions must sign in again.
- **Breaking:** the Litestream replica path changed, so the first backup after upgrading starts a new replica. Keep the old one until a restore from the new one is verified.
- README no longer claims role guards on every endpoint.

### Added
- Product documents 01-07, agent roles, and handover board.

## [0.1.0] - 2026-12-16

### Added
- Single-binary Go monolith with embedded SvelteKit static SPA (`//go:embed all:dist`) and SQLite WAL persistence.
- Multi-tenant JWT authentication (`ADMIN` / `OPERATOR`) with strict `tenant_id` query isolation.
- Append-only billing ledger with locked tax snapshot (`ppn_rate_bps`), `credit_notes`, and CSV export.
- Idempotent payment webhook (`/webhooks/xendit`) triggering transactional settlement and automatic un-isolation.
- Outbox-backed MikroTik RouterOS API provisioning client and WhatsApp HTTP notification dispatcher with per-endpoint circuit breakers.
- GenieACS TR-069 NBI read-only bridge with singleflight coalescing and TTL caching.
- Read-only OLT optical diagnostics and blast-radius triage powered by `github.com/airing-labs/fiberdoctor`.
- Streaming KML/KMZ parser (`<= 5 MB`) and optical link budget calculator.
