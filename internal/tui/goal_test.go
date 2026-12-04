package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// goalModel is a full window whose agent has an active goal with three
// criteria: one passed, one failed, one not run yet.
func goalModel(t *testing.T, w, h int) *model {
	m := fullModel(t, w, h)
	setGoalModel(m)
	return m
}

// setGoalModel gives m's agent the goal of goalModel.
func setGoalModel(m *model) {
	m.o.Commands = commands.Load("", "")
	s := m.a.State()
	s.StartGoal("go test ./... passes and notes list --tag shows only the notes with that tag")
	s.AgreeGoal("", []tools.Criterion{
		{Check: "go test ./...", Proves: "the tests pass"},
		{Check: "sh .kyro/checks/tag-list.sh", Proves: "list --tag shows only tagged notes"},
		{Check: "go vet ./...", Proves: "vet is clean"},
	})
	s.RecordCriterion("go test ./...", true, time.Now())
	s.RecordCriterion("sh .kyro/checks/tag-list.sh", false, time.Now())
	s.UpdateGoal(func(g *tools.Goal) {
		g.Set = time.Now().Add(-12*time.Minute - 30*time.Second)
		g.Turns, g.AutoTurns, g.AutoTotal = 5, 3, 3
	})
	m.sideAt, m.statusAt = time.Time{}, time.Time{}
}

// Only one of /goal's own words, alone, is a command: anything longer is a
// goal, so "/goal stop the crash" sets one.
func TestGoalSubcommandsParse(t *testing.T) {
	for word, want := range map[string]string{"status": "status", "pause": "pause", "resume": "resume", "clear": "clear",
		"stop": "clear", "off": "clear", "reset": "clear", "none": "clear", "cancel": "clear", " Stop ": "clear"} {
		if got, ok := agent.GoalWord(word); !ok || got != want {
			t.Errorf("%q: %q %v", word, got, ok)
		}
	}
	for _, goal := range []string{"stop the crash", "pause between retries", "resumes upload"} {
		if _, ok := agent.GoalWord(goal); ok {
			t.Errorf("%q is a goal", goal)
		}
	}
	m := fullModel(t, 120, 40)
	m.o.Commands = commands.Load("", "")
	if _, handled := m.cmdGoal("stop the crash"); handled {
		t.Fatal("a goal's words go to the command")
	}
	if _, handled := m.cmdGoal(""); handled {
		t.Fatal("with no goal set, /goal alone asks what should be true")
	}
	m = goalModel(t, 120, 40)
	if _, handled := m.cmdGoal(""); !handled || !strings.HasPrefix(lastPrinted(m, 100), "  Goal      go test ./... passes") {
		t.Fatalf("with a goal set, /goal alone shows it:\n%s", lastPrinted(m, 100))
	}
	m.cmdGoal("stop")
	if m.a.State().GoalSnapshot() != nil || lastPrinted(m, 200) != "  ✓ Goal cleared: go test ./... passes and notes list --tag shows only the notes with that tag." {
		t.Fatalf("stop clears it: %q", lastPrinted(m, 200))
	}
}

// /goal pause while Kyro works holds the goal and stops the turn, as Esc
// does; /goal resume waits until it has stopped.
func TestGoalPauseWhileRunningStopsTurn(t *testing.T) {
	m := goalModel(t, 120, 40)
	m.running, m.agentTurn = true, true
	stopped := false
	m.cancel = func() { stopped = true }
	m.streamFeed("The tag list test still fails; I am now rewriting the ind")
	m.slash("/goal pause")
	if !stopped || !m.stopping {
		t.Fatal("the turn goes on")
	}
	g := m.a.State().GoalSnapshot()
	if g.Status != "paused" || g.Why != "you paused it" {
		t.Fatalf("%+v", g)
	}
	// What the turn streamed comes first, then the notice.
	streamed, notice := -1, -1
	for i, l := range printedText(m) {
		switch {
		case strings.Contains(l, "I am now rewriting the ind"):
			streamed = i
		case strings.Contains(l, "· Goal paused: you paused it. /goal resume carries it on; /goal clear ends it."):
			notice = i
		}
	}
	if streamed < 0 || notice < streamed {
		t.Fatalf("printed:\n%s", strings.Join(printedText(m), "\n"))
	}
	m.slash("/goal resume")
	if lastPrinted(m, 200) != "  ! "+workingGoal {
		t.Fatalf("resume while it works: %q", lastPrinted(m, 200))
	}
	m.slash("/goal more tests")
	if lastPrinted(m, 200) != "  ! "+workingGoal {
		t.Fatalf("a goal while it works: %q", lastPrinted(m, 200))
	}
}

// A new goal over one still set is asked about, in every mode: Bypass
// skips permission questions, not this one. Words too long, and a workflow
// of other work, are refused.
func TestGoalReplaceAsks(t *testing.T) {
	m := goalModel(t, 120, 40)
	m.slash("/goal the notes sync")
	if m.pick == nil || m.pick.title != "A goal is set already: go test ./... passes and notes list --tag shows only the notes with that tag. Replace it with this one?" ||
		len(m.pick.items) != 2 || m.pick.items[0].Label != "Replace it" || m.pick.items[0].Detail != "the current goal and its workflow stop; the files stay as they are" || m.pick.items[1].Label != "Keep the current goal" {
		t.Fatalf("%+v", m.pick)
	}
	m.pick.onPick(m.pick.items[1])
	m.pick = nil
	if m.running {
		t.Fatal("kept: nothing starts")
	}
	m.a.SetMode(permission.Full)
	m.slash("/goal the notes sync")
	if m.pick == nil || m.running || m.pick.items[0].Label != "Replace it" {
		t.Fatalf("Bypass: %v %v", m.pick, m.running)
	}
	m.pick.onPick(m.pick.items[0])
	m.pick = nil
	if !m.running {
		t.Fatal("replaced: the new goal starts")
	}

	m = goalModel(t, 120, 40)
	m.slash("/goal " + strings.Repeat("x", 4001))
	if lastPrinted(m, 300) != "  ! A goal can be up to 4,000 characters; this one is 4,001. Put the detail in a file and name the file in the goal." {
		t.Fatalf("too long: %q", lastPrinted(m, 300))
	}
	m.a.State().ClearGoal()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "review", Started: time.Now()}
	m.slash("/goal the notes sync")
	if lastPrinted(m, 300) != "  ! A workflow is running (Add tags, in Review): let it finish, or stop it, before you set a goal." {
		t.Fatalf("a workflow runs: %q", lastPrinted(m, 300))
	}
	m.a.State().Workflow.Goal = "Add a --tag filter to notes list."
	m.slash("/goal the notes sync")
	if lastPrinted(m, 300) != "  ! A workflow is running (Add a --tag filter to notes list, in Review): let it finish, or stop it, before you set a goal." {
		t.Fatalf("a workflow's goal with a full stop: %q", lastPrinted(m, 300))
	}

	// A paused goal is not resumed beside other work: verify would run
	// only that workflow's checks.
	m = goalModel(t, 120, 40)
	m.a.PauseGoal("you paused it")
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags", Phase: "build", Started: time.Now()}
	m.slash("/goal resume")
	if m.running || lastPrinted(m, 300) != "  · A workflow is running (Add tags, in Build): let it finish, or stop it, before you resume the goal." {
		t.Fatalf("resume beside other work: %v %q", m.running, lastPrinted(m, 300))
	}
	if g := m.a.State().GoalSnapshot(); g.Status != "paused" {
		t.Fatalf("%+v", g)
	}
}

// /goal status shows the goal, how it stands, each criterion with its
// mark, its workflow and what it used.
func TestGoalStatusBlock(t *testing.T) {
	m := goalModel(t, 120, 40)
	m.slash("/goal status")
	got := lastPrinted(m, 110)
	for _, want := range []string{
		"  Goal      go test ./... passes and notes list --tag shows only the notes with that tag\n",
		"  Status    active · running for 12m 30s · 5 turns, 3 of 20 automatic\n",
		"  Criteria  1 of 3 pass\n",
		"            ✓ go test ./...  the tests pass  ",
		"            ✗ sh .kyro/checks/tag-list.sh  list --tag shows only tagged notes  ",
		"            ○ go vet ./...  vet is clean  not run since the last change\n",
		"  Workflow  none yet\n",
		"  Tokens    0 since it was set\n",
		"            /goal pause holds it · /goal clear ends it",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("status lacks %q:\n%s", want, got)
		}
	}
	m.a.PauseGoal("you paused it")
	m.slash("/goal")
	if got := lastPrinted(m, 110); !strings.Contains(got, "  Status    paused: you paused it\n") || !strings.Contains(got, "/goal resume carries it on · /goal clear ends it") {
		t.Fatalf("paused:\n%s", got)
	}
	m.a.State().ClearGoal()
	m.slash("/goal status")
	if got := lastPrinted(m, 110); got != "  · No goal is set. /goal <what must be true when done> sets one." {
		t.Fatalf("none: %q", got)
	}
}

// With automatic turns off (goal_turns 0), neither /goal status nor the
// sidebar counts them against a cap of 0.
func TestGoalTurnsOffShown(t *testing.T) {
	m := goalModel(t, 160, 45)
	m.a.SetGoalTurns(0)
	m.a.State().UpdateGoal(func(g *tools.Goal) { g.AutoTurns = 0 })
	m.sideAt = time.Time{}
	side := ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 40), "\n"))
	if !strings.Contains(side, "12m 30s") || strings.Contains(side, "/0") {
		t.Fatalf("sidebar:\n%s", side)
	}
	m.slash("/goal status")
	if got := lastPrinted(m, 110); !strings.Contains(got, "  Status    active · running for 12m 30s · 5 turns, automatic turns off\n") || strings.Contains(got, "of 0") {
		t.Fatalf("status:\n%s", got)
	}
}

// /goal pause while Kyro is idle and waits for the reports of agents at
// work holds those too: a report that ends starts no turn until the user
// writes again or resumes the goal.
func TestGoalPauseWhileIdleHoldsWakes(t *testing.T) {
	_, m := endedJobModel(t)
	setGoalModel(m)
	m.slash("/goal pause")
	if g := m.a.State().GoalSnapshot(); g.Status != "paused" || g.Why != "you paused it" {
		t.Fatalf("%+v", g)
	}
	if m.wake() != nil || m.running {
		t.Fatal("a report woke Kyro while the goal is paused")
	}
}

// /goal resume on a goal still being agreed says what carries it on, true
// whether or not its criteria were shown yet.
func TestGoalResumeWhileAgreeing(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.o.Commands = commands.Load("", "")
	m.a.State().StartGoal("notes list --tag shows only tagged notes")
	m.slash("/goal resume")
	if got := lastPrinted(m, 200); got != "  · The goal's criteria are not agreed yet: your next message carries on agreeing them, or /goal clear ends it." {
		t.Fatalf("%q", got)
	}
}

// A goal set after an Esc, or after /goal pause, is carried on by the
// reports of its agents: a command the user starts is them writing again,
// so the report that ends wakes Kyro.
func TestGoalAfterStopWakesForReports(t *testing.T) {
	_, m := endedJobModel(t)
	m.o.Commands = commands.Load("", "")
	m.noWake = true // an Esc earlier in the session
	m.slash("/goal make the tests pass")
	if !m.running || !m.agentTurn || m.noWake {
		t.Fatalf("running %v, agent turn %v, reports held %v", m.running, m.agentTurn, m.noWake)
	}
	s := m.a.State()
	s.StartGoal("make the tests pass")
	s.AgreeGoal("", []tools.Criterion{{Check: "go test ./...", Proves: "the tests pass"}})
	m.endRun()
	if m.wake() == nil || !m.running {
		t.Fatal("the report did not wake Kyro for the goal")
	}

	// A goal that replaces one paused with /goal pause.
	_, m = endedJobModel(t)
	setGoalModel(m)
	m.slash("/goal pause")
	if !m.noWake {
		t.Fatal("the pause holds the reports")
	}
	m.slash("/goal notes list --tag shows only tagged notes")
	if m.pick == nil {
		t.Fatal("replacing the paused goal is asked")
	}
	m.pick.onPick(m.pick.items[0])
	m.pick = nil
	if !m.running || m.noWake {
		t.Fatalf("running %v, reports held %v", m.running, m.noWake)
	}
	s = m.a.State()
	s.StartGoal("notes list --tag shows only tagged notes")
	s.AgreeGoal("", []tools.Criterion{{Check: "go test ./...", Proves: "the tests pass"}})
	m.endRun()
	if m.wake() == nil || !m.running {
		t.Fatal("the report did not wake Kyro for the new goal")
	}
}

// The sidebar's GOAL section and the status bar's chip follow the goal:
// active, paused, met until the next message.
func TestGoalSidebarAndChip(t *testing.T) {
	m := goalModel(t, 160, 45)
	side := ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 40), "\n"))
	for _, want := range []string{"GOAL", "12m 30s · 3/20", "✓ go test ./...", "✗ sh .kyro/checks/tag-list.sh", "○ go vet ./..."} {
		if !strings.Contains(side, want) {
			t.Fatalf("sidebar lacks %q:\n%s", want, side)
		}
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "◎ goal 1/3") {
		t.Fatalf("chip: %s", bar)
	}
	m.a.PauseGoal("two automatic turns in a row did no work (no tool call)")
	m.sideAt, m.statusAt = time.Time{}, time.Time{}
	side = ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 40), "\n"))
	if !strings.Contains(side, "paused") || !strings.Contains(side, "■ Paused: two automatic turns") || !strings.Contains(ansi.Strip(m.statusBar()), "◎ goal paused") {
		t.Fatalf("paused:\n%s", side)
	}
	m.a.State().ResumeGoal()
	m.sentAt = time.Now().Add(-time.Minute)
	m.a.State().EndGoal("met", "")
	m.sideAt = time.Time{}
	if side := ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 40), "\n")); !strings.Contains(side, "✓ Met · ") || !strings.Contains(ansi.Strip(m.statusBar()), "◎ goal met") {
		t.Fatalf("met:\n%s", side)
	}
	m.sentAt = time.Now()
	m.sideAt = time.Time{}
	if side := ansi.Strip(strings.Join(m.viewSidebar(m.sideW(), 40), "\n")); strings.Contains(side, "GOAL") || strings.Contains(ansi.Strip(m.statusBar()), "◎ goal") {
		t.Fatalf("after the next message:\n%s", side)
	}
	// At 80 columns the chip is kept: the branch goes first.
	m = goalModel(t, 80, 24)
	m.git = gitState{branch: "feature/notes-tags-and-a-long-branch-name", read: true}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "◎ goal 1/3") {
		t.Fatalf("80 columns: %q", bar)
	}
}

// The goal's lines in the conversation: a faint one for each automatic
// turn, notices for the rest, the card when it is met.
func TestGoalEventLines(t *testing.T) {
	m := goalModel(t, 120, 40)
	g := m.a.State().GoalSnapshot()
	m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "auto", Text: "Kyro carries on with the goal: 1 of 3 criteria pass · automatic turn 4 of 20", Goal: g, Turn: 2})
	if got := lastPrinted(m, 120); got != "  Kyro carries on with the goal: 1 of 3 criteria pass · automatic turn 4 of 20" || m.turnAt[2] == 0 {
		t.Fatalf("auto: %q %v", got, m.turnAt)
	}
	m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "blocked", Level: "warn", Text: "Goal blocked: the database is down. /goal resume tries again once that is fixed; /goal clear ends it.", Goal: g})
	if got := lastPrinted(m, 200); got != "  ! Goal blocked: the database is down. /goal resume tries again once that is fixed; /goal clear ends it." {
		t.Fatalf("blocked: %q", got)
	}
	m.a.State().RecordCriterion("go vet ./...", true, time.Now())
	m.a.State().EndGoal("met", "")
	g = m.a.State().GoalSnapshot()
	m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "met", Level: "ok", Text: agent.GoalMetLine(g), Goal: g})
	card := lastPrinted(m, 120)
	if !strings.HasPrefix(card, "  ✓ Goal met · 12m 30s · 5 turns, 3 automatic · 0 tokens\n    go test ./... passes and notes list --tag") || !strings.Contains(card, "\n    ✓ go vet ./...   vet is clean") {
		t.Fatalf("card:\n%s", card)
	}
	// Each criterion is marked as it last ran: the card never shows a pass
	// that did not happen.
	if !strings.Contains(card, "\n    ✗ sh .kyro/checks/tag-list.sh   list --tag shows only tagged notes") {
		t.Fatalf("card marks:\n%s", card)
	}
}

// The met card writes the tokens a goal used as /goal status does.
func TestGoalMetCardTokensReadAsStatus(t *testing.T) {
	for spent, want := range map[int64]string{950: "950", 1_200: "1.2k", 9_960: "10k", 484_000: "484k", 999_950: "1.0M"} {
		m := goalModel(t, 120, 40)
		m.a.State().UpdateGoal(func(g *tools.Goal) { g.TokensSpent = spent })
		m.a.State().EndGoal("met", "")
		g := m.a.State().GoalSnapshot()
		card := ansi.Strip(goalMetCard(g)(120))
		status := ansi.Strip(m.goalStatusBlock(g)(120))
		if !strings.Contains(strings.Split(card, "\n")[0], " · "+want+" tokens") || !strings.Contains(status, "Tokens    "+want+" since it was set") {
			t.Fatalf("%d: card:\n%s\nstatus:\n%s", spent, card, status)
		}
		if line := agent.GoalMetLine(g); !strings.HasSuffix(line, " · "+want+" tokens") {
			t.Fatalf("%d: %q", spent, line)
		}
	}
}

// A criterion's row too wide for its column keeps the check on its first
// line and what it proves and when it ran on the next, two spaces apart.
func TestGoalRowWraps(t *testing.T) {
	c := tools.Criterion{Check: "sh .kyro/checks/tag-list.sh", Proves: "list --tag shows only tagged notes", Now: "fail"}
	var got []string
	for _, l := range goalRow(c, "  ", "just now", 50) {
		got = append(got, ansi.Strip(l))
	}
	if strings.Join(got, "|") != "✗ sh .kyro/checks/tag-list.sh|  list --tag shows only tagged notes  just now" {
		t.Fatalf("%q", got)
	}
	got = nil
	for _, l := range goalRow(c, "  ", "just now", 30) {
		got = append(got, ansi.Strip(l))
		if lipgloss.Width(l) > 30 {
			t.Fatalf("too wide: %q", l)
		}
	}
	if strings.Join(got, "|") != "✗ sh .kyro/checks/tag-list.sh|  list --tag shows only tagged|  notes  just now" {
		t.Fatalf("narrow: %q", got)
	}
	if row := goalRow(c, "  ", "just now", 80); len(row) != 1 || ansi.Strip(row[0]) != "✗ sh .kyro/checks/tag-list.sh  list --tag shows only tagged notes  just now" {
		t.Fatalf("fits: %q", row)
	}
	// /goal status at 80 columns keeps the gaps.
	m := goalModel(t, 80, 24)
	m.slash("/goal status")
	if got := lastPrinted(m, 80); !strings.Contains(got, "            ✗ sh .kyro/checks/tag-list.sh\n              list --tag shows only tagged notes  just now\n") {
		t.Fatalf("80 columns:\n%s", got)
	}
}

// /goal status says the times as they were when it was asked, however
// often the block is drawn again later.
func TestGoalStatusTimesKept(t *testing.T) {
	m := goalModel(t, 120, 40)
	b := m.goalStatusBlock(m.a.State().GoalSnapshot())
	first := ansi.Strip(b(110))
	time.Sleep(1100 * time.Millisecond)
	if again := ansi.Strip(b(110)); again != first || !strings.Contains(first, "running for 12m 30s") || !strings.Contains(first, "just now") {
		t.Fatalf("first:\n%s\nagain:\n%s", first, again)
	}
}

// The goal's workflow stopped, by the user or when its final checks
// failed, is said as stopped in its phase, not as done.
func TestGoalWorkflowStopped(t *testing.T) {
	now := time.Now()
	g := &tools.Goal{Status: "not_met", Flow: now}
	wf := &tools.Workflow{Phase: "done", Started: now, Stopped: tools.FinalChecksFailed, StoppedIn: "final_checks"}
	if got := goalWorkflow(g, wf); got != "stopped in Final checks: checks failed" {
		t.Fatalf("%q", got)
	}
	wf.Stopped, wf.StoppedIn = "the user asked", "review"
	if got := goalWorkflow(g, wf); got != "stopped in Review" {
		t.Fatalf("%q", got)
	}
	wf.Stopped = ""
	if got := goalWorkflow(g, wf); got != "done" {
		t.Fatalf("%q", got)
	}
}

// A goal's words end the sentences they are put in once, without the
// backticks; /goal alone after a goal has ended asks again.
func TestGoalTextsEndOnce(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.o.Commands = commands.Load("", "")
	s := m.a.State()
	s.StartGoal("Make `go test ./...` pass.")
	s.AgreeGoal("", []tools.Criterion{{Check: "go test ./...", Proves: "the tests pass"}})
	m.slash("/goal the notes sync")
	if m.pick == nil || m.pick.title != "A goal is set already: Make go test ./... pass. Replace it with this one?" {
		t.Fatalf("%+v", m.pick)
	}
	m.pick = nil
	m.cmdGoal("clear")
	if got := lastPrinted(m, 200); got != "  ✓ Goal cleared: Make go test ./... pass." {
		t.Fatalf("clear: %q", got)
	}
	s.StartGoal("Make the tests pass.")
	s.AgreeGoal("", []tools.Criterion{{Check: "true", Proves: "it runs"}})
	m.newConversation()
	if got := strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " "); !strings.HasSuffix(got, "The goal went with the conversation: Make the tests pass.") {
		t.Fatalf("new: %q", got)
	}
	// A goal that ends in a Go path pattern keeps its dots and ends the
	// sentence with them.
	s = m.a.State()
	s.StartGoal("go test ./...")
	s.AgreeGoal("", []tools.Criterion{{Check: "go test ./...", Proves: "the tests pass"}})
	m.slash("/goal the notes sync")
	if m.pick == nil || m.pick.title != "A goal is set already: go test ./... Replace it with this one?" {
		t.Fatalf("%+v", m.pick)
	}
	m.pick = nil
	m.cmdGoal("clear")
	if got := lastPrinted(m, 200); got != "  ✓ Goal cleared: go test ./..." {
		t.Fatalf("clear: %q", got)
	}
	// One that ends with a question or exclamation mark ends the sentence
	// with it.
	for _, text := range []string{"Can notes list run under 50ms?", "Make the tests pass!"} {
		s = m.a.State()
		s.StartGoal(text)
		s.AgreeGoal("", []tools.Criterion{{Check: "true", Proves: "it runs"}})
		m.slash("/goal the notes sync")
		if m.pick == nil || m.pick.title != "A goal is set already: "+text+" Replace it with this one?" {
			t.Fatalf("%+v", m.pick)
		}
		m.pick = nil
		m.cmdGoal("clear")
		if got := lastPrinted(m, 200); got != "  ✓ Goal cleared: "+text {
			t.Fatalf("clear: %q", got)
		}
		s.StartGoal(text)
		s.AgreeGoal("", []tools.Criterion{{Check: "true", Proves: "it runs"}})
		s.EndGoal("met", "")
		m.cmdGoal("resume")
		if got := lastPrinted(m, 200); !strings.HasSuffix(got, "The goal is met already: "+text) {
			t.Fatalf("met: %q", got)
		}
		s.StartGoal(text)
		s.AgreeGoal("", []tools.Criterion{{Check: "true", Proves: "it runs"}})
		m.newConversation()
		if got := strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " "); !strings.HasSuffix(got, "The goal went with the conversation: "+text) {
			t.Fatalf("new: %q", got)
		}
	}
	s = m.a.State()
	s.StartGoal("Make the tests pass.")
	s.AgreeGoal("", []tools.Criterion{{Check: "true", Proves: "it runs"}})
	s.EndGoal("met", "")
	if _, handled := m.cmdGoal(""); handled {
		t.Fatal("/goal alone after a goal has ended asks what should be true")
	}
	if _, handled := m.cmdGoal("status"); !handled || !strings.Contains(lastPrinted(m, 110), "  Status    met ") {
		t.Fatalf("status still shows it: %q", lastPrinted(m, 110))
	}
}

// Without the sidebar, on the two-line bar, the goal's chip stays when the
// branch leaves no room for it: the branch goes first.
func TestGoalChipBeforeBranch(t *testing.T) {
	for _, w := range []int{100, 105, 110, 117} {
		for _, branch := range []string{"feature/notes-tags", "feature/notes-tags-and-a-long-branch-name"} {
			m := goalModel(t, w, 30)
			m.git = gitState{branch: branch, read: true}
			m.stats.CtxUsed, m.stats.CtxMax, m.stats.CachePct = 61_200, 262_144, 93
			bar := ansi.Strip(m.statusBar())
			if !strings.Contains(strings.Split(bar, "\n")[0], "◎ goal 1/3") {
				t.Errorf("%d columns, %s:\n%s", w, branch, bar)
			}
			for _, l := range strings.Split(m.statusBar(), "\n") {
				if lipgloss.Width(l) > w {
					t.Errorf("%d columns: a line is %d wide", w, lipgloss.Width(l))
				}
			}
		}
	}
	// With an agent at work and the checks failing, the other chips go
	// before the goal's: it stays in the window up to the sidebar's width,
	// and inline, with the context past 60% saying when it compacts.
	for _, full := range []bool{true, false} {
		for w := 100; w < 140; w++ {
			if full && w >= 118 {
				break // the sidebar shows the goal
			}
			m := goalModel(t, w, 30)
			m.full = full
			m.git = gitState{branch: "feature/notes-tags", read: true}
			m.stats.CtxUsed, m.stats.CtxMax, m.stats.CachePct = 61_200, 262_144, 93
			if !full {
				m.stats.CtxUsed, m.stats.CompactAt = 170_000, 200_000
			}
			m.stats.Checks = "failing"
			m.running, m.stats.LiveTPS = true, 74
			m.fr.bgItems = func() []tools.BackgroundItem {
				return []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true, State: "running", Started: time.Now()}}
			}
			bar := ansi.Strip(m.statusBar())
			line := strings.Split(bar, "\n")[0]
			if !strings.Contains(line, "◎ goal 1/3") || !full && !strings.Contains(line, "30k left") {
				t.Errorf("full %v, %d columns, at work:\n%s", full, w, bar)
			}
			for _, l := range strings.Split(m.statusBar(), "\n") {
				if lipgloss.Width(l) > w {
					t.Errorf("full %v, %d columns, at work: a line is %d wide", full, w, lipgloss.Width(l))
				}
			}
		}
	}

	// The weekly allowance goes before the goal's chip, in the window and
	// inline, where no sidebar shows the goal at any width.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/usage" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"object":"usage","week":{"limited":true,"used_percent":42,"resets_at":%q,"state":"open"}}`, time.Now().Add(50*time.Hour).UTC().Format(time.RFC3339))
	}))
	defer srv.Close()
	for _, full := range []bool{true, false} {
		for _, w := range []int{100, 105, 110, 115, 118, 140} {
			a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: provider.New(srv.URL+"/v1", "k"), Info: provider.ModelInfo{ID: "kyro", Context: 262144}}}, NewBridge())
			if err := a.RefreshWeek(context.Background(), true); err != nil {
				t.Fatal(err)
			}
			m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
			m.full = full
			m.Update(teaSize(w, 30))
			setGoalModel(m)
			m.git = gitState{branch: "feature/notes-tags", read: true}
			m.stats.CtxUsed, m.stats.CtxMax, m.stats.CachePct = 61_200, 262_144, 93
			if m.weekText() == "" {
				t.Fatal("no weekly allowance")
			}
			bar := ansi.Strip(m.statusBar())
			if line := strings.Split(bar, "\n")[0]; !strings.Contains(line, "◎ goal 1/3") {
				t.Errorf("full %v, %d columns:\n%s", full, w, bar)
			}
			for _, l := range strings.Split(m.statusBar(), "\n") {
				if lipgloss.Width(l) > w {
					t.Errorf("full %v, %d columns: a line is %d wide", full, w, lipgloss.Width(l))
				}
			}
		}
	}

	// On the one-line bar below 100 columns the chip comes before the
	// weekly allowance and the speed while Kyro writes: at 80 columns the
	// speed is what goes.
	for _, full := range []bool{true, false} {
		for _, w := range []int{80, 85, 90, 99} {
			a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: provider.New(srv.URL+"/v1", "k"), Info: provider.ModelInfo{ID: "kyro", Context: 262144}}}, NewBridge())
			if err := a.RefreshWeek(context.Background(), true); err != nil {
				t.Fatal(err)
			}
			m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
			m.full = full
			m.Update(teaSize(w, 30))
			setGoalModel(m)
			m.git = gitState{branch: "feature/notes-tags", read: true}
			m.stats.CtxUsed, m.stats.CtxMax, m.stats.CachePct = 61_200, 262_144, 93
			m.running, m.stats.LiveTPS = true, 74.2
			bar := ansi.Strip(m.statusBar())
			if !strings.Contains(bar, "◎ goal 1/3") || !strings.Contains(bar, "Kyro 42%") {
				t.Errorf("full %v, %d columns, writing:\n%s", full, w, bar)
			}
			for _, l := range strings.Split(m.statusBar(), "\n") {
				if lipgloss.Width(l) > w {
					t.Errorf("full %v, %d columns, writing: a line is %d wide", full, w, lipgloss.Width(l))
				}
			}
		}
	}

	// With room for both, the branch stays on the right.
	m := goalModel(t, 117, 30)
	m.git = gitState{branch: "main", read: true}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "◎ goal 1/3") || !strings.Contains(strings.Split(bar, "\n")[0], "⎇ main") {
		t.Fatalf("both:\n%s", bar)
	}
}

// agreeQuestion is the question workflow action agree asks for a goal with
// n criteria, as the tool builds it.
func agreeQuestion(t *testing.T, n int) tools.Question {
	t.Helper()
	var q tools.Question
	env := &tools.Env{Root: t.TempDir(), State: tools.NewState(), TmpDir: t.TempDir(), Ask: func(ctx context.Context, asked tools.Question) (string, error) {
		q = asked
		return "Yes, these are right", nil
	}}
	text := "go test ./... passes and notes list --tag shows only the notes with that tag"
	env.State.StartGoal(text)
	crit := []any{
		map[string]any{"check": "go test ./...", "proves": "the tests pass"},
		map[string]any{"check": "sh .kyro/checks/tag-list.sh", "proves": "list --tag shows only tagged notes"},
		map[string]any{"check": "go vet ./...", "proves": "vet is clean"},
	}
	for i := len(crit); i < n; i++ {
		crit = append(crit, map[string]any{"check": fmt.Sprintf("sh .kyro/checks/case-%d.sh", i+1), "proves": fmt.Sprintf("tag case %d lists the right notes", i+1)})
	}
	if r := (tools.WorkflowTool{}).Run(context.Background(), env, map[string]any{"action": "agree", "goal": text, "criteria": crit[:n]}); r.IsError || q.Text == "" {
		t.Fatalf("%+v", r)
	}
	return q
}

// The question that agrees a goal's criteria keeps its label, its question
// and its answers in the box at every size, however many criteria there
// are: the goal and the criteria are printed above it.
func TestGoalAgreeQuestionFits(t *testing.T) {
	for _, n := range []int{1, 3, 12} {
		q := agreeQuestion(t, n)
		for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {160, 45}} {
			m := fullModel(t, sz[0], sz[1])
			m.Update(askMsg{q: q, reply: make(chan string, 1)})
			v := ansi.Strip(m.View())
			for _, want := range []string{"KYRO ASKS · GOAL", "Are these the success criteria for this goal?", "Yes, these are right", "Change them"} {
				if !strings.Contains(strings.Join(strings.Fields(v), " "), want) {
					t.Errorf("%d criteria, %dx%d: %q missing:\n%s", n, sz[0], sz[1], want, v)
				}
			}
			shown := ansi.Strip(m.printed[len(m.printed)-1](sz[0]))
			for _, want := range []string{"GOAL", "Goal: go test ./... passes", "1. go test ./...: the tests pass", fmt.Sprintf("%d. ", n)} {
				if !strings.Contains(strings.Join(strings.Fields(shown), " "), want) {
					t.Errorf("%d criteria, %dx%d: %q not shown above the box:\n%s", n, sz[0], sz[1], want, shown)
				}
			}
		}
	}
}

// Not a check: the goal on screen, drawn into recordings for screenshots
// (KYRO_SHOTS_GOAL=dir): the sidebar active, paused and met, the status
// bar's chip (with an agent at work and the checks failing too), /goal
// status (active, and not met with its workflow stopped),
// the met card, a copy whose goal is held in the other window, /goal
// resume on a goal still being agreed and the criteria to agree, at 80x24,
// 100x30, 120x40 and 160x45, in the kyro and mono themes.
func TestShotsGoal(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_GOAL")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_GOAL")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(termenv.Ascii)
		applyTheme(builtinThemes[0])
	})
	for _, theme := range []string{"kyro", "mono"} {
		setTheme(theme)
		for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {160, 45}} {
			w, h := sz[0], sz[1]
			scene := func() *model {
				m := goalModel(t, w, h)
				m.o.Version = "v0.1.47"
				m.o.Root = "/home/sam/code/notes"
				m.git = gitState{branch: "feature/notes-tags", dirty: 2, read: true}
				m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.CachePct = 61_200, 262_144, 74, 93
				m.emit(func(w int) string {
					return renderUser("/goal go test ./... passes and notes list --tag shows only the notes with that tag", w)
				})
				m.emit(static("  " + sAccent.Render(glyphAgent) + " The criteria are agreed and the plan is approved; the builder is on it."))
				m.emit(static(""))
				g := m.a.State().GoalSnapshot()
				m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "auto", Text: fmt.Sprintf("Kyro carries on with the goal: %d of %d criteria pass · automatic turn 3 of 20", g.Passing(), len(g.Criteria)), Goal: g, Turn: 1})
				m.emit(static("  " + sAccent.Render(glyphAgent) + " The tag list test still fails: list --tag reads the old index. Fixing the index next."))
				return m
			}
			name := func(s string) string {
				if theme != "kyro" {
					s = theme + "-" + s
				}
				return fmt.Sprintf("goal-%s_%dx%d", s, w, h)
			}

			m := scene()
			m.View()
			m.sideAt = time.Time{}
			shotWrite(t, dir, name("active"), m)

			m = scene()
			m.stats.Checks = "failing"
			m.running, m.agentTurn, m.stats.LiveTPS = true, true, 74
			m.started, m.turnStart = time.Now().Add(-4*time.Minute), time.Now().Add(-4*time.Minute)
			m.fr.bgItems = func() []tools.BackgroundItem {
				return []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true, State: "running", Started: time.Now().Add(-3 * time.Minute)}}
			}
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("atwork"), m)

			m = scene()
			m.a.PauseGoal("two automatic turns in a row ended with the same reply")
			g := m.a.State().GoalSnapshot()
			m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "paused", Level: "warn", Text: "Goal paused: two automatic turns in a row ended with the same reply. /goal resume carries it on; /goal clear ends it.", Goal: g})
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("paused"), m)

			m = scene()
			m.slash("/goal status")
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("status"), m)

			// Not met: the goal's workflow stopped when its final checks failed.
			m = scene()
			s := m.a.State()
			now := time.Now()
			s.Workflow = &tools.Workflow{Goal: "Tag the notes", Phase: "done", Started: now.Add(-10 * time.Minute), Stopped: tools.FinalChecksFailed, StoppedIn: "final_checks",
				Results: map[string]string{}, PhaseStart: map[string]time.Time{"build": now.Add(-10 * time.Minute)}, PhaseEnd: map[string]time.Time{"done": now}}
			s.UpdateGoal(func(g *tools.Goal) { g.Flow = s.Workflow.Started })
			s.EndGoal("not_met", "the final checks failed: `go test ./...` failed")
			m.sentAt = now.Add(-time.Hour)
			m.slash("/goal status")
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("notmet"), m)

			m = scene()
			m.sentAt = time.Now().Add(-time.Hour)
			s = m.a.State()
			s.RecordCriterion("sh .kyro/checks/tag-list.sh", true, time.Now())
			s.RecordCriterion("go vet ./...", true, time.Now())
			s.UpdateGoal(func(g *tools.Goal) { g.TokensSpent = 484_000 })
			s.EndGoal("met", "")
			g = s.GoalSnapshot()
			m.emit(static("  " + sAccent.Render(glyphAgent) + " Done: list --tag now reads the new index, and every criterion passed in the final checks."))
			m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "met", Level: "ok", Text: agent.GoalMetLine(g), Goal: g})
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("met"), m)

			// A copy of a session whose workflow and goal are held in the
			// other window.
			m = scene()
			m.a.State().ClearGoal()
			m.say(agent.Resumed{Phase: "build", Elsewhere: true, HeldGoal: "go test ./... passes and notes list --tag shows only the notes with that tag"}.Notice(), "info")
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("copy"), m)

			m = scene()
			m.a.State().StartGoal("go test ./... passes and notes list --tag shows only the notes with that tag")
			m.slash("/goal resume")
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("agreeing"), m)

			// The criteria to agree, three and the most there can be.
			for _, n := range []int{3, 12} {
				m = scene()
				m.a.State().StartGoal("go test ./... passes and notes list --tag shows only the notes with that tag")
				m.Update(askMsg{q: agreeQuestion(t, n), reply: make(chan string, 1)})
				m.sideAt, m.statusAt = time.Time{}, time.Time{}
				shotWrite(t, dir, name(fmt.Sprintf("agree%d", n)), m)
			}
		}
	}
}

// The goal's criteria, why it is blocked and what was tried are the
// model's words: the sidebar, /goal status, the card of a goal met and the
// notices draw them safe to draw, each row on its own row.
func TestGoalDrawsOutsideTextSafely(t *testing.T) {
	m := fullModel(t, 203, 52)
	m.o.Commands = commands.Load("", "")
	s := m.a.State()
	s.StartGoal("Ship the game \x1b[999Gnow")
	s.AgreeGoal("", []tools.Criterion{
		{Check: "go test \x1b[999Gx ./...", Proves: "it \x1b[999Gworks\u0085"},
		{Check: "sh check.sh \x1b]8;;http://x and more", Proves: "tabs\tand\x0cfeeds"},
	})
	s.RecordCriterion("go test \x1b[999Gx ./...", true, time.Now())
	s.UpdateGoal(func(g *tools.Goal) {
		g.Status, g.Why, g.Tried = "blocked", "because \x1b[999Gx", "tried \x1b[999Gy"
	})
	m.sideAt = time.Time{}
	check := func(what string, rows []string, cols int) {
		t.Helper()
		for i, r := range rows {
			if kind, seq := strayIn(r); kind != "" {
				t.Errorf("%s, row %d carries %s %s: %q", what, i, kind, seq, ansi.Strip(r))
			}
			if !landsOnOneRow(r, cols) {
				t.Errorf("%s, row %d does not fit on its row: %q", what, i, ansi.Strip(r))
			}
		}
	}
	view := m.View()
	check("the window", strings.Split(view, "\n"), 203)
	plain := ansi.Strip(view)
	for _, want := range []string{"✓ go test x ./...", "○ sh check.sh", "■ Blocked: because x"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the sidebar shows %q:\n%s", want, plain)
		}
	}

	m.cmdGoal("status")
	block := m.printed[len(m.printed)-1](120)
	check("/goal status", strings.Split(block, "\n"), 120)
	if b := ansi.Strip(block); !strings.Contains(b, "blocked: because x, tried: tried y") || !strings.Contains(b, "it works") {
		t.Errorf("/goal status:\n%s", b)
	}

	m.onEvent(agent.Event{Kind: agent.EvGoal, Summary: "met", Goal: s.GoalSnapshot()})
	card := m.printed[len(m.printed)-1](120)
	check("the card of a goal met", strings.Split(card, "\n"), 120)

	m.cmdGoal("clear")
	check("the notice", strings.Split(m.printed[len(m.printed)-1](120), "\n"), 120)
}
