# AGENTS.md

Requirements, sprint and test tracker (CENG413 term project). Go, PostgreSQL via `pgx`.

## Start here
1. `PRODUCT.md` (what and why), then `docs/FEATURES.md` (capability → owner file).
2. `docs/ARCHITECTURE.md` for layout, request flow, data model and every env var.
3. `docs/DECISIONS.md` before changing status rules, auth, the schema or the Dockerfile.

## Rules
- Keep `PRODUCT.md` and `docs/*` in sync with code, in the same change.
- Status rules live only in `internal/status`; the store and handlers call them. Change the
  rule there and its table tests together.
- Schema changes are new files in `internal/store/migrations/` (`002_…sql`); never edit an
  applied migration.
- Every store query that takes a child id also takes the project id.
- Config only from env vars. Never print or render secret values (`DATABASE_URL` included).
- `/healthz` never touches the database; `/readyz` does. Both stay registered before auth.
- No CDNs: fonts and assets are embedded from `web/static/`. No inline scripts or styles (CSP).
- Before any platform action: `go vet ./...`, `go test ./...` (with `TEST_DATABASE_URL` set,
  see README), run locally and curl `/healthz` + `/readyz`.
- Ask the vibe-coder before every commit, push, build or deploy.
- Never `COPY` from `.vibehub/samples/` in the Dockerfile.

## Commands
```sh
go vet ./... && go test ./...
DATABASE_URL=postgres://… PORT=8080 go run .
```
