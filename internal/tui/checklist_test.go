package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/checklist"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// clTestList is a website's list as the plan box shows it: three items
// asked for, the ones the work needs (one to find out on the web, one for
// the user), three nice ones, two left out, Kyro's notes.
func clTestList() *checklist.List {
	it := func(id, text string, must, asked bool, proof, cmd string, flags ...string) checklist.Item {
		return checklist.Item{ID: id, Text: text, Must: must, Asked: asked, Proof: proof, Cmd: cmd, Flags: flags}
	}
	return &checklist.List{Plan: ".kyro/plans/admin-site.md", Shapes: []string{"build"},
		Items: []checklist.Item{
			it("T.find1", "Find out how Prisma 6 runs migrations on SQLite", true, false, checklist.ProofRun, "", checklist.FlagSrc, checklist.FlagBefore),
			it("REQ.1", "Users sign up and log in with email and password", true, true, checklist.ProofRun, "npm test -- auth"),
			it("REQ.2", "The admin dashboard lists, adds and removes users", true, true, checklist.ProofRun, ""),
			it("REQ.3", "The dashboard shows the sign-ups of each day", true, true, checklist.ProofShot, "", checklist.FlagBoth),
			it("AUTH.hash", "Passwords are stored hashed (bcrypt or argon2), never as written", true, false, checklist.ProofCode, ""),
			it("AUTH.rights", "Every admin page and API call checks that the user is an admin", true, false, checklist.ProofCmd, "npm test -- rights"),
			it("AUTH.reset", "A user who forgets the password can set a new one", true, false, checklist.ProofRun, ""),
			it("SEC.input", "Every form checks its input on the server too", true, false, checklist.ProofCmd, "npm test -- validate"),
			it("SEC.secrets", "No key or password is in the code or the repository", true, false, checklist.ProofCmd, "npx secretlint \"**/*\""),
			it("DATA.migrate", "The database is made by migrations that run from empty", true, false, checklist.ProofCmd, "npm run migrate:fresh"),
			it("DATA.backup", "The database can be backed up and put back", true, false, checklist.ProofUser, ""),
			it("UI.look", "Every page pictured wide and narrow, and reviewed", true, false, checklist.ProofShot, "", checklist.FlagBoth),
			it("UI.errors", "Pages for not found and for a server error", true, false, checklist.ProofShot, ""),
			it("U.readme", "The README says how to install, run and test it", true, false, checklist.ProofCode, ""),
			it("UI.themes", "Light and dark themes", false, false, checklist.ProofShot, ""),
			it("PERF.cache", "Static files are cached", false, false, checklist.ProofCmd, "npm run check:cache"),
			it("DOC.api", "The API is described", false, false, checklist.ProofCode, ""),
		},
		LeftOut:  []checklist.Left{{ID: "PAY.cards", Why: "no payments asked"}, {ID: "MAIL.send", Why: "no email: the admin resets passwords"}},
		Notes:    []string{"Assumed: no email: the admin resets passwords", "Kyro added AUTH.reset (the draft left it out)."},
		Reviewed: "a fresh reviewer",
	}
}

// clPlanDoc is the plan box's document: the plan, then its checklist.
func clPlanDoc(l *checklist.List) string {
	return "# Admin site\n\n## Goal\nA site where users sign up and an admin manages them.\n\n## Steps\n1. The schema and its migrations.\n2. Sign-up, log-in and reset.\n3. The dashboard.\n\n" + l.Render(checklist.Box) + "\n"
}

// clAtWork is the list nine items into the work: proven, changed since
// proven, for the user, and one blocked when blocked is set.
func clAtWork(blocked bool) *checklist.List {
	l := clTestList()
	l.LockedAt, l.By, l.Active = time.Now().Add(-20*time.Minute), "you", true
	at := time.Now().Add(-3 * time.Minute)
	prove := map[string]string{"T.find1": "read prisma.io/docs/orm/prisma-migrate", "REQ.1": "verify: npm test -- auth", "AUTH.hash": "src/auth/hash.ts:14",
		"SEC.input": "verify: npm test -- validate", "SEC.secrets": "verify: npx secretlint", "DATA.migrate": "verify: npm run migrate:fresh", "U.readme": "README.md:9"}
	for i := range l.Items {
		x := &l.Items[i]
		x.Status = checklist.Open
		if ev, ok := prove[x.ID]; ok {
			x.Status, x.At, x.Evidence = checklist.Proven, at, ev
		}
		switch x.ID {
		case "T.find1":
			x.Sources = []string{"https://www.prisma.io/docs/orm/prisma-migrate"}
		case "AUTH.rights":
			x.Status = checklist.Stale
		case "DATA.backup":
			x.Status = checklist.ForYou
		case "UI.errors":
			if blocked {
				x.Status, x.Why = checklist.Blocked, "no browser can start on this machine"
			}
		}
	}
	return l
}

// clDone is the list with every item Kyro can check proven and the audit
// agreeing.
func clDone() *checklist.List {
	l := clAtWork(false)
	for i := range l.Items {
		if x := &l.Items[i]; x.Must && x.Status != checklist.ForYou {
			x.Status = checklist.Proven
			if x.Evidence == "" {
				x.Evidence = "pictures #12 #13"
			}
		}
	}
	l.Done, l.Audit = true, "passed"
	return l
}

func clKey(m *model, keys ...string) {
	for _, k := range keys {
		switch k {
		case "enter":
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		case "esc":
			pressEsc(m) // esc is held a moment: it may start a key's sequence
		case "down":
			m.Update(tea.KeyMsg{Type: tea.KeyDown})
		case "up":
			m.Update(tea.KeyMsg{Type: tea.KeyUp})
		case "space":
			m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		default:
			typeIn(m, k)
		}
	}
}

// clPlanAsk opens the plan box with the list's checklist.
func clPlanAsk(m *model, l *checklist.List) chan string {
	ans := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Header: "Plan", Show: clPlanDoc(l), Recommended: 0,
		Text:    "Approve this plan (.kyro/plans/admin-site.md)?\nApproving also locks its checklist: 14 must items that Kyro will not call done until each is proven. To add, remove or move an item, choose Change it.",
		Options: []string{"Approve and build it with a workflow", "Approve and build it now", "Approve and keep it for later"},
		Details: []string{"plan, build, review, fix, with checks", "in this conversation", "build it later"},
		Other:   "Change it", OtherDetail: "say what to change"}, reply: ans})
	return ans
}

// The screen reads back the checklist the plan box shows, as the
// checklist package renders it: each item's ID, group, text, proof,
// command and why, the nice items, what was left out and the notes.
func TestChecklistBoxReadsBack(t *testing.T) {
	lists := map[string]*checklist.List{"handmade": clTestList()}
	for _, words := range []string{
		"Build me a full website with a dashboard admin, users log in with email and password",
		"build me a full lxc updated and with jellyfin on it, strong password for the admin account",
		"fix my winodws issue, i do not know what it is, the log-in screen hangs",
	} {
		lists[words] = checklist.Floor(checklist.FloorIn{Shapes: checklist.Classify(words), Text: words, Words: words, WebOn: true})
	}
	for name, l := range lists {
		l.Items[0].Why = "the helper could not read it (yet)"
		for _, locked := range []bool{false, true} {
			if locked {
				l.LockedAt = time.Now()
			}
			plan, bx := splitClBox(clPlanDoc(l))
			if bx == nil {
				t.Fatalf("%s: no box read", name)
			}
			if !strings.HasPrefix(plan, "# Admin site") || strings.Contains(plan, "## Checklist") {
				t.Errorf("%s: the plan part: %q", name, plan)
			}
			if bx.Locked != locked {
				t.Errorf("%s: locked %v, read %v", name, locked, bx.Locked)
			}
			c := l.Counts()
			if bx.Counts != fmt.Sprintf("%d must · %d nice · %d left out", c.Must, c.Nice, c.LeftOut) {
				t.Errorf("%s: counts %q", name, bx.Counts)
			}
			var must []checklist.Item
			var nice []string
			for _, it := range l.Items {
				if it.Must {
					must = append(must, it)
				} else {
					nice = append(nice, it.ID)
				}
			}
			// The box lists the asked items first.
			var want []checklist.Item
			for _, asked := range []bool{true, false} {
				for _, it := range must {
					if it.Asked == asked {
						want = append(want, it)
					}
				}
			}
			if len(bx.Items) != len(want) {
				t.Fatalf("%s: %d items read, %d must", name, len(bx.Items), len(want))
			}
			for i, it := range want {
				got := bx.Items[i]
				if got.ID != it.ID || got.Text != it.Text || got.Proof != checklist.ProofWord(it) || got.Cmd != it.Cmd || got.Why != it.Why || got.Asked != it.Asked {
					t.Errorf("%s: item %d read as %+v, is %+v (%s)", name, i, got, it, checklist.ProofWord(it))
				}
			}
			if strings.Join(bx.Nice, ",") != strings.Join(nice, ",") {
				t.Errorf("%s: nice %q, is %q", name, bx.Nice, nice)
			}
			if len(bx.LeftOut) != len(l.LeftOut) || len(bx.Notes) != len(l.Notes) || bx.Reviewed != l.Reviewed {
				t.Errorf("%s: left out %q, notes %q, reviewed %q", name, bx.LeftOut, bx.Notes, bx.Reviewed)
			}
		}
	}
	// A document with no checklist, or a heading of the model's own, is
	// drawn as written.
	for _, doc := range []string{"# Plan\n\nNo list here.", "# Plan\n\n## Checklist (locked when you approve the plan)\nSomething else\n"} {
		if plan, bx := splitClBox(doc); bx != nil || plan != doc {
			t.Errorf("read a box from %q", doc)
		}
	}
}

// The plan box shows the checklist grouped: asked, needed, the nice ones
// in a row, what was left out and Kyro's notes, each item with how it is
// proven; at any width no row is wider than the window, and in a narrow
// one the text goes under the ID.
func TestPlanBoxShowsTheChecklistGrouped(t *testing.T) {
	l := clTestList()
	for _, w := range []int{160, 100, 64, 40} {
		out := renderShown("Plan", clPlanDoc(l), w, false)
		plain := ansi.Strip(out)
		// The words, whatever rows they wrap over (each row starts with the
		// document's bar).
		words := strings.Join(strings.Fields(strings.ReplaceAll(plain, "┃", "")), " ")
		for _, want := range []string{"PLAN", "Admin site", "CHECKLIST · locked when you approve the plan", "14 must · 3 nice · 2 left out",
			"ASKED", "NEEDED", "NICE", "UI.themes, PERF.cache, DOC.api", "LEFT OUT", "PAY.cards (no payments asked)", "Assumed: no email", "fresh reviewer"} {
			if !strings.Contains(words, want) {
				t.Errorf("%d: no %q in\n%s", w, want, plain)
			}
		}
		rows := strings.Split(plain, "\n")
		asked, needed := -1, -1
		for i, r := range rows {
			if cells(r) > w {
				t.Errorf("%d: row %d is %d wide: %q", w, i, cells(r), r)
			}
			switch strings.TrimSpace(strings.TrimPrefix(r, "┃")) {
			case "ASKED":
				asked = i
			case "NEEDED":
				needed = i
			}
		}
		if asked < 0 || needed < asked {
			t.Errorf("%d: the groups, asked at %d and needed at %d:\n%s", w, asked, needed, plain)
		}
		// REQ.1 is asked and AUTH.hash needed, each under its own group.
		for _, c := range []struct {
			id   string
			from int
		}{{"REQ.1", asked}, {"AUTH.hash", needed}} {
			at := -1
			for i, r := range rows {
				if strings.Contains(r, c.id) {
					at = i
					break
				}
			}
			if at < c.from {
				t.Errorf("%d: %s at row %d, its group at %d", w, c.id, at, c.from)
			}
		}
		onOwnRow := false
		for _, r := range rows {
			if strings.TrimSpace(strings.TrimPrefix(r, "┃")) == "REQ.1" {
				onOwnRow = true
			}
		}
		if onOwnRow != (w-4 < 64) {
			t.Errorf("%d: REQ.1 on a row of its own: %v", w, onOwnRow)
		}
		if !strings.Contains(words, "test or pictures after acting · npm test -- auth") {
			t.Errorf("%d: the proof and command of REQ.1:\n%s", w, plain)
		}
	}
}

// In the plan box the user marks changes item by item: c opens the list,
// space removes an item (and keeps it again), t moves it between must and
// nice, a adds one of their own; enter sends the marks as their answer,
// esc goes back to the choices with the marks kept. A locked list opens
// no such list, and c typed into the answer field is a letter.
func TestPlanBoxMarksChangesItemByItem(t *testing.T) {
	m := fullModel(t, 120, 40)
	ans := clPlanAsk(m, clTestList())
	if m.ask == nil || m.ask.cl == nil {
		t.Fatal("the plan box has its checklist to change")
	}
	box := ansi.Strip(m.viewAsk())
	if !strings.Contains(box, "c  change the checklist item by item") {
		t.Fatalf("the box says how:\n%s", box)
	}
	clKey(m, "c")
	if !m.ask.cl.open {
		t.Fatal("c opens the checklist")
	}
	box = ansi.Strip(m.viewAsk())
	for _, want := range []string{"KYRO ASKS · PLAN · CHECKLIST", "ASKED", "NEEDED", "NICE", "must  REQ.1", "nice  UI.themes", "Nothing marked yet.", "space remove/keep"} {
		if !strings.Contains(box, want) {
			t.Errorf("no %q in\n%s", want, box)
		}
	}
	// Enter with nothing marked goes back to the choices.
	clKey(m, "enter")
	if m.ask == nil || m.ask.cl.open {
		t.Fatal("enter with nothing marked goes back to the choices")
	}
	clKey(m, "c")
	clKey(m, "down", "space")               // REQ.2 removed
	clKey(m, "down", "space", "space", "t") // REQ.3 removed, kept again, then made nice
	// the last nice item made must
	for i := 0; i < 20; i++ {
		clKey(m, "down")
	}
	clKey(m, "t")
	clKey(m, "a", "Users can export the user list as CSV", "enter")
	clKey(m, "a", "never mind", "esc")
	if got := m.ask.cl.summary(); got != "1 removed · 2 moved · 1 added" {
		t.Fatalf("the marks: %q", got)
	}
	box = ansi.Strip(m.viewAsk())
	for _, want := range []string{"gone  REQ.2", "nice  REQ.3", "must  DOC.api", "YOURS", "must  + yours", "Users can export the user list as CSV", "Marked: 1 removed · 2 moved · 1 added", "enter send marks"} {
		if !strings.Contains(box, want) {
			t.Errorf("no %q in\n%s", want, box)
		}
	}
	if strings.Contains(box, "never mind") {
		t.Error("esc drops the item being typed")
	}
	// Esc keeps the marks; the choices say they wait.
	clKey(m, "esc")
	if box := ansi.Strip(m.viewAsk()); !strings.Contains(box, "Checklist marked (1 removed · 2 moved · 1 added), not sent") {
		t.Fatalf("the choices say the marks wait:\n%s", box)
	}
	clKey(m, "c", "enter")
	select {
	case got := <-ans:
		for _, want := range []string{"Change the checklist as I marked it", "- Remove: REQ.2", "- Make must: DOC.api", "- Make nice: REQ.3", "- Add (must, I ask for it): Users can export the user list as CSV"} {
			if !strings.Contains(got, want) {
				t.Errorf("no %q in the answer:\n%s", want, got)
			}
		}
	default:
		t.Fatal("enter sends the marks")
	}
	if m.ask != nil {
		t.Fatal("the box closes")
	}

	// Every row fits, and the cursor's row stays in sight in a short window.
	for _, sz := range [][2]int{{80, 24}, {60, 18}, {160, 45}} {
		m := fullModel(t, sz[0], sz[1])
		clPlanAsk(m, clTestList())
		clKey(m, "c")
		for i := 0; i < 30; i++ {
			clKey(m, "down")
		}
		v := m.View()
		rows := strings.Split(v, "\n")
		if len(rows) != sz[1] {
			t.Errorf("%dx%d: %d rows", sz[0], sz[1], len(rows))
		}
		for i, r := range rows {
			if ansi.StringWidth(r) > sz[0] {
				t.Errorf("%dx%d: row %d is %d wide", sz[0], sz[1], i, ansi.StringWidth(r))
			}
		}
		if !strings.Contains(ansi.Strip(v), "DOC.api") {
			t.Errorf("%dx%d: the cursor's row (the last) is not in sight:\n%s", sz[0], sz[1], ansi.Strip(v))
		}
	}

	// A locked list is changed only by a proposal.
	m = fullModel(t, 120, 40)
	l := clTestList()
	l.LockedAt = time.Now()
	clPlanAsk(m, l)
	if m.ask.cl != nil || strings.Contains(ansi.Strip(m.viewAsk()), "change the checklist") {
		t.Fatal("a locked list has nothing to mark")
	}
	// In the answer field, c is a letter.
	m = fullModel(t, 120, 40)
	clPlanAsk(m, clTestList())
	clKey(m, "4") // Change it
	clKey(m, "cut REQ.3")
	if m.ask == nil || !m.ask.typing || m.ask.cl.open || m.ask.field.Value() != "cut REQ.3" {
		t.Fatalf("typing: %v %v %q", m.ask != nil && m.ask.typing, m.ask != nil && m.ask.cl.open, m.ask.field.Value())
	}
}

// clModel is a full window on the admin site, the list's state set to l.
func clModel(t *testing.T, w, h int, l *checklist.List) *model {
	m := fullModel(t, w, h)
	m.o.Version = "v0.1.83"
	m.o.Root = "/home/sam/code/admin-site"
	m.fr.checklist = func() *checklist.List { return l.Clone() }
	m.sideAt, m.statusAt = time.Time{}, time.Time{}
	return m
}

// While the work runs the list shows beside the conversation: the count, a
// bar, the item on now and the next; without the sidebar a chip on the
// status bar says the count and the pinned panel the item on now. A done
// list stays until the user writes again; none shows nothing.
func TestChecklistWhileTheWorkRuns(t *testing.T) {
	m := clModel(t, 160, 45, clAtWork(true))
	v := ansi.Strip(m.View())
	for _, want := range []string{"CHECKLIST", "7/13 must", "› REQ.2", "○ REQ.3", "~ AUTH.rights", "2 more", "1 blocked", "1 for you"} {
		if !strings.Contains(v, want) {
			t.Errorf("the sidebar has no %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "checklist 7/13") {
		t.Error("no chip beside the sidebar")
	}
	for _, sz := range [][2]int{{117, 40}, {100, 30}, {80, 24}} {
		m := clModel(t, sz[0], sz[1], clAtWork(true))
		m.running, m.agentTurn, m.started = true, true, time.Now()
		v := m.View()
		rows := strings.Split(v, "\n")
		if len(rows) != sz[1] {
			t.Errorf("%dx%d: %d rows", sz[0], sz[1], len(rows))
		}
		for i, r := range rows {
			if ansi.StringWidth(r) > sz[0] {
				t.Errorf("%dx%d: row %d is %d wide", sz[0], sz[1], i, ansi.StringWidth(r))
			}
		}
		p := ansi.Strip(v)
		for _, want := range []string{"checklist 7/13 · 1 blocked", "CHECKLIST", "7 of 13 must", "next REQ.2"} {
			if !strings.Contains(p, want) {
				t.Errorf("%dx%d: no %q:\n%s", sz[0], sz[1], want, p)
			}
		}
	}
	// Under the tasks, the row joins their panel.
	m = clModel(t, 100, 30, clAtWork(false))
	m.a.State().Todos = []tools.Todo{{Content: "Build the dashboard", Status: "in_progress"}, {Content: "Picture every page", Status: "pending"}}
	if p := ansi.Strip(m.flowPanel()); strings.Count(p, "╭") != 1 || !strings.Contains(p, "TASKS") || !strings.Contains(p, "next REQ.2") {
		t.Errorf("one panel, the tasks then the list:\n%s", p)
	}
	// Idle with no tasks: only the chip.
	m = clModel(t, 100, 30, clAtWork(false))
	if p := m.flowPanel(); p != "" {
		t.Errorf("no panel while idle:\n%s", ansi.Strip(p))
	}
	// Done: the sidebar says so until the user writes again.
	m = clModel(t, 160, 45, clDone())
	m.sentAt = time.Now().Add(-time.Minute)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "done") || !strings.Contains(v, "all proven · audit agreed") {
		t.Errorf("done:\n%s", v)
	}
	m.sentAt = time.Now().Add(time.Second)
	m.sideAt = time.Time{}
	if v := ansi.Strip(m.View()); strings.Contains(v, "CHECKLIST") {
		t.Errorf("a done list goes once the user writes:\n%s", v)
	}
	// A list kept with its plan for later, or none, shows nothing.
	kept := clAtWork(false)
	kept.Active = false
	for _, l := range []*checklist.List{kept, nil} {
		m = clModel(t, 160, 45, clAtWork(false))
		m.fr.checklist = func() *checklist.List { return l }
		if v := ansi.Strip(m.View()); strings.Contains(v, "CHECKLIST") {
			t.Errorf("shown: %+v", l)
		}
	}
}

// /checklist shows every must item with its mark, how it is proven and
// what proved it, then the nice ones, what was left out and Kyro's notes;
// /checklist off drops the session's list; with none it says how one
// comes.
func TestChecklistCommand(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.slash("/checklist")
	if !strings.Contains(lastSaid(m), "No checklist here") {
		t.Fatalf("none: %q", lastSaid(m))
	}
	m.fr.checklist = func() *checklist.List { return clAtWork(true) }
	for _, w := range []int{120, 60, 40} {
		out := ansi.Strip(checklistBlock(clAtWork(true))(w))
		for _, want := range []string{"CHECKLIST · locked by you", "7 of 13 must proven after the last change · 1 blocked · 1 for you to check · 1 changed since proven",
			"✓ REQ.1", "proven: verify: npm test -- auth", "○ REQ.2", "~ AUTH.rights", "changed since its proof", "! UI.errors", "blocked", "no browser can start",
			"? DATA.backup", "for you to check", "1 page read", "Nice", "○ UI.themes", "Left out", "PAY.cards (no payments asked)", "/checklist off drops it"} {
			if !strings.Contains(strings.Join(strings.Fields(out), " "), want) {
				t.Errorf("%d: no %q in\n%s", w, want, out)
			}
		}
		for i, r := range strings.Split(out, "\n") {
			if cells(r) > w {
				t.Errorf("%d: row %d is %d wide: %q", w, i, cells(r), r)
			}
		}
	}
	m.slash("/checklist")
	if out := strings.Join(printedText(m), "\n"); !strings.Contains(out, "✓ REQ.1") {
		t.Fatalf("/checklist:\n%s", out)
	}
	// off drops the session's own list.
	m.fr.checklist = nil
	l := clTestList()
	m.a.State().LockChecklist(nil, l, "you", true)
	if m.a.State().Checklist() == nil {
		t.Fatal("locked")
	}
	m.slash("/checklist off")
	if m.a.State().Checklist() != nil || !strings.Contains(lastSaid(m), "Checklist dropped") {
		t.Fatalf("off: %q", lastSaid(m))
	}
	m.slash("/checklist off")
	if !strings.Contains(lastSaid(m), "No checklist to drop") {
		t.Fatalf("off again: %q", lastSaid(m))
	}
	m.slash("/checklist edit")
	if !strings.Contains(lastSaid(m), "/checklist off drops it") {
		t.Fatalf("a word it does not know: %q", lastSaid(m))
	}
	found := false
	for _, c := range sessionCommands {
		found = found || c.Name == "checklist"
	}
	if !found {
		t.Error("/checklist is in the menu")
	}
}

// Kyro's own count at the end of a reply is a card: done in green with the
// audit's word, or what is left, each kind under its label.
func TestChecklistBlockCard(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.onEvent(agent.Event{Kind: agent.EvNotice, Level: "info", Text: clAtWork(true).Render(checklist.Block)})
	out := strings.Join(strings.Fields(strings.Join(printedText(m), "\n")), " ")
	for _, want := range []string{"■ Checklist 7 of 13 must items proven after the last change. 1 for you to check.", "Not proven REQ.2, REQ.3, AUTH.rights, AUTH.reset, UI.look",
		"Blocked UI.errors (no browser can start on this machine)", "For you DATA.backup", "Assumed no email: the admin resets passwords", "/checklist shows every item"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	m.onEvent(agent.Event{Kind: agent.EvNotice, Level: "info", Text: clDone().Render(checklist.Block)})
	last := printedText(m)[len(printedText(m))-1]
	if !strings.Contains(last, "✓ Checklist the 13 must items Kyro can check are proven after the last change; 1 for you to check.") {
		t.Errorf("done, one for the user:\n%s", last)
	}
	all := clDone()
	all.Items[10].Status = checklist.Proven // DATA.backup, checked by the user
	all.Items[10].Proof = checklist.ProofCmd
	m.onEvent(agent.Event{Kind: agent.EvNotice, Level: "info", Text: all.Render(checklist.Block)})
	last = printedText(m)[len(printedText(m))-1]
	if !strings.Contains(last, "✓ Checklist all 14 must items proven after the last change; a fresh audit agreed.") || strings.Contains(last, "/checklist shows") {
		t.Errorf("done:\n%s", last)
	}
	for _, w := range []int{40, 80} {
		for i, r := range strings.Split(ansi.Strip(renderChecklistBlock(clAtWork(true).Render(checklist.Block), w)), "\n") {
			if cells(r) > w {
				t.Errorf("%d: row %d is %d wide: %q", w, i, cells(r), r)
			}
		}
	}
	// Another notice stays a notice.
	m.onEvent(agent.Event{Kind: agent.EvNotice, Level: "info", Text: "Checklist locked by Kyro (no plan was made): 17 must. /checklist shows it."})
	if last := printedText(m)[len(printedText(m))-1]; !strings.HasPrefix(strings.TrimSpace(last), "· Checklist locked by Kyro") {
		t.Errorf("a notice: %q", last)
	}
}

// A proposal to change a locked list is a yes-or-no box: what the item is
// now and what is proposed above it, Esc keeping the list as it is.
func TestChecklistProposalBox(t *testing.T) {
	m := fullModel(t, 120, 40)
	ans := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Header: "Checklist", Show: "Now: - UI.look [must, shot] Every page pictured wide and narrow, and reviewed\nProposed: - UI.look [nice, shot] Every page pictured wide and narrow, and reviewed",
		Text: "The model asks to change the locked checklist: the dashboard has no narrow layout in the plan", Options: []string{"Yes, change it", "No, keep it"}, Recommended: -1}, reply: ans})
	out := strings.Join(printedText(m), "\n")
	for _, want := range []string{"CHECKLIST", fmt.Sprintf("%-10s- UI.look [must, shot]", "Now"), fmt.Sprintf("%-10s- UI.look [nice, shot]", "Proposed")} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	box := ansi.Strip(m.viewAsk())
	if !strings.Contains(box, "KYRO ASKS · CHECKLIST") || !strings.Contains(box, "esc keeps the list as it is") || strings.Contains(box, "change the checklist item by item") {
		t.Fatalf("the box:\n%s", box)
	}
	clKey(m, "2")
	if got := <-ans; got != "No, keep it" {
		t.Fatalf("answer %q", got)
	}
}

// Settings › Locked checklist for big tasks turns new lists on or off, and
// the choice is saved.
func TestChecklistSettingsRow(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.cmdConfig()
	detail := ""
	for _, it := range m.pick.items {
		if it.Label == "Locked checklist for big tasks" {
			detail = it.Detail
		}
	}
	if !strings.HasPrefix(detail, "on") {
		t.Fatalf("on by default: %q", detail)
	}
	m.configItem("checklist")
	if m.pick == nil || m.pick.title != "Locked checklist for big tasks" || len(m.pick.items) != 2 || m.pick.items[1].Label != "Off" {
		t.Fatalf("the choice: %+v", m.pick)
	}
	m.pick.onPick(m.pick.items[1])
	if m.o.Settings.Checklist != "off" {
		t.Fatal("turned off")
	}
	s, err := config.Load()
	if err != nil || s.Checklist != "off" {
		t.Fatalf("saved: %+v %v", s, err)
	}
	m.configItem("checklist")
	m.pick.onPick(m.pick.items[0])
	if m.o.Settings.Checklist != "" {
		t.Fatal("turned on")
	}
}

// Not a check: the checklist on screen, drawn into recordings for
// screenshots (KYRO_SHOTS_CHECKLIST=dir): the plan box with its list, the
// list open with marks, the sidebar at work, the narrow row and chip,
// /checklist, a proposal, and the cards at the end of a reply, at 160x45,
// 120x40, 100x30 and 80x24, dark and light.
func TestShotsChecklist(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_CHECKLIST")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_CHECKLIST")
	}
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
		applyTheme(builtinThemes[0])
	})
	lipgloss.SetColorProfile(termenv.TrueColor)
	setTheme("kyro")
	for _, shade := range []string{"dark", "light"} {
		lipgloss.SetHasDarkBackground(shade == "dark")
		applyTheme(builtinThemes[0])
		for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
			w, h := sz[0], sz[1]
			name := func(s string) string { return fmt.Sprintf("checklist-%s-%s_%dx%d", s, shade, w, h) }
			scene := func(l *checklist.List) *model {
				m := clModel(t, w, h, l)
				m.git = gitState{branch: "main", dirty: 6, read: true}
				m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.CachePct = 71_400, 262_144, 88, 94
				m.addChanges([]snapshot.Change{{Path: "src/auth/hash.ts", Added: 38}, {Path: "src/routes/admin.ts", Added: 122, Removed: 4}, {Path: "prisma/schema.prisma", Added: 41}})
				m.emit(func(w int) string {
					return renderUser("Build me a full website with a dashboard admin: users sign up and log in with email and password, and the admin manages them.", w)
				})
				return m
			}

			// The plan with its checklist as the conversation shows it.
			m := scene(nil)
			m.fr.checklist = func() *checklist.List { return nil }
			m.emit(func(w int) string { return renderShown("Plan", clPlanDoc(clTestList()), w, false) })
			shotWrite(t, dir, name("plandoc"), m)

			// The plan box with its checklist, the choices, then the list
			// open with marks.
			m = scene(nil)
			m.fr.checklist = func() *checklist.List { return nil }
			clPlanAsk(m, clTestList())
			shotWrite(t, dir, name("plan"), m)
			clKey(m, "c", "down", "space", "down", "t")
			clKey(m, "a", "Users can export the user list as CSV", "enter")
			shotWrite(t, dir, name("marks"), m)

			// At work: the sidebar, or the row and the chip.
			m = scene(clAtWork(true))
			m.a.State().Todos = []tools.Todo{{Content: "Schema and migrations", Status: "completed"}, {Content: "Sign-up, log-in and reset", Status: "completed"},
				{Content: "The admin dashboard", Status: "in_progress", Started: time.Now().Add(-4 * time.Minute)}, {Content: "Picture every page", Status: "pending"}}
			m.running, m.agentTurn, m.stats.LiveTPS = true, true, 88
			m.started, m.turnStart = time.Now().Add(-9*time.Minute), time.Now().Add(-9*time.Minute)
			m.emit(static("  " + sAccent.Render(glyphAgent) + " The dashboard lists the users; the add and remove buttons are next."))
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("atwork"), m)

			// /checklist.
			m = scene(clAtWork(true))
			m.slash("/checklist")
			shotWrite(t, dir, name("status"), m)

			// A proposal.
			m = scene(clAtWork(false))
			m.Update(askMsg{q: tools.Question{Header: "Checklist", Show: "Now: - UI.errors [must, shot] Pages for not found and for a server error\nProposed: - UI.errors [nice, shot] Pages for not found and for a server error",
				Text: "The model asks to change the locked checklist: the site is only for the admin's own team, so the error pages can wait", Options: []string{"Yes, change it", "No, keep it"}, Recommended: -1}, reply: make(chan string, 1)})
			shotWrite(t, dir, name("propose"), m)

			// The end of a reply: not done, then done.
			m = scene(clAtWork(true))
			m.started, m.turnStart = time.Now().Add(-7*time.Minute), time.Now().Add(-7*time.Minute)
			shotReply(m, "The dashboard lists, adds and removes users; the sign-ups chart is drawn. The error pages could not be pictured here.")
			m.onEvent(agent.Event{Kind: agent.EvNotice, Level: "info", Text: clAtWork(true).Render(checklist.Block)})
			m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
			shotWrite(t, dir, name("left"), m)
			m = scene(clDone())
			m.sentAt, m.started, m.turnStart = time.Now().Add(-time.Hour), time.Now().Add(-12*time.Minute), time.Now().Add(-12*time.Minute)
			shotReply(m, "Every page is pictured wide and narrow and the tests pass. The backup is yours to try: `npm run db:backup`.")
			m.onEvent(agent.Event{Kind: agent.EvNotice, Level: "info", Text: clDone().Render(checklist.Block)})
			m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
			m.sideAt, m.statusAt = time.Time{}, time.Time{}
			shotWrite(t, dir, name("done"), m)
		}
	}
}
