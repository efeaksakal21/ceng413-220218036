package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/efeaksakal21/ceng413-220218036/internal/status"
	"github.com/efeaksakal21/ceng413-220218036/internal/store"
	"github.com/efeaksakal21/ceng413-220218036/internal/store/storetest"
)

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMigrateTwiceIsSafe(t *testing.T) {
	s, _ := storetest.Open(t)
	ok(t, s.Migrate(context.Background()))
}

// The full chain: a failed step fails the test, the requirement and the
// sprint board; passing it on a new run verifies them.
func TestStatusFollowsLatestRun(t *testing.T) {
	s, _ := storetest.Open(t)
	ctx := context.Background()
	id := must[int64](t)

	p := id(s.CreateProject(ctx, "Shop", ""))
	e := id(s.CreateEpic(ctx, p, "Checkout", "", "high"))
	r1 := id(s.CreateRequirement(ctx, p, e, "Pay by card", "", "", "high"))
	r2 := id(s.CreateRequirement(ctx, p, e, "Get a receipt", "", "", "medium"))
	tc := id(s.CreateTestCase(ctx, p, "Card payment", "", []int64{r1}))
	ok(t, s.AddStep(ctx, p, tc, "Open cart", "Cart shows items"))
	ok(t, s.AddStep(ctx, p, tc, "Pay", "Payment accepted"))
	sp := id(s.CreateSprint(ctx, p, "Sprint 1", ""))
	ok(t, s.AddToSprint(ctx, p, sp, r1))
	ok(t, s.AddToSprint(ctx, p, sp, r2))
	ok(t, s.AddToSprint(ctx, p, sp, r1)) // adding twice is harmless

	board := func() status.Board {
		t.Helper()
		got, _, err := s.GetSprint(ctx, p, sp)
		ok(t, err)
		return got.Board
	}
	reqStatus := func(r int64) status.Requirement {
		t.Helper()
		got, err := s.GetRequirement(ctx, p, r)
		ok(t, err)
		return got.Status
	}

	if b := board(); b != (status.Board{Waiting: 2}) {
		t.Fatalf("before any run: %+v", b)
	}

	_, steps, err := s.GetTestCase(ctx, p, tc)
	ok(t, err)
	run := id(s.StartRun(ctx, p, tc, "qa"))
	ok(t, s.SetStepResult(ctx, p, tc, run, steps[0].ID, status.StepPassed, ""))
	if got := reqStatus(r1); got != status.ReqWaiting {
		t.Errorf("half-run requirement: %s", got)
	}
	ok(t, s.SetStepResult(ctx, p, tc, run, steps[1].ID, status.StepFailed, "declined"))
	if got := reqStatus(r1); got != status.ReqFailed {
		t.Errorf("failed step: requirement %s", got)
	}
	if b := board(); b != (status.Board{Waiting: 1, Failed: 1}) {
		t.Errorf("board after fail: %+v", b)
	}

	run2 := id(s.StartRun(ctx, p, tc, "qa"))
	for _, st := range steps {
		ok(t, s.SetStepResult(ctx, p, tc, run2, st.ID, status.StepPassed, ""))
	}
	if got := reqStatus(r1); got != status.ReqVerified {
		t.Errorf("all passed: requirement %s", got)
	}
	if b := board(); b != (status.Board{Waiting: 1, Verified: 1}) {
		t.Errorf("board after pass: %+v", b)
	}

	runs, err := s.ListRuns(ctx, p, tc)
	ok(t, err)
	if len(runs) != 2 || runs[0].Status != status.TestPassed || runs[1].Status != status.TestFailed {
		t.Errorf("history: %+v", runs)
	}

	ok(t, s.RemoveFromSprint(ctx, p, sp, r2))
	if b := board(); b != (status.Board{Verified: 1}) {
		t.Errorf("board after remove: %+v", b)
	}
}

func TestStepsOrderCopyAndScope(t *testing.T) {
	s, _ := storetest.Open(t)
	ctx := context.Background()
	id := must[int64](t)

	p := id(s.CreateProject(ctx, "A", ""))
	other := id(s.CreateProject(ctx, "B", ""))
	e := id(s.CreateEpic(ctx, p, "E", "", "low"))
	r := id(s.CreateRequirement(ctx, p, e, "R", "", "", "low"))
	tc := id(s.CreateTestCase(ctx, p, "T", "", []int64{r}))
	for _, a := range []string{"one", "two", "three"} {
		ok(t, s.AddStep(ctx, p, tc, a, ""))
	}
	_, steps, _ := s.GetTestCase(ctx, p, tc)
	ok(t, s.MoveStep(ctx, p, tc, steps[2].ID, true)) // three up
	ok(t, s.MoveStep(ctx, p, tc, steps[0].ID, true)) // one already first: no-op
	ok(t, s.DeleteStep(ctx, p, tc, steps[1].ID))     // delete two
	_, steps, _ = s.GetTestCase(ctx, p, tc)
	if len(steps) != 2 || steps[0].Action != "one" || steps[1].Action != "three" || steps[1].Position != 2 {
		t.Errorf("order after move/delete: %+v", steps)
	}

	cp := id(s.CopyTestCase(ctx, p, tc))
	c, cSteps, err := s.GetTestCase(ctx, p, cp)
	ok(t, err)
	if c.Title != "Copy of T" || len(cSteps) != 2 || len(c.RequirementIDs) != 1 || c.Status != status.TestNotRun {
		t.Errorf("copy: %+v %+v", c, cSteps)
	}

	// Another project cannot see or change these records.
	if _, _, err := s.GetTestCase(ctx, other, tc); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("cross-project read: %v", err)
	}
	if err := s.UpdateRequirement(ctx, other, r, e, "x", "", "", "low"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("cross-project update: %v", err)
	}
	if _, err := s.CreateRequirement(ctx, other, e, "x", "", "", "low"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("requirement under another project's epic: %v", err)
	}
	if _, err := s.CreateEpic(ctx, p, "", "", "low"); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("empty title: %v", err)
	}
}

func TestFilterRequirements(t *testing.T) {
	s, _ := storetest.Open(t)
	ctx := context.Background()
	id := must[int64](t)
	p := id(s.CreateProject(ctx, "A", ""))
	e1 := id(s.CreateEpic(ctx, p, "Login", "", "high"))
	e2 := id(s.CreateEpic(ctx, p, "Search", "", "low"))
	id(s.CreateRequirement(ctx, p, e1, "Sign in with email", "", "", "high"))
	id(s.CreateRequirement(ctx, p, e2, "Search by name", "", "", "low"))

	count := func(f store.RequirementFilter) int {
		t.Helper()
		got, err := s.ListRequirements(ctx, p, f)
		ok(t, err)
		return len(got)
	}
	if n := count(store.RequirementFilter{EpicID: e1}); n != 1 {
		t.Errorf("by epic: %d", n)
	}
	if n := count(store.RequirementFilter{Priority: "low"}); n != 1 {
		t.Errorf("by priority: %d", n)
	}
	if n := count(store.RequirementFilter{Query: "SEARCH"}); n != 1 {
		t.Errorf("by text: %d", n)
	}
	if n := count(store.RequirementFilter{Status: status.ReqWaiting}); n != 2 {
		t.Errorf("by status: %d", n)
	}
	if n := count(store.RequirementFilter{Status: status.ReqVerified}); n != 0 {
		t.Errorf("verified: %d", n)
	}
}
