package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// Every option of kyro --rc, both names of each, and the options that say
// different things, refused in words.
func TestRemoteFlags(t *testing.T) {
	for _, args := range [][]string{{"--rc"}, {"--remote-control"}, {"-rc"}} {
		f, err := parseFlags(args)
		if err != nil || !f.rc || f.foreground {
			t.Fatalf("%v: %+v %v", args, f, err)
		}
	}
	f, err := parseFlags([]string{"--rc", "--fg", "--bypass", "--new", "--dir", "/work/app", "--trust", "--model", "kyro/velo", "--effort", "high", "--agents", "2", "--output", "json"})
	if err != nil || !f.rc || !f.foreground || f.mode != "bypass" || !f.newConv || f.dir != "/work/app" || !f.trust || f.model != "kyro/velo" ||
		f.effort != "high" || f.agents != 2 || f.output != "json" {
		t.Fatalf("all of them: %+v %v", f, err)
	}
	if f, err := parseFlags([]string{"--rc", "--foreground", "-C", "/x"}); err != nil || !f.foreground || f.dir != "/x" {
		t.Fatalf("--foreground and -C: %+v %v", f, err)
	}
	if f, err := parseFlags([]string{"--rc", "--bypass", "fix", "the", "tests"}); err != nil || f.first != "fix the tests" || f.mode != "bypass" {
		t.Fatalf("the first message: %+v %v", f, err)
	}
	if f, err := parseFlags([]string{"--rc", "--bypass", "--mode", "full"}); err != nil || f.mode != "full" {
		t.Fatalf("--bypass with --mode full agrees: %+v %v", f, err)
	}
	if f, err := parseFlags([]string{"--rc", "--continue"}); err != nil || !f.cont {
		t.Fatalf("--continue: %+v %v", f, err)
	}
	if f, err := parseFlags([]string{"--rc", "-c"}); err != nil || !f.cont {
		t.Fatalf("-c: %+v %v", f, err)
	}
	if f, err := parseFlags([]string{"--rc", "--resume", "3f2a9c"}); err != nil || f.resumeName != "3f2a9c" {
		t.Fatalf("--resume X: %+v %v", f, err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--rc", "--bypass", "--mode", "ask"}, "--bypass and --mode ask say different things: give one."},
		{[]string{"--rc", "--bypass", "--mode", "auto"}, "--bypass and --mode auto say different things: give one."},
		{[]string{"--rc", "--new", "--continue"}, "Give one of --new, --continue and --resume."},
		{[]string{"--rc", "--new", "--resume", "x"}, "Give one of --new, --continue and --resume."},
		{[]string{"--rc", "-c", "--resume=x"}, "Give one of --new, --continue and --resume."},
		{[]string{"--rc", "-p", "task"}, "--remote-control runs a session of its own: leave out -p."},
		{[]string{"--rc", "--rpc"}, "--remote-control runs a session of its own: leave out --rpc."},
		{[]string{"--rc", "--resume"}, "Name the conversation: kyro --rc --resume <n, id or name>. kyro sessions lists them."},
		{[]string{"--rc", "fix", "it", "--bypass"}, `put the first message in quotes when options follow it: kyro --rc "fix it" --bypass`},
		{[]string{"--fg"}, "--foreground goes with --rc"},
	} {
		_, err := parseFlags(tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.args, err, tc.want)
		}
	}
	// --kill among the options is kyro --kill.
	if f, err := parseFlags([]string{"-C", "/x", "--kill", "--timeout", "3"}); err != nil || f.command == nil {
		t.Fatalf("--kill: %+v %v", f, err)
	}
	// --kill in a task's words is a word: the screen's first message, or -p
	// asks for quotes, as for any option after the words.
	if f, err := parseFlags([]string{"explain", "the", "--kill", "flag"}); err != nil || f.command != nil || f.first != "explain the --kill flag" {
		t.Fatalf("--kill in the words: %+v %v", f, err)
	}
	if _, err := parseFlags([]string{"-p", "what", "does", "--kill", "do"}); err == nil || !strings.Contains(err.Error(), "put the task in quotes when options follow it") {
		t.Fatalf("-p with --kill in the words: %v", err)
	}
	if _, err := parseFlags([]string{"--kill", "now"}); err == nil || !strings.Contains(err.Error(), `kyro --kill takes no words (only --timeout <s>): "now"`) {
		t.Errorf("--kill now: %v", err)
	}
	if _, err := parseFlags([]string{"--rc", "--kill"}); err == nil || err.Error() != "--kill goes alone (with --timeout <s>): leave out --rc, -p and --rpc." {
		t.Errorf("--rc --kill: %v", err)
	}
	if _, err := parseFlags([]string{"--timeout", "3"}); err == nil || !strings.Contains(err.Error(), "--timeout goes with --kill") {
		t.Errorf("--timeout alone: %v", err)
	}
	for _, name := range []string{"ps", "logs", "stop", "--kill", "kill"} {
		if _, ok := subcommand(name, nil); !ok {
			t.Errorf("%s is not a command", name)
		}
	}
}

// saveConversation writes a conversation with the given messages in dir
// and returns its file.
func saveConversation(t *testing.T, dir string, at time.Time, msgs ...string) string {
	t.Helper()
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, at.Format("2006-01-02T15-04-05")+".jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	l, err := session.Append(p)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		l.Message(provider.Message{Role: role, Content: m})
	}
	l.Close()
	return p
}

// kyro --resume names a conversation: a number of kyro sessions, the
// file's id or a prefix of it, the short id with or without kyro-, a name,
// a title; none or several are refused in words. Bare --resume still opens
// the picker.
func TestResumeTakesAName(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local) // the three in one hour, whenever the test runs
	a := saveConversation(t, dir, now, "Fix the login retry", "ok")
	b := saveConversation(t, dir, now.Add(time.Minute), "Add the pricing page", "ok")
	c := saveConversation(t, dir, now.Add(2*time.Minute), "Add the pricing table", "ok")
	session.AddEvent(b, "name", map[string]string{"name": "Pricing"})
	short := session.ShortID(session.RemoteID(a))
	for _, tc := range []struct{ q, want string }{
		{"1", c}, {"3", a},
		{session.FileID(a), a}, {session.FileID(b)[:len(session.FileID(b))-1], ""}, // a prefix shared by none other but long: matches b
		{short, a}, {"kyro-" + short, a}, {strings.TrimPrefix(session.RemoteID(a), "kyro-")[:10], a},
		{"pricing", b}, {"Fix the login retry", a},
	} {
		got, err := session.Find(dir, tc.q)
		want := tc.want
		if want == "" {
			want = b
		}
		if err != nil || got.Path != want {
			t.Errorf("%q: %v %v, want %s", tc.q, got.Path, err, filepath.Base(want))
		}
	}
	if _, err := session.Find(dir, "nothing like it"); err == nil || !strings.Contains(err.Error(), "No conversation here matches “nothing like it”. kyro sessions lists them.") {
		t.Errorf("none: %v", err)
	}
	if _, err := session.Find(dir, now.Format("2006-01-02T15")); err == nil || !strings.Contains(err.Error(), "matches 3 conversations") {
		t.Errorf("several: %v", err)
	}
	f, err := parseFlags([]string{"--resume"})
	if err != nil || !f.resume || f.resumeName != "" {
		t.Fatalf("bare --resume: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"--resume=Pricing"})
	if err != nil || f.resumeName != "Pricing" {
		t.Fatalf("--resume=X: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"--resume", "two words"})
	if err != nil || f.resumeName != "two words" || f.first != "" {
		t.Fatalf("--resume \"two words\": %+v %v", f, err)
	}
	f, err = parseFlags([]string{"--resume", "--mode", "auto"})
	if err != nil || !f.resume || f.resumeName != "" || f.mode != "auto" {
		t.Fatalf("--resume then an option: %+v %v", f, err)
	}
}

// rcHome is a Kyro folder with a Kyro console signed in and a model
// server, for the starts that are refused before anything runs.
func rcHome(t *testing.T, signedIn bool) (root string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	m := newFakeModelServer(t)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{
  "providers": [
    {"name": "kyro", "base_url": "https://kyro.invalid/v1", "preset": "kyro"},
    {"name": "fake", "base_url": "`+m.URL+`/v1"}
  ],
  "model": {"provider": "fake", "model": "velo"}
}`)
	if signedIn {
		saveSignIn(t, "https://kyro.invalid")
	}
	root = t.TempDir()
	t.Chdir(root)
	return root
}

// Each refusal of kyro --rc in its words: nothing started, no entry, no
// session file left.
func TestRemoteStartRefusals(t *testing.T) {
	check := func(name string, f *startFlags, want string) {
		t.Helper()
		_, err := prepareRemote(f)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
		if es := bg.Entries(); len(es) != 0 {
			t.Errorf("%s: entries left: %+v", name, es)
		}
		root, _ := os.Getwd()
		if list, _ := os.ReadDir(config.Path("sessions", config.ProjectSlug(root))); len(list) != 0 {
			t.Errorf("%s: session files left", name)
		}
	}
	// No Kyro console set up.
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Chdir(t.TempDir())
	check("no console", &startFlags{rc: true, trust: true, agents: -1}, "Remote control works with your Kyro console: sign in to it with kyro login, then run this again.")
	// An API key only.
	writeTestFile(t, filepath.Join(home, "settings.json"), `{"providers": [{"name": "kyro", "base_url": "https://kyro.invalid/v1", "preset": "kyro", "key_name": "kyro"}]}`)
	check("an API key", &startFlags{rc: true, trust: true, agents: -1}, "Remote control needs the Kyro account sign-in. Sign in with kyro login (or /connect › Sign in with your Kyro account), then run this again.")

	rcHome(t, true)
	// The folder not trusted, no terminal to ask.
	check("not trusted", &startFlags{rc: true, agents: -1}, "This folder is not trusted yet: run kyro here once, or pass --trust.")
	// --model names a model the console has not loaded.
	m := newFakeModelServer(t)
	m.loaded = map[string]bool{"velo": true, "kryo": false}
	writeTestFile(t, config.Path("settings.json"), `{
  "providers": [
    {"name": "kyro", "base_url": "https://kyro.invalid/v1", "preset": "kyro"},
    {"name": "fake", "base_url": "`+m.URL+`/v1"}
  ],
  "model": {"provider": "fake", "model": "velo"}
}`)
	check("not loaded", &startFlags{rc: true, trust: true, model: "fake/kryo", agents: -1}, "Kryo is not loaded on the console. A background session never loads a model: load it with /model in kyro (it asks first), then run this again.")
	// No model chosen and none loaded.
	m.loaded = map[string]bool{"velo": false, "kryo": false}
	writeTestFile(t, config.Path("settings.json"), `{
  "providers": [
    {"name": "kyro", "base_url": "https://kyro.invalid/v1", "preset": "kyro"},
    {"name": "fake", "base_url": "`+m.URL+`/v1"}
  ],
  "model": {"provider": "fake"}
}`)
	check("no model", &startFlags{rc: true, trust: true, agents: -1}, "No model is chosen, and none is loaded now. Run kyro and pick one with /model, or pass --model <name>.")
	// --resume X that matches nothing.
	rcHome(t, true)
	check("resume none", &startFlags{rc: true, trust: true, resume: true, resumeName: "nothing", agents: -1}, "No conversation here matches “nothing”. kyro sessions lists them.")
}

// With no conversation flag, kyro --rc goes on with the folder's last
// remote conversation; with none, or one whose file is gone, a new one, and
// it says so; --continue and --new override it.
func TestRemoteDefaultConversation(t *testing.T) {
	root := rcHome(t, true)
	dir := config.Path("sessions", config.ProjectSlug(root))
	now := time.Now().Add(-time.Hour)
	old := saveConversation(t, dir, now, "Fix the login retry", "ok", "and the tests", "ok")
	newest := saveConversation(t, dir, now.Add(time.Minute), "Add the pricing page", "ok")
	plan, err := prepareRemote(&startFlags{rc: true, trust: true, agents: -1})
	if err != nil || !plan.isNew || !plan.noPointer || !strings.Contains(plan.note, "A new conversation: none had remote control in this folder yet. --continue takes the newest one instead (also one shared with /rc before v0.1.69, which comes back in its chat).") {
		t.Fatalf("no pointer: %+v %v", plan, err)
	}
	// No pointer, but a conversation whose log says it was shown on the
	// console: that one, in its chat.
	session.AddEvent(old, "remote", map[string]string{"session": "kyro-0123456789abcdef01234567", "url": "https://console/remote/x"})
	plan, err = prepareRemote(&startFlags{rc: true, trust: true, agents: -1})
	if err != nil || plan.isNew || plan.log != absPath(old) || plan.remoteID != "kyro-0123456789abcdef01234567" || !strings.HasSuffix(plan.note, "in the same chat as before") {
		t.Fatalf("a conversation shown before, with no pointer: %+v %v", plan, err)
	}
	bg.WriteLast(root, bg.Last{Log: old, Session: session.DerivedRemoteID(old)})
	plan, err = prepareRemote(&startFlags{rc: true, trust: true, agents: -1})
	if err != nil || plan.isNew || plan.log != absPath(old) || plan.turns != 2 || plan.note != "Continuing “Fix the login retry” (2 turns) in the same chat as before" {
		t.Fatalf("the pointer: %+v %v", plan, err)
	}
	if plan.runID != session.ShortID(session.RemoteID(old)) {
		t.Fatalf("run id %s", plan.runID)
	}
	plan, err = prepareRemote(&startFlags{rc: true, trust: true, cont: true, agents: -1})
	if err != nil || plan.log != absPath(newest) {
		t.Fatalf("--continue: %+v %v", plan, err)
	}
	plan, err = prepareRemote(&startFlags{rc: true, trust: true, newConv: true, agents: -1})
	if err != nil || !plan.isNew || plan.log != "" {
		t.Fatalf("--new: %+v %v", plan, err)
	}
	os.Remove(old)
	plan, err = prepareRemote(&startFlags{rc: true, trust: true, agents: -1})
	if err != nil || !plan.isNew || !strings.Contains(plan.note, "the last one remote control ran here is gone") {
		t.Fatalf("a pointer to a deleted file: %+v %v", plan, err)
	}
}

// kyro sessions shows each conversation's short id, ⌁ on the folder's
// last remote conversation, and "open" on one another Kyro Code holds.
func TestSessionsListShowsIDs(t *testing.T) {
	dir := t.TempDir()
	p := saveConversation(t, dir, time.Now(), "Fix the login retry", "ok")
	info := session.List(dir)[0]
	row := sessionRow(1, info, true, false)
	if !strings.Contains(row, "⌁") || !strings.Contains(row, session.ShortID(session.RemoteID(p))) || strings.Contains(row, "open") {
		t.Fatalf("row: %q", row)
	}
	l, _ := session.Append(p)
	defer l.Close()
	row = sessionRow(1, info, false, session.InUse(p))
	if strings.Contains(row, "⌁") || !strings.HasSuffix(strings.TrimSpace(stripANSI(row)), "· open") {
		t.Fatalf("open row: %q", row)
	}
}

// kyro -c on a conversation a background session holds goes on in a copy,
// and the notice names the session and how to go on in it here.
func TestCopyNoticeNamesTheBackgroundSession(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "a.jsonl")
	os.WriteFile(p, nil, 0o600)
	if got := copyNoticeFor(p); got != copyNotice {
		t.Fatalf("no holder: %q", got)
	}
	r, err := bg.Register(bg.Entry{ID: "3f2a9c", Kind: bg.KindRemote, Conversation: bg.Conversation{Log: p},
		Remote: &bg.Remote{Session: "kyro-3f2a9c", URL: "https://kyro.example/remote/Q2x8"}}, "v0.1.69")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// The test binary is not Kyro Code, so its entry would be stale: the
	// holder is looked up as live here.
	defer bg.SetLive(func(bg.Entry) bool { return true })()
	got := copyNoticeFor(p)
	want := "The last session runs in the background (3f2a9c, shared at https://kyro.example/remote/Q2x8), so this one goes on in a copy. kyro stop 3f2a9c first to go on in it here."
	if got != want {
		t.Fatalf("notice:\n%s\nwant\n%s", got, want)
	}
}

// A Kyro Code found by the process list whose build gives only Go's
// pseudo-version (a release built from a git checkout with -trimpath, as
// v0.1.67 was) is named by its commit in kyro --kill and kyro ps --all, not
// as v0.0.0-20261220155624-842babfc7f7d.
func TestVersionShown(t *testing.T) {
	for in, want := range map[string]string{
		"v0.0.0-20261220155624-842babfc7f7d":          "build 842babf",
		"v0.1.68-0.20261220191427-437d546e5f8b+dirty": "build 437d546",
		"v0.2.0-rc.1.0.20261220191427-437d546e5f8b":   "build 437d546",
		"v0.1.69":      "v0.1.69",
		"v0.1.69-test": "v0.1.69-test",
		"":             "",
	} {
		if got := versionShown(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	r := bg.Result{Target: bg.Target{PID: 4242, Version: "v0.0.0-20261220155624-842babfc7f7d"}, Ended: true}
	if got := killHow(r); got != "kyro build 842babf · ended" {
		t.Fatalf("kill line: %q", got)
	}
	r.Target.Version = ""
	if got := killHow(r); got != "kyro (version not known) · ended" {
		t.Fatalf("kill line, no version: %q", got)
	}
}

// kyro ps and kyro logs take no task's words, and -n no negative number
// (it panicked).
func TestListingCommandsTakeNoWords(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"ps", []string{"everything"}, "kyro ps takes no words"},
		{"logs", []string{"abc1", "def2"}, "kyro logs takes one session id"},
		{"logs", []string{"abcdef", "-n", "-5"}, "-n takes a number of lines, 0 or more"},
	} {
		cmd, ok := subcommand(tc.name, tc.args)
		if !ok {
			t.Fatalf("%s is not a command", tc.name)
		}
		if err := cmd(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("kyro %s %v: %v, want %q", tc.name, tc.args, err, tc.want)
		}
	}
}

// The marks a start gives its background session never reach what that
// session starts.
func TestEnvWithout(t *testing.T) {
	got := envWithout([]string{"PATH=/bin", "KYRO_BG=abc", "KYRO_BG_JOB=inside", "KYRO_BGX=keep", "HOME=/h"}, "KYRO_BG", "KYRO_BG_JOB")
	if strings.Join(got, " ") != "PATH=/bin KYRO_BGX=keep HOME=/h" {
		t.Fatalf("env: %v", got)
	}
}

// kyro logs -f reads session.log with sharing that lets the session move
// it aside (Windows), and sees that it was moved.
func TestFollowSeesTheLogMoved(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "session.log")
	os.WriteFile(p, []byte("one\n"), 0o600)
	f, err := openShared(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if moved(f, p) {
		t.Fatal("moved before it was")
	}
	if err := os.Rename(p, filepath.Join(dir, "session.1.log")); err != nil {
		t.Fatalf("the session could not move the log aside while it was followed: %v", err)
	}
	os.WriteFile(p, []byte("two\n"), 0o600)
	if !moved(f, p) {
		t.Fatal("the move was not seen")
	}
}
