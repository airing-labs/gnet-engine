# Changelog

All notable changes to this project will be documented in this file.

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
