# ceng413-220218036

CENG Vitrin: an unofficial student showcase for Okan University Computer Engineering, written in Go.

> Unofficial student demo. Not affiliated with Okan University.

## Run locally

Needs Go 1.26.

```sh
go vet ./... && go test ./...
PORT=8080 go run .   # http://localhost:8080
curl -s localhost:8080/healthz   # ok
```

With no environment variables the app runs with SSO, AI chat and mail turned off.
All settings come from environment variables; see `docs/ARCHITECTURE.md` for the full list.

## Deploy

The app is built and deployed on VibeHub from the `main` branch of this repository
(`Dockerfile` at the repo root, port 8080, probes `/healthz` and `/readyz`).

See `AGENTS.md`, `PRODUCT.md` and `docs/`.

## AI use log

AI assistants were used in this project, as the course allows. Every change below was
reviewed by the student and passes the same `go vet`, `go test` and VibeHub pipeline checks.
No keys or passwords were pasted into an AI chat or committed to the repo.

| Date | Tool | Task | What changed | One mistake it made |
|---|---|---|---|---|
| 2026-12-12 | Codex | Connect an AI agent to the VibeHub project | Local MCP settings only (`.mcp.json`, `.codex/config.toml`, both kept out of Git); no app code | — |
| 2026-12-12 | Claude Code | First version of the app from the course prompt, first VibeHub builds | All Go source, templates, assets, Dockerfile, docs (commit `0d42cec`). I read the code, ran `go vet` / `go test` and checked `/healthz` locally before committing | Every build failed at `git-clone`. It decided the problem was on the VibeHub side and that only the instructor could fix it, and drafted an email to him. The real cause was an invalid token saved in the project's repo credential, which I fixed myself the next day. It also pinned `alpine:3.21` without upgrading its packages, so a busybox HIGH CVE blocked the image scan |
| 2026-12-13 | Claude Code | Find why every VibeHub build failed at `git-clone` | No code change. The repo credential saved in VibeHub was not a valid GitHub token; a new fine-grained token (read-only, this repo only) was entered in VibeHub | It first blamed the repo being private, then tried switching the build provider to `generic`; neither was the cause. Checking the saved token against the GitHub API found the real cause |
| 2026-12-13 | Claude Code | Fix the image-scan gate (busybox CVE-2026-140044, HIGH) | `Dockerfile`: `apk upgrade` in the runtime stage; note in `docs/DECISIONS.md` | Ran builds before running `go vet`, `go test` and the local `/healthz` check that `AGENTS.md` asks for; those checks were run afterwards and passed |
| 2026-12-14 | Claude Code | VibeHub "Assess my project" review | Findings report; this AI use log; AI chat and contact form now need SSO | — |
