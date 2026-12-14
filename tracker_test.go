package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/efeaksakal21/ceng413-220218036/internal/store/storetest"
)

const testToken = "test-csrf-token-0123456789"

type client struct {
	t *testing.T
	h http.Handler
}

func newDBClient(t *testing.T) client {
	t.Helper()
	db, _ := storetest.Open(t)
	app, err := newApp(loadConfig(func(string) string { return "" }))
	if err != nil {
		t.Fatal(err)
	}
	app.db = db
	app.ready.Store(true)
	return client{t, app.routes()}
}

func (c client) get(path string) (int, string) {
	c.t.Helper()
	rec := do(c.t, c.h, "GET", path, nil, map[string]string{"Cookie": csrfCookie + "=" + testToken})
	return rec.Code, rec.Body.String()
}

// post sends a form and returns the redirect target (path without query).
func (c client) post(path string, form url.Values) string {
	c.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf", testToken)
	rec := do(c.t, c.h, "POST", path, strings.NewReader(form.Encode()), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "Cookie": csrfCookie + "=" + testToken,
	})
	if rec.Code != http.StatusSeeOther {
		c.t.Fatalf("POST %s: got %d, want 303\n%s", path, rec.Code, rec.Body.String())
	}
	return rec.Header().Get("Location")
}

func pathOnly(loc string) string {
	p, _, _ := strings.Cut(loc, "?")
	p, _, _ = strings.Cut(p, "#")
	return p
}

var stepIDs = regexp.MustCompile(`/steps/(\d+)/move`)

// TestDemoFlow is the demo from the brief: create a project, write a
// requirement and a test, put it in a sprint, run the test, fail one step and
// watch the board change.
func TestDemoFlow(t *testing.T) {
	c := newDBClient(t)

	proj := pathOnly(c.post("/projects", url.Values{"name": {"Library app"}}))
	if !regexp.MustCompile(`^/p/\d+$`).MatchString(proj) {
		t.Fatalf("project redirect: %q", proj)
	}
	c.post(proj+"/epics", url.Values{"title": {"Borrowing"}, "priority": {"high"}})
	_, page := c.get(proj)
	epicID := regexp.MustCompile(`/epics/(\d+)"`).FindStringSubmatch(page)
	if epicID == nil {
		t.Fatal("epic not listed on overview")
	}

	req := pathOnly(c.post(proj+"/requirements", url.Values{
		"epic_id": {epicID[1]}, "title": {"Member can borrow a book"}, "priority": {"high"},
		"acceptance": {"Due date is shown\nStock goes down by one"},
	}))
	reqID := req[strings.LastIndex(req, "/")+1:]

	test := pathOnly(c.post(proj+"/tests", url.Values{"title": {"Borrow happy path"}, "requirement_id": {reqID}}))
	c.post(test+"/steps", url.Values{"action": {"Open a book page"}, "expected": {"Borrow button visible"}})
	c.post(test+"/steps", url.Values{"action": {"Press Borrow"}, "expected": {"Due date shown"}})

	_, page = c.get(req)
	if !strings.Contains(page, "Borrow happy path") || !strings.Contains(page, "Stock goes down by one") {
		t.Error("requirement page does not show its linked test and criteria")
	}

	sprint := pathOnly(c.post(proj+"/sprints", url.Values{"name": {"Sprint 1"}}))
	c.post(sprint+"/add", url.Values{"requirement_id": {reqID}})
	c.post(sprint+"/state", url.Values{"state": {"active"}})

	column := func(status string) string {
		t.Helper()
		code, b := c.get(sprint + "/board")
		if code != 200 {
			t.Fatalf("board: %d", code)
		}
		i := strings.Index(b, "col-"+status)
		if i < 0 {
			t.Fatalf("no %s column", status)
		}
		rest := b[i:]
		if j := strings.Index(rest[1:], `<section class="column`); j > 0 {
			rest = rest[:j]
		}
		return rest
	}
	if !strings.Contains(column("waiting"), "Member can borrow a book") {
		t.Fatal("requirement should start in waiting")
	}

	_, page = c.get(test)
	steps := stepIDs.FindAllStringSubmatch(page, -1)
	if len(steps) < 2 {
		t.Fatalf("steps not found on test page")
	}
	run := pathOnly(c.post(test+"/runs", url.Values{"executed_by": {"QA Ayşe"}}))
	c.post(run+"/steps/"+steps[0][1], url.Values{"result": {"passed"}})
	c.post(run+"/steps/"+steps[2][1], url.Values{"result": {"failed"}, "note": {"No due date shown"}})

	if !strings.Contains(column("failed"), "Member can borrow a book") {
		t.Error("failed step should move the requirement to failed")
	}
	_, page = c.get(run)
	if !strings.Contains(page, "No due date shown") || !strings.Contains(page, "QA Ayşe") {
		t.Error("run page lost the note or tester")
	}

	run2 := pathOnly(c.post(test+"/runs", nil))
	c.post(run2+"/steps/"+steps[0][1], url.Values{"result": {"passed"}})
	c.post(run2+"/steps/"+steps[2][1], url.Values{"result": {"passed"}})
	if !strings.Contains(column("verified"), "Member can borrow a book") {
		t.Error("all steps passed should verify the requirement")
	}

	_, page = c.get(test)
	if strings.Count(page, "/runs/") < 2 {
		t.Error("run history should list both runs")
	}
	if _, page = c.get(proj + "/requirements?status=verified"); !strings.Contains(page, "Member can borrow a book") {
		t.Error("status filter")
	}
}

func TestArchivedProjectIsReadOnly(t *testing.T) {
	c := newDBClient(t)
	proj := pathOnly(c.post("/projects", url.Values{"name": {"Old"}}))
	c.post(proj+"/archive", url.Values{"archived": {"1"}})

	if loc := c.post(proj+"/epics", url.Values{"title": {"E"}, "priority": {"low"}}); !strings.Contains(loc, "msg=archived") {
		t.Errorf("write to archived project: %q", loc)
	}
	if _, page := c.get("/"); strings.Contains(page, ">Old<") {
		t.Error("archived project shown in the default list")
	}
	if _, page := c.get("/?archived=1"); !strings.Contains(page, "Old") {
		t.Error("archived project missing from the full list")
	}
	c.post(proj+"/archive", url.Values{"archived": {"0"}})
	if loc := c.post(proj+"/epics", url.Values{"title": {"E"}, "priority": {"low"}}); strings.Contains(loc, "archived") {
		t.Error("unarchived project still read-only")
	}
}

func TestBadInputAndMissingRecords(t *testing.T) {
	c := newDBClient(t)
	proj := pathOnly(c.post("/projects", url.Values{"name": {"P"}}))
	if loc := c.post(proj+"/epics", url.Values{"title": {"  "}, "priority": {"high"}}); !strings.Contains(loc, "msg=invalid") {
		t.Errorf("blank title: %q", loc)
	}
	if loc := c.post(proj+"/epics", url.Values{"title": {"E"}, "priority": {"urgent"}}); !strings.Contains(loc, "msg=invalid") {
		t.Errorf("bad priority: %q", loc)
	}
	for _, p := range []string{"/p/999999", proj + "/tests/999999", proj + "/requirements/abc", "/nope"} {
		if code, _ := c.get(p); code != http.StatusNotFound {
			t.Errorf("GET %s: got %d, want 404", p, code)
		}
	}
	// HTML in user text is escaped, not rendered.
	c.post(proj, url.Values{"name": {`<script>alert(1)</script>`}})
	if _, page := c.get(proj); strings.Contains(page, "<script>alert(1)") {
		t.Error("project name not escaped")
	}
}
