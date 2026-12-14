# ceng413-220218036

**Tracker**: a requirements, sprint and test tracker, the CENG413 term project.
A project manager plans epics and sprints, a business analyst writes requirements with
acceptance criteria, and QA writes test cases with ordered steps and runs them. When QA
fails a step, the requirement and the sprint board show it right away.

Written in Go with PostgreSQL. See `PRODUCT.md` for what it does and `docs/FEATURES.md`
for the feature list (FR-01 … FR-24) and where each one lives in the code.

## Run locally

Needs Go 1.26 and a PostgreSQL server (14 or newer).

```sh
createdb tracker
DATABASE_URL="postgres://localhost/tracker?sslmode=disable" PORT=8080 go run .
# http://localhost:8080
curl -s localhost:8080/healthz   # ok: the process is up
curl -s localhost:8080/readyz    # ok: the database is reachable and migrated
```

The schema is created on first start. Without `DATABASE_URL` the app still starts, but
every page explains that a database must be linked and `/readyz` returns 503.
All settings come from environment variables; see `docs/ARCHITECTURE.md`.

## Tests

```sh
go vet ./...
go test ./...                       # status rules and HTTP checks; database tests skip
TEST_DATABASE_URL="postgres://localhost/postgres?sslmode=disable" go test ./...   # everything
```

With `TEST_DATABASE_URL` set, each database test creates its own throwaway database on
that server and drops it afterwards. `TestDemoFlow` in `tracker_test.go` walks through the
demo from the brief: create a project, a requirement and a test, put it in a sprint, run
the test, fail one step and check that the board moves the requirement to *failed*.

## Deploy

Built and deployed on VibeHub from the `main` branch (`Dockerfile` at the repo root,
port 8080, probes `/healthz` and `/readyz`). The image build runs `go vet` and `go test`,
then the VibeHub pipeline runs secret, SAST, dependency and image scans. Link a PostgreSQL
database to the service so the platform sets `DATABASE_URL`.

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
| 2026-12-15 | Claude Code | Replace the showcase with the tracker the term project asks for | New `internal/status` (status rules + table tests), `internal/store` (schema, migrations, queries, `pgx/v5`), `tracker.go`, `web.go`, all templates, `board.js`, CSS; removed the showcase pages, AI chat, contact form and TR/EN strings; tests in the Dockerfile; docs rewritten. I read each file, ran all tests against a local Postgres and checked every page in a browser | The live sprint board fragment was first rendered without the form token, so the "Remove" buttons would have vanished after the first auto refresh. Caught on review before any commit. The bigger mistake came earlier: the first version was built from the course e-mail instead of the term project PDF |
