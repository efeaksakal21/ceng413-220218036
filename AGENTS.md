# AGENTS.md

Unofficial student showcase for Okan University Computer Engineering (Go, stdlib only).
**Unofficial student demo. Not affiliated with Okan University.**

## Start here
1. `PRODUCT.md` (what and why), then `docs/FEATURES.md` (one row per capability → owner file).
2. `docs/ARCHITECTURE.md` for layout, request flow and every env var.
3. `docs/DECISIONS.md` before changing auth, sessions, fonts or the Dockerfile.

## Rules
- Keep `PRODUCT.md` and `docs/*` in sync with code, in the same change.
- Config only from env vars. Never print or render secret values; `/app` shows names only.
- `/healthz` and `/readyz` stay registered before any auth and always return 200.
- No CDNs: fonts and assets are embedded from `web/static/`.
- Original artwork only (seal, PCB). Do not add the university's official logo.
- Before any platform action: `go vet ./...`, `go test ./...`, run locally and curl `/healthz` + `/readyz`.
- Ask the vibe-coder before every commit, push, build or deploy.
- Never `COPY` from `.vibehub/samples/` in the Dockerfile.

## Commands
```sh
go vet ./... && go test ./...
PORT=8080 go run .
```
