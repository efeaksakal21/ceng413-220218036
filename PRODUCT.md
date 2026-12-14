# PRODUCT

**Tracker** is a requirements, sprint and test tracker: the CENG413 term project
(Okan University). Student work, not an official university service.

## Who it is for
A small software team:
- **Project manager:** creates the project, its epics (with a priority) and sprints.
- **Business analyst:** writes functional requirements under epics, with acceptance criteria.
- **QA:** writes test cases linked to requirements, with ordered steps, runs them and
  records a result and a note for each step.

## What it does
- Traceability from top to bottom: epic → requirement → test case → step → run result.
- Status is derived, never typed in:
  - a run fails if any step failed, and passes when every step passed; otherwise it is not run;
  - a test case takes the status of its latest run;
  - a requirement is *failed* if any linked test failed, *verified* when all linked tests
    passed, otherwise *waiting for tests* (also when it has no tests).
- Sprint board with three columns (waiting, failed, verified) that refreshes itself every
  few seconds, so a QA result shows up on the PM's screen without a reload.
- Filters on requirements (epic, priority, status, text), test case copy, step reordering,
  run history, project archive (an archived project is read-only).
- Optional SSO (`/login`, `/logout`) when the platform injects `VK_AUTH_*`; the tester's
  name then comes from the signed-in user.

## Look and feel
Navy and crimson, Red Hat Display / Red Hat Text (self-hosted), server-rendered forms.

## Not done yet (optional parts of the brief)
Role permissions (QA cannot delete requirements → 403), evidence file attachments,
AI helpers (priority suggestions, draft test cases, sprint summary).
