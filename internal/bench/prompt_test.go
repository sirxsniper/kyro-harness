package bench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ---- the tests /bench offers -----------------------------------------------------------

func TestPresetsAreTheOnesOffered(t *testing.T) {
	want := []struct{ name, category, prompt string }{
		{"Landing page", "Web design", "Make a landing page that presents me as an AI solutions specialist, with my name as a placeholder I can change. It needs a striking first screen with who I am and what I do, my services, selected projects with the results they brought, the tools and skills I work with, a short story about me, testimonials and a way to contact me. State-of-the-art design, smooth and tasteful animation, light and dark looks, fast to load, accessible, and perfect on phone and desktop."},
		{"Chef demo", "Web design", "Make a demo website for a private chef who cooks in people's homes and runs small supper clubs. It should feel like a premium restaurant brand: a striking first screen, the chef's story, seasonal sample menus with prices per person, a gallery of dishes, upcoming supper-club dates with seats left, reviews, and a booking request form with date, guests, dietary needs and budget that checks everything before sending. Animation is smooth and appetising without slowing the page, everything works and looks great on phone and desktop, it is accessible, and all content and pictures are made up but believable."},
		{"Seating planner", "Apps", "Make a wedding seating planner I can use in the browser. I add guests with their name, their group (family, friends, work) and who they must sit with or be kept away from. I set up round and long tables with how many seats each has. Then I drag guests onto seats, or press one button to seat everyone automatically: couples together, groups at the same table where possible, and every keep-apart rule respected. Show which rules are broken and why, let me lock a guest to a seat, undo and redo, and search for a guest. Let me print or save a clean seating chart and a guest list by table. It keeps my work when I close the page, stays smooth with 200 guests, and looks good on a laptop and a tablet."},
		{"Sudoku", "Apps", "Make a Sudoku game for the browser that creates new puzzles at easy, medium, hard and expert levels, each with exactly one solution. Let me fill in numbers and pencil marks, highlight mistakes only if I want, ask for a hint that explains the next logical step, undo, and time myself. It solves any puzzle I type in, or tells me why it has no solution or more than one."},
		{"Sand physics", "Games", "Make a falling-sand simulation I can play with in the browser. I paint with the mouse or a finger and choose the material: sand that piles up and slides, water that flows and finds its level, stone that stays put, wood that burns, fire that rises, spreads to wood and burns out, smoke that drifts up and fades, oil that floats on water and burns, and acid that eats through other materials. They react to each other believably: sand sinks in water, water puts out fire, fire turns water into steam. Give me brush sizes, an eraser, pause and step, a speed control, clear, and a count of particles and frames per second. It stays smooth with the screen full and works on phone and desktop."},
		{"Dungeon crawler", "Games", "Make an original turn-based dungeon crawler I can play in the browser. Every floor is generated fresh with rooms, corridors, doors, traps and stairs down, and the map reveals itself as I explore, with the keyboard or taps on a phone. Monsters get tougher deeper down and behave differently: some chase, some keep their distance, some flee when hurt. I find weapons, armour, potions and scrolls of random strength, manage an inventory with limited space, gain levels and choose what to improve. Show health, level, floor and a message log. Save the run so I can continue later, keep a high-score table, and put a boss on floor 10 with a clear win screen and death screen. Give it an atmosphere of its own with simple original art and sound."},
		{"Homelab dashboard", "Homelab", "Make a dashboard for my home lab that I run on one of my servers. I list my machines and services in one settings file (name, address, port, what it is), and it shows each one live: up or down, response time, how long it has been up, with a history chart for the last 24 hours. It alerts me in the page and by a notification when something goes down or comes back, groups machines by location, and looks clean on a wall screen as well as a phone."},
		{"Failing tests", "Bug fix", "This project's tests fail. Find out why and fix it."},
		{"Server hardening", "Servers", "Write a script that hardens a fresh Debian 12 server: SSH keys only, a firewall, automatic security updates and fail2ban. It must never lock me out, and it tells me clearly what it changed and how to undo each change."},
		{"Backups compared", "Research", "Compare Proxmox Backup Server and restic for backing up LXCs to a NAS, and tell me which to use and why, with sources."},
	}
	got := Presets()
	if len(got) != len(want) {
		t.Fatalf("%d presets, want %d", len(got), len(want))
	}
	ids := map[string]bool{}
	for i, w := range want {
		p := got[i]
		if p.Name != w.name || p.Category != w.category || p.Prompt != w.prompt {
			t.Errorf("preset %d: %q · %q · %q", i, p.Name, p.Category, p.Prompt)
		}
		if p.FromProject != (w.name == "Failing tests") {
			t.Errorf("%s: from the project %v", p.Name, p.FromProject)
		}
		if strings.ContainsAny(p.Name+p.Category+p.Prompt, "\u2013\u2014") {
			t.Errorf("%s holds a long dash", p.Name)
		}
		if p.ID == "" || ids[p.ID] || p.Slug == "" || p.Source != "built-in" {
			t.Errorf("%s: id %q, slug %q, source %q", p.Name, p.ID, p.Slug, p.Source)
		}
		ids[p.ID] = true
	}
	if got[0].ID != "landing-page" || got[0].Slug != "landing-page" || failingTests().ID != "failing-tests" {
		t.Errorf("the number orders the files and is no part of the name: %+v", got[0])
	}
}

// failingTests is the ready-made test that runs on a copy of the project.
func failingTests() Test {
	for _, p := range Presets() {
		if p.ID == "failing-tests" {
			return p
		}
	}
	panic("no failing-tests preset")
}

func TestParseTestFrontMatter(t *testing.T) {
	tt, err := ParseTest("api-health", []byte("---\nname: \"API health\"\ncategory: Network\nstart: project\n---\n\nCheck every endpoint.\nThen report.\n"))
	if err != nil || tt.Name != "API health" || tt.Category != "Network" || !tt.FromProject || tt.Prompt != "Check every endpoint.\nThen report." {
		t.Fatalf("%+v %v", tt, err)
	}
	tt, err = ParseTest("my-own_test", []byte("\ufeffJust the prompt.\r\n"))
	if err != nil || tt.Name != "My own test" || tt.Category != "" || tt.FromProject || tt.Prompt != "Just the prompt." {
		t.Fatalf("no front matter: %+v %v", tt, err)
	}
	if _, err := ParseTest("x", []byte("---\nname: Empty\n---\n  \n")); err == nil || !strings.Contains(err.Error(), "no prompt") {
		t.Fatalf("an empty prompt: %v", err)
	}
	if _, err := ParseTest("x", []byte("---\nstart: somewhere\n---\nDo it.")); err == nil || !strings.Contains(err.Error(), "empty or project") {
		t.Fatalf("an unknown start: %v", err)
	}
}

func TestUserTestsFromTheProjectAndHome(t *testing.T) {
	proj, home := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(proj, "b-deploy.md"), []byte("---\nname: Deploy check\ncategory: Ops\n---\nCheck the deploy."), 0o644)
	os.WriteFile(filepath.Join(proj, "a-lint.md"), []byte("Lint it."), 0o644)
	os.WriteFile(filepath.Join(proj, "notes.txt"), []byte("not a test"), 0o644)
	os.WriteFile(filepath.Join(proj, "empty.md"), []byte("---\nname: x\n---\n"), 0o644)
	os.WriteFile(filepath.Join(home, "rome.md"), []byte("Plan Rome."), 0o644)
	os.MkdirAll(filepath.Join(home, "runs", "old"), 0o755)
	os.WriteFile(filepath.Join(home, "runs", "old", "README.md"), []byte("a run's file"), 0o644)
	os.WriteFile(filepath.Join(home, HistoryFile), []byte("{}\n"), 0o644)

	tests, problems := UserTests(proj, home)
	var names []string
	for _, tt := range tests {
		names = append(names, tt.Name)
	}
	if !reflect.DeepEqual(names, []string{"A lint", "Deploy check", "Rome"}) {
		t.Fatalf("tests: %v", names)
	}
	if tests[1].Category != "Ops" || tests[1].Source != filepath.Join(proj, "b-deploy.md") || tests[1].ID != "file:"+filepath.Join(proj, "b-deploy.md") || tests[1].Slug != "deploy-check" {
		t.Fatalf("a test of the user's: %+v", tests[1])
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "empty.md") {
		t.Fatalf("problems: %v", problems)
	}
	// The project's folder and Kyro's are one when the project is home.
	again, _ := UserTests(home, home)
	if len(again) != 1 {
		t.Fatalf("one folder read twice: %+v", again)
	}
	if none, p := UserTests(filepath.Join(proj, "missing"), ""); len(none) != 0 || len(p) != 0 {
		t.Fatalf("no folder: %v %v", none, p)
	}
}

func TestTypedTestIsKnownByItsWords(t *testing.T) {
	a := Typed("  Write a haiku about  Proxmox. ")
	b := Typed("Write a haiku about Proxmox.")
	c := Typed("Write a haiku about Unraid.")
	if a.ID != b.ID || a.ID == c.ID || !strings.HasPrefix(a.ID, "typed:") {
		t.Fatalf("ids: %s %s %s", a.ID, b.ID, c.ID)
	}
	if b.Name != "Write a haiku about Proxmox." || b.Prompt != "Write a haiku about Proxmox." || a.Slug != "write-a-haiku-about-proxmox" {
		t.Fatalf("typed: %+v", a)
	}
	long := Typed(strings.Repeat("plan the £600 trip ", 10))
	if r := []rune(long.Name); len(r) > 48 || !strings.HasSuffix(long.Name, "…") {
		t.Fatalf("a long prompt's name: %q", long.Name)
	}
	if Slug("!!!") != "test" || len(Slug(strings.Repeat("abcdefghij", 5))) != 28 {
		t.Fatalf("slugs: %q %q", Slug("!!!"), Slug(strings.Repeat("abcdefghij", 5)))
	}
}

// ---- a run --------------------------------------------------------------------------

// treeSum is every file under dir with what it holds, links as where they
// lead, for telling a folder was not touched.
func treeSum(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			out[rel] = "link " + l
		case fi.IsDir():
			out[rel] = "dir " + fi.Mode().String()
		default:
			b, _ := os.ReadFile(p)
			s := sha256.Sum256(b)
			out[rel] = hex.EncodeToString(s[:]) + " " + fi.Mode().String() + " " + fi.ModTime().String()
		}
		return nil
	})
	return out
}

func promptOpts(t *testing.T, url string) PromptOptions {
	t.Helper()
	kh := t.TempDir()
	return PromptOptions{Model: testModel(url), Project: t.TempDir(), Home: filepath.Join(kh, "bench"), TmpDir: filepath.Join(kh, "tmp", "bench"), KyroHome: kh}
}

var runName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d{6}-[a-z0-9-]+$`)

func TestRunPromptInAFreshFolder(t *testing.T) {
	srv := scriptServer(t, map[string][]step{
		"Write the notes": {
			{calls: []provider.ToolCall{native("write_file", `{"file_path": "notes.txt", "content": "hello\n"}`)}},
			{calls: []provider.ToolCall{native("ask_user", `{"question": "Which colour?", "options": ["Blue", "Green"]}`)}},
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "rm notes.txt"}`)}},
			{calls: []provider.ToolCall{native("read_file", `{"file_path": "missing.txt"}`)}},
			{text: "Wrote notes.txt and chose blue. Deleting notes.txt needs your approval, so I left it as it is."},
		},
	})
	o := promptOpts(t, srv.URL)
	os.WriteFile(filepath.Join(o.Project, "main.go"), []byte("package main\n"), 0o644)
	project := treeSum(t, o.Project)
	test := Test{ID: "notes", Name: "Notes", Category: "Writing", Prompt: "Write the notes file.", Slug: "notes"}
	live := NewLive(test)
	r := RunPrompt(context.Background(), test, o, live)

	if r.Outcome != Finished || r.Reason != "" {
		t.Fatalf("outcome %q %q", r.Outcome, r.Reason)
	}
	if r.ToolCalls != 4 || r.Questions != 1 || r.Refused != 1 || r.ToolErrors != 1 || r.ModelCalls != 5 {
		t.Fatalf("counts: %d tools, %d questions, %d refused, %d errors, %d model calls", r.ToolCalls, r.Questions, r.Refused, r.ToolErrors, r.ModelCalls)
	}
	if r.PromptTokens != 1000+1100+1200+1300+1400 || r.CompletionTokens != 250 || r.CachedTokens != 4500 || r.Tokens() != 6250 {
		t.Fatalf("tokens: %d read, %d written, %d cached", r.PromptTokens, r.CompletionTokens, r.CachedTokens)
	}
	if !reflect.DeepEqual(r.Files, []string{"notes.txt"}) || r.FileCount != 1 || r.Removed != 0 || len(r.Checks) != 0 {
		t.Fatalf("files %v (%d), checks %+v", r.Files, r.FileCount, r.Checks)
	}
	if filepath.Dir(r.Dir) != filepath.Join(o.Home, "runs") || !runName.MatchString(filepath.Base(r.Dir)) || !strings.HasSuffix(r.Dir, "-notes") {
		t.Fatalf("the run's folder: %s", r.Dir)
	}
	if b, err := os.ReadFile(filepath.Join(r.Dir, "notes.txt")); err != nil || string(b) != "hello\n" {
		t.Fatalf("the file it made: %q %v", b, err)
	}
	if r.Log == "" || !strings.HasPrefix(r.Log, filepath.Join(o.Home, "logs")) {
		t.Fatalf("the log is kept beside the runs, out of the run's folder: %s", r.Log)
	}
	if entries, _ := os.ReadDir(r.Dir); len(entries) != 2 || entries[0].Name() != "notes.txt" || entries[1].Name() != "report.html" {
		t.Fatalf("the run's folder holds only what the run made, and its report: %v", entries)
	}
	if !reflect.DeepEqual(treeSum(t, o.Project), project) {
		t.Fatal("a fresh-folder test never touches the project")
	}
	if r.Model != "fake-model" || r.Previous != nil || r.AgentMS <= 0 {
		t.Fatalf("model %q, previous %v, time %d", r.Model, r.Previous, r.AgentMS)
	}

	s := live.Now()
	if s.Running() || s.Result != r || s.ToolCalls != 4 || s.Dir != r.Dir || s.Tokens != 6250 {
		t.Fatalf("live: running %v, calls %d, dir %s, tokens %d", s.Running(), s.ToolCalls, s.Dir, s.Tokens)
	}
	var tools []string
	for _, st := range s.Steps {
		if !st.Auto {
			tools = append(tools, st.Tool)
		}
	}
	if !reflect.DeepEqual(tools, []string{"write_file", "ask_user", "run_shell_command", "read_file"}) {
		t.Fatalf("live steps: %v", tools)
	}

	// The history keeps it, and the next run of the test is set against it.
	h := History(o.Home)
	if len(h) != 1 || h[0].ID != "notes" || h[0].Outcome != Finished || h[0].Tokens() != 6250 || h[0].Dir != r.Dir {
		t.Fatalf("history: %+v", h)
	}
	r2 := RunPrompt(context.Background(), test, o, nil)
	if r2.Previous == nil || r2.Previous.Dir != r.Dir || r2.Previous.AgentMS != r.AgentMS || r2.Previous.Tokens() != r.Tokens() {
		t.Fatalf("the second run's previous: %+v", r2.Previous)
	}
	if r2.Dir == r.Dir || len(History(o.Home)) != 2 {
		t.Fatalf("each run has its own folder and line: %s %s", r.Dir, r2.Dir)
	}
	if LastRun(o.Home, "notes", "").Dir != r2.Dir || LastRun(o.Home, "other", "") != nil {
		t.Fatal("the last run is the latest of the same test")
	}
}

func TestRunPromptOnACopyNeverTouchesTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	srv := scriptServer(t, map[string][]step{
		"tests fail": {
			{calls: []provider.ToolCall{native("read_file", `{"file_path": "calc.txt"}`)}},
			{calls: []provider.ToolCall{native("write_file", `{"file_path": "calc.txt", "content": "1+1=2\n"}`)}},
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "echo changed > abs-link && echo also > rel-link"}`)}},
			{calls: []provider.ToolCall{native("write_file", `{"file_path": "fixed.txt", "content": "yes\n"}`)}},
			{text: "Fixed: 1+1 is 2."},
		},
	})
	o := promptOpts(t, srv.URL)
	p := o.Project
	os.MkdirAll(filepath.Join(p, "sub"), 0o755)
	os.MkdirAll(filepath.Join(p, ".git", "refs"), 0o755)
	os.WriteFile(filepath.Join(p, "calc.txt"), []byte("1+1=3\n"), 0o644)
	os.WriteFile(filepath.Join(p, "sub", "keep.txt"), []byte("keep\n"), 0o600)
	os.WriteFile(filepath.Join(p, "sub", "other.txt"), []byte("other\n"), 0o644)
	os.WriteFile(filepath.Join(p, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	os.WriteFile(filepath.Join(p, "KYRO.md"), []byte("## Checks\n- test -f fixed.txt\n- grep -q 2 calc.txt\n"), 0o644)
	os.Symlink(filepath.Join(p, "sub", "keep.txt"), filepath.Join(p, "abs-link"))
	os.Symlink(filepath.Join("sub", "other.txt"), filepath.Join(p, "rel-link"))
	project := treeSum(t, p)

	test := failingTests()
	test.Prompt = "This project's tests fail. Find out why and fix it."
	r := RunPrompt(context.Background(), test, o, nil)
	if r.Outcome != Finished {
		t.Fatalf("outcome %q %q", r.Outcome, r.Reason)
	}
	if !reflect.DeepEqual(treeSum(t, p), project) {
		t.Fatal("the project changed")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".git")); !os.IsNotExist(err) {
		t.Fatal("the copy has no .git")
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(r.Dir, rel))
		return string(b)
	}
	if read("calc.txt") != "1+1=2\n" || read("sub/keep.txt") != "changed\n" || read("sub/other.txt") != "also\n" || read("fixed.txt") != "yes\n" || read("KYRO.md") == "" {
		t.Fatalf("the copy: %q %q %q %q", read("calc.txt"), read("sub/keep.txt"), read("sub/other.txt"), read("fixed.txt"))
	}
	if l, _ := os.Readlink(filepath.Join(r.Dir, "abs-link")); l != filepath.Join(r.Dir, "sub", "keep.txt") {
		t.Fatalf("a link into the project leads into the copy: %s", l)
	}
	if fi, _ := os.Stat(filepath.Join(r.Dir, "sub", "keep.txt")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("modes are kept: %v", fi.Mode())
	}
	if !reflect.DeepEqual(r.Files, []string{"calc.txt", "fixed.txt", "sub/keep.txt", "sub/other.txt"}) || r.FileCount != 4 {
		t.Fatalf("files made or changed: %v (%d)", r.Files, r.FileCount)
	}
	if len(r.Checks) != 2 || !r.Checks[0].OK || !r.Checks[1].OK || r.Checks[0].Command != "test -f fixed.txt" {
		t.Fatalf("the copy's checks: %+v", r.Checks)
	}
}

// A project reached through a link above it: a link that names it by
// that path, one that leaves it and comes back in by its folder's name,
// and one to the folder that holds it all stay out of the project, and
// the checks after the run write only in the copy.
func TestRunPromptOnACopyOfAProjectBehindALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	srv := scriptServer(t, map[string][]step{"tests fail": {{text: "Nothing to fix."}}})
	o := promptOpts(t, srv.URL)
	base, _ := filepath.EvalSymlinks(t.TempDir())
	real := filepath.Join(base, "real", "proj")
	os.MkdirAll(filepath.Join(real, "sub"), 0o755)
	os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "logical"))
	given := filepath.Join(base, "logical", "proj")
	os.WriteFile(filepath.Join(real, "data.txt"), []byte("as it was\n"), 0o644)
	os.WriteFile(filepath.Join(base, "outside.txt"), []byte("outside\n"), 0o644)
	os.WriteFile(filepath.Join(real, "KYRO.md"), []byte("## Checks\n- echo by the check > abs-link && echo also > sub/rel-up && cat out-link\n"), 0o644)
	os.Symlink(filepath.Join(given, "data.txt"), filepath.Join(real, "abs-link"))
	os.Symlink("..", filepath.Join(real, "up"))
	os.Symlink(filepath.Join(base, "logical"), filepath.Join(real, "parent-link"))
	os.Symlink(filepath.Join("..", "..", "proj", "data.txt"), filepath.Join(real, "sub", "rel-up"))
	os.Symlink(filepath.Join(base, "outside.txt"), filepath.Join(real, "out-link"))
	project, outside := treeSum(t, real), treeSum(t, base)
	o.Project = given

	r := RunPrompt(context.Background(), failingTests(), o, nil)
	if r.Outcome != Finished || len(r.Checks) != 1 || !r.Checks[0].OK {
		t.Fatalf("outcome %q %q, checks %+v", r.Outcome, r.Reason, r.Checks)
	}
	if !reflect.DeepEqual(treeSum(t, real), project) {
		t.Fatal("the project changed")
	}
	if !reflect.DeepEqual(treeSum(t, base), outside) {
		t.Fatal("what is around the project changed")
	}
	dst, _ := filepath.EvalSymlinks(r.Dir)
	if l, _ := os.Readlink(filepath.Join(r.Dir, "abs-link")); l != filepath.Join(dst, "data.txt") {
		t.Fatalf("a link by the path the project was given by leads into the copy: %s", l)
	}
	if l, _ := os.Readlink(filepath.Join(r.Dir, "sub", "rel-up")); l != filepath.Join("..", "data.txt") {
		t.Fatalf("a link that leaves and comes back in leads into the copy: %s", l)
	}
	for _, name := range []string{"up", "parent-link"} {
		if _, err := os.Lstat(filepath.Join(r.Dir, name)); !os.IsNotExist(err) {
			t.Fatalf("a link to the folder that holds the project is left out: %s %v", name, err)
		}
	}
	if l, _ := os.Readlink(filepath.Join(r.Dir, "out-link")); l != filepath.Join(base, "outside.txt") {
		t.Fatalf("a link out of the project leads where it led: %s", l)
	}
	if b, _ := os.ReadFile(filepath.Join(r.Dir, "data.txt")); string(b) != "also\n" {
		t.Fatalf("the checks wrote in the copy: %q", b)
	}
}

func TestCopiedLinkByTheRealPathOfTheTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	base, _ := filepath.EvalSymlinks(t.TempDir())
	proj := filepath.Join(base, "proj")
	os.MkdirAll(proj, 0o755)
	os.Symlink(proj, filepath.Join(base, "alias"))
	dst := filepath.Join(base, "copy")
	p := filepath.Join(proj, "l")
	// Another name for the project, found by following the target's links.
	if to, ok := copiedLink([]string{proj}, dst, p, filepath.Join(base, "alias", "not-made-yet", "x")); !ok || to != filepath.Join(dst, "not-made-yet", "x") {
		t.Fatalf("by an alias: %q %v", to, ok)
	}
	if _, ok := copiedLink([]string{proj}, dst, p, "/"); ok {
		t.Fatal("a link to the top of the disk holds the project")
	}
	if to, ok := copiedLink([]string{proj}, dst, p, "."); !ok || to != "." {
		t.Fatalf("a link to the project itself: %q %v", to, ok)
	}
}

func TestRunPromptKeepsTheUsersRules(t *testing.T) {
	srv := scriptServer(t, map[string][]step{
		"Make the files": {
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "touch denied.txt"}`)}},
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "echo asked > asked.txt"}`)}},
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "echo fine > fine.txt"}`)}},
			{text: "Made fine.txt; the others were not allowed."},
		},
	})
	o := promptOpts(t, srv.URL)
	o.Rules = permission.Rules{Deny: []string{"run_shell_command(touch *)"}, Ask: []string{"run_shell_command(echo asked*)"}}
	r := RunPrompt(context.Background(), Typed("Make the files."), o, nil)
	if r.Outcome != Finished {
		t.Fatalf("outcome %q %q", r.Outcome, r.Reason)
	}
	for name, want := range map[string]bool{"denied.txt": false, "asked.txt": false, "fine.txt": true} {
		if _, err := os.Stat(filepath.Join(r.Dir, name)); (err == nil) != want {
			t.Errorf("%s made %v, want %v", name, err == nil, want)
		}
	}
	if r.Refused != 1 || r.ToolErrors != 1 || r.ToolCalls != 3 {
		t.Fatalf("refused %d, errors %d, calls %d", r.Refused, r.ToolErrors, r.ToolCalls)
	}
}

// Each run has a scratch folder of its own, named as the run, and leaves
// a bench of another Kyro window alone.
func TestRunPromptScratchIsTheRunsOwn(t *testing.T) {
	srv := scriptServer(t, map[string][]step{
		"Say where": {
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "echo $KYRO_TMP > where.txt"}`)}},
			{text: "Said."},
		},
	})
	o := promptOpts(t, srv.URL)
	other := filepath.Join(o.TmpDir, "2026-11-29-120000-other", "scratch")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "keep.txt"), []byte("another window's\n"), 0o644)
	os.MkdirAll(filepath.Join(o.TmpDir, "scratch"), 0o755)
	r := RunPrompt(context.Background(), Typed("Say where it is."), o, nil)
	b, _ := os.ReadFile(filepath.Join(r.Dir, "where.txt"))
	own := filepath.Join(o.TmpDir, filepath.Base(r.Dir))
	if strings.TrimSpace(string(b)) != filepath.Join(own, "scratch") {
		t.Fatalf("the run's scratch: %q, want under %s", b, own)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatal("the run's own folder goes when it ends")
	}
	if _, err := os.Stat(filepath.Join(other, "keep.txt")); err != nil {
		t.Fatal("another run's scratch is left alone")
	}
}

func TestRunPromptStoppedWhileTheChecksRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep is a command of its own here")
	}
	srv := scriptServer(t, map[string][]step{"tests fail": {{text: "Nothing to change."}}})
	o := promptOpts(t, srv.URL)
	os.WriteFile(filepath.Join(o.Project, "KYRO.md"), []byte("## Checks\n- sleep 20\n"), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	test := failingTests()
	live := NewLive(test)
	go func() {
		for live.Brief().Stage != "running the checks" {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	r := RunPrompt(ctx, test, o, live)
	if r.Outcome != Stopped || r.Reason != "you stopped it while the checks ran" || !r.StoppedByYou() || time.Since(start) > 15*time.Second {
		t.Fatalf("outcome %q %q after %s", r.Outcome, r.Reason, time.Since(start))
	}
	if len(r.Checks) != 0 || r.ChecksRun || !r.ChecksStopped {
		t.Fatalf("checks %+v, run %v, stopped %v", r.Checks, r.ChecksRun, r.ChecksStopped)
	}
	if h := History(o.Home); len(h) != 1 || h[0].Outcome != Stopped || !h[0].ChecksStopped {
		t.Fatalf("history: %+v", h)
	}
}

func TestRunPromptCarriesTheSessionsHelpers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hi.\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	o := promptOpts(t, srv.URL)
	vision := testModel(srv.URL)
	vision.Info.ID, vision.Info.Vision = "fake-vision", true
	o.Vision, o.ContextLimit = &vision, 32000
	live := NewLive(Typed("Say hi."))
	r := RunPrompt(context.Background(), Typed("Say hi."), o, live)
	live.mu.Lock()
	got := live.agent
	live.mu.Unlock()
	if r.Outcome != Finished || got == nil {
		t.Fatalf("outcome %q %q", r.Outcome, r.Reason)
	}
	if v := got.VisionModel(); v == nil || v.Info.ID != "fake-vision" {
		t.Fatalf("the vision model: %+v", v)
	}
	if got.ContextLimit() != 32000 {
		t.Fatalf("the context limit: %d", got.ContextLimit())
	}
}

func TestCopyProjectRefusesTheHomeFolder(t *testing.T) {
	home, _ := os.UserHomeDir()
	if home == "" {
		t.Skip("no home folder")
	}
	if err := CopyProject(context.Background(), home, t.TempDir()); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Fatalf("copying home: %v", err)
	}
	p := t.TempDir()
	if err := CopyProject(context.Background(), p, filepath.Join(p, "inside")); err == nil {
		t.Fatal("a run folder inside the project is refused")
	}
}

// The copy keeps the files' and folders' times, so which is older stays
// as in the project: a build output older than its source stays stale,
// whatever order the copy wrote them in.
func TestCopyProjectKeepsTheTimes(t *testing.T) {
	p := t.TempDir()
	for _, d := range []string{"src", filepath.Join("target", "debug")} {
		os.MkdirAll(filepath.Join(p, d), 0o755)
	}
	files := []string{"in.txt", "out.txt", "foo.c", "foo.o", filepath.Join("src", "main.rs"), filepath.Join("target", "debug", "app")}
	for _, f := range files {
		os.WriteFile(filepath.Join(p, f), []byte(f+"\n"), 0o644)
	}
	now := time.Now()
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	// out.txt, foo.o and target/ are older than what they are made from,
	// and in.txt, foo.c and src/ are copied after them in name order.
	set := map[string]time.Time{
		"in.txt": ago(1), "out.txt": ago(48), "foo.c": ago(2), "foo.o": ago(30),
		filepath.Join("src", "main.rs"): ago(3), filepath.Join("target", "debug", "app"): ago(40),
		"src": ago(3), filepath.Join("target", "debug"): ago(40), "target": ago(41),
	}
	for _, f := range files {
		os.Chtimes(filepath.Join(p, f), set[f], set[f])
	}
	for _, d := range []string{filepath.Join("target", "debug"), "target", "src"} {
		os.Chtimes(filepath.Join(p, d), set[d], set[d])
	}
	dst := filepath.Join(t.TempDir(), "run")
	os.Mkdir(dst, 0o755)
	if err := CopyProject(context.Background(), p, dst); err != nil {
		t.Fatal(err)
	}
	mod := func(root, rel string) time.Time {
		fi, err := os.Stat(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return fi.ModTime()
	}
	for rel := range set {
		if from, to := mod(p, rel), mod(dst, rel); !from.Equal(to) {
			t.Errorf("%s: the project's %s, the copy's %s", rel, from, to)
		}
	}
	for _, pair := range [][2]string{{"out.txt", "in.txt"}, {"foo.o", "foo.c"}, {filepath.Join("target", "debug", "app"), filepath.Join("src", "main.rs")}, {"target", "src"}} {
		if !mod(dst, pair[0]).Before(mod(dst, pair[1])) {
			t.Errorf("in the copy %s is not older than %s, as it is in the project", pair[0], pair[1])
		}
	}
}

// A test on a copy of the project is set against its last run on the same
// project, never one on another project's code; one in a fresh folder,
// against the last in a fresh folder.
func TestRunPromptComparesWithTheSameProject(t *testing.T) {
	srv := scriptServer(t, map[string][]step{"tests fail": {{text: "Fixed."}}, "Write the notes": {{text: "Written."}}})
	o := promptOpts(t, srv.URL)
	a, b := o.Project, t.TempDir()
	os.WriteFile(filepath.Join(a, "a.txt"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(b, "b.txt"), []byte("b\n"), 0o644)
	test := failingTests() // Failing tests
	if !test.FromProject {
		t.Fatal("Failing tests starts from the project")
	}

	ra := RunPrompt(context.Background(), test, o, nil)
	if want, _ := filepath.Abs(a); ra.Project != want || ra.Previous != nil {
		t.Fatalf("the first run on a: project %q, previous %v", ra.Project, ra.Previous)
	}
	o.Project = b
	rb := RunPrompt(context.Background(), test, o, nil)
	if rb.Previous != nil {
		t.Fatalf("the first run on b is set against the run on a: %s", rb.Previous.Dir)
	}
	o.Project = a
	ra2 := RunPrompt(context.Background(), test, o, nil)
	if ra2.Previous == nil || ra2.Previous.Dir != ra.Dir {
		t.Fatalf("the second run on a is set against the first on a: %+v", ra2.Previous)
	}
	o.Project = b
	if rb2 := RunPrompt(context.Background(), test, o, nil); rb2.Previous == nil || rb2.Previous.Dir != rb.Dir {
		t.Fatalf("the second run on b is set against the first on b: %+v", rb2.Previous)
	}
	h := History(o.Home)
	if len(h) != 4 || h[0].Project == "" || h[0].Project == h[1].Project {
		t.Fatalf("each line names the project it copied: %+v", h)
	}

	// A test in a fresh folder is the same test whatever the project.
	notes := Test{ID: "notes", Name: "Notes", Prompt: "Write the notes file.", Slug: "notes"}
	o.Project = a
	n1 := RunPrompt(context.Background(), notes, o, nil)
	o.Project = b
	n2 := RunPrompt(context.Background(), notes, o, nil)
	if n1.Project != "" || n2.Previous == nil || n2.Previous.Dir != n1.Dir {
		t.Fatalf("fresh folder runs: project %q, previous %+v", n1.Project, n2.Previous)
	}
	if LastRun(o.Home, test.ID, "") != nil {
		t.Fatal("a run on a copy of a project is not one in a fresh folder")
	}
}

func TestRunPromptChecksThatFail(t *testing.T) {
	srv := scriptServer(t, map[string][]step{"a broken script": {{text: "Here it is."}}})
	o := promptOpts(t, srv.URL)
	os.WriteFile(filepath.Join(o.Project, "KYRO.md"), []byte("## Checks\n- echo first-line; echo the reason; exit 3\n"), 0o644)
	test := Test{ID: "broken", Name: "Broken", Prompt: "Write a broken script.", FromProject: true, Slug: "broken"}
	r := RunPrompt(context.Background(), test, o, nil)
	if len(r.Checks) != 1 || r.Checks[0].OK || !strings.Contains(r.Checks[0].Tail, "the reason") {
		t.Fatalf("checks: %+v", r.Checks)
	}
}

func TestRunPromptStopped(t *testing.T) {
	var asked atomic.Int32
	arrived := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // lets the server notice the client leaving
		if asked.Add(1) == 1 {
			arrived <- struct{}{}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	o := promptOpts(t, srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-arrived
		cancel()
	}()
	test := Typed("Say something slowly.")
	live := NewLive(test)
	if !live.Now().Running() {
		t.Fatal("a run is running until it ends")
	}
	start := time.Now()
	r := RunPrompt(ctx, test, o, live)
	if r.Outcome != Stopped || r.Reason != "you stopped it" || len(r.Checks) != 0 || time.Since(start) > 20*time.Second {
		t.Fatalf("stopped: %q %q %+v after %s", r.Outcome, r.Reason, r.Checks, time.Since(start))
	}
	if h := History(o.Home); len(h) != 1 || h[0].Outcome != Stopped || h[0].ID != test.ID {
		t.Fatalf("a stopped run is kept too: %+v", h)
	}
	if live.Now().Running() {
		t.Fatal("it ended")
	}
}

func TestRunPromptFailedSaysWhyWithoutTheServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error": {"message": "invalid key secret-key at ` + r.Host + `"}}`))
	}))
	defer srv.Close()
	o := promptOpts(t, srv.URL)
	o.Redact = []string{srv.URL, "secret-key"}
	r := RunPrompt(context.Background(), Typed("Say hi."), o, nil)
	host := strings.TrimPrefix(srv.URL, "http://")
	if r.Outcome != Failed || r.Reason == "" || strings.Contains(r.Reason, host) || strings.Contains(r.Reason, "secret-key") {
		t.Fatalf("failed: %q %q", r.Outcome, r.Reason)
	}
	if h := History(o.Home); len(h) != 1 || strings.Contains(h[0].Reason, host) {
		t.Fatalf("history: %+v", h)
	}
	none := RunPrompt(context.Background(), Typed("Say hi."), PromptOptions{Home: o.Home}, nil)
	if none.Outcome != Failed || !strings.Contains(none.Reason, "no model") {
		t.Fatalf("no model: %+v", none)
	}
}

func TestHistorySkipsLinesItCannotRead(t *testing.T) {
	home := t.TempDir()
	AppendHistory(home, &PromptResult{ID: "a", Name: "A", AgentMS: 10})
	f, _ := os.OpenFile(filepath.Join(home, HistoryFile), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("not json\n{\"name\": \"no id\"}\n")
	f.Close()
	AppendHistory(home, &PromptResult{ID: "a", Name: "A", AgentMS: 20})
	AppendHistory(home, &PromptResult{ID: "b", Name: "B", AgentMS: 30})
	h := History(home)
	var ids []string
	for _, r := range h {
		ids = append(ids, r.ID)
	}
	sort.Strings(ids)
	if !reflect.DeepEqual(ids, []string{"a", "a", "b"}) || LastRun(home, "a", "").AgentMS != 20 {
		t.Fatalf("history: %v, last a %+v", ids, LastRun(home, "a", ""))
	}
	if History(t.TempDir()) != nil || LastRun("", "a", "") != nil {
		t.Fatal("no history")
	}
}

// What a run left running, a program started with & inside a command, is
// stopped when the run ends and named in its result.
func TestRunPromptStopsWhatTheRunLeft(t *testing.T) {
	if tools.IsPowerShell(tools.DefaultShell()) {
		t.Skip("needs a POSIX shell")
	}
	srv := scriptServer(t, map[string][]step{
		"Start it": {
			{calls: []provider.ToolCall{native("run_shell_command", `{"command": "sleep 30 > /dev/null 2>&1 &"}`)}},
			{text: "Started it. Not verified: nothing to check."},
		},
	})
	r := RunPrompt(context.Background(), Typed("Start it."), promptOpts(t, srv.URL), nil)
	if r.Stopped != "job 1 (sleep 30 > /dev/null 2>&1 &)" {
		t.Fatalf("stopped: %q (%s %s)", r.Stopped, r.Outcome, r.Reason)
	}
}
