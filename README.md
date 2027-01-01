# Valreta

[![CI](https://github.com/airing-labs/valreta/actions/workflows/ci.yml/badge.svg)](https://github.com/airing-labs/valreta/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Valreta** is a vendor-neutral, clean-room ISP and FTTH operations core built as a **single Go binary** with an **embedded SvelteKit SPA** and **SQLite WAL** persistence. It unifies multi-tenant subscriber billing, automated RouterOS provisioning, read-only OLT/TR-069 optical diagnostics, and outside-plant fiber route analysis without external runtime dependencies such as Node.js SSR or Redis.

> **Status: pre-production.** Valreta (from Finnish *valo*, light, and Latin *rete*, net) was named `gnet-engine` until December 2026. Run it for a single trusted operator only; shared multi-tenant hosting waits for milestone V0 in the [implementation plan](docs/IMPLEMENTATION-PLAN.md).

## Core Capabilities

- **Single Binary & Low Footprint**: Compiles Go backend + static SvelteKit bundle (`//go:embed`) into one executable targeted for `< 150 MB` RAM on minimal Linux VMs or containers.
- **Multi-Tenant Isolation**: JWT authentication, `tenant_id` scoping on operator queries, and two operator roles (`ADMIN` / `OPERATOR`). A per-module permission matrix is on the roadmap.
- **Append-Only Billing Ledger**: Immutable invoice issuance with locked tax-rate snapshots (`ppn_rate_bps`), `credit_notes` adjustments, and CSV export.
- **Idempotent Payment Webhooks**: Token-authenticated callback endpoint (`/webhooks/xendit`) deduplicated by external payment ID, triggering transactional settlement, outbox notification, and automatic un-isolation.
- **MikroTik Provisioning & Circuit Breaker**: Outbox-backed RouterOS API client for PPPoE isolate/un-isolate + active session kick, protected by per-router circuit breakers and explicit timeouts.
- **TR-069 & OLT Read-Only Telemetry**:
  - **GenieACS NBI Bridge**: Singleflight request coalescing, TTL caching, and circuit breaker for CPE optical power, SSID, and online status.
  - **FiberDoctor OLT Diagnostics**: Strictly read-only OLT health capture and PON blast-radius triage (`GPON_DROPCORE_FAULT`, `GPON_ODC_DEGRADATION`, `FIBER_CUT_ABSOLUTE`) via [`airing-labs/fiberdoctor`](https://github.com/airing-labs/fiberdoctor), plus correlated CPE + OLT optical diagnosis.
- **Per-Tenant Device Secrets (V0.2)**: Router, OLT, and GenieACS credentials are entered write-only by each tenant's ADMIN (UI/API), stored AES-256-GCM-encrypted in the database, and bound to one tenant, device, purpose, and device address. Values are never returned by the API, logged, or audited; changing a device address marks its credential `perlu_diisi` until re-entered. See [SPEC V0.2](docs/specs/V0.2_RAHASIA.md).
- **OSP Fiber Route & Link Budget**: Streaming KML/KMZ parser (`<= 5 MB` limit) and optical link-budget calculator for 1310 nm and 1550 nm wavelengths.

## Architecture Overview

```
+-------------------------------------------------------------------+
|                         Valreta (Go 1.25+)                        |
|  HTTP API + Auth (JWT) + Embedded SvelteKit SPA (internal/web)    |
|  Outbox Workers: MikroTik Provisioning | WhatsApp HTTP Dispatch   |
|  Read-Only Telemetry: GenieACS NBI | FiberDoctor OLT | KML/KMZ    |
+---------------------------------+---------------------------------+
                                  |
                         SQLite (WAL Mode)
```

## Quick Start

### Prerequisites

- Go `1.25+`
- Node.js `22+` and `npm` (only required to rebuild the static frontend assets)

### Build & Run Tests

```bash
# 1. Build the embedded SvelteKit static SPA into internal/web/dist
cd web
npm ci
npm run build
cd ..

# 2. Run Go vet and full test suite
go vet ./...
go test -race -count=1 ./...

# 3. Build static binary
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o valreta ./cmd/valreta
```

### Deployment

A hardened systemd unit template (with `NoNewPrivileges=true`, `ProtectSystem=strict`, and conservative CPU/memory limits) is provided at [`deploy/valreta.service`](deploy/valreta.service).

Configuration examples live in [`deploy/env.example`](deploy/env.example) (application process) and [`deploy/litestream.env.example`](deploy/litestream.env.example) (Litestream backup process). Keep the two environment files separate: the application never holds backup-storage credentials, and the backup process never holds application secrets or the keyring.

#### Device secret keyring

The operator supplies the master keyring through `VALRETA_SECRET_KEYS`: a comma-separated list of base64-encoded 32-byte keys (`openssl rand -base64 32`). The first key encrypts new and rotated device secrets; every listed key can decrypt. Production refuses to start with an empty, malformed, duplicated, or example keyring — there is no default key. In development an empty keyring is replaced by a random per-process key, so the next restart generates a different keyring and the server refuses to start while stored device secrets use the old key; set `VALRETA_SECRET_KEYS`, or drop those rows with `valreta secret forget-key <key_id>` and refill the credentials.

**Back up the keyring before upgrading, separately from database backups.** A database backup without its keyring cannot recover any device credential (each one would have to be re-entered by the tenant ADMIN), and storing the keyring backup next to the database backup defeats the encryption. To rotate keys: prepend the new key, keep the old key after it, restart, run `valreta secret reencrypt`, and remove the old key only after reencrypt finishes and older database backups have expired.

Upgrading from V0.1: back up the database and keyring first. Existing devices that require authentication start as `perlu_diisi`; their ADMIN re-enters each credential through the UI/API (there is no automatic migration of old values, and the legacy `secret_ref` API field is rejected). Rollback means restoring the pre-upgrade binary together with the pre-migration database backup.

## AiRing Labs Suite

Valreta integrates with the broader open-source **AiRing Labs** FTTH/ISP tooling ecosystem:

- [`airing-labs/airing-go`](https://github.com/airing-labs/airing-go) — Go v2 event-driven ISP NOC automation core
- [`airing-labs/fiberdoctor`](https://github.com/airing-labs/fiberdoctor) — Vendor-neutral Go OLT diagnostic library (ZTE C320, C-Data)
- [`airing-labs/fiber-route-kml`](https://github.com/airing-labs/fiber-route-kml) — Outside-plant KML/KMZ analyzer and optical budget tool

## Documentation & Policies

- [Product and engineering documents](docs/README.md) (Indonesian)
- [Agent roles](AGENTS.md) and [handover board](BLACKBOARD.md) (Indonesian)
- [Contributing Guide](CONTRIBUTING.md)
- [Security Policy](SECURITY.md)
- [Changelog](CHANGELOG.md)
- [License (MIT)](LICENSE)
