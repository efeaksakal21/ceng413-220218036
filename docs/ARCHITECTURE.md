# ARCHITECTURE

One Go binary. Templates and static files are embedded with `//go:embed web`; the
database schema is embedded with `//go:embed migrations/*.sql`. All state lives in
PostgreSQL, so any number of replicas can run.

## Layout
```
main.go                     server, routes, probes, SIGTERM → 20 s graceful shutdown, DB startup
config.go                   env → Config
web.go                      rendering, notices, CSRF, form helpers
tracker.go                  every tracker page and form handler
auth.go, session.go         optional VibeHub SSO and HMAC-signed session cookie
memlimit.go                 Go soft memory limit = 90% of the container (cgroup) limit
internal/status             status rules (pure functions, table-tested)
internal/store              pgx pool, migrations, all SQL
internal/store/migrations   001_init.sql …
internal/store/storetest    throwaway test databases for integration tests
web/templates               layout, partials, one file per page
web/static                  css, js/board.js, img/mark.svg, fonts (woff2)
```

## Data model
```
projects ─< epics ─< requirements >─< test_cases ─< test_steps
   │                     │                │
   └─< sprints >─────────┘                └─< test_runs ─< step_results (one per step)
```
`test_case_requirements` and `sprint_requirements` are the many-to-many links.
Status is computed on read from the latest run of each test case (`Store.testStatuses`).

## Startup
1. Read config. Without `DATABASE_URL` the server still starts: pages show a setup notice,
   `/readyz` returns 503.
2. Open the pool (`DB_POOL_MAX`, default 5) and run migrations in the background, retrying
   every 3 s. A Postgres advisory lock makes concurrent replicas migrate one at a time.
3. `/readyz` turns 200 once migrations have run and a ping succeeds.

## Request order
1. `/healthz` (no DB), `/readyz` (DB ping); no auth, no logging.
2. `/static/*` (never redirected to login).
3. CSRF check on every POST, then the `?code=` SSO exchange (only when SSO is on).
4. Pages: `requireUser` (when SSO is on) → `requireDB` → tracker routes.

## Environment variables
| Name | Required | Purpose |
|---|---|---|
| `PORT` | no (8080) | listen port |
| `DATABASE_URL` | yes, for the app to work | PostgreSQL URL (platform-injected when the database is linked). Never logged |
| `DB_POOL_MAX` | no (5) | max connections per replica, 1–100 |
| `VK_AUTH_URL`, `VK_AUTH_PATH` | no | enable SSO (platform-injected) |
| `VK_APP_URL` | no | absolute `return_to` base. Missing → request `Host` (never `X-Forwarded-Host`) |
| `SESSION_SECRET` | with SSO and >1 replica | ≥32 chars; signs session cookies. Missing → random per process |
| `GOMEMLIMIT` | no | Go memory limit. Missing → 90% of the container limit |
| `TEST_DATABASE_URL` | tests only | server where tests may create and drop databases |

## Security
CSP `default-src 'self'` (no inline scripts or styles), `nosniff`, `X-Frame-Options: DENY`.
All SQL uses parameters. Every POST carries a CSRF token. Request bodies are capped at 64 KiB.
Access log records method, path, status only.
