package checklist

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The reviews' findings of 2 Jan 2027 (docs/checklist.md §2.0b), one test
// each in this package.

// S5, Q1: the big tasks the classifier missed are strong; the small edits
// it fired on are not.
func TestClassifyReviewPrompts(t *testing.T) {
	big := map[string]string{
		"Create an online store with a shopping cart, user accounts, payments and an admin panel":           "build",
		"Build a REST API for a todo app with auth and a Postgres database":                                 "build",
		"I need an inventory management system for my warehouse, with barcode scanning, users and reports":  "build",
		"Make a multiplayer chess game in the browser with accounts and a leaderboard":                      "build",
		"Build a booking website for my barber shop: customers book online, I manage it from an admin page": "build",
		"Write a Discord bot with slash commands, a SQLite database and a web dashboard":                    "build",
		"Set up a Proxmox LXC with Jellyfin, updated, starting on boot":                                     "ops",
		"Build me a full lxc updated and with something on it":                                              "ops",
		"My Windows PC is slow since the last update":                                                       "fix",
		"fix me a windows issue i do not know":                                                              "fix",
		"Install and configure Nextcloud on my Ubuntu server with HTTPS":                                    "ops",
		"Set up WireGuard on my router so I can reach my home network":                                      "ops",
	}
	for w, shape := range big {
		got := Classify(w)
		i := slices.IndexFunc(got, func(s Shape) bool { return s.Name == shape })
		if i < 0 || !got[i].Strong {
			t.Errorf("%q: got %v, want %s strong", w, got, shape)
		}
	}
	small := []string{
		"Configure nginx to add gzip",
		"Deploy the fix to the server",
		"Install docker",
		"Restart the nginx service and check the logs",
		"Make the app's logo complete with the new colours",
		"Write the entire config for the API client",
		"Create a full backup of the database folder",
		"Update the docker image tag in the compose file",
		"Rename the variable userId to userID across the whole app",
		"Fix the printer, it's not working",
		"write a complete system prompt for the agent",
		"make the whole app work with the new api",
		"make the entire dashboard dark mode",
		"create the whole admin ui for the console",
		"the database queries are suddenly slow",
		"the windows build suddenly fails",
		"the updates page keeps crashing",
		"fix the wifi toggle in the tray menu, it has stopped responding",
		"I don't know if this is right, but can you update the server config to use port 9000",
		"configure the backup path in settings.go",
		"add a vpn option and configure the docker socket in the settings",
		"build a complete cli for the bench runner",
		"create a full api client for the console",
		"Write a function for the api that returns the users from the database",
		"I need the api to return the users from the database",
	}
	for _, w := range small {
		if s := Classify(w); Strong(s) {
			t.Errorf("%q is strong: %v", w, s)
		}
	}
	for _, plan := range []string{"Rename the variable userId to userID across the whole app.", "Add pagination to the orders list. The app keeps its users and orders in Postgres."} {
		if s := ClassifyPlan(plan); Strong(s) {
			t.Errorf("plan %q is strong: %v", plan, s)
		}
	}
	if s := ClassifyPlan("A website with an admin dashboard, log-in and bookings."); !Strong(s) {
		t.Errorf("a website plan: %v", s)
	}
}

// S4: a draft padded to the flood guard keeps every catalog must item; the
// draft's own lines are cut, and the note says so.
func TestDraftPaddingKeepsFloor(t *testing.T) {
	floor := webFloor()
	var lines []string
	for i := 0; i < MaxItems; i++ {
		lines = append(lines, fmt.Sprintf("- PAD.%d [must, asked, run] page %d shows its heading", i, i))
	}
	l := Merge(MergeIn{Draft: draftOf(lines...), Floor: floor, Words: "build me a full website"})
	for _, f := range floor.Items {
		if l.Find(f.ID) == nil {
			t.Errorf("%s lost to the padding", f.ID)
		}
	}
	if len(l.Items) != MaxItems || !slices.ContainsFunc(l.Notes, func(n string) bool { return strings.Contains(n, "the draft's last") }) {
		t.Fatalf("%d items, notes %v", len(l.Items), l.Notes)
	}
}

// B1: a command that does nothing through a shell or an interpreter proves
// nothing either.
func TestNoOpSeesThroughWrappers(t *testing.T) {
	for _, c := range []string{"sh -c 'exit 0'", "sh -c 'exit  0'", "bash -c true", "cmd /c exit 0", "node -e 0", `python -c "pass"`, "powershell -NoProfile -Command exit 0", "go version", "git --version", "node --version"} {
		if !NoOp(c) {
			t.Errorf("%q counts as a check", c)
		}
	}
	for _, c := range []string{"sh .kyro/checks/api.sh", "npx playwright test booking.spec.ts", "sh -c 'test -s backup.cfg.bak'", "go test ./...", "node -e \"require('./app').check()\""} {
		if NoOp(c) {
			t.Errorf("%q counts as doing nothing", c)
		}
	}
}

// B2, Q2: the user's marks are read from their own words or the terminal's
// editor; an answer that names no item marks nothing.
func TestParseAndApplyMarks(t *testing.T) {
	shown := Merge(MergeIn{Floor: webFloor(), Words: "Build me a full website with an admin dashboard"})
	if m := ParseMarks("Make the header blue", shown); !m.Empty() {
		t.Fatalf("an unrelated answer marked %+v", m)
	}
	m := ParseMarks("Remove AUTH.reset only, keep the rest. Make AUTH.limit and UI.a11y nice.", shown)
	if !slices.Equal(m.Remove, []string{"AUTH.reset"}) || !slices.Equal(m.Nice, []string{"AUTH.limit", "UI.a11y"}) {
		t.Fatalf("own words: %+v", m)
	}
	ed := ParseMarks("Change the checklist as I marked it, then show me the plan again with it:\n- Remove: AUTH.hash, UI.meta\n- Make must: U.ci\n- Make nice: SEC.headers\n- Add (must, I ask for it): Customers get an email when a booking is made", shown)
	if !slices.Equal(ed.Remove, []string{"AUTH.hash", "UI.meta"}) || !slices.Equal(ed.Must, []string{"U.ci"}) || !slices.Equal(ed.Nice, []string{"SEC.headers"}) || len(ed.Add) != 1 || !ed.Add[0].Must || !ed.Add[0].Asked {
		t.Fatalf("editor lines: %+v", ed)
	}
	l := shown.Clone()
	if !ApplyMarks(l, ed) {
		t.Fatal("nothing applied")
	}
	if l.Find("AUTH.hash") != nil || l.Find("UI.meta") != nil || l.Find("U1") == nil || l.Find("SEC.headers").Must {
		t.Fatalf("applied: %v", ids(l))
	}
	if u := l.Find("U.ci"); u != nil && !u.Must {
		t.Fatalf("made must: %+v", u)
	}
	n := 0
	for _, lo := range l.LeftOut {
		if lo.Why == "you asked" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("you asked for %d: %v", n, l.LeftOut)
	}
}

// Q11: only sentences that ask for something become asked items: talk and
// questions about how things go do not.
func TestRequestItemsSkipTalk(t *testing.T) {
	w := "I am going to sleep, please do not overdue this checklist, just make sure is working properly sometimes the llm model can be the issue. How is everything else is going on? I will go to sleep so i will let you work, everything is approved for you to finish."
	got := RequestItems(w)
	if len(got) != 1 || !strings.Contains(got[0].Text, "make sure") {
		t.Fatalf("%+v", got)
	}
	if r := RequestItems("Can you fix my backup? It stopped a week ago."); len(r) != 1 {
		t.Fatalf("a request put as a question: %+v", r)
	}
}

// Duplicate IDs: a request item never takes an ID the draft uses.
func TestRequestIDsUnique(t *testing.T) {
	l := Merge(MergeIn{Draft: draftOf("- R1 [must, needed, run] the admin can log in"), Floor: &List{}, Words: "Build the shop with an admin page. Add a cart that keeps items."})
	seen := map[string]bool{}
	for _, it := range l.Items {
		if seen[strings.ToLower(it.ID)] {
			t.Fatalf("two items %s: %v", it.ID, ids(l))
		}
		seen[strings.ToLower(it.ID)] = true
	}
}

// Q4: backticks in a code, pictures or user item name a file or a page,
// not a command; a catalog item keeps its own proof kind.
func TestBacktickPathAndCatalogProof(t *testing.T) {
	it, _, _ := ParseLine("- SEC.hash [must, needed, code] Passwords are hashed with bcrypt in `src/auth.ts`", "model")
	if it.Cmd != "" || !strings.Contains(it.Text, "src/auth.ts") {
		t.Fatalf("code item: %+v", it)
	}
	if it, _, _ := ParseLine("- UI.look [must, needed, shot, both] The `/admin` page pictured wide and narrow", "model"); it.Cmd != "" {
		t.Fatalf("shot item: %+v", it)
	}
	if it, _, _ := ParseLine("- A1 [must, asked] Bookings are saved: `npm test -- bookings`", "model"); it.Cmd == "" || it.Proof != ProofCmd {
		t.Fatalf("a command item: %+v", it)
	}
	f := &List{Items: []Item{{ID: "UI.look", Must: true, Proof: ProofShot, Flags: []string{FlagBoth}, From: "catalog", Rank: 3}}}
	l := Merge(MergeIn{Draft: draftOf("- UI.look [must, needed, cmd] Every page looks right: `npm run build`"), Floor: f, Words: "build me a full website with an admin"})
	if u := l.Find("UI.look"); u.Proof != ProofShot || u.Cmd != "" {
		t.Fatalf("catalog pictures item: %+v", u)
	}
}

// Q12: the catalog's own words are no guess; a hedge the model wrote is.
func TestHedgeOnlyModelLines(t *testing.T) {
	w := "Build me a complete automation system with scripts that convert the csv exports"
	f := Floor(FloorIn{Shapes: []Shape{{Name: "build", Strong: true}}, Text: w, Words: w, WebOn: true})
	if f.Find("SCR.io") == nil {
		t.Fatal("no SCR.io to check")
	}
	l := Merge(MergeIn{Floor: f, Words: w})
	if it := l.Find("SCR.io"); it != nil && it.Has(FlagSrc) {
		t.Fatalf("SCR.io marked a guess: %+v", it)
	}
	m := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] I think port 8096 is the default"), Floor: &List{}})
	if !m.Find("A1").Has(FlagSrc) {
		t.Fatal("the model's hedge is no longer a guess")
	}
}

// Q10: a new machine has nothing to back up first: O.before only for what
// exists already.
func TestOBeforeOnlyExisting(t *testing.T) {
	if l := floorFor("build me a full lxc updated and with jellyfin on it"); l.Find("O.before") != nil {
		t.Fatal("O.before on a new machine")
	}
	if l := floorFor("set up my existing proxmox lxc again with jellyfin, fully updated"); l.Find("O.before") == nil {
		t.Fatalf("no O.before for an upgrade: %v", ids(l))
	}
}

// S6 and the block's wording: an audit that covered part is "partial", and
// "agreed" is said only for "passed" (with items for the user too); items
// skipped with the user's OK leave the count.
func TestBlockAuditAndSkipped(t *testing.T) {
	l := &List{Active: true, Items: []Item{
		{ID: "A1", Must: true, Proof: ProofCmd, Status: Proven},
		{ID: "A2", Must: true, Proof: ProofCmd, Status: Skipped, Why: "you agreed"},
		{ID: "U1", Must: true, Proof: ProofUser, Status: ForYou},
	}}
	l.Audit = "passed"
	b := l.Render(Block)
	if !strings.Contains(b, "the 1 must items Kyro can check are proven after the last change; a fresh audit agreed; 1 for you") {
		t.Fatalf("%s", b)
	}
	l.Audit = "partial: 1 of 2 items checked"
	if b := l.Render(Block); strings.Contains(b, "agreed") || !strings.Contains(b, "Audit: partial") {
		t.Fatalf("%s", b)
	}
	if line := l.Line(); !strings.HasPrefix(line, "1/1 must") {
		t.Fatalf("line %q", line)
	}
}
