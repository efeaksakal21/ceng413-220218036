# DECISIONS

- **2026-12-12 · Stdlib only.** No third-party Go modules; `go.sum` is committed empty so the
  Dockerfile can copy `go.mod`/`go.sum` before source.
- **2026-12-12 · Signed-cookie sessions.** Keeps the app stateless across replicas without Redis.
  Set `SESSION_SECRET` when SSO is on; otherwise each pod signs with its own random key.
- **2026-12-12 · Landing page stays public under SSO.** Only `/chat`, `/mail`, `/app` and `/api/*`
  are gated, so the showcase is visible to anyone.
- **2026-12-12 · No official logo.** The site is unofficial; using the university's logo would
  suggest endorsement. The header seal is an original SVG (three columns inside a circle).
- **2026-12-12 · Mail recipient from `CONTACT_TO`.** The gateway needs a `to` address; without it
  the form shows as disabled even if `VK_MAIL_*` is present.
- **2026-12-12 · Runtime image pinned by digest.** `alpine:3.21@sha256:…` for reproducible builds.
- **2026-12-13 · `apk upgrade` in the runtime stage.** The pinned digest ships packages that later
  get security fixes (busybox CVE-2026-140044 blocked the image-scan gate). Upgrading at build time
  keeps the digest pin while pulling patched packages.
- **2026-12-14 · AI chat and contact form need SSO.** Without SSO, `/api/chat` and `/mail` are open
  to anyone and there is no rate limit that holds across replicas, so a linked gateway alone does
  not turn them on (`Config.ChatAvailable` / `MailAvailable`). Found by the VibeHub app assessment.
- **2026-12-14 · Go memory limit from the container limit.** The pod limit is read from cgroup and
  90% of it is set as the Go soft limit, so GC tightens before an OOM kill. `GOMEMLIMIT` overrides it.
- **2026-12-14 · `X-Forwarded-Host` is ignored.** Without `VK_APP_URL` the SSO `return_to` uses the
  request `Host` only; the forwarded header is client-controlled.
- **2026-12-14 · Runtime image stays on Alpine.** A distroless image would drop busybox (the source of
  the CVE above), but the course prompt asks for a pinned `alpine:3.21` runtime with a `/healthz`
  HEALTHCHECK, so `apk upgrade` is kept instead.
