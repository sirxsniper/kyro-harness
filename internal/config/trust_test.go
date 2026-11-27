package config

import (
	"os"
	"strings"
	"testing"
)

// withCaseless tries the Windows rule (case does not matter) on any system.
func withCaseless(t *testing.T, on bool) {
	t.Helper()
	was := caseless
	caseless = on
	t.Cleanup(func() { caseless = was })
}

// On Windows a folder is the same whatever the case it is written in: trust,
// the project's slug and the home folder check agree on that.
func TestFolderCaseOnWindows(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	withCaseless(t, true)
	if err := Trust("/Code/App"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/code/app", "/CODE/APP/src", "/Code/App/"} {
		if !IsTrusted(p) {
			t.Errorf("%s is not trusted", p)
		}
	}
	if IsTrusted("/code/other") {
		t.Fatal("another folder is trusted")
	}
	Trust("/code/app") // the same folder again: one entry
	if l := TrustedFolders(); len(l) != 1 {
		t.Fatalf("trusted = %q", l)
	}
	if err := Untrust("/CODE/App"); err != nil || IsTrusted("/Code/App") {
		t.Fatalf("still trusted after untrust: %v", err)
	}
	if ProjectSlug(`C:\Code\app`) != ProjectSlug(`c:\code\APP`) {
		t.Fatal("slugs differ by case")
	}
	if ProjectSlug(`C:\Code\app`) == ProjectSlug(`C:\Code\app2`) {
		t.Fatal("two folders share a slug")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	if RiskyRoot(strings.ToUpper(home)) == "" && strings.ToUpper(home) != home {
		t.Fatal("the home folder in capitals is not recognised")
	}
}

// Elsewhere case matters, and slugs stay what earlier versions made.
func TestFolderCaseElsewhere(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	withCaseless(t, false)
	Trust("/Code/App")
	if !IsTrusted("/Code/App/src") || IsTrusted("/code/app") {
		t.Fatal("trust must follow the case here")
	}
	if ProjectSlug("/home/me/App") == ProjectSlug("/home/me/app") {
		t.Fatal("two folders share a slug")
	}
	// sha256("/home/me/kyro") starts 409a8583, as in every earlier version.
	if got := ProjectSlug("/home/me/kyro"); got != "kyro-409a8583" {
		t.Fatalf("the slug of an existing project changed: %q", got)
	}
}

// Moving to case-free slugs keeps a project's sessions, memory and
// approvals made by an earlier version.
func TestMoveProjectData(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	withCaseless(t, true)
	root := `C:\Code\App`
	old := slugOf(root)
	os.MkdirAll(Path("sessions", old), 0o700)
	os.WriteFile(Path("sessions", old, "a.jsonl"), []byte("{}\n"), 0o600)
	os.MkdirAll(Path("memory", old), 0o700)
	os.MkdirAll(Path("approvals"), 0o700)
	os.WriteFile(Path("approvals", old+".json"), []byte("{}"), 0o600)
	MoveProjectData(root)
	now := ProjectSlug(root)
	if now == old {
		t.Fatal("the slug did not change")
	}
	for _, p := range []string{Path("sessions", now, "a.jsonl"), Path("memory", now), Path("approvals", now+".json")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("not moved: %v", err)
		}
	}
	// Opened later as c:\code\app: the data is found under the same slug.
	if ProjectSlug(`c:\code\app`) != now {
		t.Fatal("another case, another slug")
	}
	MoveProjectData(`c:\code\app`) // nothing left to move; nothing breaks
	if entries, _ := os.ReadDir(Path("sessions")); len(entries) != 1 {
		t.Fatalf("sessions folders: %v", entries)
	}
}
