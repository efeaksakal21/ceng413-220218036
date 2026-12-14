package status

import "testing"

func TestOfRun(t *testing.T) {
	cases := []struct {
		name  string
		steps []Step
		want  Test
	}{
		{"any step failed → test failed", []Step{StepPassed, StepFailed, StepPassed}, TestFailed},
		{"failed wins over not run", []Step{StepNotRun, StepFailed}, TestFailed},
		{"all steps passed → test passed", []Step{StepPassed, StepPassed}, TestPassed},
		{"a step not run yet → not run", []Step{StepPassed, StepNotRun}, TestNotRun},
		{"nothing run → not run", []Step{StepNotRun, StepNotRun}, TestNotRun},
		{"no steps → not run", nil, TestNotRun},
	}
	for _, c := range cases {
		if got := OfRun(c.steps); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestOfRequirement(t *testing.T) {
	cases := []struct {
		name  string
		tests []Test
		want  Requirement
	}{
		{"all tests passed → verified", []Test{TestPassed, TestPassed}, ReqVerified},
		{"any test failed → failed", []Test{TestPassed, TestFailed}, ReqFailed},
		{"failed wins over waiting", []Test{TestNotRun, TestFailed}, ReqFailed},
		{"some tests not run → waiting", []Test{TestPassed, TestNotRun}, ReqWaiting},
		{"no tests → waiting", nil, ReqWaiting},
	}
	for _, c := range cases {
		if got := OfRequirement(c.tests); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestOfSprint(t *testing.T) {
	b := OfSprint([]Requirement{ReqVerified, ReqFailed, ReqWaiting, ReqWaiting})
	if b != (Board{Waiting: 2, Failed: 1, Verified: 1}) || b.Total() != 4 {
		t.Errorf("got %+v", b)
	}
}

func TestStepValid(t *testing.T) {
	for _, s := range []Step{StepNotRun, StepPassed, StepFailed} {
		if !s.Valid() {
			t.Errorf("%s should be valid", s)
		}
	}
	if Step("skipped").Valid() {
		t.Error("unknown step value accepted")
	}
}
