package main

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/efeaksakal21/ceng413-220218036/internal/status"
	"github.com/efeaksakal21/ceng413-220218036/internal/store"
)

// trackerRoutes registers every tracker page. All writes are POST forms that
// redirect afterwards; FR numbers refer to the term project brief.
func (a *App) trackerRoutes(m *http.ServeMux) {
	// Projects and epics (FR-01 … FR-04)
	m.HandleFunc("GET /{$}", a.listProjects)
	m.HandleFunc("POST /projects", a.createProject)
	m.HandleFunc("GET /p/{pid}", a.showProject)
	m.HandleFunc("POST /p/{pid}", a.updateProject)
	m.HandleFunc("POST /p/{pid}/archive", a.archiveProject)
	m.HandleFunc("POST /p/{pid}/epics", a.createEpic)
	m.HandleFunc("GET /p/{pid}/epics/{eid}", a.showEpic)
	m.HandleFunc("POST /p/{pid}/epics/{eid}", a.updateEpic)

	// Requirements (FR-05 … FR-08)
	m.HandleFunc("GET /p/{pid}/requirements", a.listRequirements)
	m.HandleFunc("POST /p/{pid}/requirements", a.createRequirement)
	m.HandleFunc("GET /p/{pid}/requirements/{rid}", a.showRequirement)
	m.HandleFunc("POST /p/{pid}/requirements/{rid}", a.updateRequirement)

	// Test cases and steps (FR-09 … FR-13)
	m.HandleFunc("GET /p/{pid}/tests", a.listTests)
	m.HandleFunc("POST /p/{pid}/tests", a.createTest)
	m.HandleFunc("GET /p/{pid}/tests/{tid}", a.showTest)
	m.HandleFunc("POST /p/{pid}/tests/{tid}", a.updateTest)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/copy", a.copyTest)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/delete", a.deleteTest)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/steps", a.addStep)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/steps/{sid}", a.updateStep)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/steps/{sid}/delete", a.deleteStep)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/steps/{sid}/move", a.moveStep)

	// Sprints (FR-14 … FR-17) and the live board (FR-22, FR-23)
	m.HandleFunc("GET /p/{pid}/sprints", a.listSprints)
	m.HandleFunc("POST /p/{pid}/sprints", a.createSprint)
	m.HandleFunc("GET /p/{pid}/sprints/{sid}", a.showSprint)
	m.HandleFunc("GET /p/{pid}/sprints/{sid}/board", a.sprintBoard)
	m.HandleFunc("POST /p/{pid}/sprints/{sid}", a.updateSprint)
	m.HandleFunc("POST /p/{pid}/sprints/{sid}/state", a.sprintState)
	m.HandleFunc("POST /p/{pid}/sprints/{sid}/add", a.addToSprint)
	m.HandleFunc("POST /p/{pid}/sprints/{sid}/remove", a.removeFromSprint)

	// Test execution (FR-18 … FR-21, FR-24)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/runs", a.startRun)
	m.HandleFunc("GET /p/{pid}/tests/{tid}/runs/{run}", a.showRun)
	m.HandleFunc("POST /p/{pid}/tests/{tid}/runs/{run}/steps/{sid}", a.setStepResult)

	m.HandleFunc("/", a.notFound)
}

// project loads the {pid} project. A POST to an archived project is refused,
// except the request that unarchives it.
func (a *App) project(w http.ResponseWriter, r *http.Request) (store.Project, string, bool) {
	id, ok := pathID(r, "pid")
	if !ok {
		a.notFound(w, r)
		return store.Project{}, "", false
	}
	p, err := a.db.GetProject(r.Context(), id)
	if err != nil {
		a.fail(w, r, err, "/")
		return p, "", false
	}
	base := fmt.Sprintf("/p/%d", p.ID)
	if r.Method == http.MethodPost && p.Archived && r.URL.Path != base+"/archive" {
		redirect(w, r, base, "archived")
		return p, base, false
	}
	return p, base, true
}

// ids reads further numeric path values; on a bad one it answers 404.
func (a *App) ids(w http.ResponseWriter, r *http.Request, names ...string) ([]int64, bool) {
	out := make([]int64, len(names))
	for i, n := range names {
		id, ok := pathID(r, n)
		if !ok {
			a.notFound(w, r)
			return nil, false
		}
		out[i] = id
	}
	return out, true
}

// ---- projects and epics -----------------------------------------------------

type projectsData struct {
	Projects     []store.Project
	ShowArchived bool
}

func (a *App) listProjects(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("archived") == "1"
	ps, err := a.db.ListProjects(r.Context(), all)
	if err != nil {
		a.fail(w, r, err, "/")
		return
	}
	a.render(w, r, http.StatusOK, "projects.html", pageData{Title: "Projects", Data: projectsData{ps, all}})
}

func (a *App) createProject(w http.ResponseWriter, r *http.Request) {
	name, ok1 := text(r, "name", 120, true)
	desc, ok2 := text(r, "description", 5000, false)
	if !ok1 || !ok2 {
		redirect(w, r, "/", "invalid")
		return
	}
	id, err := a.db.CreateProject(r.Context(), name, desc)
	if err != nil {
		a.fail(w, r, err, "/")
		return
	}
	redirect(w, r, fmt.Sprintf("/p/%d", id), "created")
}

type projectData struct {
	Epics      []store.Epic
	Sprints    []store.Sprint
	Board      status.Board // all requirements of the project
	Priorities []string
}

func (a *App) showProject(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	epics, err := a.db.ListEpics(ctx, p.ID)
	if err != nil {
		a.fail(w, r, err, "/")
		return
	}
	sprints, err := a.db.ListSprints(ctx, p.ID)
	if err != nil {
		a.fail(w, r, err, "/")
		return
	}
	reqs, err := a.db.ListRequirements(ctx, p.ID, store.RequirementFilter{})
	if err != nil {
		a.fail(w, r, err, "/")
		return
	}
	var rs []status.Requirement
	for _, q := range reqs {
		rs = append(rs, q.Status)
	}
	a.render(w, r, http.StatusOK, "project.html", pageData{
		Title: p.Name, Active: "overview", Project: &p,
		Data: projectData{epics, sprints, status.OfSprint(rs), priorities},
	})
}

func (a *App) updateProject(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	name, ok1 := text(r, "name", 120, true)
	desc, ok2 := text(r, "description", 5000, false)
	if !ok1 || !ok2 {
		redirect(w, r, base, "invalid")
		return
	}
	if err := a.db.UpdateProject(r.Context(), p.ID, name, desc); err != nil {
		a.fail(w, r, err, base)
		return
	}
	redirect(w, r, base, "saved")
}

func (a *App) archiveProject(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	archive := r.PostFormValue("archived") == "1"
	if err := a.db.SetProjectArchived(r.Context(), p.ID, archive); err != nil {
		a.fail(w, r, err, base)
		return
	}
	redirect(w, r, base, "saved")
}

func (a *App) createEpic(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	title, ok1 := text(r, "title", 200, true)
	desc, ok2 := text(r, "description", 5000, false)
	prio, ok3 := priority(r)
	if !ok1 || !ok2 || !ok3 {
		redirect(w, r, base, "invalid")
		return
	}
	if _, err := a.db.CreateEpic(r.Context(), p.ID, title, desc, prio); err != nil {
		a.fail(w, r, err, base)
		return
	}
	redirect(w, r, base, "created")
}

type epicData struct {
	Epic         store.Epic
	Requirements []store.Requirement
	Priorities   []string
}

func (a *App) showEpic(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "eid")
	if !ok {
		return
	}
	e, err := a.db.GetEpic(r.Context(), p.ID, ids[0])
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	reqs, err := a.db.ListRequirements(r.Context(), p.ID, store.RequirementFilter{EpicID: e.ID})
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	a.render(w, r, http.StatusOK, "epic.html", pageData{Title: e.Title, Active: "overview", Project: &p,
		Data: epicData{e, reqs, priorities}})
}

func (a *App) updateEpic(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "eid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/epics/%d", base, ids[0])
	title, ok1 := text(r, "title", 200, true)
	desc, ok2 := text(r, "description", 5000, false)
	prio, ok3 := priority(r)
	if !ok1 || !ok2 || !ok3 {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.UpdateEpic(r.Context(), p.ID, ids[0], title, desc, prio); err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, back, "saved")
}

// ---- requirements -----------------------------------------------------------

var reqStatuses = []status.Requirement{status.ReqWaiting, status.ReqFailed, status.ReqVerified}

type requirementsData struct {
	Requirements []store.Requirement
	Epics        []store.Epic
	Filter       store.RequirementFilter
	Priorities   []string
	Statuses     []status.Requirement
}

func (a *App) listRequirements(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := store.RequirementFilter{Query: q.Get("q")}
	fmt.Sscan(q.Get("epic"), &f.EpicID) //nolint:errcheck // empty means any epic
	if slices.Contains(priorities, q.Get("priority")) {
		f.Priority = q.Get("priority")
	}
	if st := status.Requirement(q.Get("status")); slices.Contains(reqStatuses, st) {
		f.Status = st
	}
	reqs, err := a.db.ListRequirements(r.Context(), p.ID, f)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	epics, err := a.db.ListEpics(r.Context(), p.ID)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	a.render(w, r, http.StatusOK, "requirements.html", pageData{Title: "Requirements", Active: "requirements", Project: &p,
		Data: requirementsData{reqs, epics, f, priorities, reqStatuses}})
}

func (a *App) requirementForm(r *http.Request) (epic int64, title, desc, acc, prio string, ok bool) {
	title, ok1 := text(r, "title", 200, true)
	desc, ok2 := text(r, "description", 5000, false)
	acc, ok3 := text(r, "acceptance", 5000, false)
	prio, ok4 := priority(r)
	epic = formID(r, "epic_id")
	return epic, title, desc, acc, prio, ok1 && ok2 && ok3 && ok4 && epic > 0
}

func (a *App) createRequirement(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	back := base + "/requirements"
	epic, title, desc, acc, prio, ok := a.requirementForm(r)
	if !ok {
		redirect(w, r, back, "invalid")
		return
	}
	id, err := a.db.CreateRequirement(r.Context(), p.ID, epic, title, desc, acc, prio)
	if err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, fmt.Sprintf("%s/%d", back, id), "created")
}

type requirementData struct {
	Requirement store.Requirement
	Tests       []store.TestCase
	Epics       []store.Epic
	Priorities  []string
}

func (a *App) showRequirement(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "rid")
	if !ok {
		return
	}
	ctx := r.Context()
	req, err := a.db.GetRequirement(ctx, p.ID, ids[0])
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	tests, err := a.db.ListTestCases(ctx, p.ID, req.ID)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	epics, err := a.db.ListEpics(ctx, p.ID)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	a.render(w, r, http.StatusOK, "requirement.html", pageData{Title: req.Title, Active: "requirements", Project: &p,
		Data: requirementData{req, tests, epics, priorities}})
}

func (a *App) updateRequirement(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "rid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/requirements/%d", base, ids[0])
	epic, title, desc, acc, prio, ok := a.requirementForm(r)
	if !ok {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.UpdateRequirement(r.Context(), p.ID, ids[0], epic, title, desc, acc, prio); err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, back, "saved")
}

// ---- test cases and steps ---------------------------------------------------

type testsData struct {
	Tests        []store.TestCase
	Requirements []store.Requirement
	Preselect    int64 // requirement to tick in the new-test form
}

func (a *App) listTests(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	tests, err := a.db.ListTestCases(r.Context(), p.ID, 0)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	reqs, err := a.db.ListRequirements(r.Context(), p.ID, store.RequirementFilter{})
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	var pre int64
	fmt.Sscan(r.URL.Query().Get("req"), &pre) //nolint:errcheck // optional
	a.render(w, r, http.StatusOK, "tests.html", pageData{Title: "Test cases", Active: "tests", Project: &p,
		Data: testsData{tests, reqs, pre}})
}

func (a *App) createTest(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	back := base + "/tests"
	title, ok1 := text(r, "title", 200, true)
	desc, ok2 := text(r, "description", 5000, false)
	if !ok1 || !ok2 {
		redirect(w, r, back, "invalid")
		return
	}
	id, err := a.db.CreateTestCase(r.Context(), p.ID, title, desc, formIDs(r, "requirement_id"))
	if err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, fmt.Sprintf("%s/%d", back, id), "created")
}

type testData struct {
	Test         store.TestCase
	Steps        []store.Step
	Runs         []store.Run
	Requirements []store.Requirement
}

func (a *App) showTest(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid")
	if !ok {
		return
	}
	ctx := r.Context()
	tc, steps, err := a.db.GetTestCase(ctx, p.ID, ids[0])
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	runs, err := a.db.ListRuns(ctx, p.ID, tc.ID)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	reqs, err := a.db.ListRequirements(ctx, p.ID, store.RequirementFilter{})
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	a.render(w, r, http.StatusOK, "testcase.html", pageData{Title: tc.Title, Active: "tests", Project: &p,
		Data: testData{tc, steps, runs, reqs}})
}

func (a *App) updateTest(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d", base, ids[0])
	title, ok1 := text(r, "title", 200, true)
	desc, ok2 := text(r, "description", 5000, false)
	if !ok1 || !ok2 {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.UpdateTestCase(r.Context(), p.ID, ids[0], title, desc, formIDs(r, "requirement_id")); err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, back, "saved")
}

func (a *App) copyTest(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid")
	if !ok {
		return
	}
	id, err := a.db.CopyTestCase(r.Context(), p.ID, ids[0])
	if err != nil {
		a.fail(w, r, err, base+"/tests")
		return
	}
	redirect(w, r, fmt.Sprintf("%s/tests/%d", base, id), "copied")
}

func (a *App) deleteTest(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid")
	if !ok {
		return
	}
	if err := a.db.DeleteTestCase(r.Context(), p.ID, ids[0]); err != nil {
		a.fail(w, r, err, base+"/tests")
		return
	}
	redirect(w, r, base+"/tests", "deleted")
}

func stepForm(r *http.Request) (action, expected string, ok bool) {
	action, ok1 := text(r, "action", 1000, true)
	expected, ok2 := text(r, "expected", 1000, false)
	return action, expected, ok1 && ok2
}

func (a *App) addStep(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d#steps", base, ids[0])
	action, expected, ok := stepForm(r)
	if !ok {
		redirect(w, r, fmt.Sprintf("%s/tests/%d", base, ids[0]), "invalid")
		return
	}
	if err := a.db.AddStep(r.Context(), p.ID, ids[0], action, expected); err != nil {
		a.fail(w, r, err, back)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func (a *App) updateStep(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid", "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d", base, ids[0])
	action, expected, ok := stepForm(r)
	if !ok {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.UpdateStep(r.Context(), p.ID, ids[0], ids[1], action, expected); err != nil {
		a.fail(w, r, err, back)
		return
	}
	http.Redirect(w, r, back+"#steps", http.StatusSeeOther)
}

func (a *App) deleteStep(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid", "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d", base, ids[0])
	if err := a.db.DeleteStep(r.Context(), p.ID, ids[0], ids[1]); err != nil {
		a.fail(w, r, err, back)
		return
	}
	http.Redirect(w, r, back+"#steps", http.StatusSeeOther)
}

func (a *App) moveStep(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid", "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d", base, ids[0])
	if err := a.db.MoveStep(r.Context(), p.ID, ids[0], ids[1], r.PostFormValue("dir") == "up"); err != nil {
		a.fail(w, r, err, back)
		return
	}
	http.Redirect(w, r, back+"#steps", http.StatusSeeOther)
}

// ---- sprints ----------------------------------------------------------------

func (a *App) listSprints(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	sprints, err := a.db.ListSprints(r.Context(), p.ID)
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	a.render(w, r, http.StatusOK, "sprints.html", pageData{Title: "Sprints", Active: "sprints", Project: &p, Data: sprints})
}

func (a *App) createSprint(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	back := base + "/sprints"
	name, ok1 := text(r, "name", 120, true)
	goal, ok2 := text(r, "goal", 2000, false)
	if !ok1 || !ok2 {
		redirect(w, r, back, "invalid")
		return
	}
	id, err := a.db.CreateSprint(r.Context(), p.ID, name, goal)
	if err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, fmt.Sprintf("%s/%d", back, id), "created")
}

type sprintData struct {
	Sprint    store.Sprint
	Columns   []boardColumn
	Available []store.Requirement // project requirements not yet in the sprint
	States    []string
	BoardURL  string
}

type boardColumn struct {
	Status       status.Requirement
	Requirements []store.Requirement
}

func (a *App) loadSprint(w http.ResponseWriter, r *http.Request) (store.Project, sprintData, bool) {
	p, base, ok := a.project(w, r)
	if !ok {
		return p, sprintData{}, false
	}
	ids, ok := a.ids(w, r, "sid")
	if !ok {
		return p, sprintData{}, false
	}
	sp, reqs, err := a.db.GetSprint(r.Context(), p.ID, ids[0])
	if err != nil {
		a.fail(w, r, err, "")
		return p, sprintData{}, false
	}
	d := sprintData{Sprint: sp, States: store.SprintStates, BoardURL: fmt.Sprintf("%s/sprints/%d/board", base, sp.ID)}
	for _, st := range reqStatuses {
		col := boardColumn{Status: st}
		for _, q := range reqs {
			if q.Status == st {
				col.Requirements = append(col.Requirements, q)
			}
		}
		d.Columns = append(d.Columns, col)
	}
	return p, d, true
}

func (a *App) showSprint(w http.ResponseWriter, r *http.Request) {
	p, d, ok := a.loadSprint(w, r)
	if !ok {
		return
	}
	all, err := a.db.ListRequirements(r.Context(), p.ID, store.RequirementFilter{})
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	in := map[int64]bool{}
	for _, c := range d.Columns {
		for _, q := range c.Requirements {
			in[q.ID] = true
		}
	}
	for _, q := range all {
		if !in[q.ID] {
			d.Available = append(d.Available, q)
		}
	}
	a.render(w, r, http.StatusOK, "sprint.html", pageData{Title: d.Sprint.Name, Active: "sprints", Project: &p, Data: d})
}

// sprintBoard returns only the board markup; sprint.js polls it so the board
// follows test results without a page reload.
func (a *App) sprintBoard(w http.ResponseWriter, r *http.Request) {
	p, d, ok := a.loadSprint(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := a.tmpl["sprint.html"].ExecuteTemplate(w, "board", pageData{Project: &p, CSRF: csrfFrom(r), Data: d}); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (a *App) updateSprint(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/sprints/%d", base, ids[0])
	name, ok1 := text(r, "name", 120, true)
	goal, ok2 := text(r, "goal", 2000, false)
	if !ok1 || !ok2 {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.UpdateSprint(r.Context(), p.ID, ids[0], name, goal); err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, back, "saved")
}

func (a *App) sprintState(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/sprints/%d", base, ids[0])
	state := r.PostFormValue("state")
	if !slices.Contains(store.SprintStates, state) {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.SetSprintState(r.Context(), p.ID, ids[0], state); err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, back, "saved")
}

func (a *App) addToSprint(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/sprints/%d", base, ids[0])
	reqIDs := formIDs(r, "requirement_id")
	if len(reqIDs) == 0 {
		redirect(w, r, back, "invalid")
		return
	}
	for _, id := range reqIDs {
		if err := a.db.AddToSprint(r.Context(), p.ID, ids[0], id); err != nil {
			a.fail(w, r, err, back)
			return
		}
	}
	redirect(w, r, back, "saved")
}

func (a *App) removeFromSprint(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/sprints/%d", base, ids[0])
	if err := a.db.RemoveFromSprint(r.Context(), p.ID, ids[0], formID(r, "requirement_id")); err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, back, "saved")
}

// ---- test runs --------------------------------------------------------------

func (a *App) startRun(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d", base, ids[0])
	who, ok := text(r, "executed_by", 80, false)
	if !ok {
		redirect(w, r, back, "invalid")
		return
	}
	if u := a.currentUser(r); u != nil {
		who = u.Display()
	}
	id, err := a.db.StartRun(r.Context(), p.ID, ids[0], who)
	if err != nil {
		a.fail(w, r, err, back)
		return
	}
	redirect(w, r, fmt.Sprintf("%s/runs/%d", back, id), "started")
}

type runData struct {
	Test    store.TestCase
	Run     store.Run
	Results []store.StepResult
	Choices []status.Step
}

func (a *App) showRun(w http.ResponseWriter, r *http.Request) {
	p, _, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid", "run")
	if !ok {
		return
	}
	ctx := r.Context()
	tc, _, err := a.db.GetTestCase(ctx, p.ID, ids[0])
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	run, results, err := a.db.GetRun(ctx, p.ID, ids[0], ids[1])
	if err != nil {
		a.fail(w, r, err, "")
		return
	}
	a.render(w, r, http.StatusOK, "run.html", pageData{Title: "Run #" + fmt.Sprint(run.ID), Active: "tests", Project: &p,
		Data: runData{tc, run, results, []status.Step{status.StepPassed, status.StepFailed, status.StepNotRun}}})
}

func (a *App) setStepResult(w http.ResponseWriter, r *http.Request) {
	p, base, ok := a.project(w, r)
	if !ok {
		return
	}
	ids, ok := a.ids(w, r, "tid", "run", "sid")
	if !ok {
		return
	}
	back := fmt.Sprintf("%s/tests/%d/runs/%d", base, ids[0], ids[1])
	note, ok := text(r, "note", 2000, false)
	result := status.Step(r.PostFormValue("result"))
	if !ok || !result.Valid() {
		redirect(w, r, back, "invalid")
		return
	}
	if err := a.db.SetStepResult(r.Context(), p.ID, ids[0], ids[1], ids[2], result, note); err != nil {
		a.fail(w, r, err, back)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("%s#step-%d", back, ids[2]), http.StatusSeeOther)
}
