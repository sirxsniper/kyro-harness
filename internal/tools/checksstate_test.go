package tools

import (
	"testing"
	"time"
)

// The times are set by hand where an order matters, so the tests do not
// depend on how finely the clock ticks.

func TestMarkChecksFailedHoldsUntilAFileChanges(t *testing.T) {
	s := NewState()
	if s.ChecksFailed() {
		t.Fatal("a new state has no failed checks")
	}
	s.MarkChanged("/p/a.go")
	s.MarkChecksFailed()
	if s.failedAt.IsZero() {
		t.Fatal("MarkChecksFailed must note when the checks failed")
	}
	if !s.ChecksFailed() {
		t.Fatal("checks that failed after the last change are failing")
	}
	// a change after the failure: the failure no longer says anything
	s.failedAt = s.lastChange.Add(-time.Second)
	if s.ChecksFailed() {
		t.Fatal("a change after the failed run means the files were not checked as they are")
	}
	// a failure in the same instant as the change still counts
	s.failedAt = s.lastChange
	if !s.ChecksFailed() {
		t.Fatal("a failure at the time of the last change is on the files as they are")
	}
}

func TestChecksFailedWithNoChangeYet(t *testing.T) {
	s := NewState()
	s.MarkChecksFailed()
	if !s.ChecksFailed() {
		t.Fatal("with no change at all, failed checks are failing")
	}
}

func TestRecordChecksPassingClearsTheFailure(t *testing.T) {
	s := NewState()
	s.MarkChanged("/p/a.go")
	s.MarkChecksFailed()
	s.RecordChecks(false, "", "")
	if !s.ChecksFailed() {
		t.Fatal("a failing run leaves the failure as it is")
	}
	s.RecordChecks(true, "", "go test ./... passed")
	if s.ChecksFailed() || !s.failedAt.IsZero() {
		t.Fatal("a passing run clears the failure")
	}
}

func TestResetProofClearsTheFailure(t *testing.T) {
	s := NewState()
	s.MarkChecksFailed()
	s.ResetProof()
	if s.ChecksFailed() || !s.failedAt.IsZero() {
		t.Fatal("new checks: the old failure says nothing about them")
	}
	if got := s.ChecksState(); got != "unchecked" {
		t.Fatalf("after ResetProof the work is unchecked, got %q", got)
	}
}

func TestChecksStateFailing(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.MarkChanged("/p/web/index.html")
	s.testsOK = s.lastChange.Add(time.Second) // would be "shot" but for the failure
	s.failedAt = s.lastChange.Add(2 * time.Second)
	if got := s.ChecksState(); got != "failing" {
		t.Fatalf("got %q, want failing", got)
	}
}

func TestChecksStateShot(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.MarkChanged("/p/web/index.html")
	s.testsOK = s.lastChange.Add(time.Second)
	if got := s.ChecksState(); got != "shot" {
		t.Fatalf("checks passed, a page changed and no screenshot: got %q, want shot", got)
	}
	// a screenshot from before the change does not count
	early := s.lastChange.Add(-time.Second)
	s.pics = append(s.pics, &Pic{N: 1, Own: true, W: 1280, H: 800, At: early, Reviewed: true}, &Pic{N: 2, Own: true, W: 390, H: 844, At: early, Reviewed: true})
	if got := s.ChecksState(); got != "shot" {
		t.Fatalf("a screenshot before the change: got %q, want shot", got)
	}
	// nor does a wide one alone
	s.pics = append(s.pics, &Pic{N: 3, Own: true, W: 1280, H: 800, At: s.lastChange.Add(time.Second), Reviewed: true})
	if got := s.ChecksState(); got != "shot" {
		t.Fatalf("a wide screenshot alone: got %q, want shot", got)
	}
}

func TestChecksStateShotNeedsAll(t *testing.T) {
	cases := []struct {
		name    string
		browser bool
		file    string
		set     func(s *State)
	}{
		{"no browser", false, "/p/web/index.html", func(s *State) { s.testsOK = s.lastChange.Add(time.Second) }},
		{"no screen changed", true, "/p/main.go", func(s *State) { s.testsOK = s.lastChange.Add(time.Second) }},
		{"checks not passed since", true, "/p/web/index.html", func(s *State) { s.testsOK = s.lastChange.Add(-time.Second) }},
		{"checks passed at the change", true, "/p/web/index.html", func(s *State) { s.testsOK = s.lastChange }},
		{"screenshots at the change", true, "/p/web/index.html", func(s *State) {
			s.testsOK = s.lastChange.Add(time.Second)
			s.pics = append(s.pics, &Pic{N: 1, Own: true, W: 1280, H: 800, At: s.lastChange, Reviewed: true}, &Pic{N: 2, Own: true, W: 390, H: 844, At: s.lastChange, Reviewed: true})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withBrowser(t, c.browser)
			s := NewState()
			s.MarkChanged(c.file)
			c.set(s)
			if got := s.ChecksState(); got != "unchecked" {
				t.Fatalf("got %q, want unchecked", got)
			}
		})
	}
}

func TestChecksStateUncheckedAndChecked(t *testing.T) {
	s := NewState()
	if got := s.ChecksState(); got != "" {
		t.Fatalf("a new state: got %q, want nothing", got)
	}
	s.MarkChanged("/p/a.go")
	if got := s.ChecksState(); got != "unchecked" {
		t.Fatalf("a change with no run: got %q, want unchecked", got)
	}
	s.MarkVerified("tree", "go test ./... passed")
	if got := s.ChecksState(); got != "" {
		t.Fatalf("verified: got %q, want nothing", got)
	}
}

// What came first is told even when two happen in one tick of the clock: a
// change right after a passed check is not checked, one right before it is.
func TestTheOrderIsKeptWithinATick(t *testing.T) {
	s := NewState()
	for i := range 5000 {
		s.MarkChanged("")
		s.RecordChecks(true, "", "")
		if !s.testsOK.After(s.lastChange) || s.Unverified() {
			t.Fatalf("round %d: a check after a change does not count", i)
		}
		s.MarkChanged("")
		if s.ShotDue() || s.ChecksState() != "unchecked" {
			t.Fatalf("round %d: a change after a check counts as checked", i)
		}
		s.MarkChecksFailed()
		s.MarkChanged("")
		if s.ChecksFailed() {
			t.Fatalf("round %d: the checks count as failed on files changed since", i)
		}
	}
}
