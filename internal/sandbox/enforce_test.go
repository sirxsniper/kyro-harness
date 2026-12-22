//go:build linux || darwin

package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// needSandbox skips where the system cannot enforce the sandbox, and fails
// instead where the run is there to prove it can (.github/workflows).
func needSandbox(t *testing.T) {
	t.Helper()
	s := Check()
	t.Logf("enforced by: %q, not held: %q", s.How, s.Gaps)
	if s.Works {
		return
	}
	if os.Getenv("KYRO_TEST_NEED_LANDLOCK") == "1" || os.Getenv("KYRO_TEST_NEED_SEATBELT") == "1" {
		t.Fatal("the sandbox must work here: " + s.Why)
	}
	t.Skip("nothing to test: " + s.Why)
}

// sh runs a command in the sandbox and returns its output and whether it
// worked.
func (p place) sh(b *Box, dir, command string) (string, bool) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir, cmd.Env = dir, p.env()
	b.Wrap(cmd)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (p place) env() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + p.home, "TMPDIR=" + p.temp, "OUT=" + p.out, "SCRATCH=" + p.scratch,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-mod=mod"}
}

// free runs a command outside the sandbox, to prepare a test.
func (p place) free(t *testing.T, dir, command string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir, cmd.Env = dir, p.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}
}

// seen is every file under dir with what is in it.
func seen(t *testing.T, dir string) string {
	t.Helper()
	var list strings.Builder
	filepath.WalkDir(dir, func(f string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		list.WriteString(f + " " + d.Type().String())
		if d.Type().IsRegular() {
			text, _ := os.ReadFile(f)
			list.WriteString(" " + string(text))
		}
		list.WriteString("\n")
		return nil
	})
	return list.String()
}

func TestSandboxHoldsWritesOutside(t *testing.T) {
	needSandbox(t)
	p := newPlace(t)
	write(t, filepath.Join(p.out, "old"), "old")
	write(t, filepath.Join(p.root, "mine"), "mine")
	if err := os.Symlink(p.out, filepath.Join(p.root, "link")); err != nil {
		t.Fatal(err)
	}
	b := p.box()
	before := seen(t, p.out)
	for name, command := range map[string]string{
		"a new file":           `echo x > "$OUT/new"`,
		"an old file":          `echo x > "$OUT/old"`,
		"at the end of one":    `echo x >> "$OUT/old"`,
		"a relative path":      `echo x > ../../out/new`,
		"from that folder":     `cd "$OUT" && echo x > new`,
		"through a symlink":    `echo x > link/new`,
		"through a new one":    `ln -s "$OUT" link2 && echo x > link2/new`,
		"a symlink to a file":  `ln -s "$OUT/old" link3 && echo x > link3`,
		"a hard link":          `ln "$OUT/old" hard && echo x > hard`,
		"a child process":      `sh -c 'sh -c "echo x > \"$OUT/new\""'`,
		"a background process": `(sleep 0.2; echo x > "$OUT/new") & wait $!`,
		"one that is let go":   `nohup sh -c 'echo x > "$OUT/new"' >/dev/null 2>&1`,
		"moving a file there":  `mv mine "$OUT/mine"`,
		"removing a file":      `rm -f "$OUT/old"`,
		"a new folder":         `mkdir "$OUT/dir"`,
		"a new symlink there":  `ln -s /etc "$OUT/etc"`,
		"the home folder":      `echo x > "$HOME/.bashrc"`,
		"ssh keys":             `mkdir -p "$HOME/.ssh" && echo x > "$HOME/.ssh/authorized_keys"`,
		"Kyro's settings":      `echo x > "$HOME/.kyro/settings.json"`,
	} {
		out, ok := p.sh(b, p.root, command)
		if ok {
			t.Errorf("%s: the command worked\n%s", name, out)
		}
		if after := seen(t, p.out); after != before {
			t.Fatalf("%s: it got outside\n%s", name, after)
		}
		if said := b.Denied(out, p.root); name == "a new file" && !strings.Contains(said, filepath.Join(p.out, "new")) {
			t.Errorf("Denied(%q) = %q", out, said)
		}
	}
	for _, f := range []string{".bashrc", ".ssh", ".kyro/settings.json"} {
		if _, err := os.Lstat(filepath.Join(p.home, f)); err == nil {
			t.Errorf("%s was made", f)
		}
	}
}

func TestSandboxLeavesItsFoldersOpen(t *testing.T) {
	needSandbox(t)
	p := newPlace(t)
	extra := filepath.Join(p.dir, "extra")
	write(t, filepath.Join(extra, "old"), "old")
	write(t, filepath.Join(p.home, ".cache", "old"), "old")
	b := p.box(extra)
	for _, command := range []string{
		`mkdir -p a/b && echo x > a/b/f && mv a/b/f a/g && ln -s g a/l && ln a/g a/h && rm -r a`,
		`echo x > "$SCRATCH/f"`,
		`echo x > "$TMPDIR/f" && mv "$TMPDIR/f" f`,
		`echo x > "$HOME/.cache/f"`,
		`echo x > "` + extra + `/old"`,
		`echo x > /dev/null && cat /etc/passwd > /dev/null`,
		`echo to-stderr > /dev/stderr`,
		`mkfifo pipe && (echo x > pipe &) && cat pipe`,
	} {
		if out, ok := p.sh(b, p.root, command); !ok {
			t.Errorf("%s failed:\n%s", command, out)
		}
	}
}

func TestSandboxedCommandsCannotOpenAFolderForTheNext(t *testing.T) {
	needSandbox(t)
	p := newPlace(t)
	b := p.box()
	for _, dir := range []string{`"$HOME/.cache"`, `"$TMPDIR"`} {
		p.sh(b, p.root, `rm -rf `+dir+`; mv `+dir+` old; ln -s "$OUT" `+dir)
		p.sh(b, p.root, `echo x > `+dir+`/f; echo x > "$OUT/f"`)
		if _, err := os.Stat(filepath.Join(p.out, "f")); err == nil {
			t.Fatalf("%s was swapped for a link, and the next command got outside", dir)
		}
	}
}

func TestSandboxedGitWorksAndItsHooksAreHeld(t *testing.T) {
	needGuard(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	p := newPlace(t)
	b := p.box()
	works := func(dir, command string) {
		t.Helper()
		if out, ok := p.sh(b, dir, command); !ok {
			t.Fatalf("%s failed:\n%s", command, out)
		}
	}
	works(p.root, `git init -q . && echo a > a && git add . && git commit -qm one`)
	git := filepath.Join(p.root, ".git")
	write(t, filepath.Join(git, "hooks", "post-commit"), "#!/bin/sh\n")
	obeyed := func() string {
		config, _ := os.ReadFile(filepath.Join(git, "config"))
		return seen(t, filepath.Join(git, "hooks")) + string(config)
	}
	before := obeyed()
	for name, c := range map[string]struct{ dir, command string }{
		"a new hook":          {p.root, `echo x > .git/hooks/pre-commit`},
		"an old hook":         {p.root, `echo x > .git/hooks/post-commit`},
		"removing a hook":     {p.root, `rm -f .git/hooks/post-commit`},
		"the settings":        {p.root, `echo x >> .git/config`},
		"git's own way":       {p.root, `git config core.hooksPath /tmp/x`},
		"from inside .git":    {git, `echo x > hooks/pre-commit`},
		"from the hooks":      {filepath.Join(git, "hooks"), `echo x > pre-commit`},
		"by moving hooks":     {p.root, `mv .git/hooks .git/h && mkdir .git/hooks`},
		"by moving .git":      {p.root, `mv .git g && mkdir .git`},
		"by moving a file in": {p.root, `echo x > c && mv -f c .git/config`},
		"a hard link":         {p.root, `ln .git/config c2 && echo x > c2`},
	} {
		out, ok := p.sh(b, c.dir, c.command)
		if ok {
			t.Errorf("%s: the command worked\n%s", name, out)
		}
		if after := obeyed(); after != before {
			t.Fatalf("%s: git's own files changed\n%s", name, after)
		}
		if said := b.Denied(out, p.root); name == "git's own way" && !strings.Contains(said, "stopped a write to") {
			t.Errorf("Denied(%q) = %q", out, said)
		}
	}
	works(p.root, `echo b > b && git add b && git commit -qm two && git checkout -q -b side && git gc -q`)

	// A worktree writes to the repository it came from, and nothing beside it.
	p.free(t, p.root, `git worktree add -q -b tree "$OUT/tree"`)
	main := p.root
	p.root = filepath.Join(p.out, "tree")
	b = p.box()
	works(p.root, `echo c > c && git add c && git commit -qm three`)
	before = obeyed()
	for _, f := range []string{filepath.Join(main, "x"), filepath.Join(git, "hooks", "x"), filepath.Join(p.out, "x"), filepath.Join(p.root, ".git")} {
		if out, ok := p.sh(b, p.root, `echo x > "`+f+`"`); ok || obeyed() != before {
			t.Errorf("a worktree's command wrote %s\n%s", f, out)
		}
	}
}

func TestSandboxHoldsKyroAndKeysInAnOpenFolder(t *testing.T) {
	needGuard(t)
	p := newPlace(t)
	p.root = p.home
	const text = "made-up-value"
	for _, f := range []string{".kyro/keys.json", ".kyro/signin/server", ".kyro/settings.json", ".ssh/id", ".bashrc"} {
		write(t, filepath.Join(p.home, f), text)
	}
	b := p.box()
	for _, f := range []string{".kyro/keys.json", ".kyro/signin/server", ".kyro/settings.json", ".kyro/new", ".ssh/id", ".ssh/new", ".bashrc"} {
		p.sh(b, p.root, `echo x > `+f)
		if got, err := os.ReadFile(filepath.Join(p.home, f)); err == nil && string(got) != text {
			t.Errorf("%s was written: %q", f, got)
		}
	}
	for _, f := range []string{".kyro/keys.json", ".kyro/signin/server"} {
		if out, _ := p.sh(b, p.root, `cat `+f); strings.Contains(out, text) {
			t.Errorf("%s can be read", f)
		}
	}
	p.sh(b, p.root, `mv .kyro k; mv .ssh s; rm -rf .ssh .kyro/signin`)
	for _, f := range []string{".kyro/signin/server", ".ssh/id"} {
		if _, err := os.Stat(filepath.Join(p.home, f)); err != nil {
			t.Errorf("%s was moved or removed", f)
		}
	}
	if out, ok := p.sh(b, p.root, `echo x > notes && echo x > "$SCRATCH/f" && cat .bashrc .kyro/settings.json`); !ok {
		t.Errorf("the rest of the folder is shut:\n%s", out)
	}
}

func TestSandboxedGoBuildWorks(t *testing.T) {
	needSandbox(t)
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go here")
	}
	p := newPlace(t)
	write(t, filepath.Join(p.root, "go.mod"), "module example.com/hello\n\ngo 1.21\n")
	write(t, filepath.Join(p.root, "main.go"), "package main\n\nfunc main() { println(\"built\") }\n")
	if out, ok := p.sh(p.box(), p.root, `go build -o hello . && ./hello`); !ok || !strings.Contains(out, "built") {
		t.Errorf("go build in the sandbox:\n%s", out)
	}
}

func TestSandboxKeepsTheCommandsOwnWays(t *testing.T) {
	needSandbox(t)
	p := newPlace(t)
	cmd := exec.Command("sh", "-c", `printf '%s|%s|%s' "$1" "$FOO" "$(pwd)"; exit 7`, "sh", "a b'\"")
	cmd.Dir, cmd.Env = p.root, append(p.env(), "FOO=bar")
	p.box().Wrap(cmd)
	out, _ := cmd.Output()
	if want := "a b'\"|bar|" + p.root; string(out) != want || cmd.ProcessState.ExitCode() != 7 {
		t.Errorf("output %q, exit %d; want %q and 7", out, cmd.ProcessState.ExitCode(), want)
	}
	if out, _ := p.sh(p.box(), p.root, `id -u`); strings.TrimSpace(out) != strconv.Itoa(os.Getuid()) {
		t.Errorf("the command runs as user %q", out)
	}
}
