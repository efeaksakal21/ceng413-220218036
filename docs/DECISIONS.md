# DECISIONS

- **2026-12-12 · Stdlib only.** *Superseded 2026-12-15 by the `pgx` entry below.*
- **2026-12-12 · Signed-cookie sessions.** Keeps the app stateless across replicas without Redis.
  Set `SESSION_SECRET` when SSO is on; otherwise each pod signs with its own random key.
- **2026-12-12 · No official logo.** The site is student work; the icon is an original SVG.
- **2026-12-12 · Runtime image pinned by digest.** `alpine:3.21@sha256:…` for reproducible builds.
- **2026-12-13 · `apk upgrade` in the runtime stage.** The pinned digest ships packages that later
  get security fixes (busybox CVE-2026-140044 blocked the image-scan gate). Upgrading at build time
  keeps the digest pin while pulling patched packages.
- **2026-12-14 · AI chat and contact form need SSO.** *Removed 2026-12-15 with the showcase.*
- **2026-12-14 · Go memory limit from the container limit.** The pod limit is read from cgroup and
  90% of it is set as the Go soft limit, so GC tightens before an OOM kill. `GOMEMLIMIT` overrides it.
- **2026-12-14 · `X-Forwarded-Host` is ignored.** Without `VK_APP_URL` the SSO `return_to` uses the
  request `Host` only; the forwarded header is client-controlled.
- **2026-12-14 · Runtime image stays on Alpine.** A distroless image would drop busybox (the source of
  the CVE above), but the course prompt asks for a pinned `alpine:3.21` runtime with a `/healthz`
  HEALTHCHECK, so `apk upgrade` is kept instead.
- **2026-12-15 · Showcase replaced by the tracker.** The first version was a department showcase
  built from the wrong brief. The term project is the requirements, sprint and test tracker, so the
  showcase pages, AI chat, contact form and TR/EN strings were removed. Probes, SSO, sessions,
  memory limit and the Dockerfile were kept.
- **2026-12-15 · PostgreSQL with `pgx/v5`.** The brief asks for data in a VibeHub database and a
  stateless app. `pgx` is the maintained Postgres driver for Go; `database/sql` with `lib/pq` was the
  other option, but `lib/pq` is in maintenance mode. The pool is capped by `DB_POOL_MAX` (default 5)
  so several replicas do not exhaust the database's connection limit.
- **2026-12-15 · Migrations embedded and run at startup under an advisory lock.** No separate
  migration job is needed, and replicas that start together cannot apply the same file twice.
  Applied files are recorded in `schema_migrations`.
- **2026-12-15 · Status is derived on read, never stored.** Step results are the only stored facts;
  test, requirement and sprint status come from `internal/status` over the latest run. Nothing can
  drift out of sync, and "QA sets a result → board changes" needs no extra writes. Fine at course
  scale; a large project would cache it.
- **2026-12-15 · A run keeps per-step rows.** Starting a run creates a `not_run` row for each current
  step. Older runs stay as history even if steps change later.
- **2026-12-15 · Live board by polling, not WebSockets.** `board.js` fetches the server-rendered board
  every 4 s while the tab is visible. Works through any proxy, keeps the app stateless, and needs no
  shared pub/sub between replicas.
- **2026-12-15 · `/healthz` does not touch the database.** A database outage should take pods out of
  the load balancer (`/readyz`), not make the platform restart them in a loop.
- **2026-12-15 · Tests run in the image build.** The Dockerfile runs `go vet ./...` and `go test ./...`
  before `go build`, so a failing test stops the pipeline. Database tests need `TEST_DATABASE_URL`
  and skip in the build; they are run locally against a throwaway Postgres.
- **2026-12-15 · English-only UI.** The brief and the demo are in English; the TR/EN layer was removed
  with the showcase to keep the templates simple.
