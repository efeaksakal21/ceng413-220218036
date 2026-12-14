# FEATURES

| Capability | Status | Owner (code) | Depends on | Notes |
|---|---|---|---|---|
| Probes `/healthz`, `/readyz` | done | `main.go` `routes()` | none | registered before auth, always 200 |
| Landing (hero, console, intro) | done | `handlers.go` `handleHome`, `web/templates/home.html`, `web/static/js/console.js` | none | console lines in `i18n.go` `consoleLines`, fake data |
| Header / seal / faculty strip / footer | done | `web/templates/layout.html`, `partials.html`, `web/static/css/site.css` | none | secondary nav hidden ≤1200px |
| TR/EN i18n | done | `i18n.go` | none | `?lang=` → `lang` cookie → `tr` |
| AI chat | done | `llm.go`, `web/templates/chat.html`, `web/static/js/chat.js` | `VK_LLM_*` + SSO | 503 + "AI not configured" when unset; "needs sign-in" when SSO is off |
| Contact form | done | `mail.go`, `web/templates/mail.html` | `VK_MAIL_*`, `CONTACT_TO` + SSO | CSRF double-submit + honeypot; disabled when SSO is off |
| Control panel | done | `handlers.go` `components()`, `web/templates/app.html` | env presence | names only, never values |
| SSO login/logout | done | `auth.go`, `session.go` | `VK_AUTH_URL`, `VK_AUTH_PATH` (+`VK_APP_URL`, `SESSION_SECRET`) | protects `/chat`, `/mail`, `/app`, `/api/*`; landing stays public |
| Self-hosted fonts | done | `web/static/fonts/`, `site.css` | none | OFL licence in `fonts/OFL.txt` |
| Container image | done | `Dockerfile`, `.dockerignore` | none | non-root 65532, HEALTHCHECK `/healthz` |
