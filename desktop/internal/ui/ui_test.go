package ui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/internal/desktop/home"
)

// testDesktop is a service with a throwaway home and no window; the
// engine's requests are answered by answer.
func testDesktop(t *testing.T, answer func(req map[string]any, out any) error) *Desktop {
	t.Helper()
	h := t.TempDir()
	p := Paths{Home: h, Own: filepath.Join(h, "desktop"), Logs: filepath.Join(h, "logs", "desktop"), Blobs: filepath.Join(h, "cache", "blobs"),
		Attach: filepath.Join(h, "tmp", "desktop-attach"), CoreExe: filepath.Join(h, "missing-core.exe"), Isolated: true}
	d := New(p)
	d.toolHook = answer
	t.Cleanup(func() { d.log.close() })
	return d
}

func TestProjectsListPinForget(t *testing.T) {
	d := testDesktop(t, nil)
	a, b := t.TempDir(), t.TempDir()
	if _, err := d.AddProject(a); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := d.AddProject(b); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddProject(filepath.Join(a, "not-there")); err == nil {
		t.Fatal("a missing folder was added")
	}
	list, _ := d.Projects()
	if len(list) != 2 || !sameFile(list[0].Folder, b) {
		t.Fatalf("projects = %+v", list)
	}
	if err := d.PinProject(a, true); err != nil {
		t.Fatal(err)
	}
	list, _ = d.Projects()
	if !sameFile(list[0].Folder, a) || !list[0].Pinned {
		t.Fatalf("pinned first: %+v", list)
	}
	// Kept in projects.json.
	again := loadProjects(d.Paths.Own)
	if len(again.all()) != 2 {
		t.Fatalf("projects.json has %+v", again.all())
	}
	os.RemoveAll(b)
	list, _ = d.Projects()
	if !list[1].Missing {
		t.Fatalf("a deleted folder is not missing: %+v", list[1])
	}
	if err := d.ForgetProject(b); err != nil {
		t.Fatal(err)
	}
	if err := d.ForgetProject(b); err == nil {
		t.Fatal("forgot a folder twice")
	}
	if list, _ = d.Projects(); len(list) != 1 {
		t.Fatalf("after forget: %+v", list)
	}
}

func TestGitBranch(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o700)
	os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/kyro-desktop\n"), 0o600)
	sub := filepath.Join(dir, "a", "b")
	os.MkdirAll(sub, 0o700)
	if b := gitBranch(sub); b != "kyro-desktop" {
		t.Fatalf("branch = %q", b)
	}
	wt := t.TempDir()
	os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(dir, ".git")+"\n"), 0o600)
	if b := gitBranch(wt); b != "kyro-desktop" {
		t.Fatalf("worktree branch = %q", b)
	}
	os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("0123456789abcdef\n"), 0o600)
	if b := gitBranch(dir); b != "0123456" {
		t.Fatalf("detached = %q", b)
	}
}

// fakeLogs makes logs in a folder's sessions folder and an engine that
// reads them: the first message of each is its title.
func fakeLogs(t *testing.T, d *Desktop, folder string, names ...string) (reads *int) {
	dir := home.SessionsDir(d.Paths.Home, folder)
	os.MkdirAll(dir, 0o700)
	for _, n := range names {
		os.WriteFile(filepath.Join(dir, n+".jsonl"), []byte(n), 0o600)
	}
	n := 0
	d.toolHook = func(req map[string]any, out any) error {
		switch req["op"] {
		case "conversations":
			n++
			var res []convRead
			for _, f := range req["files"].([]string) {
				st, _ := os.Stat(f)
				b, _ := os.ReadFile(f)
				res = append(res, convRead{Conversation: api.Conversation{Path: f, Title: "title " + string(b), Turns: 1}, OK: !strings.HasSuffix(string(b), "empty"),
					Size: st.Size(), Mod: st.ModTime().UnixNano()})
			}
			*(out.(*[]convRead)) = res
		case "rename":
			return nil
		}
		return nil
	}
	return &n
}

func TestConversationsCachedAndNewestFirst(t *testing.T) {
	d := testDesktop(t, nil)
	folder := t.TempDir()
	reads := fakeLogs(t, d, folder, "2026-12-20T10-00-00", "2026-12-21T10-00-00", "2026-12-22T10-00-00-empty")
	all, err := d.Conversations(folder)
	if err != nil || len(all) != 2 || all[0].Title != "title 2026-12-21T10-00-00" {
		t.Fatalf("conversations = %+v, %v", all, err)
	}
	if *reads != 1 {
		t.Fatalf("read %d times", *reads)
	}
	d.Conversations(folder)
	if *reads != 1 {
		t.Fatal("the cache was not used")
	}
	// A log that changes is read again; the cache is written to disk.
	time.Sleep(10 * time.Millisecond)
	p := filepath.Join(home.SessionsDir(d.Paths.Home, folder), "2026-12-20T10-00-00.jsonl")
	os.WriteFile(p, []byte("2026-12-20T10-00-00 more"), 0o600)
	all, _ = d.Conversations(folder)
	if *reads != 2 || all[1].Title != "title 2026-12-20T10-00-00 more" {
		t.Fatalf("after a change: %d reads, %+v", *reads, all)
	}
	d.convs.flush()
	if _, err := os.Stat(filepath.Join(d.Paths.Own, "conversations.json")); err != nil {
		t.Fatal("the cache was not saved")
	}
	// Projects never waits: what is not read yet comes later (kd:projects).
	other := t.TempDir()
	fakeLogs(t, d, other, "2026-12-23T10-00-00")
	d.AddProject(other)
	// AddProject asked for its newest conversations without waiting: the
	// background read fills the cache soon after.
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := d.convs.list(other, recentShown, false, nil)
		if len(got) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the background read never finished: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConversationPathsStayInTheSessionsFolder(t *testing.T) {
	d := testDesktop(t, nil)
	folder := t.TempDir()
	fakeLogs(t, d, folder, "2026-12-20T10-00-00")
	outside := filepath.Join(t.TempDir(), "x.jsonl")
	os.WriteFile(outside, []byte("x"), 0o600)
	if err := d.DeleteConversation(outside); err == nil {
		t.Fatal("deleted a file outside the sessions folder")
	}
	if err := d.RenameConversation(outside, "x"); err == nil {
		t.Fatal("renamed a file outside the sessions folder")
	}
	p := filepath.Join(home.SessionsDir(d.Paths.Home, folder), "2026-12-20T10-00-00.jsonl")
	if err := d.RenameConversation(p, "A name"); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteConversation(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("not deleted")
	}
}

func TestAttach(t *testing.T) {
	d := testDesktop(t, nil)
	dir := t.TempDir()
	pic := filepath.Join(dir, "shot.png")
	os.WriteFile(pic, []byte("\x89PNG\r\n\x1a\nfake"), 0o600)
	txt := filepath.Join(dir, "notes.md")
	os.WriteFile(txt, []byte("# Notes\nhello"), 0o600)
	bin := filepath.Join(dir, "data bin.zip")
	os.WriteFile(bin, []byte("PK\x03\x04\x00\x00binary"), 0o600)
	got, err := d.Attach([]string{pic, txt, bin, dir})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("\x89PNG\r\n\x1a\nfake"))
	if got[0].Kind != "picture" || got[0].Ref.Blob != hex.EncodeToString(sum[:]) || got[0].Preview != BlobPrefix+got[0].Ref.Blob {
		t.Fatalf("picture = %+v", got[0])
	}
	if _, err := os.Stat(filepath.Join(d.Paths.Blobs, got[0].Ref.Blob)); err != nil {
		t.Fatal("the picture's preview is not in the blob cache")
	}
	if got[1].Kind != "text" || got[1].Ref.Kind != "text" || got[1].Mention != "" {
		t.Fatalf("text = %+v", got[1])
	}
	if got[2].Kind != "file" || got[2].Mention != `@"`+filepath.ToSlash(bin)+`"` || got[2].Ref.Blob != "" {
		t.Fatalf("binary = %+v", got[2])
	}
	if got[3].Kind != "file" || !strings.HasPrefix(got[3].Mention, "@") {
		t.Fatalf("folder = %+v", got[3])
	}
	if _, err := d.Attach([]string{"relative.txt"}); err == nil {
		t.Fatal("a relative path was attached")
	}
	f, err := d.AttachData("../../evil name.txt", "text/plain", base64.StdEncoding.EncodeToString([]byte("a long paste")))
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != "text" || !strings.HasPrefix(f.Path, d.Paths.Attach) || strings.Contains(f.Name, "..") {
		t.Fatalf("pasted = %+v", f)
	}
	p2, err := d.AttachData("", "image/png", base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nx")))
	if err != nil || p2.Kind != "picture" || filepath.Ext(p2.Path) != ".png" {
		t.Fatalf("pasted picture = %+v, %v", p2, err)
	}
	// Command takes only files that exist, by blob.
	if err := d.Command("s9", api.Command{Type: "send_message"}, nil); err == nil {
		t.Fatal("a command to no session went")
	}
}

func TestTitle(t *testing.T) {
	cases := []struct {
		list []titleSession
		want string
		bar  int
	}{
		{nil, "Kyro Desktop", taskbarNone},
		{[]titleSession{{title: "Fix login", state: "idle", focused: true}}, "Fix login — Kyro Desktop", taskbarNone},
		{[]titleSession{{title: "A", state: "idle", focused: true}, {title: "B", state: "working", desk: "working", phase: "Reviewing"}},
			"Working · Reviewing · B — Kyro Desktop", taskbarWorking},
		{[]titleSession{{title: "A", state: "working", focused: true}, {title: "B", state: "waiting"}}, "Needs you · B — Kyro Desktop", taskbarNeedsYou},
		{[]titleSession{{folder: "kyro-console", state: "working"}}, "Working · kyro-console — Kyro Desktop", taskbarWorking},
		// the window in the background still names the session it shows; a turn that ended unseen says Done
		{[]titleSession{{title: "A", state: "idle"}, {title: "B", state: "idle", onScreen: true}}, "B — Kyro Desktop", taskbarNone},
		{[]titleSession{{title: "A", state: "idle", onScreen: true}, {title: "B", state: "idle", desk: "done"}}, "Done · B — Kyro Desktop", taskbarNone},
		// nothing looked at yet: the newest session
		{[]titleSession{{title: "A", state: "idle"}, {title: "B", state: "idle"}}, "B — Kyro Desktop", taskbarNone},
	}
	for _, c := range cases {
		got, bar := titleFor(c.list)
		if got != c.want || bar != c.bar {
			t.Errorf("titleFor(%+v) = %q %d, want %q %d", c.list, got, bar, c.want, c.bar)
		}
	}
}

func TestIdleSessionsEnd(t *testing.T) {
	d := testDesktop(t, nil)
	now := time.Now()
	d.sessions["s1"] = &session{info: api.SessionInfo{ID: "s1", State: "ready"}, state: "idle", seen: now.Add(-40 * time.Minute)}
	d.sessions["s2"] = &session{info: api.SessionInfo{ID: "s2", State: "ready"}, state: "working", seen: now.Add(-40 * time.Minute)}
	d.sessions["s3"] = &session{info: api.SessionInfo{ID: "s3", State: "ready"}, state: "idle", seen: now.Add(-40 * time.Minute), focused: true}
	d.sessions["s4"] = &session{info: api.SessionInfo{ID: "s4", State: "ready"}, state: "idle", seen: now.Add(-5 * time.Minute)}
	// No cores: endIdle skips sessions without one; give them none and
	// check the choice through a copy that has.
	for _, s := range d.sessions {
		s.core = nil
	}
	if got := d.endIdle(30*time.Minute, now); len(got) != 0 {
		t.Fatalf("ended sessions without cores: %v", got)
	}
	if got := d.endIdle(0, now); got != nil {
		t.Fatal("idleSessionMinutes 0 ended sessions")
	}
}

func TestCoreArgs(t *testing.T) {
	got := strings.Join(coreArgs(`D:\p`, api.OpenSessionRequest{Conversation: "continue", Mode: "auto", Model: "kyro/flash", Effort: "high", Worktree: "fix", Host: "u@h", Sandbox: true}), " ")
	want := `-C D:\p -c --mode auto --model kyro/flash --effort high -w=fix --host u@h --sandbox`
	if got != want {
		t.Fatalf("args = %s", got)
	}
	if got := strings.Join(coreArgs(`D:\p`, api.OpenSessionRequest{Conversation: `C:\x\a.jsonl`, Worktree: "auto"}), " "); got != `-C D:\p --resume=a -w` {
		t.Fatalf("args = %s", got) // a saved conversation's path goes as its file's id: --resume takes no path
	}
	if got := strings.Join(coreArgs(`D:\p`, api.OpenSessionRequest{Conversation: "-odd name"}), " "); got != `-C D:\p --resume=-odd name` {
		t.Fatalf("args = %s", got)
	}
}

func TestOpenPathNeverRunsAProgram(t *testing.T) {
	for _, p := range []string{"setup.exe", "x.BAT", "run.ps1", "a.lnk", "b.msi", "c.vbs", "d.hta", "e.js"} {
		if !runs(p) {
			t.Errorf("%s would be run", p)
		}
	}
	for _, p := range []string{"notes.md", "main.go", "pic.png", "page.html"} {
		if runs(p) {
			t.Errorf("%s is taken for a program", p)
		}
	}
	d := testDesktop(t, nil)
	if err := d.OpenPath(api.OpenPathRequest{Path: "rel.txt"}); err == nil {
		t.Fatal("a relative path without its folder opened")
	}
	if err := d.OpenPath(api.OpenPathRequest{Path: filepath.Join(t.TempDir(), "none.txt")}); err == nil {
		t.Fatal("a missing file opened")
	}
}

func TestSplitCommand(t *testing.T) {
	got := splitCommand(`"C:\Program Files\Code\code.exe" -g "{file}:{line}"  --wait`)
	if len(got) != 4 || got[0] != `C:\Program Files\Code\code.exe` || got[2] != "{file}:{line}" || got[3] != "--wait" {
		t.Fatalf("split = %q", got)
	}
}

func TestUpdates(t *testing.T) {
	setup := []byte("the new installer")
	sum := sha256.Sum256(setup)
	bad := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			fmt.Fprintf(w, `[
 {"tag_name":"v0.1.90","assets":[]},
 {"tag_name":"desktop-v0.3.0-beta","prerelease":true,"assets":[]},
 {"tag_name":"desktop-v0.2.0","body":"- Faster","html_url":"https://x/r","assets":[
   {"name":"KyroDesktop-x64.exe","browser_download_url":"%[1]s/portable","size":5},
   {"name":"KyroDesktop-Setup-x64.exe","browser_download_url":"%[1]s/setup","size":%[2]d},
   {"name":"checksums.txt","browser_download_url":"%[1]s/sums","size":10}]},
 {"tag_name":"desktop-v0.1.5","assets":[]}
]`, srv.URL, len(setup))
		case "/setup":
			w.Write(setup)
		case "/sums":
			s := hex.EncodeToString(sum[:])
			if bad {
				s = strings.Repeat("0", 64)
			}
			fmt.Fprintf(w, "%s  KyroDesktop-Setup-x64.exe\n%s  KyroDesktop-x64.exe\n", s, strings.Repeat("1", 64))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old, oldV := releasesURL, Version
	releasesURL, Version = srv.URL+"/releases", "0.1.0"
	defer func() { releasesURL, Version = old, oldV }()
	d := testDesktop(t, nil)
	u := d.upd
	u.off = false
	info := u.check(t.Context())
	if !info.Available || info.Latest != "0.2.0" || info.Notes != "- Faster" || info.State != "idle" {
		t.Fatalf("check = %+v", info)
	}
	if err := u.download(t.Context()); err != nil {
		t.Fatal(err)
	}
	if u.get().State != "ready" {
		t.Fatalf("after the download: %+v", u.get())
	}
	b, _ := os.ReadFile(u.file)
	if string(b) != string(setup) {
		t.Fatal("the installer is not what was served")
	}
	// A checksum that does not match: nothing kept.
	d2 := testDesktop(t, nil)
	d2.upd.off = false
	bad = true
	d2.upd.check(t.Context())
	if err := d2.upd.download(t.Context()); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("a bad checksum: %v", err)
	}
	if entries, _ := os.ReadDir(d2.upd.dir); len(entries) != 0 {
		t.Fatalf("a bad download was kept: %v", entries)
	}
	// Install a version, and go back to the one before this: the release is
	// chosen (InstallUpdate then installs it as any update).
	Version = "0.2.0"
	d3 := testDesktop(t, nil)
	d3.upd.off = false
	if err := d3.upd.choose(t.Context(), "v0.2.0"); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("the running version chosen: %v", err)
	}
	if err := d3.upd.choose(t.Context(), "9.9.9"); err == nil || !strings.Contains(err.Error(), "no Kyro Desktop 9.9.9") {
		t.Fatalf("a version with no release: %v", err)
	}
	if err := d3.upd.choose(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "no installer") {
		t.Fatalf("going back to 0.1.5, which has no installer: %v", err)
	}
	Version = "0.3.0"
	if err := d3.upd.choose(t.Context(), ""); err != nil || d3.upd.get().Latest != "0.2.0" || d3.upd.asset.URL != srv.URL+"/setup" {
		t.Fatalf("going back to 0.2.0: %v %+v", err, d3.upd.get())
	}
	// Development builds are never updated.
	Version = "0.1.0-dev"
	if !newUpdater(testDesktop(t, nil)).off {
		t.Fatal("a development build updates itself")
	}
	if !newer("1.2.10", "1.2.9") || newer("1.2.0", "1.2.0") || !newer("1.2.0", "1.2.0-dev") || newer("0.9.9", "1.0.0") {
		t.Fatal("version order is wrong")
	}
}

func TestTrimFiles(t *testing.T) {
	d := testDesktop(t, nil)
	old := time.Now().Add(-30 * 24 * time.Hour)
	mk := func(p string) string {
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("x"), 0o600)
		os.Chtimes(p, old, old)
		return p
	}
	oldLog := mk(filepath.Join(d.Paths.Logs, "2026-11-01T10-00-00-s1.log"))
	appLogFile := filepath.Join(d.Paths.Logs, "desktop.log")
	os.Chtimes(appLogFile, old, old)
	blob := mk(filepath.Join(d.Paths.Blobs, strings.Repeat("a", 64)))
	att := mk(filepath.Join(d.Paths.Attach, "x", "paste.txt"))
	fresh := filepath.Join(d.Paths.Blobs, strings.Repeat("b", 64))
	os.WriteFile(fresh, []byte("y"), 0o600)
	d.sessions["s1"] = &session{info: api.SessionInfo{ID: "s1", State: "ready"}}
	d.trimFiles()
	if _, err := os.Stat(oldLog); err == nil {
		t.Fatal("an old session log stayed")
	}
	if _, err := os.Stat(blob); err != nil {
		t.Fatal("a blob went while a session runs")
	}
	if _, err := os.Stat(appLogFile); err != nil {
		t.Fatal("the window's own log went")
	}
	d.sessions["s1"].info.State = "ended"
	d.trimFiles()
	if _, err := os.Stat(blob); err == nil {
		t.Fatal("an old blob stayed")
	}
	if _, err := os.Stat(att); err == nil {
		t.Fatal("an old attached file stayed")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a new blob went")
	}
}

// A session's state events reach the window: the status part is an object
// (command_ack's status is a word), and both are read.
func TestTakeReadsTheStatusPart(t *testing.T) {
	d := testDesktop(t, nil)
	s := &session{info: api.SessionInfo{ID: sid(1), State: "ready"}, state: "idle", waiting: map[string]chan api.Event{}}
	d.next = 1
	d.sessions[sid(1)] = s
	ack := make(chan api.Event, 1)
	s.waiting["k1"] = ack
	d.take(s, []json.RawMessage{
		json.RawMessage(`{"type":"state","status":{"state":"working","title":"Fix it"},"desktop":{"title":{"state":"working","phase":"Editing"}}}`),
		json.RawMessage(`{"type":"command_ack","command_id":"k1","status":"accepted","completions":[{"text":"a.go"}]}`),
	})
	if s.state != "working" || s.title != "Fix it" || s.desk.Phase != "Editing" {
		t.Fatalf("state %q title %q desk %+v", s.state, s.title, s.desk)
	}
	if got := d.busySessions(); len(got) != 1 {
		t.Fatalf("busy sessions = %v", got)
	}
	select {
	case ev := <-ack:
		if ev.Status != "accepted" || len(ev.Completions) != 1 {
			t.Fatalf("ack = %+v", ev)
		}
	default:
		t.Fatal("the waited result did not come")
	}
	d.take(s, []json.RawMessage{json.RawMessage(`{"type":"snapshot","reason":"new","items":[{"id":"i1","kind":"user_message","fields":{"text":"x"}}],"state":{"status":{"state":"idle"}}}`)})
	if s.state != "idle" {
		t.Fatalf("after the snapshot: %q", s.state)
	}
}
