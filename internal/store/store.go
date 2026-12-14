// Package store keeps the tracker's data in PostgreSQL. Every query that takes a
// child id also takes its project id, so a record can only be reached through the
// project it belongs to.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/efeaksakal21/ceng413-220218036/internal/status"
)

// ErrNotFound means the record does not exist in that project.
var ErrNotFound = errors.New("not found")

// ErrInvalid means the input broke a rule of the schema (empty name, bad value).
var ErrInvalid = errors.New("invalid input")

//go:embed migrations/*.sql
var migrations embed.FS

// Store wraps a connection pool.
type Store struct{ pool *pgxpool.Pool }

// Open connects to databaseURL with at most maxConns connections.
func Open(ctx context.Context, databaseURL string, maxConns int32) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	cfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database for /readyz.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Migrate applies the embedded migrations in order. An advisory lock makes it
// safe when several replicas start at once: one migrates, the others wait.
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	const lockID = 413_220_218_036
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lockID) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
		var done bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)", version).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES ($1)", version); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// mapErr turns "no rows" into ErrNotFound and schema rule violations into ErrInvalid.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23514", "23502", "22001": // check, not null, too long
			return fmt.Errorf("%w: %s", ErrInvalid, pg.ConstraintName)
		case "23503": // foreign key: the parent is gone or belongs elsewhere
			return ErrNotFound
		}
	}
	return err
}

// mustAffect returns ErrNotFound when an update or delete matched nothing.
func mustAffect(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- projects ---------------------------------------------------------------

type Project struct {
	ID          int64
	Name        string
	Description string
	Archived    bool
	CreatedAt   time.Time
}

func (s *Store) ListProjects(ctx context.Context, includeArchived bool) ([]Project, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, description, archived, created_at FROM projects
		WHERE $1 OR NOT archived ORDER BY archived, id DESC`, includeArchived)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Project, error) {
		var p Project
		err := r.Scan(&p.ID, &p.Name, &p.Description, &p.Archived, &p.CreatedAt)
		return p, err
	})
}

func (s *Store) GetProject(ctx context.Context, id int64) (Project, error) {
	var p Project
	err := s.pool.QueryRow(ctx, `SELECT id, name, description, archived, created_at FROM projects WHERE id=$1`, id).
		Scan(&p.ID, &p.Name, &p.Description, &p.Archived, &p.CreatedAt)
	return p, mapErr(err)
}

func (s *Store) CreateProject(ctx context.Context, name, description string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO projects(name, description) VALUES ($1, $2) RETURNING id`, name, description).Scan(&id)
	return id, mapErr(err)
}

func (s *Store) UpdateProject(ctx context.Context, id int64, name, description string) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE projects SET name=$2, description=$3 WHERE id=$1`, id, name, description))
}

func (s *Store) SetProjectArchived(ctx context.Context, id int64, archived bool) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE projects SET archived=$2 WHERE id=$1`, id, archived))
}

// ---- epics ------------------------------------------------------------------

type Epic struct {
	ID          int64
	ProjectID   int64
	Title       string
	Description string
	Priority    string
}

const epicCols = `id, project_id, title, description, priority`

func scanEpic(r pgx.Row) (Epic, error) {
	var e Epic
	err := r.Scan(&e.ID, &e.ProjectID, &e.Title, &e.Description, &e.Priority)
	return e, err
}

func (s *Store) ListEpics(ctx context.Context, projectID int64) ([]Epic, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+epicCols+` FROM epics WHERE project_id=$1
		ORDER BY CASE priority WHEN 'high' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END, id`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Epic, error) { return scanEpic(r) })
}

func (s *Store) GetEpic(ctx context.Context, projectID, id int64) (Epic, error) {
	e, err := scanEpic(s.pool.QueryRow(ctx, `SELECT `+epicCols+` FROM epics WHERE project_id=$1 AND id=$2`, projectID, id))
	return e, mapErr(err)
}

func (s *Store) CreateEpic(ctx context.Context, projectID int64, title, description, priority string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO epics(project_id, title, description, priority) VALUES ($1,$2,$3,$4) RETURNING id`,
		projectID, title, description, priority).Scan(&id)
	return id, mapErr(err)
}

func (s *Store) UpdateEpic(ctx context.Context, projectID, id int64, title, description, priority string) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE epics SET title=$3, description=$4, priority=$5 WHERE project_id=$1 AND id=$2`,
		projectID, id, title, description, priority))
}

// ---- requirements -----------------------------------------------------------

type Requirement struct {
	ID          int64
	ProjectID   int64
	EpicID      int64
	EpicTitle   string
	Title       string
	Description string
	Acceptance  string
	Priority    string
	UpdatedAt   time.Time
	Status      status.Requirement
	TestCount   int
}

// RequirementFilter narrows ListRequirements. Zero values mean "any".
type RequirementFilter struct {
	EpicID   int64
	Priority string
	Status   status.Requirement
	Query    string
}

const reqCols = `r.id, r.project_id, r.epic_id, e.title, r.title, r.description, r.acceptance, r.priority, r.updated_at`

func scanReq(r pgx.Row) (Requirement, error) {
	var q Requirement
	err := r.Scan(&q.ID, &q.ProjectID, &q.EpicID, &q.EpicTitle, &q.Title, &q.Description, &q.Acceptance, &q.Priority, &q.UpdatedAt)
	return q, err
}

func (s *Store) ListRequirements(ctx context.Context, projectID int64, f RequirementFilter) ([]Requirement, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+reqCols+` FROM requirements r JOIN epics e ON e.id = r.epic_id
		WHERE r.project_id=$1
		  AND ($2 = 0 OR r.epic_id = $2)
		  AND ($3 = '' OR r.priority = $3)
		  AND ($4 = '' OR r.title ILIKE '%' || $4 || '%' OR r.description ILIKE '%' || $4 || '%')
		ORDER BY r.id`, projectID, f.EpicID, f.Priority, f.Query)
	if err != nil {
		return nil, err
	}
	reqs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Requirement, error) { return scanReq(r) })
	if err != nil {
		return nil, err
	}
	if err := s.fillRequirementStatus(ctx, projectID, reqs); err != nil {
		return nil, err
	}
	if f.Status == "" {
		return reqs, nil
	}
	out := reqs[:0]
	for _, r := range reqs {
		if r.Status == f.Status {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *Store) GetRequirement(ctx context.Context, projectID, id int64) (Requirement, error) {
	r, err := scanReq(s.pool.QueryRow(ctx, `SELECT `+reqCols+` FROM requirements r JOIN epics e ON e.id = r.epic_id
		WHERE r.project_id=$1 AND r.id=$2`, projectID, id))
	if err != nil {
		return r, mapErr(err)
	}
	one := []Requirement{r}
	if err := s.fillRequirementStatus(ctx, projectID, one); err != nil {
		return r, err
	}
	return one[0], nil
}

func (s *Store) CreateRequirement(ctx context.Context, projectID, epicID int64, title, description, acceptance, priority string) (int64, error) {
	var id int64
	// The epic must belong to the same project.
	err := s.pool.QueryRow(ctx, `INSERT INTO requirements(project_id, epic_id, title, description, acceptance, priority)
		SELECT $1, e.id, $3, $4, $5, $6 FROM epics e WHERE e.id=$2 AND e.project_id=$1 RETURNING id`,
		projectID, epicID, title, description, acceptance, priority).Scan(&id)
	return id, mapErr(err)
}

func (s *Store) UpdateRequirement(ctx context.Context, projectID, id, epicID int64, title, description, acceptance, priority string) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE requirements SET epic_id=$3, title=$4, description=$5, acceptance=$6, priority=$7, updated_at=now()
		WHERE project_id=$1 AND id=$2 AND EXISTS (SELECT 1 FROM epics WHERE id=$3 AND project_id=$1)`,
		projectID, id, epicID, title, description, acceptance, priority))
}

// ---- derived status ---------------------------------------------------------

// testStatuses returns the status of every test case in the project, taken from
// each case's latest run.
func (s *Store) testStatuses(ctx context.Context, projectID int64) (map[int64]status.Test, error) {
	rows, err := s.pool.Query(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (tr.test_case_id) tr.test_case_id, tr.id AS run_id
			FROM test_runs tr JOIN test_cases tc ON tc.id = tr.test_case_id
			WHERE tc.project_id = $1
			ORDER BY tr.test_case_id, tr.id DESC)
		SELECT tc.id, sr.result
		FROM test_cases tc
		LEFT JOIN latest l ON l.test_case_id = tc.id
		LEFT JOIN step_results sr ON sr.run_id = l.run_id
		WHERE tc.project_id = $1`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := map[int64][]status.Step{}
	for rows.Next() {
		var id int64
		var result *string
		if err := rows.Scan(&id, &result); err != nil {
			return nil, err
		}
		if _, ok := steps[id]; !ok {
			steps[id] = nil
		}
		if result != nil {
			steps[id] = append(steps[id], status.Step(*result))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make(map[int64]status.Test, len(steps))
	for id, st := range steps {
		out[id] = status.OfRun(st)
	}
	return out, nil
}

// requirementStatuses returns the derived status and test count of every
// requirement in the project.
func (s *Store) requirementStatuses(ctx context.Context, projectID int64) (map[int64]status.Requirement, map[int64]int, error) {
	tests, err := s.testStatuses(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT r.id, tcr.test_case_id FROM requirements r
		LEFT JOIN test_case_requirements tcr ON tcr.requirement_id = r.id
		WHERE r.project_id = $1`, projectID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	per := map[int64][]status.Test{}
	for rows.Next() {
		var reqID int64
		var tcID *int64
		if err := rows.Scan(&reqID, &tcID); err != nil {
			return nil, nil, err
		}
		if _, ok := per[reqID]; !ok {
			per[reqID] = nil
		}
		if tcID != nil {
			per[reqID] = append(per[reqID], tests[*tcID])
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	st := make(map[int64]status.Requirement, len(per))
	counts := make(map[int64]int, len(per))
	for id, ts := range per {
		st[id] = status.OfRequirement(ts)
		counts[id] = len(ts)
	}
	return st, counts, nil
}

func (s *Store) fillRequirementStatus(ctx context.Context, projectID int64, reqs []Requirement) error {
	if len(reqs) == 0 {
		return nil
	}
	st, counts, err := s.requirementStatuses(ctx, projectID)
	if err != nil {
		return err
	}
	for i := range reqs {
		reqs[i].Status = st[reqs[i].ID]
		if reqs[i].Status == "" {
			reqs[i].Status = status.ReqWaiting
		}
		reqs[i].TestCount = counts[reqs[i].ID]
	}
	return nil
}

// ---- test cases and steps ---------------------------------------------------

type TestCase struct {
	ID             int64
	ProjectID      int64
	Title          string
	Description    string
	RequirementIDs []int64
	Status         status.Test
	StepCount      int
}

type Step struct {
	ID       int64
	Position int
	Action   string
	Expected string
}

// ListTestCases returns the project's test cases; when requirementID is not 0,
// only those linked to that requirement.
func (s *Store) ListTestCases(ctx context.Context, projectID, requirementID int64) ([]TestCase, error) {
	rows, err := s.pool.Query(ctx, `SELECT tc.id, tc.project_id, tc.title, tc.description,
			COALESCE(array_agg(DISTINCT tcr.requirement_id) FILTER (WHERE tcr.requirement_id IS NOT NULL), '{}'),
			(SELECT count(*) FROM test_steps ts WHERE ts.test_case_id = tc.id)
		FROM test_cases tc LEFT JOIN test_case_requirements tcr ON tcr.test_case_id = tc.id
		WHERE tc.project_id = $1
		  AND ($2 = 0 OR EXISTS (SELECT 1 FROM test_case_requirements x WHERE x.test_case_id = tc.id AND x.requirement_id = $2))
		GROUP BY tc.id ORDER BY tc.id`, projectID, requirementID)
	if err != nil {
		return nil, err
	}
	cases, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TestCase, error) {
		var t TestCase
		err := r.Scan(&t.ID, &t.ProjectID, &t.Title, &t.Description, &t.RequirementIDs, &t.StepCount)
		return t, err
	})
	if err != nil {
		return nil, err
	}
	st, err := s.testStatuses(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for i := range cases {
		cases[i].Status = st[cases[i].ID]
		if cases[i].Status == "" {
			cases[i].Status = status.TestNotRun
		}
	}
	return cases, nil
}

func (s *Store) GetTestCase(ctx context.Context, projectID, id int64) (TestCase, []Step, error) {
	var t TestCase
	err := s.pool.QueryRow(ctx, `SELECT tc.id, tc.project_id, tc.title, tc.description,
			COALESCE(array_agg(tcr.requirement_id ORDER BY tcr.requirement_id) FILTER (WHERE tcr.requirement_id IS NOT NULL), '{}')
		FROM test_cases tc LEFT JOIN test_case_requirements tcr ON tcr.test_case_id = tc.id
		WHERE tc.project_id=$1 AND tc.id=$2 GROUP BY tc.id`, projectID, id).
		Scan(&t.ID, &t.ProjectID, &t.Title, &t.Description, &t.RequirementIDs)
	if err != nil {
		return t, nil, mapErr(err)
	}
	steps, err := s.listSteps(ctx, id)
	if err != nil {
		return t, nil, err
	}
	t.StepCount = len(steps)
	st, err := s.testStatuses(ctx, projectID)
	if err != nil {
		return t, nil, err
	}
	t.Status = st[id]
	if t.Status == "" {
		t.Status = status.TestNotRun
	}
	return t, steps, nil
}

func (s *Store) listSteps(ctx context.Context, testCaseID int64) ([]Step, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, position, action, expected FROM test_steps WHERE test_case_id=$1 ORDER BY position, id`, testCaseID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Step, error) {
		var st Step
		err := r.Scan(&st.ID, &st.Position, &st.Action, &st.Expected)
		return st, err
	})
}

// setLinks replaces a test case's requirement links, keeping only requirements
// of the same project.
func setLinks(ctx context.Context, tx pgx.Tx, projectID, testCaseID int64, reqIDs []int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM test_case_requirements WHERE test_case_id=$1`, testCaseID); err != nil {
		return err
	}
	if len(reqIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO test_case_requirements(test_case_id, requirement_id)
		SELECT $1, r.id FROM requirements r WHERE r.project_id=$2 AND r.id = ANY($3)`, testCaseID, projectID, reqIDs)
	return err
}

func (s *Store) CreateTestCase(ctx context.Context, projectID int64, title, description string, reqIDs []int64) (int64, error) {
	var id int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO test_cases(project_id, title, description)
			SELECT id, $2, $3 FROM projects WHERE id=$1 RETURNING id`, projectID, title, description).Scan(&id); err != nil {
			return err
		}
		return setLinks(ctx, tx, projectID, id, reqIDs)
	})
	return id, mapErr(err)
}

func (s *Store) UpdateTestCase(ctx context.Context, projectID, id int64, title, description string, reqIDs []int64) error {
	return mapErr(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE test_cases SET title=$3, description=$4 WHERE project_id=$1 AND id=$2`, projectID, id, title, description)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return setLinks(ctx, tx, projectID, id, reqIDs)
	}))
}

func (s *Store) DeleteTestCase(ctx context.Context, projectID, id int64) error {
	return mustAffect(s.pool.Exec(ctx, `DELETE FROM test_cases WHERE project_id=$1 AND id=$2`, projectID, id))
}

// CopyTestCase duplicates a test case with its steps and requirement links, but
// not its runs: the copy starts as not run.
func (s *Store) CopyTestCase(ctx context.Context, projectID, id int64) (int64, error) {
	var newID int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO test_cases(project_id, title, description)
			SELECT project_id, left('Copy of ' || title, 200), description FROM test_cases WHERE project_id=$1 AND id=$2
			RETURNING id`, projectID, id).Scan(&newID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO test_steps(test_case_id, position, action, expected)
			SELECT $2, position, action, expected FROM test_steps WHERE test_case_id=$1`, id, newID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO test_case_requirements(test_case_id, requirement_id)
			SELECT $2, requirement_id FROM test_case_requirements WHERE test_case_id=$1`, id, newID)
		return err
	})
	return newID, mapErr(err)
}

// caseInProject is the guard used by step and run queries.
const caseInProject = `EXISTS (SELECT 1 FROM test_cases tc WHERE tc.id = $2 AND tc.project_id = $1)`

func (s *Store) AddStep(ctx context.Context, projectID, testCaseID int64, action, expected string) error {
	return mustAffect(s.pool.Exec(ctx, `INSERT INTO test_steps(test_case_id, position, action, expected)
		SELECT $2, COALESCE((SELECT max(position) FROM test_steps WHERE test_case_id=$2), 0) + 1, $3, $4
		WHERE `+caseInProject, projectID, testCaseID, action, expected))
}

func (s *Store) UpdateStep(ctx context.Context, projectID, testCaseID, stepID int64, action, expected string) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE test_steps SET action=$4, expected=$5
		WHERE id=$3 AND test_case_id=$2 AND `+caseInProject, projectID, testCaseID, stepID, action, expected))
}

func (s *Store) DeleteStep(ctx context.Context, projectID, testCaseID, stepID int64) error {
	return mapErr(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM test_steps WHERE id=$3 AND test_case_id=$2 AND `+caseInProject, projectID, testCaseID, stepID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return renumber(ctx, tx, testCaseID)
	}))
}

// MoveStep swaps a step with its neighbour; up is towards position 1.
func (s *Store) MoveStep(ctx context.Context, projectID, testCaseID, stepID int64, up bool) error {
	return mapErr(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var pos int
		if err := tx.QueryRow(ctx, `SELECT position FROM test_steps WHERE id=$3 AND test_case_id=$2 AND `+caseInProject+` FOR UPDATE`,
			projectID, testCaseID, stepID).Scan(&pos); err != nil {
			return err
		}
		other := pos + 1
		if up {
			other = pos - 1
		}
		tag, err := tx.Exec(ctx, `UPDATE test_steps SET position=$3 WHERE test_case_id=$1 AND position=$2`, testCaseID, other, pos)
		if err != nil || tag.RowsAffected() == 0 {
			return err // already first or last: nothing to do
		}
		_, err = tx.Exec(ctx, `UPDATE test_steps SET position=$2 WHERE id=$1`, stepID, other)
		return err
	}))
}

func renumber(ctx context.Context, tx pgx.Tx, testCaseID int64) error {
	_, err := tx.Exec(ctx, `UPDATE test_steps t SET position = n.rn FROM (
		SELECT id, row_number() OVER (ORDER BY position, id) AS rn FROM test_steps WHERE test_case_id=$1) n
		WHERE t.id = n.id`, testCaseID)
	return err
}

// ---- sprints ----------------------------------------------------------------

type Sprint struct {
	ID        int64
	ProjectID int64
	Name      string
	Goal      string
	State     string
	Board     status.Board
}

// SprintStates in their normal order.
var SprintStates = []string{"planned", "active", "closed"}

func (s *Store) ListSprints(ctx context.Context, projectID int64) ([]Sprint, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, project_id, name, goal, state FROM sprints WHERE project_id=$1
		ORDER BY CASE state WHEN 'active' THEN 0 WHEN 'planned' THEN 1 ELSE 2 END, id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	sprints, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Sprint, error) {
		var sp Sprint
		err := r.Scan(&sp.ID, &sp.ProjectID, &sp.Name, &sp.Goal, &sp.State)
		return sp, err
	})
	if err != nil || len(sprints) == 0 {
		return sprints, err
	}
	st, _, err := s.requirementStatuses(ctx, projectID)
	if err != nil {
		return nil, err
	}
	members, err := s.sprintMembers(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for i := range sprints {
		var rs []status.Requirement
		for _, id := range members[sprints[i].ID] {
			rs = append(rs, st[id])
		}
		sprints[i].Board = status.OfSprint(rs)
	}
	return sprints, nil
}

func (s *Store) sprintMembers(ctx context.Context, projectID int64) (map[int64][]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT sr.sprint_id, sr.requirement_id FROM sprint_requirements sr
		JOIN sprints sp ON sp.id = sr.sprint_id WHERE sp.project_id=$1`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int64{}
	for rows.Next() {
		var sid, rid int64
		if err := rows.Scan(&sid, &rid); err != nil {
			return nil, err
		}
		out[sid] = append(out[sid], rid)
	}
	return out, rows.Err()
}

// GetSprint returns the sprint and its requirements with their live status.
func (s *Store) GetSprint(ctx context.Context, projectID, id int64) (Sprint, []Requirement, error) {
	var sp Sprint
	err := s.pool.QueryRow(ctx, `SELECT id, project_id, name, goal, state FROM sprints WHERE project_id=$1 AND id=$2`, projectID, id).
		Scan(&sp.ID, &sp.ProjectID, &sp.Name, &sp.Goal, &sp.State)
	if err != nil {
		return sp, nil, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+reqCols+` FROM requirements r JOIN epics e ON e.id = r.epic_id
		JOIN sprint_requirements sr ON sr.requirement_id = r.id WHERE sr.sprint_id=$1 ORDER BY r.id`, id)
	if err != nil {
		return sp, nil, err
	}
	reqs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Requirement, error) { return scanReq(r) })
	if err != nil {
		return sp, nil, err
	}
	if err := s.fillRequirementStatus(ctx, projectID, reqs); err != nil {
		return sp, nil, err
	}
	var rs []status.Requirement
	for _, r := range reqs {
		rs = append(rs, r.Status)
	}
	sp.Board = status.OfSprint(rs)
	return sp, reqs, nil
}

func (s *Store) CreateSprint(ctx context.Context, projectID int64, name, goal string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO sprints(project_id, name, goal) SELECT id, $2, $3 FROM projects WHERE id=$1 RETURNING id`,
		projectID, name, goal).Scan(&id)
	return id, mapErr(err)
}

func (s *Store) UpdateSprint(ctx context.Context, projectID, id int64, name, goal string) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE sprints SET name=$3, goal=$4 WHERE project_id=$1 AND id=$2`, projectID, id, name, goal))
}

func (s *Store) SetSprintState(ctx context.Context, projectID, id int64, state string) error {
	return mustAffect(s.pool.Exec(ctx, `UPDATE sprints SET state=$3 WHERE project_id=$1 AND id=$2`, projectID, id, state))
}

func (s *Store) AddToSprint(ctx context.Context, projectID, sprintID, reqID int64) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO sprint_requirements(sprint_id, requirement_id)
		SELECT sp.id, r.id FROM sprints sp JOIN requirements r ON r.project_id = sp.project_id
		WHERE sp.project_id=$1 AND sp.id=$2 AND r.id=$3 ON CONFLICT DO NOTHING`, projectID, sprintID, reqID)
	return mapErr(err)
}

func (s *Store) RemoveFromSprint(ctx context.Context, projectID, sprintID, reqID int64) error {
	return mustAffect(s.pool.Exec(ctx, `DELETE FROM sprint_requirements sr USING sprints sp
		WHERE sr.sprint_id = sp.id AND sp.project_id=$1 AND sp.id=$2 AND sr.requirement_id=$3`, projectID, sprintID, reqID))
}

// ---- runs -------------------------------------------------------------------

type Run struct {
	ID         int64
	TestCaseID int64
	ExecutedBy string
	CreatedAt  time.Time
	Status     status.Test
}

type StepResult struct {
	Step
	Result status.Step
	Note   string
}

// StartRun creates a run with every current step set to not run.
func (s *Store) StartRun(ctx context.Context, projectID, testCaseID int64, executedBy string) (int64, error) {
	var id int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO test_runs(test_case_id, executed_by) SELECT $2, $3 WHERE `+caseInProject+` RETURNING id`,
			projectID, testCaseID, executedBy).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO step_results(run_id, step_id) SELECT $1, id FROM test_steps WHERE test_case_id=$2`, id, testCaseID)
		return err
	})
	return id, mapErr(err)
}

// ListRuns returns the run history of a test case, newest first.
func (s *Store) ListRuns(ctx context.Context, projectID, testCaseID int64) ([]Run, error) {
	rows, err := s.pool.Query(ctx, `SELECT tr.id, tr.test_case_id, tr.executed_by, tr.created_at,
			COALESCE(array_agg(sr.result) FILTER (WHERE sr.result IS NOT NULL), '{}')
		FROM test_runs tr LEFT JOIN step_results sr ON sr.run_id = tr.id
		WHERE tr.test_case_id=$2 AND `+caseInProject+`
		GROUP BY tr.id ORDER BY tr.id DESC LIMIT 100`, projectID, testCaseID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) {
		var run Run
		var results []string
		if err := r.Scan(&run.ID, &run.TestCaseID, &run.ExecutedBy, &run.CreatedAt, &results); err != nil {
			return run, err
		}
		steps := make([]status.Step, len(results))
		for i, x := range results {
			steps[i] = status.Step(x)
		}
		run.Status = status.OfRun(steps)
		return run, nil
	})
}

// GetRun returns a run and its step results in step order.
func (s *Store) GetRun(ctx context.Context, projectID, testCaseID, runID int64) (Run, []StepResult, error) {
	var run Run
	err := s.pool.QueryRow(ctx, `SELECT id, test_case_id, executed_by, created_at FROM test_runs
		WHERE id=$3 AND test_case_id=$2 AND `+caseInProject, projectID, testCaseID, runID).
		Scan(&run.ID, &run.TestCaseID, &run.ExecutedBy, &run.CreatedAt)
	if err != nil {
		return run, nil, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT ts.id, ts.position, ts.action, ts.expected, sr.result, sr.note
		FROM step_results sr JOIN test_steps ts ON ts.id = sr.step_id WHERE sr.run_id=$1 ORDER BY ts.position, ts.id`, runID)
	if err != nil {
		return run, nil, err
	}
	results, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (StepResult, error) {
		var x StepResult
		var res string
		err := r.Scan(&x.ID, &x.Position, &x.Action, &x.Expected, &res, &x.Note)
		x.Result = status.Step(res)
		return x, err
	})
	if err != nil {
		return run, nil, err
	}
	steps := make([]status.Step, len(results))
	for i, x := range results {
		steps[i] = x.Result
	}
	run.Status = status.OfRun(steps)
	return run, results, nil
}

// SetStepResult records one step's result in a run.
func (s *Store) SetStepResult(ctx context.Context, projectID, testCaseID, runID, stepID int64, result status.Step, note string) error {
	if !result.Valid() {
		return ErrInvalid
	}
	return mustAffect(s.pool.Exec(ctx, `UPDATE step_results sr SET result=$5, note=$6
		FROM test_runs tr
		WHERE sr.run_id = tr.id AND tr.id=$3 AND tr.test_case_id=$2 AND sr.step_id=$4 AND `+caseInProject,
		projectID, testCaseID, runID, stepID, string(result), note))
}
