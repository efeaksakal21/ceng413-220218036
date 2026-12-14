# FEATURES

FR ranges follow the term project brief. Handlers are in `tracker.go`, queries in
`internal/store/store.go`, status rules in `internal/status/status.go`.

| FR | Capability | Status | Owner (code) | Notes |
|---|---|---|---|---|
| 01–04 | Create, edit, archive / unarchive projects; epics with priority | done | `listProjects`, `updateProject`, `archiveProject`, `createEpic`, `updateEpic`; `projects.html`, `project.html`, `epic.html` | archived project is read-only (POSTs redirect with a notice) |
| 05–08 | Requirements under an epic with acceptance criteria; edit; filter by epic, priority, status, text; linked tests on the requirement page | done | `createRequirement`, `updateRequirement`, `listRequirements`, `showRequirement`; `requirements.html`, `requirement.html` | status filter applied after status is derived |
| 09–13 | Test cases linked to one or more requirements; ordered steps (add, edit, delete, move up/down); copy a test case; edit and delete | done | `createTest`, `updateTest`, `copyTest`, `deleteTest`, `addStep`, `updateStep`, `deleteStep`, `moveStep`; `tests.html`, `testcase.html` | copy keeps steps and links, not runs |
| 14–17 | Sprints: create, edit, add / remove requirements, state planned → active → closed | done | `createSprint`, `updateSprint`, `addToSprint`, `removeFromSprint`, `sprintState`; `sprints.html`, `sprint.html` | |
| 18–21 | Run a test, set each step to passed / failed / not run with a note; derived test and requirement status | done | `startRun`, `showRun`, `setStepResult`; `run.html`; `internal/status` | a run snapshots the steps that exist when it starts |
| 22–23 | Sprint board by status, refreshing itself | done | `showSprint`, `sprintBoard`; `sprint.html` (`board` block), `web/static/js/board.js` | polls every 4 s while the tab is visible |
| 24 | Run history per test case | done | `ListRuns`; `testcase.html` | newest first, last 100 |
| — | Probes `/healthz` (process) and `/readyz` (database) | done | `main.go` | readyz 503 until migrations ran |
| — | SSO login / logout (optional) | done | `auth.go`, `session.go` | gates every page when on |
| — | CSRF protection on every form | done | `web.go` `checkCSRF` | double-submit cookie |
| — | Roles (QA cannot delete a requirement → 403) | not started | | optional |
| — | Evidence attachments | not started | | optional; would need object storage to survive restarts |
| — | AI helpers | not started | | optional |
