package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// savedSession writes a closed session with one typed message in dir, and
// a state record when phase is not "" ("todos" keeps only a task list,
// "goal" only a goal).
func savedSession(t *testing.T, dir, phase string) string {
	t.Helper()
	l, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "add tags"})
	l.Message(provider.Message{Role: "assistant", Content: "On it."})
	setPhase(t, l.Path, phase)
	l.Close()
	return l.Path
}

// setPhase adds a state record to a saved session.
func setPhase(t *testing.T, path, phase string) {
	t.Helper()
	switch phase {
	case "":
		return
	case "todos":
		session.AddEvent(path, "state", map[string]any{"todos": []map[string]any{{"content": "tidy", "status": "pending"}}})
		return
	case "goal":
		session.AddEvent(path, "state", map[string]any{"goal_state": map[string]any{"text": "tidy the notes", "status": "active"}})
		return
	}
	session.AddEvent(path, "state", map[string]any{"workflow": map[string]any{"goal": "add tags", "phase": phase}})
}

// savedCopy writes a closed copy of a saved session, as kyro -c makes one
// when that session is open in another window.
func savedCopy(t *testing.T, dir, of string) string {
	t.Helper()
	msgs, err := session.Load(of)
	if err != nil {
		t.Fatal(err)
	}
	l, err := newCopy(dir, of, msgs)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	return l.Path
}

// lastOpened runs kyro -c's choice and closes what it opened.
func lastOpened(t *testing.T, dir string) opened {
	t.Helper()
	o, err := openLast(dir)
	if err != nil || o.log == nil {
		t.Fatalf("nothing opened: %v", err)
	}
	o.log.Close()
	return o
}

// A copy kyro -c made while its session was open elsewhere leaves the
// workflow there. With both closed, kyro -c goes back to the session while
// its workflow runs, and stays with it after the workflow is done, until
// the copy is written to again.
func TestContinueGoesBackFromCopy(t *testing.T) {
	dir := t.TempDir()
	orig := savedSession(t, dir, "review")
	cp := savedCopy(t, dir, orig)
	if list := session.List(dir); len(list) != 2 || list[0].Path != cp {
		t.Fatalf("the copy is the last session: %+v", list)
	}

	if o := lastOpened(t, dir); o.log.Path != orig || o.copyOf != "" || o.notice != backNotice || len(o.resumed) != 2 {
		t.Fatalf("not back with the workflow: %+v", o)
	}
	if r, ok := session.LastEvent(orig, "return"); !ok || string(r) != `{"from":"`+filepath.Base(cp)+`"}` {
		t.Fatalf("the return record: %s", r)
	}

	// The workflow ends there: kyro -c still goes on there, not in the
	// older conversation of the copy, and says nothing more about it.
	setPhase(t, orig, "done")
	if o := lastOpened(t, dir); o.log.Path != orig || o.notice != "" {
		t.Fatalf("not with the session after its workflow: %+v", o)
	}

	// The user reopens the copy and goes on in it: it is the last session
	// again.
	l, err := session.Append(cp)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "and the colours?"})
	l.Close()
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(cp, later, later); err != nil {
		t.Fatal(err)
	}
	if o := lastOpened(t, dir); o.log.Path != cp || o.copyOf != "" || o.notice != "" {
		t.Fatalf("not the copy written to since: %+v", o)
	}

	// A new workflow in the session brings kyro -c back to it.
	setPhase(t, orig, "build")
	if o := lastOpened(t, dir); o.log.Path != orig || o.notice != backNotice {
		t.Fatalf("not back with the new workflow: %+v", o)
	}
}

// A copy leaves a goal still set with its session, workflow or not: with
// both closed, kyro -c goes back to the goal and says so. A goal that has
// ended holds nothing there.
func TestContinueGoesBackToGoal(t *testing.T) {
	dir := t.TempDir()
	orig := savedSession(t, dir, "goal")
	savedCopy(t, dir, orig)
	if o := lastOpened(t, dir); o.log.Path != orig || o.copyOf != "" || o.notice != backGoalNotice {
		t.Fatalf("not back with the goal: %+v", o)
	}

	for _, status := range []string{"agreeing", "paused", "blocked"} {
		dir := t.TempDir()
		orig := savedSession(t, dir, "")
		session.AddEvent(orig, "state", map[string]any{"goal_state": map[string]any{"text": "tidy the notes", "status": status}})
		savedCopy(t, dir, orig)
		if o := lastOpened(t, dir); o.log.Path != orig || o.notice != backGoalNotice {
			t.Fatalf("%s: not back with the goal: %+v", status, o)
		}
	}

	// With its workflow, the session is said to hold the workflow.
	dir = t.TempDir()
	orig = savedSession(t, dir, "")
	session.AddEvent(orig, "state", map[string]any{"workflow": map[string]any{"goal": "tidy", "phase": "fix"}, "goal_state": map[string]any{"text": "tidy the notes", "status": "active"}})
	savedCopy(t, dir, orig)
	if o := lastOpened(t, dir); o.log.Path != orig || o.notice != backNotice {
		t.Fatalf("not back with the workflow: %+v", o)
	}

	dir = t.TempDir()
	orig = savedSession(t, dir, "")
	session.AddEvent(orig, "state", map[string]any{"goal_state": map[string]any{"text": "tidy the notes", "status": "met"}})
	cp := savedCopy(t, dir, orig)
	if o := lastOpened(t, dir); o.log.Path != cp || o.notice != "" {
		t.Fatalf("a goal that is met holds the session: %+v", o)
	}
}

// Only a copy with no workflow or goal of its own is followed back, and
// only to a session with a running workflow: otherwise the copy is the last
// session. A task list the model kept in the copy does not hold it there,
// and a workflow an older Kyro left in its plan phase, which is not
// reopened, does not count as running.
func TestContinueKeepsCopyOfItsOwn(t *testing.T) {
	dir := t.TempDir()
	orig := savedSession(t, dir, "review")
	setPhase(t, savedCopy(t, dir, orig), "todos")
	if o := lastOpened(t, dir); o.log.Path != orig || o.notice != backNotice {
		t.Fatalf("a task list holds the copy: %+v", o)
	}

	for _, c := range []struct{ name, orig, cp string }{
		{"copy runs its own workflow", "review", "build"},
		{"copy kept an older plan phase", "review", "plan"},
		{"copy finished its own workflow", "review", "done"},
		{"workflow left planning by an older Kyro", "plan", ""},
		{"copy has a goal", "review", "goal"},
		{"workflow done", "done", ""},
		{"no workflow", "", ""},
		{"task list only", "todos", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			cp := savedCopy(t, dir, savedSession(t, dir, c.orig))
			setPhase(t, cp, c.cp)
			if o := lastOpened(t, dir); o.log.Path != cp || o.copyOf != "" || o.notice != "" {
				t.Fatalf("not the copy: %+v", o)
			}
		})
	}
}

// A copy of a copy is followed back to the session with the workflow; a
// /fork, which names no session, and copies that name themselves or each
// other are not.
func TestContinueFollowsCopies(t *testing.T) {
	dir := t.TempDir()
	orig := savedSession(t, dir, "final_checks")
	savedCopy(t, dir, savedCopy(t, dir, orig))
	if o := lastOpened(t, dir); o.log.Path != orig || o.notice != backNotice {
		t.Fatalf("not back through the copies: %+v", o)
	}

	fork := savedSession(t, dir, "")
	session.AddEvent(fork, "fork", map[string]any{"messages": 2})
	if o := lastOpened(t, dir); o.log.Path != fork {
		t.Fatalf("a /fork is followed: %+v", o)
	}

	for _, of := range []func(self, other string) string{
		func(self, other string) string { return self },
		func(self, other string) string { return other },
	} {
		dir := t.TempDir()
		a := savedSession(t, dir, "")
		b := savedSession(t, dir, "")
		session.AddEvent(a, "fork", map[string]any{"messages": 2, "of": filepath.Base(of(a, b))})
		session.AddEvent(b, "fork", map[string]any{"messages": 2, "of": filepath.Base(of(b, a))})
		if o := lastOpened(t, dir); o.log.Path != b {
			t.Fatalf("a loop of copies: %+v", o)
		}
	}

	// A record that names a file outside the folder is not followed.
	dir = t.TempDir()
	outside := savedSession(t, t.TempDir(), "review")
	cp := savedSession(t, dir, "")
	session.AddEvent(cp, "fork", map[string]any{"messages": 2, "of": "../" + filepath.Base(filepath.Dir(outside)) + "/" + filepath.Base(outside)})
	if o := lastOpened(t, dir); o.log.Path != cp {
		t.Fatalf("followed outside the folder: %+v", o)
	}
}
