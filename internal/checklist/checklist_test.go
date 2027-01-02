package checklist

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCatalogParses(t *testing.T) {
	for _, err := range CatalogErrors() {
		t.Error(err)
	}
	facts := map[string]bool{}
	for _, f := range catalog.Facts {
		facts[f.Name] = true
	}
	for f := range map[string]bool{"db": true, "login": true, "admin": true, "api": true, "ui": true} {
		facts[f] = true // set by the groups they name
	}
	pulled := map[string]bool{}
	for _, g := range catalog.ShapeGroup {
		pulled[g] = true
	}
	for _, k := range catalog.Kinds {
		for _, g := range k.Groups {
			pulled[g] = true
		}
	}
	for _, f := range catalog.Facts {
		for _, g := range f.Groups {
			pulled[g] = true
		}
	}
	for _, e := range catalog.Entries {
		if !pulled[e.Group] {
			t.Errorf("%s: group %s is pulled in by no shape, kind or fact", e.ID, e.Group)
		}
		for _, w := range e.When {
			for _, alt := range strings.Split(w, "|") {
				if name := strings.TrimPrefix(strings.TrimSpace(alt), "!"); !facts[name] {
					t.Errorf("%s: when names %q, which is no fact", e.ID, name)
				}
			}
		}
	}
	if len(catalog.Entries) < 150 || len(catalog.Kinds) < 20 {
		t.Fatalf("catalog too small: %d entries, %d kinds", len(catalog.Entries), len(catalog.Kinds))
	}
}

func TestClassifyBasicBenchNeverFires(t *testing.T) {
	files, _ := filepath.Glob("../../bench/tasks/*/task.md")
	if len(files) < 40 {
		t.Fatalf("found %d bench tasks", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if s := Classify(string(b)); len(s) > 0 {
			t.Errorf("%s fires %v", filepath.Base(filepath.Dir(f)), s)
		}
	}
}

// The owner's prompts, and the prompts of the reviewed spec's misses.
func TestClassifyOwnerPrompts(t *testing.T) {
	cases := []struct {
		words, shape string
		strong       bool
	}{
		{"Build me a full website with a dashboard admin etc", "build", true},
		{"build me a full website with an admin dashboard, log-in and bookings", "build", true},
		{"Set me up a Postgres server, fully updated", "ops", true},
		{"my nightly backup stopped working and I don't know why", "fix", true},
		{"build me a full lxc updated and with something on it", "ops", true},
		{"I might ask to build me a full lxc updated and with jellyfin on it", "ops", true},
		{"fix me a winodws issue i do not know", "fix", true},
		{"My Windows laptop keeps crashing with a blue screen since the update, fix it", "fix", true},
		{"Windows Update fails with 0x80070005", "fix", true},
		{"the backup task fails with 0x80070005 every night", "fix", true},
		{"My PC is slow, can you speed it up?", "fix", true},
		{"set up a backup of the database every night", "ops", true},
		{"fix my Windows issue", "fix", false},
		{"install redis", "ops", false},
	}
	for _, c := range cases {
		got := Classify(c.words)
		i := slices.IndexFunc(got, func(s Shape) bool { return s.Name == c.shape })
		if i < 0 || got[i].Strong != c.strong {
			t.Errorf("%q: got %v, want %s strong=%v", c.words, got, c.shape, c.strong)
		}
	}
}

// Ordinary developer prompts: none is strong, so none drafts a list at the
// plan or gates a project change. Those with a weak shape gate only a
// change of the system.
func TestClassifyDeveloperPromptsNotStrong(t *testing.T) {
	prompts := []string{
		"Fix the typo in README.md",
		"the login button is not working on my site, fix it",
		"Add a /health endpoint to the server",
		"make a snake game",
		"create a migration for the users table",
		"make the docker image smaller",
		"Create a docker compose file for the app",
		"Fix the failing test in the docker build",
		"the tests keep failing on my laptop, fix it",
		"write the full docs for the api",
		"Fix the error when the server starts",
		"fix the issue with the login service",
		"Fix the database migration error",
		"make the admin page full width",
		"add a dark mode toggle to the settings page",
		"rename getUser to fetchUser everywhere",
		"why does this function return nil?",
		"explain how the auth middleware works",
		"add pagination to the orders list",
		"write tests for the parser",
		"update the dependencies",
		"install the dependencies and run the tests",
		"refactor the exporters into one package",
		"the build fails with a stack trace in the compiler, fix it",
		"configure eslint for the project",
		"add a retry to the http client",
		"create a new component for the user card",
		"make the api return 404 for missing items",
		"fix the css on the pricing page",
		"speed up the test suite",
		"write a script that converts the csv to json",
		"configure the docker build to cache layers",
	}
	for _, p := range prompts {
		if s := Classify(p); Strong(s) {
			t.Errorf("%q is strong: %v", p, s)
		}
	}
	for _, p := range prompts[:10] {
		if s := Classify(p); len(s) > 0 {
			t.Errorf("%q fires at all: %v", p, s)
		}
	}
}

func TestClassifyPlanNeedsNoVerb(t *testing.T) {
	if !Strong(ClassifyPlan("## Goal\nA website with an admin dashboard for the bike shop")) {
		t.Fatal("a plan's goal of a website with an admin needs no build verb")
	}
	if Strong(ClassifyPlan("## Goal\nThe README's typo is fixed")) {
		t.Fatal("a small plan")
	}
}

func TestOffWords(t *testing.T) {
	for _, w := range []string{"build a full website, no checklist", "without a checklist please", "skip the checklist"} {
		if !Off(w) {
			t.Errorf("%q", w)
		}
	}
	if Off("make a checklist app") {
		t.Fatal("a checklist app is not the word off")
	}
}

func ids(l *List) []string {
	var out []string
	for _, it := range l.Items {
		out = append(out, it.ID)
	}
	return out
}

func mustN(l *List) int {
	n := 0
	for _, it := range l.Items {
		if it.Must {
			n++
		}
	}
	return n
}

func floorFor(words string) *List {
	return Floor(FloorIn{Shapes: Classify(words), Text: words, Words: words, WebOn: true})
}

// A fact pulls a group only for a shape found: no web items for a server
// setup, an LXC or a Windows fix.
func TestFloorFactsStayInTheirShape(t *testing.T) {
	cases := []struct {
		words   string
		none    []string // groups that must not be there
		has     []string
		maxMust int
	}{
		{"Set me up a Postgres server, fully updated", []string{"DATA.", "AUTH.", "SEC.", "U."}, []string{"SVC.pkg", "O.access"}, 20},
		{"build me a full LXC updated with Jellyfin on it and a strong password for the admin account", []string{"AUTH.", "SEC.", "ADM.", "DATA."}, []string{"LXC.template", "LXC.update"}, 25},
		{"I can't log in to Windows since the update and I don't know why, the password is refused", []string{"AUTH.", "SEC.", "U."}, []string{"T.backup", "WIN.evidence"}, 16},
		{"build me a full website with an admin dashboard", nil, []string{"AUTH.authz", "ADM.roles", "UI.look"}, 40},
	}
	for _, c := range cases {
		l := floorFor(c.words)
		for _, id := range ids(l) {
			for _, g := range c.none {
				if strings.HasPrefix(id, g) {
					t.Errorf("%q: %s should not be there", c.words, id)
				}
			}
		}
		for _, want := range c.has {
			if l.Find(want) == nil {
				t.Errorf("%q: %s missing from %v", c.words, want, ids(l))
			}
		}
		if n := mustN(l); n > c.maxMust {
			t.Errorf("%q: %d must items", c.words, n)
		}
	}
	// "in order to" is no order.
	if f := Detect("build a full web app in order to track time", []Shape{{Name: "build", Strong: true}}); f.Facts["db"] && !slices.Contains(f.Groups, "DATA") {
		t.Fatal("db fact without its group")
	}
	if f := Detect("a full site in order to sell", []Shape{{Name: "build", Strong: true}}); f.Facts["db"] {
		t.Fatal("'in order to' set db")
	}
}

func TestExposedAssumption(t *testing.T) {
	lan := floorFor("set me up a full lxc with jellyfin on it")
	out := floorFor("set me up a full lxc with jellyfin on it, reachable from the internet")
	hasNote := func(l *List, s string) bool {
		return slices.ContainsFunc(l.Notes, func(n string) bool { return strings.Contains(n, s) })
	}
	if !hasNote(lan, "LAN only") {
		t.Fatalf("LAN assumption missing: %v", lan.Notes)
	}
	if hasNote(out, "LAN only") {
		t.Fatalf("LAN assumed though the words say the internet: %v", out.Notes)
	}
	if out.Find("PRX.cert") == nil {
		t.Fatalf("exposed pulls the proxy items: %v", ids(out))
	}
}

func TestFindTriggers(t *testing.T) {
	ops := []Shape{{Name: "ops", Strong: true}}
	if f := FindItems("build me a full lxc, updated, with jellyfin", ops); len(f) != 0 {
		t.Fatalf("'updated' means apply the updates: %v", f)
	}
	f := FindItems("install the latest jellyfin", ops)
	if len(f) != 1 || !strings.Contains(f[0].Text, "jellyfin") || f[0].Proof != ProofCode || !f[0].Has(FlagSrc) {
		t.Fatalf("R1: %+v", f)
	}
	fix := []Shape{{Name: "fix", Strong: true}}
	f = FindItems("backup fails with 0x8007010B, and later -2147024629; node says EACCES", fix)
	if len(f) != 3 || f[0].ID != "FIND.1" || !strings.Contains(f[1].Text, "-2147024629") {
		t.Fatalf("R2: %+v", f)
	}
	many := "errors 0x80070001 0x80070002 0x80070003 0x80070004 0x80070005 0x80070006 0x80070007 0x80070008"
	if f := FindItems(many, fix); len(f) != maxFind || !strings.Contains(f[maxFind-1].Text, "0x80070008") {
		t.Fatalf("cap: %d %+v", len(f), f[len(f)-1])
	}
	if f := FindItems("the ERROR log says so", fix); len(f) != 0 {
		t.Fatalf("a word in capitals is no error code: %+v", f)
	}
}

func TestParseTolerant(t *testing.T) {
	plan := "# Plan\n## Goal\nx\n## Checklist\n" +
		"- A1 [must, asked, cmd] A 4th bike is refused: `node tests/booking.test.mjs`\n" +
		"- [ ] A2 [asked nice] The page has a footer\n" +
		"- **A3** [CMD, Must, asked] Prices come from the server `go test ./shop` https://example.org/doc\n" +
		"1. A4 [needed, shot, both] Every page pictured\n" +
		"- A1 [must] a duplicate\n" +
		"- AUTH.mfa [left out] not asked for; one owner account\n" +
		"- AUTH.mail [left-out] no email\n" +
		"- this line is no item\n" +
		"## Risks\n- not read\n"
	p := Parse(plan)
	if !p.Heading || len(p.Items) != 5 || len(p.LeftOut) != 2 || len(p.Unreadable) != 1 {
		t.Fatalf("parsed: %+v", p)
	}
	a1, a2, a3, a4, dup := p.Items[0], p.Items[1], p.Items[2], p.Items[3], p.Items[4]
	if a1.Cmd != "node tests/booking.test.mjs" || a1.Proof != ProofCmd || !a1.Asked || !a1.Must || a1.Text != "A 4th bike is refused" {
		t.Fatalf("a1: %+v", a1)
	}
	if a2.Must || a2.Proof != ProofRun {
		t.Fatalf("a2: %+v", a2)
	}
	if a3.ID != "A3" || a3.Cmd != "go test ./shop" || len(a3.Sources) != 1 || a3.Text != "Prices come from the server" {
		t.Fatalf("a3: %+v", a3)
	}
	if a4.Proof != ProofShot || !a4.Has(FlagBoth) || a4.Asked {
		t.Fatalf("a4: %+v", a4)
	}
	if dup.ID != "A1-2" {
		t.Fatalf("dup: %+v", dup)
	}
	if p.Bad() != "" {
		t.Fatalf("bad: %s", p.Bad())
	}
	if Parse("## Goal\nx").Bad() == "" || Parse("## Checklist\n- junk\n- more junk\n").Bad() == "" {
		t.Fatal("no section or all junk is bad")
	}
	if s := StripSection(plan); strings.Contains(s, "A1") || !strings.Contains(s, "## Risks") {
		t.Fatalf("strip: %q", s)
	}
}

func webFloor() *List {
	return floorFor("build me a full website with an admin dashboard, log-in and bookings")
}

func draftOf(lines ...string) *Parsed {
	return Parse("## Checklist\n" + strings.Join(lines, "\n") + "\n")
}

func TestDroppedItemsBack(t *testing.T) {
	floor := webFloor()
	l := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] Bookings work"), Floor: floor, Words: "x"})
	for _, f := range floor.Items {
		if l.Find(f.ID) == nil {
			t.Errorf("%s not put back", f.ID)
		}
	}
	if !slices.ContainsFunc(l.Notes, func(n string) bool { return strings.HasPrefix(n, "Kyro added: ") }) {
		t.Fatal("no note of what Kyro added")
	}
	// Only the user's own marks take a catalog item out, and only it is
	// "you asked".
	ApplyMarks(l, Marks{Remove: []string{"AUTH.hash"}})
	if l.Find("AUTH.hash") != nil || l.Find("AUTH.session") == nil || !slices.ContainsFunc(l.LeftOut, func(x Left) bool { return x.ID == "AUTH.hash" && x.Why == "you asked" }) {
		t.Fatalf("after the mark: %v %v", ids(l), l.LeftOut)
	}
	for _, lo := range l.LeftOut {
		if lo.Why == "you asked" && lo.ID != "AUTH.hash" {
			t.Fatalf("%s said to be the user's choice", lo.ID)
		}
	}
}

func TestLeftOutCap(t *testing.T) {
	floor := webFloor()
	var lines []string
	for _, f := range floor.Items {
		if f.Must {
			lines = append(lines, "- "+f.ID+" [left out] not needed")
		}
	}
	l := Merge(MergeIn{Draft: draftOf(append(lines, "- A1 [must, asked, run] x y z")...), Floor: floor})
	if len(l.LeftOut) != 0 || l.Find("AUTH.hash") == nil {
		t.Fatalf("left-outs over a third stand: %v", l.LeftOut)
	}
	one := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] x y z", "- AUTH.reset [left out] one admin resets"), Floor: floor})
	if one.Find("AUTH.reset") != nil || len(one.LeftOut) != 1 {
		t.Fatalf("one left-out stands: %v", one.LeftOut)
	}
}

func TestTierAndProofRestored(t *testing.T) {
	l := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] x y z", "- AUTH.authz [nice, code] rights checked", "- SHOP.x [user] y"), Floor: webFloor()})
	it := l.Find("AUTH.authz")
	if !it.Must || it.Proof != ProofCmd && it.Proof != ProofRun {
		t.Fatalf("restored: %+v", it)
	}
	// cmd with no command is run: never code or user.
	if it.Proof != ProofRun {
		t.Fatalf("a cmd item with no command is run: %+v", it)
	}
	// The user's own tier stands (their mark), the model's does not.
	l = Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] x y z", "- AUTH.authz [nice, user] rights"), Floor: webFloor()})
	ApplyMarks(l, Marks{Nice: []string{"AUTH.authz"}})
	if it := l.Find("AUTH.authz"); it.Must || it.Proof != ProofRun {
		t.Fatalf("the user's tier, the catalog's proof: %+v", it)
	}
}

func TestNoOpCommandDropped(t *testing.T) {
	l := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, cmd] works: `true`", "- A2 [must, asked, cmd] looks: `cat app.js`", "- A3 [must, asked, cmd] runs: `go test ./...`"), Floor: &List{}})
	if l.Find("A1").Cmd != "" || l.Find("A1").Proof != ProofRun || l.Find("A2").Cmd != "" || l.Find("A3").Cmd == "" {
		t.Fatalf("%+v", l.Items)
	}
}

func TestUnreadSourceDroppedAndHedge(t *testing.T) {
	read := "https://pve.proxmox.com/wiki/Linux_Container"
	l := Merge(MergeIn{Draft: draftOf(
		"- A1 [must, asked, cmd] template `pveam list local` "+read+" https://never.example.org/x http://192.168.1.2/admin",
		"- A2 [must, asked, run] I think port 8096 is the default"), Floor: &List{},
		Fetched: func(u string) bool { return u == read || strings.Contains(u, "192.168") }})
	a1 := l.Find("A1")
	if len(a1.Sources) != 1 || a1.Sources[0] != read {
		t.Fatalf("sources: %v", a1.Sources)
	}
	if !l.Find("A2").Has(FlagSrc) {
		t.Fatal("a hedge sets src")
	}
	if !slices.ContainsFunc(l.Notes, func(n string) bool { return strings.Contains(n, "never.example.org") }) {
		t.Fatal("no note of the unread page")
	}
}

func TestCapKeepsAskedRank1Find(t *testing.T) {
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, "- A"+itoa(i+1)+" [must, asked, run] asked thing "+itoa(i))
	}
	floor := floorFor("build me a full online shop with an admin dashboard and log-in, fully production ready, latest php")
	l := Merge(MergeIn{Draft: draftOf(lines...), Floor: floor})
	if n := mustN(l); n > MaxMust {
		// Over the cap only when what is left may not move.
		for _, it := range l.Items {
			if it.Must && !it.Asked && it.Rank >= 3 && it.From != "find" {
				t.Fatalf("%d must, and %s could have moved", n, it.ID)
			}
		}
	}
	if !slices.ContainsFunc(l.Notes, func(n string) bool { return strings.HasPrefix(n, "Moved to nice") }) {
		t.Fatal("no note of what moved")
	}
	for _, it := range l.Items {
		if !it.Must && (it.Asked || it.Rank == 1 || it.From == "find") {
			t.Errorf("moved: %+v", it)
		}
	}
}

func TestFloodGuardAndRequestFallback(t *testing.T) {
	var lines []string
	for i := 0; i < 80; i++ {
		lines = append(lines, "- X"+itoa(i+1)+" [nice] thing")
	}
	l := Merge(MergeIn{Draft: draftOf(lines...), Floor: &List{}, Words: "Build the shop. Add a cart that keeps items! ok"})
	if len(l.Items) != MaxItems {
		t.Fatalf("%d items", len(l.Items))
	}
	if l.Items[0].ID != "R1" || !l.Items[0].Asked || l.Items[1].ID != "R2" || l.Find("R3") != nil {
		t.Fatalf("request items: %v", ids(l)[:3])
	}
	long := strings.Repeat("Do this one more thing now. ", 14)
	if r := RequestItems(long); len(r) != MaxRequest+1 || r[MaxRequest].Text != "Everything else in the request" {
		t.Fatalf("%d", len(r))
	}
}

func TestBrokenDraftFloorAndSeenKeepsPrev(t *testing.T) {
	floor := webFloor()
	l := Merge(MergeIn{Draft: draftOf("- junk", "- more junk"), Floor: floor, Words: "Build the whole site with an admin"})
	if l.Find("AUTH.hash") == nil || l.Find("R1") == nil {
		t.Fatalf("floor plus request: %v", ids(l))
	}
	prev := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] x y z"), Floor: floor})
	again := Merge(MergeIn{Draft: draftOf("- junk"), Floor: floor, Prev: prev})
	if again.Find("A1") == nil || again.Find("R1") != nil {
		t.Fatalf("after seen an unreadable section keeps the list seen: %v", ids(again))
	}
}

func TestWebOffNoLoop(t *testing.T) {
	l := Floor(FloorIn{Shapes: []Shape{{Name: "fix", Strong: true}}, Words: "backup fails with 0x80070005", WebOn: false})
	f := l.Find("FIND.1")
	if f == nil || f.Proof != ProofUser || f.Has(FlagSrc) || f.Why != NotResearched {
		t.Fatalf("%+v", f)
	}
}

func TestSumIgnoresStatus(t *testing.T) {
	l := webFloor()
	s := l.ComputeSum()
	l.Items[0].Status, l.Items[0].Evidence = Proven, "x"
	if l.ComputeSum() != s {
		t.Fatal("status changed the sum")
	}
	l.Items[0].Text += "!"
	if l.ComputeSum() == s {
		t.Fatal("definition did not change the sum")
	}
}

func TestRenderCounts(t *testing.T) {
	l := &List{Items: []Item{
		{ID: "A1", Text: "a", Must: true, Asked: true, Proof: ProofCmd, Cmd: "go test ./...", Status: Proven},
		{ID: "A2", Text: "b", Must: true, Proof: ProofRun, Status: Open},
		{ID: "A3", Text: "c", Must: true, Proof: ProofUser, Status: ForYou},
		{ID: "A4", Text: "d", Must: true, Proof: ProofRun, Status: Blocked, Why: "needs your router"},
		{ID: "N1", Text: "e", Proof: ProofRun},
	}, LeftOut: []Left{{ID: "AUTH.mfa", Why: "not asked for"}}, Notes: []string{"Assumed: LAN only"}}
	c := l.Counts()
	if c.Must != 4 || c.Proven != 1 || c.Open != 1 || c.ForYou != 1 || c.Blocked != 1 || c.Nice != 1 || c.LeftOut != 1 {
		t.Fatalf("%+v", c)
	}
	box := l.Render(Box)
	if !strings.Contains(box, "4 must · 1 nice · 1 left out") || !strings.Contains(box, "`go test ./...`") || !strings.Contains(box, "Nice: N1") {
		t.Fatalf("box:\n%s", box)
	}
	blk := l.Render(Block)
	if !strings.Contains(blk, "1 of 3 must items") || !strings.Contains(blk, "Not proven: A2") || !strings.Contains(blk, "Blocked: A4 (needs your router)") || !strings.Contains(blk, "For you to check: A3") {
		t.Fatalf("block:\n%s", blk)
	}
	l.Items[1].Status, l.Items[3].Status = Proven, Proven
	if blk := l.Render(Block); strings.Contains(blk, "all ") || !strings.Contains(blk, "for you to check") {
		t.Fatalf("user items are never 'all proven': %s", blk)
	}
	if line := l.Line(); !strings.Contains(line, "3/3 must") {
		t.Fatalf("line: %s", line)
	}
}

func TestCriticApply(t *testing.T) {
	l := Merge(MergeIn{Draft: draftOf("- A1 [must, asked, run] Bookings work"), Floor: webFloor()})
	n := len(l.Items)
	r := ApplyCritic(l, "Some thoughts first.\nADD X1 [must, needed, run] A booking confirmation is shown\n- ADD A1 [must] duplicate\nGUESS A1: names no source\nVAGUE AUTH.reset: how\nREMOVE AUTH.hash\nDROP everything")
	if !r.Readable || len(r.Added) != 1 || r.AddedMust != 1 || len(l.Items) != n+1 {
		t.Fatalf("%+v", r)
	}
	if !l.Find("A1").Has(FlagSrc) || l.Find("AUTH.hash") == nil {
		t.Fatal("guess not applied, or something removed")
	}
	if r := ApplyCritic(l, "I think the list is great overall."); r.Readable {
		t.Fatal("junk is not readable")
	}
	if r := ApplyCritic(l, "Nothing missing."); !r.Readable || len(r.Added) != 0 {
		t.Fatal("nothing missing")
	}
	var many []string
	for i := 0; i < 12; i++ {
		many = append(many, "ADD Y"+itoa(i+1)+" [nice] more")
	}
	if r := ApplyCritic(l, strings.Join(many, "\n")); len(r.Added) != MaxCriticAdds {
		t.Fatalf("%d added", len(r.Added))
	}
}

func TestAuditParse(t *testing.T) {
	l := &List{Items: []Item{{ID: "A1", Must: true, Proof: ProofCmd}, {ID: "A2", Must: true, Proof: ProofRun}, {ID: "U1", Must: true, Proof: ProofUser}}}
	got, ok := ParseAudit("I looked.\n```json\n{\"items\":[{\"id\":\"a1\",\"met\":false,\"evidence\":\"the test asserts nothing\"},{\"id\":\"A2\",\"met\":true,\"evidence\":\"ok\"},{\"id\":\"ZZ\",\"met\":false}]}\n```", l)
	if !ok || len(got) != 2 || got["A1"].Met || !got["A2"].Met {
		t.Fatalf("%v %v", ok, got)
	}
	if c, a := AuditCovers(got, l); c != 2 || a != 2 {
		t.Fatalf("covers %d of %d", c, a)
	}
	half, ok := ParseAudit(`{"items":[{"id":"A2","met":true,"evidence":"ok"}]}`, l)
	if c, a := AuditCovers(half, l); !ok || c != 1 || a != 2 {
		t.Fatalf("a half reply: %v covers %d of %d", ok, c, a)
	}
	if _, ok := ParseAudit("all good!", l); ok {
		t.Fatal("junk")
	}
	if task := AuditTask("build it", l, "npm start"); strings.Contains(task, "U1") || !strings.Contains(task, "A2") || strings.Contains(task, "status") && strings.Contains(task, "proven:") {
		t.Fatalf("task: %s", task)
	}
}
