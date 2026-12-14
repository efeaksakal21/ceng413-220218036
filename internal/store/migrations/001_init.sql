-- Core tracker schema: project → epic → requirement → test case → step → run result.

CREATE TABLE projects (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    description TEXT NOT NULL DEFAULT '',
    archived    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE epics (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    description TEXT NOT NULL DEFAULT '',
    priority    TEXT NOT NULL DEFAULT 'medium' CHECK (priority IN ('high', 'medium', 'low')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX epics_project_idx ON epics(project_id);

CREATE TABLE requirements (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    epic_id     BIGINT NOT NULL REFERENCES epics(id) ON DELETE CASCADE,
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    description TEXT NOT NULL DEFAULT '',
    acceptance  TEXT NOT NULL DEFAULT '',
    priority    TEXT NOT NULL DEFAULT 'medium' CHECK (priority IN ('high', 'medium', 'low')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX requirements_project_idx ON requirements(project_id);
CREATE INDEX requirements_epic_idx ON requirements(epic_id);

CREATE TABLE test_cases (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title       TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX test_cases_project_idx ON test_cases(project_id);

-- A test case can cover several requirements, and a requirement several tests.
CREATE TABLE test_case_requirements (
    test_case_id   BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    requirement_id BIGINT NOT NULL REFERENCES requirements(id) ON DELETE CASCADE,
    PRIMARY KEY (test_case_id, requirement_id)
);
CREATE INDEX tcr_requirement_idx ON test_case_requirements(requirement_id);

CREATE TABLE test_steps (
    id           BIGSERIAL PRIMARY KEY,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    position     INT NOT NULL,
    action       TEXT NOT NULL CHECK (length(action) BETWEEN 1 AND 1000),
    expected     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX test_steps_case_idx ON test_steps(test_case_id, position);

CREATE TABLE sprints (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    goal        TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL DEFAULT 'planned' CHECK (state IN ('planned', 'active', 'closed')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX sprints_project_idx ON sprints(project_id);

CREATE TABLE sprint_requirements (
    sprint_id      BIGINT NOT NULL REFERENCES sprints(id) ON DELETE CASCADE,
    requirement_id BIGINT NOT NULL REFERENCES requirements(id) ON DELETE CASCADE,
    PRIMARY KEY (sprint_id, requirement_id)
);

-- A run is one execution of a test case. Results are kept per step, so the
-- latest run gives the test's status and older runs form its history.
CREATE TABLE test_runs (
    id           BIGSERIAL PRIMARY KEY,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    executed_by  TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX test_runs_case_idx ON test_runs(test_case_id, id DESC);

CREATE TABLE step_results (
    run_id  BIGINT NOT NULL REFERENCES test_runs(id) ON DELETE CASCADE,
    step_id BIGINT NOT NULL REFERENCES test_steps(id) ON DELETE CASCADE,
    result  TEXT NOT NULL DEFAULT 'not_run' CHECK (result IN ('not_run', 'passed', 'failed')),
    note    TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (run_id, step_id)
);
