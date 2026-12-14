// Package status turns step results into test, requirement and sprint status.
// These are the course's core rules; everything else in the app only stores data.
//
//	Any step of a test failed          → the test failed
//	All steps passed                   → the test passed
//	All tests of a requirement passed  → requirement verified
//	Any test of a requirement failed   → requirement failed
//	Some tests have not run yet        → requirement waiting for tests
package status

// Step is the result of one test step in a run.
type Step string

const (
	StepNotRun Step = "not_run"
	StepPassed Step = "passed"
	StepFailed Step = "failed"
)

// Valid reports whether s is a value a user may set.
func (s Step) Valid() bool { return s == StepNotRun || s == StepPassed || s == StepFailed }

// Test is the status of a test case, taken from its latest run.
type Test string

const (
	TestNotRun Test = "not_run" // no run yet, or the latest run is unfinished
	TestPassed Test = "passed"
	TestFailed Test = "failed"
)

// Requirement is the derived status of a requirement.
type Requirement string

const (
	ReqWaiting  Requirement = "waiting" // waiting for tests
	ReqVerified Requirement = "verified"
	ReqFailed   Requirement = "failed"
)

// OfRun derives a test's status from the step results of one run.
// A failed step fails the test at once; the test passes only when every step
// passed. A run with no steps has not proved anything, so it counts as not run.
func OfRun(steps []Step) Test {
	if len(steps) == 0 {
		return TestNotRun
	}
	passed := 0
	for _, s := range steps {
		switch s {
		case StepFailed:
			return TestFailed
		case StepPassed:
			passed++
		}
	}
	if passed == len(steps) {
		return TestPassed
	}
	return TestNotRun
}

// OfRequirement derives a requirement's status from the status of its tests.
// A failure wins over tests still waiting to run. A requirement with no tests
// is waiting: nothing has verified it.
func OfRequirement(tests []Test) Requirement {
	if len(tests) == 0 {
		return ReqWaiting
	}
	passed := 0
	for _, t := range tests {
		switch t {
		case TestFailed:
			return ReqFailed
		case TestPassed:
			passed++
		}
	}
	if passed == len(tests) {
		return ReqVerified
	}
	return ReqWaiting
}

// Board counts a sprint's requirements per status, for the sprint board.
type Board struct {
	Waiting, Failed, Verified int
}

// Total is the number of requirements on the board.
func (b Board) Total() int { return b.Waiting + b.Failed + b.Verified }

// OfSprint counts the requirements of a sprint by status.
func OfSprint(reqs []Requirement) Board {
	var b Board
	for _, r := range reqs {
		switch r {
		case ReqFailed:
			b.Failed++
		case ReqVerified:
			b.Verified++
		default:
			b.Waiting++
		}
	}
	return b
}
