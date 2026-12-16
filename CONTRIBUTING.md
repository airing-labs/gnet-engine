# Contributing to gnet-engine

## Quick Start

```bash
git clone https://github.com/airing-labs/gnet-engine.git
cd gnet-engine
cd web && npm ci && npm run build && cd ..
CGO_ENABLED=1 go test -race -count=1 ./...
```

## Guidelines

1. Keep backend dependencies minimal and pure-Go where practical so single-binary builds remain portable.
2. Keep OLT and TR-069 diagnostic adapters strictly read-only unless gated behind explicit audited state transitions.
3. Never commit real tenant data, IP addresses outside RFC 5737 (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`), credentials, or local environment files.

## Pull Request Process

1. Fork the repository and create a feature branch.
2. Rebuild static frontend assets (`cd web && npm run build`) if you modified files under `web/`.
3. Run `go vet ./...` and `CGO_ENABLED=1 go test -race -count=1 ./...`.
4. Ensure `gofmt -l .` returns no unformatted Go files.
5. Open a pull request against `main`.
