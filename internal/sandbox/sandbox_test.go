package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// place is a project with a home, a scratch folder, a temporary folder and
// an outside of its own, so nothing real is written.
type place struct{ dir, root, home, kyro, scratch, temp, out string }

func newPlace(t *testing.T) place {
	t.Helper()
	for _, v := range []string{"GOPATH", "GOCACHE", "GOMODCACHE", "XDG_CACHE_HOME", "CARGO_HOME", "GRADLE_USER_HOME", "npm_config_cache", "DENO_DIR", "PIP_CACHE_DIR", "UV_CACHE_DIR"} {
		t.Setenv(v, "")
	}
	d := realPath(t.TempDir())
	p := place{dir: d, root: filepath.Join(d, "work", "proj"), home: filepath.Join(d, "home"), temp: filepath.Join(d, "temp"), out: filepath.Join(d, "out")}
	p.kyro = filepath.Join(p.home, ".kyro")
	p.scratch = filepath.Join(p.kyro, "tmp", "proj")
	for _, f := range []string{p.root, p.scratch, p.temp, p.out} {
		if err := os.MkdirAll(f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func (p place) box(extra ...string) *Box {
	return New(Options{Root: p.root, Scratch: p.scratch, KyroHome: p.kyro, Home: p.home, Extra: extra, Temps: []string{p.temp}})
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPolicyOpensTheProjectAndNotKyro(t *testing.T) {
	p := newPlace(t)
	write(t, filepath.Join(p.root, ".git", "config"), "")
	b := p.box()
	pol := b.policy()
	for f, want := range map[string]bool{
		filepath.Join(p.root, "a", "b"):              true,
		filepath.Join(p.root, ".git", "index.lock"):  true,
		filepath.Join(p.root, ".git", "hooks", "x"):  false,
		filepath.Join(p.root, ".git", "config"):      false,
		filepath.Join(p.scratch, "x"):                true,
		filepath.Join(p.temp, "x"):                   true,
		filepath.Join(p.kyro, "settings.json"):       false,
		filepath.Join(p.home, "x"):                   false,
		filepath.Join(p.home, ".ssh", "id"):          false,
		filepath.Join(p.dir, "work", "proj2", "f"):   false,
		filepath.Join(p.dir, "work", "proj", "..x"):  true,
		filepath.Join(p.out, "x"):                    false,
		filepath.Join(p.home, "go", "bin", "gopls"):  false,
		filepath.Join(p.home, ".cargo", "bin", "rg"): false,
	} {
		if got := pol.allows(f); got != want {
			t.Errorf("allows(%s) = %v, want %v", f, got, want)
		}
	}
	if !slices.Contains(pol.Pins, filepath.Join(p.root, ".git")) {
		t.Errorf(".git could be moved away: pins %q", pol.Pins)
	}
}

func TestPolicyWithTheHomeFolderAsProject(t *testing.T) {
	p := newPlace(t)
	p.root = p.home
	write(t, filepath.Join(p.home, ".bashrc"), "")
	write(t, filepath.Join(p.home, ".ssh", "id"), "")
	b := p.box()
	pol := b.policy()
	for f, want := range map[string]bool{
		filepath.Join(p.home, "notes.txt"):     true,
		filepath.Join(p.home, ".bashrc"):       false,
		filepath.Join(p.home, ".ssh", "id"):    false,
		filepath.Join(p.kyro, "settings.json"): false,
		filepath.Join(p.scratch, "x"):          true,
	} {
		if got := pol.allows(f); got != want {
			t.Errorf("allows(%s) = %v, want %v", f, got, want)
		}
	}
	if !slices.Contains(pol.Open, p.scratch) {
		t.Errorf("the scratch folder is not open again: %q", pol.Open)
	}
	if said := strings.Join(b.Notes(), " "); !guardsMissing && !strings.Contains(said, "home folder") {
		t.Errorf("nothing says what is not held: %q", said)
	}
}

func TestExtraFoldersThatOpenTooMuchAreLeftOut(t *testing.T) {
	p := newPlace(t)
	write(t, filepath.Join(p.home, "notes", "a"), "")
	write(t, filepath.Join(p.home, ".ssh", "id"), "")
	b := p.box("~/notes", p.home, "~", p.dir, p.kyro, "~/.ssh", "relative", filepath.Join(p.dir, "gone"), " ")
	pol := b.policy()
	if !pol.allows(filepath.Join(p.home, "notes", "b")) {
		t.Error("the user's folder is not open")
	}
	for _, f := range []string{filepath.Join(p.home, "x"), filepath.Join(p.kyro, "settings.json"), filepath.Join(p.home, ".ssh", "id"), filepath.Join(p.out, "x")} {
		if pol.allows(f) {
			t.Errorf("%s is open", f)
		}
	}
	if len(b.Notes()) != 7 {
		t.Errorf("notes: %q", b.Notes())
	}
}

func TestAGitFileIsNotTakenAtItsWord(t *testing.T) {
	p := newPlace(t)
	// Another repository, with a worktree that is not this project.
	other := filepath.Join(p.out, ".git")
	own := filepath.Join(other, "worktrees", "w")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(p.out, "w", ".git")+"\n")
	link := filepath.Join(p.root, ".git")
	write(t, link, "gitdir: "+own+"\n")
	pol := p.box().policy()
	if pol.allows(filepath.Join(other, "HEAD")) {
		t.Fatal("a .git file opened a repository that does not know this project")
	}
	// Once that worktree points back, it is the project's.
	write(t, filepath.Join(own, "gitdir"), link+"\n")
	pol = p.box().policy()
	if !pol.allows(filepath.Join(other, "HEAD")) {
		t.Error("the worktree's shared git folder is not open")
	}
	for _, f := range []string{filepath.Join(other, "hooks", "post-commit"), link, filepath.Join(p.out, "x")} {
		if pol.allows(f) {
			t.Errorf("%s is open", f)
		}
	}
	write(t, link, "gitdir: "+p.home+"\n")
	if pol = p.box().policy(); pol.allows(filepath.Join(p.home, "x")) {
		t.Error("a .git file opened the home folder")
	}
}

func TestASubmodulesHooksAreHeld(t *testing.T) {
	p := newPlace(t)
	for _, f := range []string{"modules/libs/a/hooks/x", "modules/libs/a/config", "modules/libs/a/objects/config"} {
		write(t, filepath.Join(p.root, ".git", filepath.FromSlash(f)), "")
	}
	pol := p.box().policy()
	in := func(f string) string {
		return filepath.Join(p.root, ".git", "modules", "libs", "a", filepath.FromSlash(f))
	}
	if pol.allows(in("hooks/x")) || pol.allows(in("config")) || !pol.allows(in("index")) {
		t.Errorf("protected: %q", pol.Protect)
	}
}

func TestProfileNeverHoldsAPath(t *testing.T) {
	evil := `/w/a")) (allow file-write* (subpath "/`
	text, params := profile(policy{Write: []string{evil, "/w/k/tmp"}, Protect: []string{"/w/k"}, Pins: []string{"/w"}, Hide: []string{"/w/k/keys.json"}})
	if strings.Contains(text, "/w") {
		t.Errorf("a path is in the profile:\n%s", text)
	}
	if !slices.Contains(params, "P2="+evil) {
		t.Errorf("parameters: %q", params)
	}
	// The folder in the protected one comes after it, so it is open again.
	shut, open := strings.Index(text, `(deny file-write* (subpath (param "P0")))`), strings.Index(text, `(allow file-write* (subpath (param "P1")))`)
	if shut < 0 || open < shut {
		t.Errorf("rules in the wrong order:\n%s", text)
	}
}

func TestDeniedNamesThePath(t *testing.T) {
	p := newPlace(t)
	b := p.box()
	target := filepath.Join(p.out, "x")
	for name, c := range map[string]struct{ output, want string }{
		"quoted":        {"touch: cannot touch '" + target + "': Permission denied", "stopped a write to " + target},
		"read-only":     {"error: '" + target + "': Read-only file system", "stopped a write to " + target},
		"relative":      {"touch: cannot touch '../../out/x': Permission denied", "stopped a write to " + target},
		"allowed":       {"sh: '" + filepath.Join(p.root, "x") + "': Permission denied", ""},
		"no path":       {"error: Operation not permitted", "may have stopped"},
		"ssh":           {"git@github.com: Permission denied (publickey).", ""},
		"another error": {"no such file: " + target, ""},
		"sudo":          {`sudo: The "no new privileges" flag is set, which prevents sudo from running as root.`, "stopped sudo"},
	} {
		if got := b.denied(c.output, p.root); c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if runtime.GOOS != "windows" {
		if got := b.denied("sh: line 1: "+target+": Permission denied", p.root); !strings.Contains(got, target) {
			t.Errorf("a shell's line: %q", got)
		}
	}
}

func TestStatusNeverPretends(t *testing.T) {
	for _, c := range []struct {
		on         bool
		s          Support
		kind, want string
	}{
		{true, Support{Works: true, How: "Landlock version 6"}, "ok", "sandbox: on (Landlock version 6)"},
		{true, Support{Works: true, How: "Landlock version 2", Gaps: []string{"one", "two"}}, "warn", "not held on this computer: one; two"},
		{true, Support{Why: "Windows is not covered yet"}, "warn", "nothing is enforced on this computer: Windows is not covered yet"},
		{false, Support{Works: true, How: "sandbox-exec"}, "dim", "can enforce it"},
		{false, Support{Why: "no Landlock"}, "dim", "could not enforce it: no Landlock"},
	} {
		if kind, line := status(c.on, c.s); kind != c.kind || !strings.Contains(line, c.want) {
			t.Errorf("status(%v, %+v) = %s %q", c.on, c.s, kind, line)
		}
	}
	if s := Check(); !s.Works && s.Why == "" || s.Works && s.How == "" {
		t.Errorf("Check says nothing: %+v", s)
	}
	if runtime.GOOS == "windows" && Check().Works {
		t.Error("Windows is said to be covered")
	}
}

// A command may write in a cache folder, so it can put a link in place of
// one inside it: that must not open where the link leads.
func TestPolicyDoesNotFollowACommandsLink(t *testing.T) {
	p := newPlace(t)
	inner := filepath.Join(p.home, ".cache", "go-build")
	t.Setenv("GOCACHE", inner)
	temp := filepath.Join(p.temp, "mine")
	b := New(Options{Root: p.root, Scratch: p.scratch, KyroHome: p.kyro, Home: p.home, Temps: []string{temp, p.temp + string(filepath.Separator)}})
	for _, f := range []string{inner, temp} {
		if err := os.MkdirAll(f, 0o755); err != nil {
			t.Fatal(err)
		}
		if pol := b.policy(); !pol.allows(filepath.Join(f, "x")) {
			t.Errorf("%s is shut", f)
		}
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(p.out, f); err != nil {
			t.Skipf("no links here: %v", err)
		}
		if pol := b.policy(); pol.allows(filepath.Join(p.out, "x")) {
			t.Errorf("a link at %s opens where it leads", f)
		}
	}

	// The user's own link, in a folder no command writes to, is followed.
	p = newPlace(t)
	if err := os.Symlink(p.out, filepath.Join(p.home, ".cache")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if pol := p.box().policy(); !pol.allows(filepath.Join(p.out, "x")) {
		t.Error("a cache folder the user moved elsewhere is shut")
	}
}
