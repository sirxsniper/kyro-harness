package skillimport

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// testEnv gives a test its own Kyro home, a project folder, git with no
// user or system settings, and an engine on them.
type testEnv struct {
	t       *testing.T
	home    string // KYRO_HOME
	user    string // a fake user folder (other apps' skills)
	project string
	s       *config.Settings
	e       *Engine
	out     []string
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	env := &testEnv{t: t, home: t.TempDir(), user: t.TempDir(), project: t.TempDir()}
	t.Setenv("KYRO_HOME", env.home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	env.s = s
	env.e = New(Options{Settings: s, UserDir: filepath.Join(env.home, "plugins"), ProjectDir: config.ProjectPluginsDir,
		Trusted: config.IsTrusted, Home: env.user, Out: func(kind, text string) { env.out = append(env.out, kind+": "+text) }})
	return env
}

func (env *testEnv) said() string { return strings.Join(env.out, "\n") }

// add runs an install with an asker.
func (env *testEnv) add(r Request, a Asker) (Result, error) {
	env.t.Helper()
	if r.Root == "" {
		r.Root = env.project
	}
	if !r.Model {
		r.UserGave = true
	}
	return env.e.Add(context.Background(), r, a)
}

// plugins is the user's plugins folder.
func (env *testEnv) plugins() string { return filepath.Join(env.home, "plugins") }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeAll(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, text := range files {
		write(t, filepath.Join(root, filepath.FromSlash(p)), text)
	}
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRepo makes a git repository holding files, on branch main.
func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	writeAll(t, repo, files)
	run(t, repo, "init", "-q", "-b", "main")
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", "first")
	return repo
}

func commitAll(t *testing.T, repo, msg string) string {
	t.Helper()
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", msg)
	return run(t, repo, "rev-parse", "HEAD")
}

func skillMD(name, desc, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body + "\n"
}

// asker answers from a list (an index per Choose, a bool per Confirm, the
// rows per ChooseMany) and counts the questions.
type asker struct {
	choose  []int
	confirm []bool
	many    [][]int
	asked   int
	titles  []string
	details []string
	options [][]string
	err     error
}

func (a *asker) Confirm(title, detail, yes, no string) (bool, error) {
	a.asked++
	a.titles, a.details = append(a.titles, title), append(a.details, detail)
	if a.err != nil {
		return false, a.err
	}
	if len(a.confirm) == 0 {
		return true, nil
	}
	v := a.confirm[0]
	a.confirm = a.confirm[1:]
	return v, nil
}

func (a *asker) Choose(title, detail string, options []string) (int, error) {
	a.asked++
	a.titles, a.details, a.options = append(a.titles, title), append(a.details, detail), append(a.options, options)
	if a.err != nil {
		return len(options) - 1, a.err
	}
	if len(a.choose) == 0 {
		return 0, nil
	}
	v := a.choose[0]
	a.choose = a.choose[1:]
	return v, nil
}

func (a *asker) ChooseMany(title, detail string, items []Item) ([]int, error) {
	a.asked++
	a.titles = append(a.titles, title)
	if a.err != nil {
		return nil, a.err
	}
	if len(a.many) == 0 {
		return []int{0}, nil
	}
	v := a.many[0]
	a.many = a.many[1:]
	return v, nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// leftovers are the quarantine folders left in a plugins folder.
func leftovers(dir string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".add-") {
			out = append(out, e.Name())
		}
	}
	return out
}
