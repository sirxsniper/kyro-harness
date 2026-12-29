package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func TestSystemChangesBySection(t *testing.T) {
	cur := "You are Kyro.\nEnvironment: Linux, date Monday 2 November 2026.\n\n# Project instructions (KYRO.md)\nUse tabs.\n\n# Skills\nheader\n- git: Commit and push.\n"
	if got := systemChanges(cur, strings.Replace(cur, "Monday 2 November", "Tuesday 3 November", 1)); got != "" {
		t.Fatalf("a new date alone is said apart, got %q", got)
	}
	next := strings.Replace(cur, "Use tabs.", "Use spaces.", 1)
	next = strings.Replace(next, "# Skills\nheader\n- git: Commit and push.\n", "", 1)
	got := systemChanges(cur, next)
	if !strings.Contains(got, "# Project instructions (KYRO.md)\nUse spaces.") || strings.Contains(got, "You are Kyro") {
		t.Fatalf("only the changed part, whole: %q", got)
	}
	if !strings.HasSuffix(got, "\n\n[Kyro] Skills changed: now off: git. Do not load them: they leave your list from the next conversation.") || strings.Contains(got, "no longer apply") {
		t.Fatalf("a list of skills gone is said in its own short note: %q", got)
	}
}

// A change of the skills is one short note naming them, never the list
// again: on and off, new, described anew, each sorted.
func TestSkillsChangeNoteIsShort(t *testing.T) {
	block := func(lines ...string) string {
		return "You are Kyro.\n" + "\n# Skills\nSkills are guides.\n" + strings.Join(lines, "\n") + "\n\n# More agents\n- x: y\n"
	}
	cur := block("- beta: B.", "- delta: D.", "- gamma: G.", "- Also (load by name): omega, zeta")
	next := block("- alpha: A.", "- beta: B, said anew.", "- epsilon: E.", "- gamma: G.", "- Also (load by name): omega")
	known := map[string]bool{"alpha": true, "beta": true, "delta": true, "gamma": true, "omega": true, "zeta": true}
	got := systemChangesWith(cur, next, known)
	want := "[Kyro] Skills changed: now on: alpha; now off: delta, zeta; new: epsilon; described anew: beta. Those now on, new or described anew are in your list from the next conversation; load any by name now. Those now off leave it: do not load them."
	if got != want {
		t.Fatalf("note:\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(got, "Skills are guides") || strings.Contains(got, "B, said anew") {
		t.Fatal("the list is not repeated")
	}
	// Unknown before (nil): every skill that comes is said to be on now.
	if got := systemChanges(cur, next); !strings.Contains(got, "now on: alpha, epsilon;") {
		t.Fatalf("no names known: %s", got)
	}
	// The first skills ever listed.
	if got := systemChangesWith("You are Kyro.\n", block("- alpha: A."), map[string]bool{}); !strings.Contains(got, "Skills changed: new: alpha.") || !strings.Contains(got, "# More agents") {
		t.Fatalf("a new list: %s", got)
	}
	if systemChanges(cur, cur) != "" {
		t.Fatal("nothing changed")
	}
}

// An instruction file with a # Skills heading of its own (or another of
// Kyro's headings) is no list of skills: nothing changed says nothing, a
// skill turned off is said alone, and an edit of the file's own # Skills
// part is told as an instruction.
func TestSkillsNoteBesideAnInstructionsSkillsPart(t *testing.T) {
	root := t.TempDir()
	notes := "# Skills\nWrite skills in British English.\n\n# Memory\nKeep notes short.\n\n# Python\nUse uv."
	sys := func(notes string, skills ...ext.Skill) string {
		return SystemPrompt(root, "/bin/bash", "KYRO.md", notes, "# Skills\nThe user's own rule for skills.", "") + ext.SkillsPrompt(skills)
	}
	alpha, python := ext.Skill{Name: "alpha", Description: "Does A."}, ext.Skill{Name: "python", Description: "Python work."}
	cur := sys(notes, alpha, python)
	if got := systemChangesWith(cur, cur, map[string]bool{"alpha": true, "python": true}); got != "" {
		t.Fatalf("nothing changed: %q", got)
	}
	if got := systemChangesWith(cur, sys(notes, python), map[string]bool{"alpha": true, "python": true}); got != "[Kyro] Skills changed: now off: alpha. Do not load them: they leave your list from the next conversation." {
		t.Fatalf("a skill off, said alone: %q", got)
	}
	edited := strings.Replace(notes, "British English", "plain English", 1)
	got := systemChangesWith(cur, sys(edited, alpha, python), map[string]bool{"alpha": true, "python": true})
	if !strings.Contains(got, "Your instructions changed") || !strings.Contains(got, "Write skills in plain English.") || strings.Contains(got, "Skills changed") {
		t.Fatalf("the file's own # Skills part edited: %q", got)
	}
	// With no skills listed, the file's # Skills part is only an instruction.
	if got := systemChangesWith(sys(notes), sys(notes), nil); got != "" {
		t.Fatalf("no list, nothing changed: %q", got)
	}
}

// A change to the system prompt mid-conversation never changes the start of
// the requests (the server would read the whole conversation again): the
// model gets it as a note at its next step, and the new prompt takes over
// at the next compaction.
func TestSystemChangeMidConversationIsANote(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"First answer.", "Second answer.", "Third answer."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	first := "test system\n\n# Memory from earlier sessions\n[1] The user likes tabs.\n"
	a.UpdateProject(first, permission.Rules{}, nil) // before the conversation: replaced outright
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	a.UpdateProject("test system\n\n# Memory from earlier sessions\n[1] The user likes spaces.\n", permission.Rules{}, nil)
	if err := a.Run(context.Background(), "and now?"); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 2 {
		t.Fatalf("want 2 calls, got %d", len(seen))
	}
	if fmt.Sprint(seen[0][0].Content) != first || fmt.Sprint(seen[1][0].Content) != first {
		t.Fatalf("the system prompt must not change mid-conversation:\n%q\n%q", seen[0][0].Content, seen[1][0].Content)
	}
	last := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(last, "and now?") || !strings.Contains(last, "The user likes spaces.") || !strings.Contains(last, "Your instructions changed") {
		t.Fatalf("the change must reach the model with the message: %q", last)
	}
	for i := range seen[0] {
		if fmt.Sprint(seen[0][i]) != fmt.Sprint(seen[1][i]) {
			t.Fatalf("message %d was rewritten", i)
		}
	}
	// Told once only.
	if err := a.Run(context.Background(), "third"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(seen[2][len(seen[2])-1].Content), "Your instructions changed") {
		t.Fatal("the change was told twice")
	}
	// A compaction starts afresh: the new prompt takes over there.
	if err := a.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if got := a.cfg.System; !strings.Contains(got, "likes spaces") {
		t.Fatalf("after compacting, the system prompt is the new one: %q", got)
	}
}

// clockAt is a clock a test moves: it starts at at.
type clockAt struct {
	mu sync.Mutex
	at time.Time
}

func (c *clockAt) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *clockAt) set(t time.Time) { c.mu.Lock(); c.at = t; c.mu.Unlock() }

// The system prompt holds no date: the first message of each conversation
// is told today's, the day's change is told when it comes, and the system
// prompt stays the same across midnight.
func TestDateNoteFirstTurn(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, nil, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	clock := &clockAt{at: time.Date(2026, 12, 28, 23, 50, 0, 0, time.Local)}
	a.now = clock.now
	for _, msg := range []string{"one", "two"} {
		if err := a.Run(context.Background(), msg); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprint(last(seen[0]).Content); !strings.HasSuffix(got, "one\n\n"+session.NoteOpen+"\n[Kyro] Today is Monday 28 December 2026.\n"+session.NoteClose) {
		t.Fatalf("first message: %q", got)
	}
	if got := fmt.Sprint(last(seen[1]).Content); strings.Contains(got, "Today") {
		t.Fatalf("told once: %q", got)
	}
	clock.set(time.Date(2026, 12, 29, 0, 5, 0, 0, time.Local))
	if err := a.Run(context.Background(), "three"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(last(seen[2]).Content); !strings.Contains(got, "[Kyro] Today's date is now Tuesday 29 December 2026.") {
		t.Fatalf("past midnight: %q", got)
	}
	for i, req := range seen {
		if req[0].Content != "test system" {
			t.Fatalf("request %d's system prompt changed: %q", i, req[0].Content)
		}
	}
	// A compaction's summary takes the place of the first message, which
	// said the date: the next step is told it again, the prompt unchanged.
	if err := a.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "four"); err != nil {
		t.Fatal(err)
	}
	after := seen[len(seen)-1]
	if got := fmt.Sprint(last(after).Content); !strings.Contains(got, "four") || !strings.Contains(got, "[Kyro] Today is Tuesday 29 December 2026.") {
		t.Fatalf("after a compaction: %q", got)
	}
	if after[0].Content != "test system" {
		t.Fatalf("after a compaction, the system prompt: %q", after[0].Content)
	}
	if err := a.Run(context.Background(), "four and a half"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(last(seen[len(seen)-1]).Content); strings.Contains(got, "Today") {
		t.Fatalf("told once after a compaction: %q", got)
	}
	// A new conversation is told it again.
	a.Reset()
	if err := a.Run(context.Background(), "five"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(last(seen[len(seen)-1]).Content); !strings.HasSuffix(got, "five\n\n"+session.NoteOpen+"\n[Kyro] Today is Tuesday 29 December 2026.\n"+session.NoteClose) {
		t.Fatalf("after /new: %q", got)
	}
}

// A reopened conversation is told today's date at its next step, and an
// older Kyro's dated prompt starts afresh without its date.
func TestResumeTellsDate(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, nil, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.now = (&clockAt{at: time.Date(2026, 12, 28, 9, 0, 0, 0, time.Local)}).now
	a.LoadMessages([]provider.Message{{Role: "user", Content: "earlier"}, {Role: "assistant", Content: "Done."}})
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(last(seen[0]).Content); !strings.Contains(got, "go on") || !strings.Contains(got, "[Kyro] Today is Monday 28 December 2026.") {
		t.Fatalf("reopened: %q", got)
	}
	b := &Agent{}
	b.cfg.System = "Environment: Linux, shell bash, date Sunday 27 December 2026, git repository: no.\n"
	b.mu.Lock()
	b.freshSystemLocked()
	b.mu.Unlock()
	if b.cfg.System != "Environment: Linux, shell bash, git repository: no.\n" {
		t.Fatalf("an older Kyro's prompt starts without its date: %q", b.cfg.System)
	}
}

// A subagent shares the main agent's prompt, which holds no date: its task
// says today's.
func TestSubagentTaskHasDate(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "explorer", "task": "Find the parser"}),
		"Found it in parse.go.",
		"It is in parse.go.",
	}, &seen)
	defer srv.Close()
	c := provider.New(srv.URL, "")
	a := New(Config{
		Root: t.TempDir(), Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: 1,
	}, &recUI{})
	a.now = (&clockAt{at: time.Date(2026, 12, 28, 9, 0, 0, 0, time.Local)}).now
	if err := a.Run(context.Background(), "where is the parser?"); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 2 {
		t.Fatalf("%d requests", len(seen))
	}
	task := fmt.Sprint(seen[1][1].Content)
	if !strings.HasSuffix(task, "# Your task\nFind the parser\n\n[Kyro] Today is Monday 28 December 2026.") || seen[1][0].Content != "s" {
		t.Fatalf("the subagent's task: %q", task)
	}
}
