# ARCHITECTURE

Single Go binary, standard library only (no third-party modules). Templates and static
files are embedded with `//go:embed web`, so the image holds one executable.

## Layout
```
main.go        server, routes, middleware, SIGTERM → 20 s graceful shutdown
config.go      env → Config (secrets kept in memory only)
i18n.go        TR/EN strings, language detection, console lines
handlers.go    page rendering, control-panel component list
auth.go        VibeHub SSO proxy: login redirect, ?code= exchange, route gate, logout
session.go     HMAC-signed session cookie (stateless)
llm.go         /api/chat → AI gateway (OpenAI-compatible /v1/chat/completions)
mail.go        /mail form → mail gateway (POST, Bearer, expects 202)
memlimit.go    Go soft memory limit = 90% of the container (cgroup) limit
web/templates  layout + pages (html/template)
web/static     css, js, img (original SVGs), fonts (woff2)
```

## Request order
1. `/healthz`, `/readyz` (no auth, no logging)
2. `/static/*` (never redirected to login)
3. `?code=` SSO exchange (only when SSO is on)
4. Pages; `requireUser` gates `/chat`, `/mail`, `/app`, `/api/chat` when SSO is on.
   HTML gets a 302 to login, API calls get 401 JSON.

## Environment variables
| Name | Required | Purpose |
|---|---|---|
| `PORT` | no (8080) | listen port |
| `VK_AUTH_URL`, `VK_AUTH_PATH` | no | enable SSO (platform-injected) |
| `VK_APP_URL` | no | absolute `return_to` base (platform-injected). Missing → request `Host` (never `X-Forwarded-Host`) |
| `SESSION_SECRET` | with SSO and >1 replica | ≥32 chars; signs session cookies. Missing → random per process |
| `VK_LLM_API_KEY`, `VK_LLM_BASE_URL`, `VK_AVAILABLE_LLM_MODELS` | no | enable AI chat (platform-injected); chat also needs SSO |
| `LLM_MODEL` | no | preferred model, used only if in the allowed list |
| `VK_MAIL_API_URL`, `VK_MAIL_TOKEN` (`VK_MAIL_USER`) | no | enable mail gateway (platform-injected) |
| `CONTACT_TO` | with mail | comma-separated recipient list for the contact form (form also needs SSO) |
| `DATABASE_URL`, `REDIS_URL`, `RUSTFS_*` | no | shown as linked on `/app` (values never shown) |
| `GOMEMLIMIT` | no | Go runtime memory limit. Missing → 90% of the container limit (`memlimit.go`) |

## Security
CSP `default-src 'self'` (no inline scripts or styles), `nosniff`, `X-Frame-Options: DENY`.
Access log records method, path, status only (never query strings: they can carry SSO codes).
