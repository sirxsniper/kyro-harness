package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain keeps every test off the real home: ~/.ssh/config is a test's
// own fixture or none.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "kyro-memory-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// clock is a test's time, a second on at each call.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(time.Second)
	return c.at
}

const proj = "charades-1a2b3c4d"

var reSecret = regexp.MustCompile(`KYRO_SECRET_[0-9]+|hunter2`)

func testStore(t *testing.T) *Store {
	t.Helper()
	c := &clock{at: time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)}
	return Open(t.TempDir(), Options{Now: c.now, SSHConfig: "-", Guard: func(s string) error {
		if reSecret.MatchString(s) {
			return errors.New("a secret")
		}
		return nil
	}})
}

func mustSave(t *testing.T, s *Store, n Note) SaveResult {
	t.Helper()
	r, err := s.Save(n)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The same subject in the same scope is one note: a save updates it, its
// id kept, the text it said kept as its previous, hosts and tags joined.
func TestSaveUpdatesSameSubject(t *testing.T) {
	s := testStore(t)
	a := mustSave(t, s, Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in CT 132.", Hosts: []string{"192.0.2.50"}})
	if a.Action != "saved" || a.Note.Scope != User {
		t.Fatalf("a host note is the user's: %+v", a)
	}
	b := mustSave(t, s, Note{Kind: "host", Subject: "  CT132   Charades ", Text: "The charades page runs in CT 132 (192.0.2.50); deploy with deploy.sh.", Hosts: []string{"ct132", "192.0.2.50"}, Tags: []string{"deploy"}})
	if b.Action != "updated" || b.Note.ID != a.Note.ID || b.Before != a.Note.Text || b.Different {
		t.Fatalf("updated in place: %+v", b)
	}
	notes := s.Notes(User, "")
	if len(notes) != 1 || notes[0].Previous != a.Note.Text || strings.Join(notes[0].Hosts, ",") != "192.0.2.50,ct132" || notes[0].Tags[0] != "deploy" || notes[0].Updated.IsZero() {
		t.Fatalf("one note: %+v", notes)
	}
	// A project's note of the same subject is a note of its own.
	c := mustSave(t, s, Note{Kind: "project", Subject: "ct132 charades", Text: "This repo deploys to CT 132.", Project: proj})
	if c.Action != "saved" || c.Note.Scope != Project {
		t.Fatalf("another scope: %+v", c)
	}
	// Two different facts under one broad subject: the result says so.
	d := mustSave(t, s, Note{Kind: "host", Subject: "ct132 charades", Text: "Backups of the container go to the NAS every night."})
	if !d.Different || d.Before != b.Note.Text {
		t.Fatalf("a different fact in place of another is said: %+v", d)
	}
}

// An update keeps what it replaced; undo puts it back, and an undo can be
// undone.
func TestSameSubjectKeepsPrevious(t *testing.T) {
	s := testStore(t)
	a := mustSave(t, s, Note{Kind: "decision", Subject: "db", Text: "We use Postgres 16.", Project: proj})
	mustSave(t, s, Note{Kind: "decision", Subject: "db", Text: "We use Postgres 17 since the upgrade.", Project: proj})
	b, _ := os.ReadFile(filepath.Join(s.Root(), proj, a.Note.ID+".md"))
	if !strings.Contains(string(b), `previous: "We use Postgres 16."`) || !strings.Contains(string(b), "subject: db\n") {
		t.Fatalf("the file:\n%s", b)
	}
	// A new Store (another process) reads it the same.
	n := Open(s.Root(), Options{SSHConfig: "-"}).Notes(Project, proj)[0]
	if n.Previous != "We use Postgres 16." || n.Text != "We use Postgres 17 since the upgrade." || n.Kind != "decision" {
		t.Fatalf("read back: %+v", n)
	}
}

func TestUndo(t *testing.T) {
	s := testStore(t)
	a := mustSave(t, s, Note{Kind: "note", Subject: "ports", Text: "The app listens on 3000.", Project: proj})
	if _, err := s.Undo(Project, proj, a.Note.ID); err == nil {
		t.Fatal("nothing to undo yet")
	}
	newText := "The app listens on 4000 now."
	if _, old, err := s.Update(Project, proj, a.Note.ID, Patch{Text: &newText}); err != nil || old != "The app listens on 3000." {
		t.Fatalf("update: %q %v", old, err)
	}
	u, err := s.Undo(Project, proj, a.Note.ID)
	if err != nil || u.Text != "The app listens on 3000." || u.Previous != newText {
		t.Fatalf("undo: %+v %v", u, err)
	}
	if r, _ := s.Undo(Project, proj, a.Note.ID); r.Text != newText {
		t.Fatalf("undo again: %+v", r)
	}
}

// With no subject, a note of the same scope and kind with many of its
// words is named; one with nearly all of them is updated.
func TestSaveSimilarWarns(t *testing.T) {
	s := testStore(t)
	a := mustSave(t, s, Note{Kind: "command", Text: "Run the tests with go test ./... from the repository root folder.", Project: proj})
	b := mustSave(t, s, Note{Kind: "command", Text: "Run the tests with go test -count=1 ./internal/... from the repository root.", Project: proj})
	if b.Action != "saved" || b.Similar == nil || b.Similar.ID != a.Note.ID {
		t.Fatalf("similar is named: %+v", b)
	}
	c := mustSave(t, s, Note{Kind: "note", Text: "Run the tests with go test ./... from the repository root folder.", Project: proj})
	if c.Action != "saved" || c.Similar != nil {
		t.Fatalf("another kind is another note: %+v", c)
	}
}

func TestSaveNearDuplicateUpdates(t *testing.T) {
	s := testStore(t)
	a := mustSave(t, s, Note{Kind: "user", Text: "The user's Proxmox host is 192.0.2.4 and its containers hold the web pages."})
	b := mustSave(t, s, Note{Kind: "user", Text: "The user's Proxmox host is 192.0.2.4; its containers hold the web pages."})
	if b.Action != "updated" || b.Note.ID != a.Note.ID || len(s.Notes(User, "")) != 1 {
		t.Fatalf("nearly the same words update it: %+v", b)
	}
}

func TestSecretRefused(t *testing.T) {
	s := testStore(t)
	for _, n := range []Note{
		{Text: "The root password is hunter2.", Project: proj},
		{Text: "Log in with $KYRO_SECRET_1.", Project: proj},
		{Text: "fine", Subject: "KYRO_SECRET_2", Project: proj},
		{Text: "fine", Hosts: []string{"hunter2"}, Project: proj},
	} {
		if _, err := s.Save(n); !errors.Is(err, ErrSecret) {
			t.Errorf("%+v: %v", n, err)
		}
	}
	if len(s.Notes(Project, proj)) != 0 {
		t.Fatal("nothing kept")
	}
	ok := mustSave(t, s, Note{Text: "Key login as root works on 192.0.2.4.", Project: proj})
	secret := "now it is hunter2"
	if _, _, err := s.Update(Project, proj, ok.Note.ID, Patch{Text: &secret}); !errors.Is(err, ErrSecret) {
		t.Fatalf("an update is checked too: %v", err)
	}
}

func TestTextCap(t *testing.T) {
	s := testStore(t)
	if _, err := s.Save(Note{Text: strings.Repeat("é", 601), Project: proj}); !errors.Is(err, ErrTooLong) {
		t.Fatalf("601 characters: %v", err)
	}
	if _, err := s.Save(Note{Text: strings.Repeat("é", 600), Project: proj}); err != nil {
		t.Fatalf("600 characters (1,200 bytes) fit: %v", err)
	}
}

func TestNotesCap(t *testing.T) {
	c := &clock{at: time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)}
	s := Open(t.TempDir(), Options{Now: c.now, MaxNotes: 3, SSHConfig: "-"})
	for i := 0; i < 3; i++ {
		if _, err := s.Add(Note{Text: fmt.Sprintf("fact number %d about zebras", i), Project: proj}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Save(Note{Text: "a quite unrelated thought on penguins", Project: proj}); !errors.Is(err, ErrFull) {
		t.Fatalf("full: %v", err)
	}
	if _, err := s.Save(Note{Text: "yours are counted apart", Scope: User}); err != nil {
		t.Fatalf("the other scope has room: %v", err)
	}
	// An update of a full scope's note still works.
	if r, err := s.Save(Note{Text: "fact number 2 about zebras", Project: proj}); err != nil || r.Action != "updated" {
		t.Fatalf("update in a full scope: %+v %v", r, err)
	}
}

// Notes older Kyros saved (no front matter) are read as notes of kind note.
func TestOldPlainNotesRead(t *testing.T) {
	s := testStore(t)
	dir := filepath.Join(s.Root(), proj)
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "20261126-141530.md"), []byte("The check command is make test.\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "20261126-141530-2.md"), []byte("---\nnot front matter, a rule\n---\nkept whole\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("not a note"), 0o600)
	notes := s.Notes(Project, proj)
	if len(notes) != 2 {
		t.Fatalf("%+v", notes)
	}
	var plain, rule Note
	for _, n := range notes {
		if n.ID == "20261126-141530" {
			plain = n
		} else {
			rule = n
		}
	}
	if plain.Text != "The check command is make test." || plain.Kind != "note" || plain.Source != "" || plain.Saved.Format(idLayout) != "20261126-141530" || plain.Scope != Project {
		t.Fatalf("plain: %+v", plain)
	}
	if !strings.HasPrefix(rule.Text, "---\nnot front matter") {
		t.Fatalf("a rule is text: %q", rule.Text)
	}
	if r := s.Search(Query{Text: "check command", Project: proj}); len(r) == 0 || r[0].Note.ID != plain.ID {
		t.Fatalf("an old note is found: %+v", r)
	}
}

// Notes are named u-<id> (yours), p-<id> (this project's), p:<slug>/<id>
// (another's); a bare id is this project's.
func TestIDsPrefixed(t *testing.T) {
	s := testStore(t)
	u := mustSave(t, s, Note{Kind: "user", Text: "The user is Daniel."}).Note
	p := mustSave(t, s, Note{Text: "Builds with make.", Project: proj}).Note
	if Ref(u, proj) != "u-"+u.ID || Ref(p, proj) != "p-"+p.ID || Ref(p, "other-00000000") != "p:"+proj+"/"+p.ID {
		t.Fatal(Ref(u, proj), Ref(p, proj), Ref(p, "other-00000000"))
	}
	for ref, want := range map[string]string{
		"u-" + u.ID:                    "user//" + u.ID,
		"[p-" + p.ID + "]":             "project/" + proj + "/" + p.ID,
		p.ID:                           "project/" + proj + "/" + p.ID,
		"p:other-00000000/" + p.ID:     "project/other-00000000/" + p.ID,
		"p:../x/" + p.ID:               "bad",
		"u-../../etc/passwd":           "bad",
		"x":                            "bad",
		"p:user/20261228-120000":       "bad",
		"p:hosts/20261228-120000":      "bad",
		"u-20261228-120000-3":          "user//20261228-120000-3",
		"p-20261228-120000-x":          "bad",
		" u-" + u.ID + " ":             "user//" + u.ID,
		"p:" + proj + "/" + p.ID + "/": "bad",
	} {
		sc, pr, id, ok := ParseRef(ref, proj)
		got := string(sc) + "/" + pr + "/" + id
		if !ok {
			got = "bad"
		}
		if got != want {
			t.Errorf("ParseRef(%q) = %s, want %s", ref, got, want)
		}
	}
	if _, err := s.Forget(Project, proj, "../../etc/passwd"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a path is no id: %v", err)
	}
}

// Moving a note between the user's and a project's keeps it whole.
func TestUpdateMovesScope(t *testing.T) {
	s := testStore(t)
	p := mustSave(t, s, Note{Kind: "user", Scope: Project, Text: "The user's NAS is 192.0.2.9.", Project: proj}).Note
	to := User
	moved, _, err := s.Update(Project, proj, p.ID, Patch{Scope: &to})
	if err != nil || moved.Scope != User || len(s.Notes(Project, proj)) != 0 || len(s.Notes(User, "")) != 1 {
		t.Fatalf("moved: %+v %v", moved, err)
	}
	back := Project
	if m, _, err := s.Update(User, proj, moved.ID, Patch{Scope: &back}); err != nil || m.Project != proj || len(s.Notes(Project, proj)) != 1 {
		t.Fatalf("back: %+v %v", m, err)
	}
}

// Moving a note whose id ends in -n to a scope that holds that id gives
// it the next free id from its base, one memory reads.
func TestUpdateMovesSuffixedID(t *testing.T) {
	s := testStore(t)
	const x = "20261228-120000"
	for _, n := range []Note{
		{ID: x, Scope: User, Kind: "user", Text: "Yours, first."},
		{ID: x + "-2", Scope: User, Kind: "user", Text: "Yours, second."},
		{ID: x, Scope: Project, Project: proj, Kind: "project", Text: "This project's, first."},
		{ID: x + "-2", Scope: Project, Project: proj, Kind: "project", Text: "This project's, second."},
	} {
		dir, _ := dirOf(n.Scope, n.Project)
		os.MkdirAll(filepath.Join(s.Root(), dir), 0o700)
		os.WriteFile(filepath.Join(s.Root(), dir, n.ID+".md"), formatNote(n), 0o600)
	}
	to := Project
	moved, _, err := s.Update(User, proj, x+"-2", Patch{Scope: &to})
	if err != nil || moved.ID != x+"-3" {
		t.Fatalf("moved: %+v %v", moved, err)
	}
	if n := s.Notes(Project, proj); len(n) != 3 || len(s.Notes(User, "")) != 1 {
		t.Fatalf("%d of the project's, %d yours", len(n), len(s.Notes(User, "")))
	}
	if r := s.Search(Query{Text: "Yours, second", Project: proj}); len(r) == 0 || r[0].Note == nil || r[0].Note.ID != x+"-3" {
		t.Fatalf("search: %+v", r)
	}
	if _, err := s.Forget(Project, proj, x+"-3"); err != nil {
		t.Fatalf("forget: %v", err)
	}
}

func TestSearchRanking(t *testing.T) {
	s := testStore(t)
	ct := mustSave(t, s, Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in LXC CT 132 (192.0.2.50) on Proxmox 192.0.2.4.", Hosts: []string{"192.0.2.4", "ct132", "charades"}}).Note
	other := mustSave(t, s, Note{Kind: "host", Subject: "blockwood", Text: "The blockwood game is served from CT 133 (192.0.2.51).", Hosts: []string{"ct133", "192.0.2.51"}}).Note
	deploy := mustSave(t, s, Note{Kind: "project", Text: "deploy.sh needs the pct host key; it pushes the page and reloads nginx.", Project: proj}).Note
	s.Record([]HostUse{{Kind: "pct", User: "root", Address: "192.0.2.4", CT: "132", Via: "192.0.2.4", Remote: "systemctl reload nginx"}},
		Activity{At: time.Date(2026, 12, 28, 12, 5, 0, 0, time.Local), Project: `D:\Projects\charades`, Commands: []string{"pct exec 132 -- systemctl reload nginx"}, OK: true})
	first := func(q string) Hit {
		t.Helper()
		r := s.Search(Query{Text: q, Project: proj})
		if len(r) == 0 {
			t.Fatalf("%q found nothing", q)
		}
		return r[0]
	}
	if h := first("192.0.2.50"); h.Note == nil || h.Note.ID != ct.ID {
		t.Fatalf("an IP: %+v", h)
	}
	if h := first("CT 133"); h.Note == nil || h.Note.ID != other.ID {
		t.Fatalf("CT 133: %+v", h)
	}
	if h := first("lxc 132"); h.Note == nil || h.Note.ID != ct.ID {
		t.Fatalf("LXC 132 is ct132: %+v", h)
	}
	if h := first("charades page"); h.Note == nil || h.Note.ID != ct.ID {
		t.Fatalf("subject words: %+v", h)
	}
	if h := first("deploy nginx"); h.Note == nil || h.Note.ID != deploy.ID {
		t.Fatalf("text words: %+v", h)
	}
	r := s.Search(Query{Text: "ct132", Project: proj})
	machine := false
	for _, h := range r {
		if h.Host != nil && h.Host.CT == "132" {
			machine = true
		}
	}
	if !machine {
		t.Fatalf("the machine is found too: %+v", r)
	}
	if line := SearchLine(Hit{Host: &s.Hosts()[0]}); !strings.Contains(line, "machine 192.0.2.4 CT 132 (root) · first 28 Dec, last 28 Dec 12:05 · used in charades") ||
		!strings.Contains(line, "\n    28 Dec 12:05 charades: pct exec 132 -- systemctl reload nginx") {
		t.Fatalf("the machine's line:\n%s", line)
	}
	if r := s.Search(Query{Text: "penguins"}); len(r) != 0 {
		t.Fatalf("nothing: %+v", r)
	}
	// Deterministic: the same order every time.
	a, b := s.Search(Query{Text: "page", Project: proj}), s.Search(Query{Text: "page", Project: proj})
	for i := range a {
		if HitKey(a[i]) != HitKey(b[i]) {
			t.Fatal("the order changed")
		}
	}
}

func TestSearchAllProjects(t *testing.T) {
	s := testStore(t)
	s.SetFolder("blockwood-00000001", `D:\Projects\blockwood`)
	mine := mustSave(t, s, Note{Text: "Charades deploys with deploy.sh.", Project: proj}).Note
	theirs := mustSave(t, s, Note{Text: "Blockwood deploys with deploy/deploy.sh too.", Project: "blockwood-00000001"}).Note
	if r := s.Search(Query{Text: "deploys", Project: proj}); len(r) != 1 || r[0].Note.ID != mine.ID {
		t.Fatalf("this project's only: %+v", r)
	}
	r := s.Search(Query{Text: "deploys", Project: proj, Scope: All})
	if len(r) != 2 {
		t.Fatalf("every project's: %+v", r)
	}
	for _, h := range r {
		if h.Note.ID == theirs.ID && h.Ref != "p:blockwood-00000001/"+theirs.ID {
			t.Fatalf("labelled with its project: %q", h.Ref)
		}
	}
	if s.Folder("blockwood-00000001") != `D:\Projects\blockwood` || s.Folder(proj) != "" {
		t.Fatal("the folder is written at the first save")
	}
}

// Only strong keys bring notes up: an address, a container, a saved
// subject of two words; a task that stands on its own reads nothing.
func TestRecallStrongKeysOnly(t *testing.T) {
	s := testStore(t)
	mustSave(t, s, Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in LXC CT 132 (192.0.2.50).", Hosts: []string{"192.0.2.50", "ct132"}})
	mustSave(t, s, Note{Kind: "project", Subject: "release checklist", Text: "Tag, build, upload the binaries, then the notes.", Project: proj})
	mustSave(t, s, Note{Kind: "project", Subject: "deploy", Text: "Deploys need the VPN.", Project: proj})
	// Subjects of everyday words only: no key.
	mustSave(t, s, Note{Kind: "project", Subject: "the page", Text: "The page is built with make.", Project: proj})
	mustSave(t, s, Note{Kind: "user", Subject: "dev server", Text: "Start it with npm run dev on port 5173."})
	mustSave(t, s, Note{Kind: "project", Subject: "test suite", Text: "The tests run with go test.", Project: proj})
	for _, msg := range []string{"write hello.py", "deploy the page", "fix the server build", "make the web page faster", "update version 1.2.3.4.5",
		"start the dev server", "run the test suite"} {
		if r := s.Recall(msg, proj, map[string]bool{}); len(r) != 0 {
			t.Errorf("%q recalled %+v", msg, r)
		}
	}
	for msg, want := range map[string]string{
		"ssh to 192.0.2.50 and look":       "192.0.2.50",
		"restart nginx in LXC 132":         "LXC 132",
		"what is on ct132?":                "ct132",
		"go through the Release Checklist": "Release Checklist",
	} {
		r := s.Recall(msg, proj, map[string]bool{})
		if len(r) != 1 || r[0].Why != want {
			t.Errorf("%q: %+v", msg, r)
		}
	}
}

// A one-word subject that is a common word never brings its note up.
func TestCommonWordSubjectNoRecall(t *testing.T) {
	s := testStore(t)
	mustSave(t, s, Note{Subject: "deploy", Text: "Deploys need the VPN.", Project: proj})
	mustSave(t, s, Note{Subject: "nginx", Text: "nginx config lives in /etc/nginx/sites-enabled.", Project: proj})
	mustSave(t, s, Note{Subject: "zigbee2mqtt", Text: "The zigbee bridge runs in docker.", Project: proj})
	if r := s.Recall("deploy it and reload nginx", proj, nil); len(r) != 0 {
		t.Fatalf("common words: %+v", r)
	}
	if r := s.Recall("is zigbee2mqtt up?", proj, nil); len(r) != 1 {
		t.Fatalf("a rare word is a key: %+v", r)
	}
}

func TestRecallSeenOnce(t *testing.T) {
	s := testStore(t)
	mustSave(t, s, Note{Kind: "host", Text: "CT 132 holds the charades page.", Hosts: []string{"ct132"}})
	seen := map[string]bool{}
	if r := s.Recall("look at CT 132", proj, seen); len(r) != 1 {
		t.Fatal(r)
	}
	if r := s.Recall("CT 132 again", proj, seen); len(r) != 0 {
		t.Fatalf("shown once a conversation: %+v", r)
	}
	if r := s.Recall("CT 132 again", proj, map[string]bool{}); len(r) != 1 {
		t.Fatal("a new conversation is shown it again")
	}
}

func TestRecallBudget(t *testing.T) {
	s := testStore(t)
	for i := 0; i < 8; i++ {
		mustSave(t, s, Note{Kind: "host", Subject: fmt.Sprintf("note %d", i), Text: fmt.Sprintf("Fact %d about 192.0.2.50: %s", i, strings.Repeat("words ", 80)), Hosts: []string{"192.0.2.50"}})
	}
	for i := 0; i < 3; i++ {
		s.Record([]HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.50", CT: fmt.Sprint(130 + i)}}, Activity{Commands: []string{"uptime"}})
	}
	s.Record([]HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.50"}}, Activity{Commands: []string{"uptime"}})
	r := s.Recall("check 192.0.2.50", proj, map[string]bool{})
	notes, hosts := 0, 0
	for _, h := range r {
		if h.Note != nil {
			notes++
		} else {
			hosts++
		}
	}
	if notes > 4 || hosts > 2 || len(FormatHits(r, 0)) > 1800 || notes == 0 || hosts == 0 {
		t.Fatalf("%d notes, %d machines, %d bytes", notes, hosts, len(FormatHits(r, 0)))
	}
	// The newest first.
	if r[0].Note.Subject != "note 7" {
		t.Fatalf("newest first: %s", r[0].Note.Subject)
	}
}

// A machine saved under a name with no dot (an ssh alias) is found by it,
// and by its HostName; a machine called by a common word is not found by
// that word in an unrelated request.
func TestRecallDotlessHost(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	os.WriteFile(cfg, []byte("Host pve\n  HostName 192.0.2.4\n  User root\nHost web\n  HostName 192.0.2.80\n"), 0o600)
	s := testStore(t)
	s.o.SSHConfig = cfg
	conf := s.SSH()
	s.Record(ParseHostCommands("ssh pve uptime", conf), Activity{Project: `D:\Projects\charades`, Commands: []string{"uptime"}, OK: true})
	s.Record(ParseHostCommands("ssh web uptime", conf), Activity{Commands: []string{"uptime"}, OK: true})
	r := s.Recall("connect to pve again and check the disks", proj, map[string]bool{})
	if len(r) != 1 || r[0].Host == nil || r[0].Host.Address != "192.0.2.4" || r[0].Why != "pve" {
		t.Fatalf("pve: %+v", r)
	}
	if r := s.Recall("is 192.0.2.4 up?", proj, map[string]bool{}); len(r) != 1 || r[0].Host == nil {
		t.Fatalf("by its HostName: %+v", r)
	}
	if r := s.Recall("make the web page", proj, map[string]bool{}); len(r) != 0 {
		t.Fatalf("a common word alone: %+v", r)
	}
	if r := s.Recall("ssh into web and restart it", proj, map[string]bool{}); len(r) != 1 {
		t.Fatalf("a common word next to ssh: %+v", r)
	}
	if r := s.Recall("log in to root@web", proj, map[string]bool{}); len(r) != 1 {
		t.Fatalf("user@name: %+v", r)
	}
	if r := s.Recall("mail dc@example.com", proj, map[string]bool{}); len(r) != 0 {
		t.Fatalf("an email: %+v", r)
	}
	// A note saved with the alias in its hosts is found by the HostName.
	mustSave(t, s, Note{Kind: "host", Text: "The Proxmox host holds the containers.", Hosts: []string{"pve"}})
	r = s.Recall("ssh root@192.0.2.4", proj, map[string]bool{})
	if len(r) != 2 || r[0].Note == nil {
		t.Fatalf("the alias's note by the address: %+v", r)
	}
}

// ssh pve and ssh root@192.0.2.4 are one machine when ~/.ssh/config says
// pve is 192.0.2.4, with pve among its names.
func TestSSHConfigJoinsAlias(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config"), []byte("# mine\nUser nobody-default\nInclude conf.d/*.conf\nMatch host x\n  HostName 192.0.2.99\nHost pve proxmox\n  HostName 192.0.2.4\n  Port 2222\n  IdentityFile ~/.ssh/id_test\nHost *.lan\n  User admin\n"), 0o600)
	os.MkdirAll(filepath.Join(dir, "conf.d"), 0o700)
	os.WriteFile(filepath.Join(dir, "conf.d", "nas.conf"), []byte("Host nas\n  HostName=192.0.2.9\n  User=dc\n"), 0o600)
	c := ReadSSHConfig(filepath.Join(dir, "config"))
	if hn, user, port, ok := c.Lookup("pve"); !ok || hn != "192.0.2.4" || port != 2222 || user != "nobody-default" {
		t.Fatalf("pve: %q %q %d %v", hn, user, port, ok)
	}
	if hn, user, _, ok := c.Lookup("nas"); !ok || hn != "192.0.2.9" || user != "nobody-default" {
		t.Fatalf("the include (the first value wins, as ssh has it): %q %q %v", hn, user, ok)
	}
	if _, _, _, ok := c.Lookup("box.lan"); ok {
		t.Fatal("a wildcard block names no alias")
	}
	if hn, _, _, _ := c.Lookup("x"); hn == "192.0.2.99" {
		t.Fatal("Match blocks are skipped")
	}
	if ReadSSHConfig(filepath.Join(dir, "none")) != nil {
		t.Fatal("no file, no config")
	}
	s := testStore(t)
	s.Record(ParseHostCommands("ssh pve uptime", c), Activity{Commands: []string{"uptime"}})
	s.Record(ParseHostCommands("ssh -p 2222 root@192.0.2.4 df -h", c), Activity{Commands: []string{"df -h"}})
	hosts := s.Hosts()
	if len(hosts) != 1 || hosts[0].Address != "192.0.2.4" || !containsFold(hosts[0].Aliases, "pve") || hosts[0].Port != 2222 || len(hosts[0].Activity) != 2 {
		t.Fatalf("one machine: %+v", hosts)
	}
	if !c.Same("pve", "root@192.0.2.4") || !SameMachine("CT 132", "lxc132") || !SameMachine("vm 132", "ct132") || SameMachine("ct132", "ct133") {
		t.Fatal("SameMachine")
	}
	if !hosts[0].Is("PVE") || !strings.Contains(hosts[0].Label(), "aka pve") {
		t.Fatalf("its names: %s", hosts[0].Label())
	}
}

func TestHostFileNameIPv6(t *testing.T) {
	s := testStore(t)
	uses := ParseHostCommands("ssh root@[2001:db8::1] uptime", nil)
	if len(uses) != 1 || uses[0].Address != "2001:db8::1" {
		t.Fatalf("%+v", uses)
	}
	if err := s.Record(uses, Activity{Commands: []string{"uptime"}, OK: true}); err != nil {
		t.Fatal(err)
	}
	name := hostFile(HostKey(uses[0]))
	if strings.ContainsAny(name, `:<>"/\|?*`) || !strings.HasPrefix(name, "2001_db8__1-") {
		t.Fatalf("file name %q", name)
	}
	h, ok := Open(s.Root(), Options{SSHConfig: "-"}).Host("2001:db8::1")
	if !ok || h.Key != "2001:db8::1" || h.Users[0] != "root" {
		t.Fatalf("read back: %+v", h)
	}
	if hostFile("a:b") == hostFile("a_b") {
		t.Fatal("two keys, two files")
	}
}

// Two files with one machine's key (a copy Windows Explorer makes,
// "<name> - Copy.json", sorts before the record's own "<name>.json"):
// Host, Hosts, Count, a search, Record and a recall all take the key's own
// file, the one Record writes, though the copy says it was used later, so
// the next turn's work goes on that record and nothing it had is lost;
// with no file of its own, every one of them takes the one used last.
func TestHostCopySameRecord(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	s := Open(root, Options{SSHConfig: "-", Now: func() time.Time { return at }})
	const key = "192.0.2.50"
	if err := s.Record([]HostUse{{Kind: "ssh", User: "root", Address: key, Alias: "newbox"}}, Activity{At: at, Commands: []string{"uptime"}}); err != nil {
		t.Fatal(err)
	}
	own := hostFile(key)
	writeCopy := func(name, alias string, last time.Time) {
		t.Helper()
		h := Host{Key: key, Address: key, Aliases: []string{alias}, First: at, Last: last, Activity: []Activity{{At: last, Commands: []string{"reboot"}}}}
		b, err := json.MarshalIndent(h, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, hostsDir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		delete(s.dirAt, hostsDir) // as 30 s later, or after the folder's time changed
		s.mu.Unlock()
	}
	copyName := strings.TrimSuffix(own, ".json") + " - Copy.json"
	if copyName > own {
		t.Fatalf("%q sorts after %q", copyName, own)
	}
	writeCopy(copyName, "oldbox", at.Add(time.Hour))
	// check: every reader takes the record that goes by want, none the one
	// that goes by not; twenty times, as a map's order changes.
	check := func(want, not string) {
		t.Helper()
		for i := 0; i < 20; i++ {
			if h, ok := s.Host(key); !ok || !h.Is(want) || h.Is(not) {
				t.Fatalf("Host: %+v", h)
			}
			if h, ok := s.Host(want); !ok || h.Key != key {
				t.Fatalf("Host(%q): %+v", want, h)
			}
			if h, ok := s.Host(not); ok {
				t.Fatalf("Host(%q): %+v", not, h)
			}
			if hs := s.Hosts(); len(hs) != 1 || !hs[0].Is(want) || hs[0].Is(not) {
				t.Fatalf("Hosts: %+v", hs)
			}
			if _, _, n := s.Count(""); n != 1 {
				t.Fatalf("Count: %d machines", n)
			}
			if hits := s.Recall("ssh to "+want+" and look", "", map[string]bool{}); len(hits) != 1 || hits[0].Host == nil || !hits[0].Host.Is(want) {
				t.Fatalf("recall of %s: %s", want, FormatHits(hits, 0))
			}
			if hits := s.Recall("ssh to "+not+" and look", "", map[string]bool{}); len(hits) != 0 {
				t.Fatalf("recall of %s: %s", not, FormatHits(hits, 0))
			}
			found := func(name string) bool {
				for _, h := range s.Search(Query{Text: name}) {
					if h.Host != nil && h.Host.Is(name) {
						return true
					}
				}
				return false
			}
			if !found(want) || found(not) {
				t.Fatalf("search: %s %v, %s %v", want, found(want), not, found(not))
			}
		}
	}
	check("newbox", "oldbox")
	// Record reads the record it writes: what the copy holds stays out of it.
	if err := s.Record([]HostUse{{Kind: "ssh", Address: key, Alias: "thirdbox"}}, Activity{At: at.Add(2 * time.Hour), Commands: []string{"df -h"}}); err != nil {
		t.Fatal(err)
	}
	check("thirdbox", "oldbox")
	h, _ := s.Host(key)
	if !h.Is("newbox") || len(h.Activity) != 2 || h.Activity[0].Commands[0] != "uptime" || len(h.Users) != 1 {
		t.Fatalf("the record after a turn: %+v", h)
	}
	// With no file of its own (deleted by hand), the copy used last: here
	// the one that sorts after the other.
	if err := os.Remove(filepath.Join(root, hostsDir, own)); err != nil {
		t.Fatal(err)
	}
	writeCopy(strings.TrimSuffix(own, ".json")+" - Copy (2).json", "olderbox", at.Add(30*time.Minute))
	check("oldbox", "olderbox")
}

// Forgetting a machine deletes every file of its key in hosts/, its own
// and the copies Windows Explorer makes, where the copy left behind became
// its record: back in recall, Host, Hosts, Count and a search. Another
// key's files stay, one named as this key's copy too, and so do a file no
// reader takes and the files outside hosts/.
func TestForgetHostTakesItsCopies(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	s := Open(root, Options{SSHConfig: "-", Now: func() time.Time { return at }})
	const key, other = "192.0.2.50", "192.0.2.51"
	for _, u := range []HostUse{{Kind: "ssh", User: "root", Address: key, Alias: "newbox"}, {Kind: "ssh", User: "root", Address: other, Alias: "keptbox"}} {
		if err := s.Record([]HostUse{u}, Activity{At: at, Commands: []string{"uptime"}}); err != nil {
			t.Fatal(err)
		}
	}
	hosts := filepath.Join(root, hostsDir)
	own, otherOwn := hostFile(key), hostFile(other)
	base := strings.TrimSuffix(own, ".json")
	write := func(path, k, alias string, last time.Time) {
		t.Helper()
		h := Host{Key: k, Address: strings.SplitN(k, "#", 2)[0], Aliases: []string{alias}, First: at, Last: last, Activity: []Activity{{At: last, Commands: []string{"reboot"}}}}
		b, err := json.MarshalIndent(h, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// This key's copies: one used later than its own file, one earlier.
	write(filepath.Join(hosts, base+" - Copy.json"), key, "oldbox", at.Add(time.Hour))
	write(filepath.Join(hosts, base+" - Copy (2).json"), key, "olderbox", at.Add(-time.Hour))
	// What stays: the other key's copy, a file of the other key with this
	// key's copy's name, files no reader takes, files outside hosts/.
	stay := map[string]string{
		filepath.Join(hosts, strings.TrimSuffix(otherOwn, ".json")+" - Copy.json"): other,
		filepath.Join(hosts, base+" - Copy (3).json"):                              other,
		filepath.Join(hosts, own+".bak"):                                           key,
		filepath.Join(hosts, "."+base+" - Copy.json"):                              key,
		filepath.Join(root, own):                                                   key,
		filepath.Join(root, userDir, own):                                          key,
	}
	if err := os.MkdirAll(filepath.Join(root, userDir), 0o700); err != nil {
		t.Fatal(err)
	}
	for p, k := range stay {
		write(p, k, "staybox", at.Add(2*time.Hour))
	}
	s.mu.Lock()
	delete(s.dirAt, hostsDir) // as 30 s later, or after the folder's time changed
	s.mu.Unlock()
	if h, ok := s.Host(key); !ok || !h.Is("newbox") {
		t.Fatalf("before: %+v", h)
	}
	if err := s.ForgetHost(key); err != nil {
		t.Fatal(err)
	}
	// gone: no reader finds the machine by any name its files gave it; the
	// other one is found as before. Twenty times, as a map's order changes;
	// then a store opened afresh, as the next Kyro reads the folder.
	gone := func(s *Store) {
		t.Helper()
		for i := 0; i < 20; i++ {
			for _, name := range []string{key, "newbox", "oldbox", "olderbox"} {
				if h, ok := s.Host(name); ok {
					t.Fatalf("Host(%q) after forgetting: %+v", name, h)
				}
				if hits := s.Recall("ssh to "+name+" and look", "", map[string]bool{}); len(hits) != 0 {
					t.Fatalf("recall of %s after forgetting: %s", name, FormatHits(hits, 0))
				}
				for _, h := range s.Search(Query{Text: name}) {
					if h.Host != nil && (h.Host.Key == key || h.Host.Is(name)) {
						t.Fatalf("search %q after forgetting: %+v", name, *h.Host)
					}
				}
			}
			if hs := s.Hosts(); len(hs) != 1 || hs[0].Key != other {
				t.Fatalf("Hosts after forgetting: %+v", hs)
			}
			if _, _, n := s.Count(""); n != 1 {
				t.Fatalf("Count after forgetting: %d machines", n)
			}
			if h, ok := s.Host("keptbox"); !ok || h.Key != other {
				t.Fatalf("the other machine: %+v", h)
			}
		}
	}
	gone(s)
	gone(Open(root, Options{SSHConfig: "-", Now: func() time.Time { return at }}))
	for _, name := range []string{own, base + " - Copy.json", base + " - Copy (2).json"} {
		if _, err := os.Stat(filepath.Join(hosts, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	stay[filepath.Join(hosts, otherOwn)] = other
	for p := range stay {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was deleted: %v", p, err)
		}
	}
	// Its own file holding no record memory reads goes too, as before; a
	// machine no longer there is an error.
	if err := s.Record([]HostUse{{Kind: "ssh", Address: key}}, Activity{At: at}); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(hosts, base+" - Copy.json"), key, "oldbox", at.Add(time.Hour))
	if err := os.WriteFile(filepath.Join(hosts, own), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.dirAt, hostsDir)
	s.mu.Unlock()
	if h, ok := s.Host(key); !ok || !h.Is("oldbox") {
		t.Fatalf("the copy with its own file unread: %+v", h)
	}
	if err := s.ForgetHost(key); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{own, base + " - Copy.json"} {
		if _, err := os.Stat(filepath.Join(hosts, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	gone(s)
	if err := s.ForgetHost(key); err == nil {
		t.Fatal("a machine forgotten twice: no error")
	}
}

func TestActivityCapAndScrub(t *testing.T) {
	s := testStore(t)
	u := []HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.4"}}
	for i := 0; i < 35; i++ {
		s.Record(u, Activity{Session: fmt.Sprint(i), Commands: []string{"a", "b", "a", "c", "d", "e", "f", strings.Repeat("x", 300)}})
	}
	h, _ := s.Host("192.0.2.4")
	if len(h.Activity) != 30 || h.Activity[29].Session != "34" || len(h.Activity[0].Commands) != 5 || strings.Join(h.Activity[0].Commands, " ") != "a b c d e" {
		t.Fatalf("%d activities, %v", len(h.Activity), h.Activity[0].Commands)
	}
	s.Record(u, Activity{Commands: []string{strings.Repeat("y", 300)}})
	h, _ = s.Host("192.0.2.4")
	if c := h.Activity[29].Commands[0]; len(c) > 160 || !strings.HasSuffix(c, "…") {
		t.Fatalf("cut: %d %q", len(c), c)
	}
	if err := s.ForgetHost("192.0.2.4"); err != nil || len(s.Hosts()) != 0 {
		t.Fatal("forgotten", err)
	}
}

// Two Kyros on one memory save at once: no note lost, no id twice.
func TestConcurrentSaves(t *testing.T) {
	root := t.TempDir()
	a, b := Open(root, Options{SSHConfig: "-"}), Open(root, Options{SSHConfig: "-"})
	var wg sync.WaitGroup
	for k, s := range []*Store{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if _, err := s.Add(Note{Text: fmt.Sprintf("store %d note %d", k, i), Project: proj}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	notes := Open(root, Options{SSHConfig: "-"}).Notes(Project, proj)
	ids := map[string]bool{}
	for _, n := range notes {
		ids[n.ID] = true
	}
	if len(notes) != 100 || len(ids) != 100 {
		t.Fatalf("%d notes, %d ids", len(notes), len(ids))
	}
}

func TestMergeDesktopIntoShared(t *testing.T) {
	desk, code := t.TempDir(), t.TempDir()
	d := Open(desk, Options{SSHConfig: "-"})
	c := Open(code, Options{SSHConfig: "-"})
	same, _ := c.Add(Note{Text: "Both apps know this.", Project: proj})
	d.Add(Note{Text: "Both apps know this.", Project: proj})
	d.Add(Note{Text: "Only Kyro Desktop knew this.", Project: proj})
	d.Add(Note{Kind: "user", Text: "The user is Daniel."})
	d.Record([]HostUse{{Kind: "ssh", Address: "192.0.2.4"}}, Activity{Commands: []string{"uptime"}})
	os.WriteFile(filepath.Join(desk, proj, ".project"), []byte(`D:\Projects\charades`+"\n"), 0o600)
	n, err := Merge(desk, code)
	if err != nil || n != 2 {
		t.Fatalf("%d copied, %v", n, err)
	}
	notes := c.Notes(Project, proj)
	if len(notes) != 2 || len(c.Notes(User, "")) != 1 || len(c.Hosts()) != 1 || c.Folder(proj) != `D:\Projects\charades` {
		t.Fatalf("merged: %+v", notes)
	}
	if _, err := os.Stat(filepath.Join(desk, ".shared")); err != nil {
		t.Fatal("marked shared")
	}
	if len(d.Notes(Project, proj)) != 2 {
		t.Fatal("the originals stay")
	}
	if n, _ := Merge(desk, code); n != 0 {
		t.Fatalf("nothing twice: %d", n)
	}
	_ = same
}

// noteAt writes a plain note (as 0.1.80 and Kyro Desktop 0.1.2 saved
// them) written at mod.
func noteAt(t *testing.T, dir, id, text string, mod time.Time) {
	t.Helper()
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, id+".md")
	if err := os.WriteFile(p, []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// idTime is when a note of that id was saved.
func idTime(id string) time.Time {
	t, _ := time.ParseInLocation(idLayout, id, time.Local)
	return t
}

// Two new notes saved in the same second, one in each app: Kyro Desktop's
// gets the next free id.
func TestMergeIdClash(t *testing.T) {
	desk, code := t.TempDir(), t.TempDir()
	id := "20261201-090000"
	noteAt(t, filepath.Join(code, proj), id, "Kyro Code's note.", idTime(id))
	noteAt(t, filepath.Join(code, proj), id+"-2", "Another of Kyro Code's.", idTime(id))
	noteAt(t, filepath.Join(desk, proj), id, "Kyro Desktop's note.", idTime(id))
	if n, err := Merge(desk, code); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	b, err := os.ReadFile(filepath.Join(code, proj, id+"-3.md"))
	if err != nil || strings.TrimSpace(string(b)) != "Kyro Desktop's note." {
		t.Fatalf("the next free id: %q %v", b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(code, proj, id+".md")); strings.TrimSpace(string(b)) != "Kyro Code's note." {
		t.Fatal("the shared note is untouched")
	}
}

// Kyro Desktop 0.1.2's import copied Kyro Code's notes into its own memory
// (ids and all). Kyro Code changed one and forgot another, and a machine,
// since: the merge brings neither back, writes no second copy of the old
// text, and still brings Kyro Desktop's own notes and machines.
func TestMergeLeavesImportCopies(t *testing.T) {
	desk, code := t.TempDir(), t.TempDir()
	imported := time.Date(2026, 12, 20, 18, 0, 0, 0, time.Local)
	kept, changed, forgot, own := "20261201-100000", "20261201-100500", "20261201-101000", "20261222-090000"
	noteAt(t, filepath.Join(code, proj), kept, "The deploy runs deploy/deploy.sh.", idTime(kept))
	noteAt(t, filepath.Join(code, proj), changed, "The user now prefers American English.", imported.Add(48*time.Hour))
	for id, text := range map[string]string{kept: "The deploy runs deploy/deploy.sh.", changed: "The user prefers British English.", forgot: "The deploy is CT 132 at 10.11.11.50."} {
		noteAt(t, filepath.Join(desk, proj), id, text, imported.Add(time.Second))
	}
	noteAt(t, filepath.Join(desk, proj), own, "Only Kyro Desktop knew this.", idTime(own))
	os.MkdirAll(filepath.Join(desk, hostsDir), 0o700)
	d := Open(desk, Options{SSHConfig: "-"})
	d.Record([]HostUse{{Kind: "ssh", Address: "192.0.2.4"}}, Activity{Commands: []string{"uptime"}})
	d.Record([]HostUse{{Kind: "ssh", Address: "192.0.2.9"}}, Activity{Commands: []string{"uptime"}})
	hosts, _ := os.ReadDir(filepath.Join(desk, hostsDir))
	for _, h := range hosts {
		if strings.Contains(h.Name(), "192.0.2.9") || strings.Contains(h.Name(), "192-0-2-9") {
			p := filepath.Join(desk, hostsDir, h.Name())
			os.Chtimes(p, imported, imported) // a machine copied by the import, forgotten in Kyro Code
		}
	}
	n, err := Merge(desk, code)
	if err != nil || n != 1 {
		t.Fatalf("%d copied, %v", n, err)
	}
	c := Open(code, Options{SSHConfig: "-"})
	var texts []string
	for _, nt := range c.Notes(Project, proj) {
		texts = append(texts, nt.ID+" "+nt.Text)
	}
	got := strings.Join(texts, " | ")
	if strings.Contains(got, "British") || strings.Contains(got, "CT 132") || !strings.Contains(got, "Only Kyro Desktop knew this.") || strings.Contains(got, "-2 ") || len(texts) != 3 {
		t.Fatalf("merged: %s", got)
	}
	if h := c.Hosts(); len(h) != 1 || h[0].Address != "192.0.2.4" {
		t.Fatalf("machines: %+v", h)
	}
}

// Recall looks at every message: with 2,000 notes, 200 machines and 60
// ssh hosts it takes well under 5 ms.
func BenchmarkRecall(b *testing.B) {
	s := benchStore(b)
	for _, c := range recallMessages() {
		b.Run(c.what, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				s.Recall(c.msg, proj, map[string]bool{})
			}
		})
	}
}

// recallMessage is a message TestRecallUnder5ms and BenchmarkRecall time,
// and the share of the walk the index replaced (refRecall) a recall's own
// work on it may take.
type recallMessage struct {
	what, msg string
	share     float64
}

// recallMessages are what TestRecallUnder5ms and BenchmarkRecall time: a
// message, one naming nothing, and a pasted access log of 200 KB with
// thousands of addresses (its first 16 KB and last 4 KB read).
func recallMessages() []recallMessage {
	var log strings.Builder
	for i := 0; log.Len() < 200<<10; i++ {
		fmt.Fprintf(&log, "10.%d.%d.%d - - [28/Dec/2026:10:00:%02d] \"GET /api/items/%d HTTP/1.1\" 200 512\n", i%250, (i/250)%250, i%200, i%60, i)
	}
	return []recallMessage{
		{"a message", "can you look at the charades page on CT 132 again? it is slow since the 192.0.2.50 move", 0.025},
		{"a message naming nothing", "please tidy the README intro and fix the typo in the second paragraph", 0.003},
		{"a 200 KB pasted log", "why does this fail?\n" + log.String(), 0.03},
	}
}

func benchStore(tb testing.TB) *Store {
	root := tb.TempDir()
	// A real ~/.ssh/config of 60 hosts, as a Proxmox user's has.
	var cfg strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&cfg, "Host ct%d box%d\n  HostName 192.0.3.%d\n  User root\n\n", 100+i, i, i)
	}
	sshCfg := filepath.Join(tb.TempDir(), "config")
	os.WriteFile(sshCfg, []byte(cfg.String()), 0o600)
	s := Open(root, Options{SSHConfig: sshCfg, MaxNotes: 5000})
	for i := 0; i < 2000; i++ {
		scope, kind := Project, "project"
		if i%2 == 0 {
			scope, kind = User, "host"
		}
		n := Note{ID: fmt.Sprintf("20261201-%06d", i), Scope: scope, Project: proj, Kind: kind, Subject: fmt.Sprintf("subject %d thing", i),
			Text: fmt.Sprintf("Note %d says the service on 192.0.%d.%d listens on port %d and deploys with make release.", i, i%250, i%200, 3000+i), Hosts: []string{fmt.Sprintf("192.0.%d.%d", i%250, i%200), fmt.Sprintf("ct%d", 100+i%300)}}
		if scope == User {
			n.Project = ""
		}
		dir, _ := dirOf(scope, n.Project)
		os.MkdirAll(filepath.Join(root, dir), 0o700)
		os.WriteFile(filepath.Join(root, dir, n.ID+".md"), formatNote(n), 0o600)
	}
	for i := 0; i < 200; i++ {
		s.Record([]HostUse{{Kind: "ssh", User: "root", Address: fmt.Sprintf("192.0.3.%d", i), CT: fmt.Sprint(100 + i)}}, Activity{Commands: []string{"uptime", "systemctl status nginx"}})
	}
	s.Recall("warm up", proj, nil)
	return s
}

// Recall runs on every message. With 2,000 notes, 200 machines and 60 ssh
// hosts, its index made, a recall is two parts: the check that its index
// is as memory is (recallIndex: with nothing changed, three folders'
// stats, 33 to 40 µs of CPU on Windows here and most of a recall), and its
// own work on the message (the scan, the lookups, the hits: 0.5 to 50 µs).
// Each is held to what it scales with, so neither hides the other and a
// busy computer moves both sides alike. The check: at most three times the
// same three stats made by hand, and a hundredth of a calibration
// (calibWork); it takes 0.9 to 1.1 of them here, 0.8 to 2.0 while every
// CPU strides through memory, and the whole index made again for each
// message, 50 (the count of its makings fails too; TestRecallIndexMadeOnce
// counts them without a clock). The recall's own work: at most the share
// each message has of the recall the index replaced (refRecall, which
// walks every note and machine: 1.1 to 8 ms here), about five times what
// it takes (a message 0.005, one naming nothing 0.0005, the pasted log
// 0.006; 0.010, 0.0003 and 0.007 at most with every CPU striding through
// memory), so its own work ten times slower fails it (0.043, 0.0057 and
// 0.06 to 0.067). Both were timed as one against calibWork before: the
// stats hid a recall's own work ten times slower (a message 0.042 -> 0.108
// of a calibration, under its quarter), and with every CPU striding
// through memory the stats took 0.37 to 0.68 ms and a recall's own work 60
// to 107 µs where calibWork, whose few maps stay in the CPU's caches, took
// only 3 to 4 ms, so a recall came to 0.25 to 0.29 of it at times and
// failed, where the walk it replaced reads memory as the index does. Off
// CI a whole recall stays under 5 ms too. Everything is measured in the
// CPU time this process used (cpuTime), so another program busy on the
// computer does not count against it (the RC round's whole run, by the
// clock against a fixed 20 ms, failed while another job held the CPU at
// 96%), each the best of three rounds, a round of each side in turn so
// both meet the same computer.
func TestRecallUnder5ms(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}
	s := benchStore(t)
	made := recallMadeOf(s)
	// One P while timing: with one for every CPU (32 here), the
	// collector's idle workers count in the process's CPU time, more for
	// work that allocates more: here calibWork took 1.2 to 1.8 ms of CPU
	// against 0.8 to 1.2 by the clock. With one, a round's CPU time is its
	// time by the clock on a computer with nothing else to do.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	// The check: recallIndex with nothing changed, against the stats of
	// the folders it looks at.
	var dirs []string
	for _, d := range []string{userDir, proj, hostsDir} {
		dirs = append(dirs, filepath.Join(s.root, d))
	}
	stats := func() {
		for _, d := range dirs {
			os.Stat(d)
		}
	}
	var ix *recallIndex
	check := func() {
		s.mu.Lock()
		ix = s.recallIndex(proj)
		s.mu.Unlock()
	}
	work := calibWork()
	calib := time.Hour
	for range 3 {
		d, _ := timeRound(work)
		calib = min(calib, d)
	}
	per, three, how := timeAgainst(check, stats)
	t.Logf("the recall's check that its index is as memory is: %v %s a call, %.2f of the three folders' stats (%v; at most 3 and %v)", per, how, float64(per)/float64(three), three, calib/100)
	if per > 3*three+calib/100 {
		t.Errorf("the recall's check takes %v %s, %.2f of the three stats it makes (%v): over 3 and a hundredth of a calibration (%v)", per, how, float64(per)/float64(three), three, calib)
	}
	if ix == nil {
		t.Fatal("no index")
	}
	for _, c := range recallMessages() {
		text := recallText(c.msg)
		own := func() {
			s.mu.Lock()
			ix.recall(text, proj, map[string]bool{})
			s.mu.Unlock()
		}
		per, ref, how := timeAgainst(own, func() { s.refRecall(c.msg, proj, map[string]bool{}) })
		share := float64(per) / float64(ref)
		t.Logf("recall with 2,000 notes, 200 machines and 60 ssh hosts, %s: its own work %v %s a call, %.4f of the walk it replaced (%v; at most %.3f)", c.what, per, how, share, ref, c.share)
		if share > c.share {
			t.Errorf("recall of %s: its own work takes %v %s, %.4f of the walk it replaced (%v): over %.3f", c.what, per, how, share, ref, c.share)
		}
		whole, how := timeRound(func() { s.Recall(c.msg, proj, map[string]bool{}) })
		if os.Getenv("CI") == "" && whole > 5*time.Millisecond {
			t.Errorf("recall of %s takes %v %s, over 5 ms", c.what, whole, how)
		}
	}
	if now := recallMadeOf(s); now != made {
		t.Errorf("the recall's index was made again while nothing changed: %+v, then %+v", made, now)
	}
}

// recallMadeOf is what s's recalls made so far (recallMade).
func recallMadeOf(s *Store) recallMade {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recall.made
}

// timeAgainst is how long f and ref take a call, each the best of three
// rounds (timeRound), a round of each in turn; how is "CPU" or "by the
// clock".
func timeAgainst(f, ref func()) (per, refPer time.Duration, how string) {
	per, refPer = time.Hour, time.Hour
	for round := 0; round < 3; round++ {
		var r, p time.Duration
		r, how = timeRound(ref)
		p, _ = timeRound(f)
		refPer, per = min(refPer, r), min(per, p)
	}
	return per, refPer, how
}

// roundCPU is the least CPU time a timed round takes: Windows counts a
// process's CPU time in steps of 15.6 ms (a clock tick), so a round of 13
// steps is within a thirteenth of what it gives (40 recalls, the round
// before the index, are not one step now).
const roundCPU = 200 * time.Millisecond

// timeRound is the CPU time this process takes for a call of f (cpuTime:
// another program's load does not count against it), over a round of at
// least roundCPU; where that is not known, the time by the clock, over a
// round of at least 50 ms (Windows' clock may move in steps of half a
// millisecond). The time is read after a batch of calls that takes about
// a millisecond, not after each (reading the CPU time costs 0.2 µs, a
// quarter of a recall of a message naming nothing).
func timeRound(f func()) (time.Duration, string) {
	c0, cpu := cpuTime()
	start := time.Now()
	for n, batch := 0, 1; ; {
		b0 := time.Now()
		for range batch {
			f()
		}
		n += batch
		if cpu {
			if c1, _ := cpuTime(); c1-c0 >= roundCPU {
				return (c1 - c0) / time.Duration(n), "CPU"
			}
		} else if took := time.Since(start); took >= 50*time.Millisecond {
			return took / time.Duration(n), "by the clock"
		}
		if time.Since(b0) < time.Millisecond {
			batch *= 2
		}
	}
}

var calibSink int

// calibWork is a fixed piece of work of the kind a recall does (map looks
// and inserts of short strings, case changes, a sort): 0.8 to 1.4 ms of
// CPU on one P (as long by the clock) on the PC TestRecallUnder5ms's
// shares were set on (a Ryzen 9 9950X3D).
func calibWork() func() {
	words := make([]string, 2000)
	for i := range words {
		words[i] = fmt.Sprintf("Box%d.lan 192.0.%d.%d", i, i%250, i%200)
	}
	return func() {
		for rep := 0; rep < calibReps; rep++ {
			m := make(map[string]int, len(words))
			for i, w := range words {
				m[strings.ToLower(w)] = i
			}
			for _, w := range words {
				calibSink += m[strings.ToLower(w)]
			}
			sorted := append([]string(nil), words...)
			sort.Strings(sorted)
			calibSink += len(sorted[0])
		}
	}
}

const calibReps = 3

// A start counts notes by their files' names (nothing read), the same as
// Count; a recall makes no word counts (a search does, once); a long
// paste is read by its start and its end, so a subject at its end is
// still found.
func TestRecallReadsLittle(t *testing.T) {
	s := Open(t.TempDir(), Options{SSHConfig: "-"})
	s.Add(Note{Text: "The charades page runs in CT 132.", Subject: "charades page", Project: proj})
	s.Add(Note{Kind: "user", Text: "The user is Daniel."})
	u, p := s.CountFiles(proj)
	if cu, cp, _ := s.Count(proj); u != cu || p != cp || u+p != 2 {
		t.Fatalf("CountFiles %d %d, Count %d %d", u, p, cu, cp)
	}
	long := strings.Repeat("filler words that name nothing at all\n", 2000) + "and the charades page is slow"
	if hits := s.Recall(long, proj, map[string]bool{}); len(hits) != 1 {
		t.Fatalf("the subject at the end of a long paste: %+v", hits)
	}
	s.mu.Lock()
	for _, e := range s.dirs[proj] {
		if e.wordsMade != nil {
			t.Error("a recall made word counts")
		}
	}
	s.mu.Unlock()
	if r := recallText(long); len(r) > recallHead+recallTail+1 || !strings.HasSuffix(r, "charades page is slow") {
		t.Fatalf("recallText: %d bytes", len(r))
	}
}

// The notes Kyro Code 0.1.80 and Kyro Desktop 0.1.2 saved (plain text) are
// counted once, for the start's one line that says they are no longer read
// in every conversation; notes of this version are not counted.
func TestPlainNotesCountedOnce(t *testing.T) {
	root := t.TempDir()
	s := Open(root, Options{SSHConfig: "-"})
	s.Add(Note{Text: "The charades page runs in CT 132.", Subject: "charades page", Project: proj})
	os.WriteFile(filepath.Join(root, proj, "20261120-101500.md"), []byte("The user wants pnpm, never npm, in this project.\n"), 0o600)
	os.MkdirAll(filepath.Join(root, userDir), 0o700)
	os.WriteFile(filepath.Join(root, userDir, "20261120-101600.md"), []byte("\ufeffThe user prefers British English.\n"), 0o600)
	if n := PlainNotesOnce(root); n != 2 {
		t.Fatalf("plain notes: %d", n)
	}
	if n := PlainNotesOnce(root); n != 0 {
		t.Fatalf("told twice: %d", n)
	}
	if n := PlainNotesOnce(filepath.Join(t.TempDir(), "none")); n != 0 {
		t.Fatalf("no memory: %d", n)
	}
}

// Resolve gives the same answers asked again (it keeps them: a search and
// a machine's recall resolve every machine the notes name, against every
// Host block), and a changed file, read into a new config, gives the new
// ones.
func TestSSHResolveKeepsItsAnswers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	os.WriteFile(path, []byte("Host pve proxmox\n  HostName 192.0.2.4\nHost *.lan\n  User admin\nHost box\n  HostName %h.example.net\n"), 0o600)
	c := ReadSSHConfig(path)
	want := map[string]string{"pve": "192.0.2.4", "PVE": "192.0.2.4", "root@proxmox": "192.0.2.4", "nas.lan": "nas.lan", "192.0.2.50": "192.0.2.50", "box": "box.example.net", "": ""}
	for round := 0; round < 2; round++ {
		for in, out := range want {
			if got := c.Resolve(in); got != out {
				t.Fatalf("round %d: Resolve(%q) = %q, want %q", round, in, got, out)
			}
		}
	}
	var nilCfg *SSHConfig
	if nilCfg.Resolve("pve") != "pve" {
		t.Fatal("no config resolves nothing")
	}
	os.WriteFile(path, []byte("Host pve\n  HostName 192.0.2.40\n"), 0o600)
	if got := ReadSSHConfig(path).Resolve("pve"); got != "192.0.2.40" {
		t.Fatalf("the changed file: %q", got)
	}
	if got := c.Resolve("pve"); got != "192.0.2.4" {
		t.Fatalf("the config read before: %q", got)
	}
	// Many names: it keeps a bounded number, and answers right past it.
	for i := 0; i < resolvedMax+10; i++ {
		c.Resolve(fmt.Sprintf("host-%d", i))
	}
	if len(c.resolved) > resolvedMax || c.Resolve("pve") != "192.0.2.4" {
		t.Fatalf("%d kept, pve %q", len(c.resolved), c.Resolve("pve"))
	}
}
