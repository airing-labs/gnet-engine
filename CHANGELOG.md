# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

### Upgrade notes
- V0.3 outbound device policy: private device addresses are denied by default; set `VALRETA_EGRESS_ALLOW` per tenant before upgrading. Plain HTTP MikroTik in production needs `VALRETA_ALLOW_PLAIN_HTTP_MIKROTIK=1` AND an allow entry covering the router address; GenieACS HTTP and OLT telnet in production need an allow entry covering the device address. Loopback is never allowed: for a device on the same host, use its interface address with an exact `/32` (or `/128`) allow entry. Denied devices show `egress_status: alamat_ditolak` and their jobs are held without consuming attempts.
- Back up the database before upgrading. V0.1 adds versioned migrations (`schema_migrations`) and an append-only `audit_logs` table; there is no automatic downgrade.
- V0.2 device secrets: `VALRETA_SECRET_KEYS` is required in production (comma-separated base64 32-byte keys, active key first). Back the keyring up separately from the database; losing it means stored device credentials cannot be recovered and must be forgotten with `valreta secret forget-key <key_id>` and refilled.
- `VALRETA_JWT_SECRET` must be at least 32 characters and integration tokens at least 16; empty, short, or example values are refused at startup.
- Device credentials are refilled by each tenant's ADMIN through the write-only secret field; the legacy `secret_ref` field is rejected with 400. Remove the old per-device password variables from the environment.
- Litestream credentials move to their own environment file (see `deploy/litestream.env.example`), separate from the application environment; rotate them after moving.
- Rollback is only through the pre-upgrade database backup together with the old binary; never run the old binary on the migrated database.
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
