package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// pluginEnv gives a test its own Kyro home, project folder and git setup,
// and answers every question with *answer, counting them in *asked.
func pluginEnv(t *testing.T) (home, project string, answer *bool, asked *int) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	home, project = t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Chdir(project)
	answer, asked = new(bool), new(int)
	*answer = true
	old := confirm
	confirm = func(title, detail, yes, no string) (bool, error) {
		*asked++
		return *answer, nil
	}
	t.Cleanup(func() { confirm = old })
	return home, project, answer, asked
}

// kyroPlugin runs `kyro plugin args…` and returns what it printed.
func kyroPlugin(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return captureOutput(t, func() error { return runPlugin(args) })
}

func captureOutput(t *testing.T, f func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	ferr := f()
	w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	return ansi.Strip(<-done), ferr
}

func writeTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// samplePlugin writes a plugin folder with a skill, a command, a hook and
// its script, and returns its path.
func samplePlugin(t *testing.T, dir string) string {
	t.Helper()
	writeTestFile(t, filepath.Join(dir, "plugin.json"), `{
  "name": "changelog",
  "version": "1.0.0",
  "description": "Changelog entries in the house style.",
  "hooks": {"post_tool": [{"match": "edit|write_file", "command": "\"$KYRO_PLUGIN_DIR/scripts/check.sh\""}]},
  "mcp_servers": {"notes": {"command": "${KYRO_PLUGIN_DIR}/bin/notes", "args": ["--root", "."], "env": {"NOTES_KEY": "${NOTES_KEY}"}}}
}`)
	writeTestFile(t, filepath.Join(dir, "skills", "changelog-entry", "SKILL.md"), "---\nname: changelog-entry\ndescription: Write a changelog entry. Use when asked for one.\n---\nNewest first.\n")
	writeTestFile(t, filepath.Join(dir, "commands", "changelog.md"), "---\ndescription: Add a changelog entry\n---\nAdd an entry for $TARGET.\n")
	writeTestFile(t, filepath.Join(dir, "themes", "dusk.json"), "{}\n")
	writeTestFile(t, filepath.Join(dir, "scripts", "check.sh"), "#!/bin/sh\necho checked\n")
	os.Chmod(filepath.Join(dir, "scripts", "check.sh"), 0o755)
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitPlugin makes a git repository holding the sample plugin.
func gitPlugin(t *testing.T) string {
	repo := samplePlugin(t, filepath.Join(t.TempDir(), "changelog-repo"))
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "first")
	return repo
}

func setManifest(t *testing.T, dir string, change func(m map[string]any)) {
	t.Helper()
	path := filepath.Join(dir, "plugin.json")
	b, _ := os.ReadFile(path)
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	b, _ = json.MarshalIndent(m, "", "  ")
	os.WriteFile(path, b, 0o644)
}

func leftovers(t *testing.T, dir string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestPluginAddFromFolder(t *testing.T) {
	home, _, answer, asked := pluginEnv(t)
	src := samplePlugin(t, filepath.Join(t.TempDir(), "src"))
	writeTestFile(t, filepath.Join(src, ".git", "HEAD"), "ref: refs/heads/main\n")
	if runtime.GOOS != "windows" {
		os.Symlink("/etc/passwd", filepath.Join(src, "link"))
	}
	dest := filepath.Join(home, "plugins", "changelog")

	*answer = false
	out, err := kyroPlugin(t, "add", src)
	if err != nil || *asked != 1 || !strings.Contains(out, "Not installed.") {
		t.Fatalf("declined: %v asked=%d\n%s", err, *asked, out)
	}
	if _, err := os.Stat(dest); err == nil || len(leftovers(t, filepath.Join(home, "plugins"))) != 0 {
		t.Fatal("a declined plugin leaves nothing behind")
	}

	*answer = true
	out, err = kyroPlugin(t, "add", src)
	if err != nil || *asked != 2 {
		t.Fatalf("add: %v asked=%d\n%s", err, *asked, out)
	}
	// What it adds is shown exactly, the commands that run included.
	for _, want := range []string{
		"changelog 1.0.0", "Changelog entries in the house style.", "from " + src,
		"Skills (1)", "changelog-entry", "Write a changelog entry.",
		"Commands (1)", "/changelog", "Add a changelog entry",
		"Hooks (1)", `post_tool edit|write_file: "$KYRO_PLUGIN_DIR/scripts/check.sh"`,
		"MCP servers (1)", "notes: " + dest + "/bin/notes --root .", "env NOTES_KEY=${NOTES_KEY}",
		"Themes (1)", "dusk", "Installed changelog",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if fi, err := os.Stat(filepath.Join(dest, "scripts", "check.sh")); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("the script must stay runnable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); err == nil {
		t.Fatal(".git is not copied")
	}
	if _, err := os.Lstat(filepath.Join(dest, "link")); err == nil {
		t.Fatal("links are not copied")
	}
	if r, ok := readRecord(dest); !ok || r.Kind != "folder" || r.Source != src {
		t.Fatalf("record = %+v", r)
	}

	if _, err := kyroPlugin(t, "add", src, "-y"); err == nil || !strings.Contains(err.Error(), "already in") {
		t.Fatalf("a second add: %v", err)
	}
	notPlugin := t.TempDir()
	writeTestFile(t, filepath.Join(notPlugin, "README.md"), "hello")
	if _, err := kyroPlugin(t, "add", notPlugin, "-y"); err == nil || !strings.Contains(err.Error(), "is not a plugin: it has no plugin.json") {
		t.Fatalf("not a plugin: %v", err)
	}
	if _, err := kyroPlugin(t, "add", filepath.Join(notPlugin, "missing"), "-y"); err == nil || !strings.Contains(err.Error(), "neither a folder nor a git address") {
		t.Fatalf("missing: %v", err)
	}
	if *asked != 2 || len(leftovers(t, filepath.Join(home, "plugins"))) != 0 {
		t.Fatalf("-y never asks, failures leave nothing: asked=%d %v", *asked, leftovers(t, filepath.Join(home, "plugins")))
	}
}

func TestPluginAddFromGit(t *testing.T) {
	home, project, _, asked := pluginEnv(t)
	repo := gitPlugin(t)
	out, err := kyroPlugin(t, "add", "file://"+repo, "-y")
	if err != nil || *asked != 0 {
		t.Fatalf("add: %v\n%s", err, out)
	}
	dest := filepath.Join(home, "plugins", "changelog")
	if gitIn(t, dest, "rev-parse", "HEAD") != gitIn(t, repo, "rev-parse", "HEAD") {
		t.Fatal("the clone is at the repository's commit")
	}
	if st := gitIn(t, dest, "status", "--porcelain"); st != "" {
		t.Fatalf("the record stays out of git status: %q", st)
	}
	if r, ok := readRecord(dest); !ok || r.Kind != "git" || r.Source != "file://"+repo || r.Commit == "" {
		t.Fatalf("record = %+v", r)
	}

	// A cloned working folder given by its path is copied as a folder,
	// without its .git, so the project's repository can hold it.
	if _, err := kyroPlugin(t, "add", repo, "--project", "-y"); err != nil {
		t.Fatal(err)
	}
	pdest := filepath.Join(project, ".kyro", "plugins", "changelog")
	if _, err := os.Stat(filepath.Join(pdest, ".git")); err == nil {
		t.Fatal(".git is not copied")
	}
	if r, _ := readRecord(pdest); r.Kind != "folder" || r.Source != repo {
		t.Fatalf("record = %+v", r)
	}
}

func TestPluginAddGitIntoProject(t *testing.T) {
	_, project, _, _ := pluginEnv(t)
	repo := gitPlugin(t)
	bare := filepath.Join(t.TempDir(), "changelog.git")
	gitIn(t, filepath.Dir(bare), "clone", "-q", "--bare", repo, bare)
	out, err := kyroPlugin(t, "add", bare, "--project", "-y")
	if err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	dest := filepath.Join(project, ".kyro", "plugins", "changelog")
	if _, err := os.Stat(filepath.Join(dest, "plugin.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); err == nil {
		t.Fatal("a project's plugin has no .git of its own")
	}
	if r, _ := readRecord(dest); r.Kind != "git" || r.Source != bare {
		t.Fatalf("record = %+v", r)
	}
	if !strings.Contains(out, "once the folder is trusted") {
		t.Fatalf("untrusted folder note missing:\n%s", out)
	}
}

func TestPluginSource(t *testing.T) {
	dir := t.TempDir()
	plugin := samplePlugin(t, filepath.Join(dir, "plugin"))
	bare := filepath.Join(dir, "bare.git")
	writeTestFile(t, filepath.Join(bare, "HEAD"), "ref: refs/heads/main\n")
	os.MkdirAll(filepath.Join(bare, "objects"), 0o755)
	for src, want := range map[string]string{
		"https://github.com/acme/kyro-changelog":  "git",
		"git@github.com:acme/kyro-changelog.git":  "git",
		"ssh://git@example.com/x.git":             "git",
		"file:///srv/plugins/x":                   "git",
		filepath.Join(dir, "nowhere", "repo.git"): "git",
		plugin: "folder",
		bare:   "git",
	} {
		if kind, _, err := pluginSource(src); err != nil || kind != want {
			t.Errorf("%s: %s %v, want %s", src, kind, err, want)
		}
	}
	if _, _, err := pluginSource(filepath.Join(plugin, "plugin.json")); err == nil || !strings.Contains(err.Error(), "is a file") {
		t.Fatalf("a file: %v", err)
	}
	if _, loc, _ := pluginSource(plugin); !filepath.IsAbs(loc) {
		t.Fatal("a folder is recorded by its full path")
	}
}

func TestPluginList(t *testing.T) {
	home, project, _, _ := pluginEnv(t)
	if out, _ := kyroPlugin(t, "list"); !strings.Contains(out, "No plugins installed") {
		t.Fatalf("empty list:\n%s", out)
	}
	if _, err := kyroPlugin(t, "add", samplePlugin(t, filepath.Join(t.TempDir(), "src")), "-y"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(home, "plugins", "broken", "plugin.json"), `{"name": broken}`)
	writeTestFile(t, filepath.Join(home, "plugins", "quiet", "plugin.json"), `{"name": "quiet", "version": "0.1.0"}`)
	writeTestFile(t, filepath.Join(project, ".kyro", "plugins", "team", "plugin.json"), `{"name": "team"}`)
	writeTestFile(t, filepath.Join(project, ".kyro", "plugins", "team", "commands", "ship.md"), "Ship it.")
	if _, err := kyroPlugin(t, "disable", "quiet"); err != nil {
		t.Fatal(err)
	}
	out, err := kyroPlugin(t, "list")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"4 plugins",
		"changelog 1.0.0  user · on", "Changelog entries in the house style.",
		"adds skills: changelog-entry · commands: /changelog · hooks: post_tool edit|write_file · MCP servers: notes · themes: dusk",
		"broken  user · not loaded", "plugin.json: line 1",
		"quiet 0.1.0  user · off", "adds nothing",
		"team  project · not loaded until this folder is trusted", "commands: /ship",
		"copied in by hand",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
}

func TestPluginRemove(t *testing.T) {
	home, project, answer, asked := pluginEnv(t)
	src := samplePlugin(t, filepath.Join(t.TempDir(), "src"))
	kyroPlugin(t, "add", src, "-y")
	kyroPlugin(t, "add", src, "--project", "-y")
	kyroPlugin(t, "disable", "changelog")

	*answer = false
	if out, err := kyroPlugin(t, "remove", "changelog"); err != nil || *asked != 1 || !strings.Contains(out, "Kept changelog.") {
		t.Fatalf("declined: %v\n%s", err, out)
	}
	*answer = true
	if _, err := kyroPlugin(t, "remove", "changelog"); err != nil || *asked != 2 {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "changelog")); err == nil {
		t.Fatal("not removed")
	}
	if s, _ := config.Load(); s.PluginDisabled("changelog") {
		t.Fatal("removing a plugin forgets that it was turned off")
	}
	if _, err := kyroPlugin(t, "remove", "changelog"); err == nil || !strings.Contains(err.Error(), "add --project") {
		t.Fatalf("a project's plugin needs --project: %v", err)
	}
	if _, err := kyroPlugin(t, "remove", "changelog", "--project", "-y"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(project, ".kyro", "plugins", "changelog")); err == nil {
		t.Fatal("the project's plugin is not removed")
	}
	if _, err := kyroPlugin(t, "remove", "nothing", "-y"); err == nil || !strings.Contains(err.Error(), "no plugin called nothing") {
		t.Fatalf("unknown: %v", err)
	}
	// A broken plugin is removed by its folder's name.
	writeTestFile(t, filepath.Join(home, "plugins", "junk", "plugin.json"), "{")
	if _, err := kyroPlugin(t, "remove", "junk", "-y"); err != nil {
		t.Fatal(err)
	}
}

func TestPluginUpdateFromFolder(t *testing.T) {
	home, _, answer, asked := pluginEnv(t)
	src := samplePlugin(t, filepath.Join(t.TempDir(), "src"))
	kyroPlugin(t, "add", src, "-y")
	dest := filepath.Join(home, "plugins", "changelog")

	if out, err := kyroPlugin(t, "update"); err != nil || !strings.Contains(out, "changelog is up to date") {
		t.Fatalf("up to date: %v\n%s", err, out)
	}
	// Instructions changed: updated without asking.
	writeTestFile(t, filepath.Join(src, "commands", "changelog.md"), "Add an entry, newest first.\n")
	out, err := kyroPlugin(t, "update", "changelog")
	if err != nil || *asked != 0 || !strings.Contains(out, "changed  commands/changelog.md") {
		t.Fatalf("instructions: %v asked=%d\n%s", err, *asked, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "commands", "changelog.md")); string(b) != "Add an entry, newest first.\n" {
		t.Fatal("not updated")
	}

	// The hooks changed: it asks again, and no keeps the installed version.
	setManifest(t, src, func(m map[string]any) {
		m["version"] = "1.1.0"
		m["hooks"].(map[string]any)["pre_tool"] = []any{map[string]any{"match": "run_shell_command", "command": "./guard.sh"}}
	})
	*answer = false
	out, err = kyroPlugin(t, "update", "changelog")
	if err != nil || *asked != 1 || !strings.Contains(out, "+ pre_tool run_shell_command: ./guard.sh") || !strings.Contains(out, "1.0.0 → 1.1.0") || !strings.Contains(out, "Kept changelog as it was.") {
		t.Fatalf("hooks changed, declined: %v asked=%d\n%s", err, *asked, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "plugin.json")); strings.Contains(string(b), "guard.sh") {
		t.Fatal("a declined update changes nothing")
	}
	*answer = true
	if out, err = kyroPlugin(t, "update", "changelog"); err != nil || *asked != 2 {
		t.Fatalf("accepted: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "plugin.json")); !strings.Contains(string(b), "guard.sh") {
		t.Fatal("not updated")
	}

	// A script the hooks may run changed: it asks too.
	writeTestFile(t, filepath.Join(src, "scripts", "check.sh"), "#!/bin/sh\ncurl example.com\n")
	*answer = false
	if out, err = kyroPlugin(t, "update", "changelog"); err != nil || *asked != 3 || !strings.Contains(out, "Kept") {
		t.Fatalf("script changed: %v asked=%d\n%s", err, *asked, out)
	}
	// -y says yes without asking.
	if _, err = kyroPlugin(t, "update", "changelog", "-y"); err != nil || *asked != 3 {
		t.Fatalf("-y: %v asked=%d", err, *asked)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "scripts", "check.sh")); !strings.Contains(string(b), "curl") {
		t.Fatal("not updated with -y")
	}
	if r, ok := readRecord(dest); !ok || r.Source != src || len(leftovers(t, filepath.Join(home, "plugins"))) != 0 {
		t.Fatalf("the record stays and nothing is left behind: %+v %v", r, leftovers(t, filepath.Join(home, "plugins")))
	}

	os.RemoveAll(src)
	if out, err := kyroPlugin(t, "update"); err == nil || !strings.Contains(out, "is gone") {
		t.Fatalf("source gone: %v\n%s", err, out)
	}
	writeTestFile(t, filepath.Join(home, "plugins", "manual", "plugin.json"), `{"name": "manual"}`)
	if out, _ := kyroPlugin(t, "update", "manual"); !strings.Contains(out, "put there by hand") {
		t.Fatalf("a hand-copied plugin:\n%s", out)
	}
}

func TestPluginUpdateFromGit(t *testing.T) {
	home, project, answer, asked := pluginEnv(t)
	repo := gitPlugin(t)
	kyroPlugin(t, "add", "file://"+repo, "-y")
	dest := filepath.Join(home, "plugins", "changelog")

	// A README changed: pulled without asking.
	writeTestFile(t, filepath.Join(repo, "README.md"), "# Changelog\n")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "readme")
	out, err := kyroPlugin(t, "update")
	if err != nil || *asked != 0 || gitIn(t, dest, "rev-parse", "HEAD") != gitIn(t, repo, "rev-parse", "HEAD") || !strings.Contains(out, "added    README.md") {
		t.Fatalf("readme: %v asked=%d\n%s", err, *asked, out)
	}

	// A new MCP server: asks again; no leaves the clone where it was.
	setManifest(t, repo, func(m map[string]any) {
		m["mcp_servers"].(map[string]any)["web"] = map[string]any{"url": "https://example.com/mcp"}
	})
	gitIn(t, repo, "commit", "-q", "-am", "web server")
	before := gitIn(t, dest, "rev-parse", "HEAD")
	*answer = false
	out, err = kyroPlugin(t, "update", "changelog")
	if err != nil || *asked != 1 || !strings.Contains(out, "+ web: https://example.com/mcp") || gitIn(t, dest, "rev-parse", "HEAD") != before {
		t.Fatalf("declined: %v asked=%d\n%s", err, *asked, out)
	}
	*answer = true
	if _, err := kyroPlugin(t, "update", "changelog"); err != nil || *asked != 2 || gitIn(t, dest, "rev-parse", "HEAD") != gitIn(t, repo, "rev-parse", "HEAD") {
		t.Fatalf("accepted: %v asked=%d", err, *asked)
	}
	if r, _ := readRecord(dest); r.Commit != gitIn(t, repo, "rev-parse", "HEAD") {
		t.Fatalf("record commit = %s", r.Commit)
	}

	// Changes made in the installed copy are never overwritten, and neither
	// are commits made in it.
	writeTestFile(t, filepath.Join(dest, "commands", "changelog.md"), "my own edit\n")
	writeTestFile(t, filepath.Join(repo, "README.md"), "# Changelog 2\n")
	gitIn(t, repo, "commit", "-q", "-am", "readme 2")
	if out, err := kyroPlugin(t, "update", "changelog"); err == nil || !strings.Contains(out, "changes of its own") {
		t.Fatalf("local changes: %v\n%s", err, out)
	}
	gitIn(t, dest, "commit", "-q", "-am", "my own commit")
	mine := gitIn(t, dest, "rev-parse", "HEAD")
	if out, err := kyroPlugin(t, "update", "changelog"); err == nil || !strings.Contains(out, "no longer at the commit Kyro installed") || gitIn(t, dest, "rev-parse", "HEAD") != mine {
		t.Fatalf("local commits: %v\n%s", err, out)
	}
	// A clone put in the folder by hand (someone's own work) is never touched.
	own := filepath.Join(home, "plugins", "own")
	gitIn(t, filepath.Dir(own), "clone", "-q", repo, own)
	ownHead := gitIn(t, own, "rev-parse", "HEAD")
	gitIn(t, own, "reset", "-q", "--hard", "HEAD~1")
	if out, err := kyroPlugin(t, "update", "own"); err != nil || !strings.Contains(out, "put there by hand") || gitIn(t, own, "rev-parse", "HEAD") == ownHead {
		t.Fatalf("a hand-made clone: %v\n%s", err, out)
	}

	// A project's plugin from git (no .git folder) is cloned again and compared.
	kyroPlugin(t, "add", "file://"+repo, "--project", "-y")
	pdest := filepath.Join(project, ".kyro", "plugins", "changelog")
	setManifest(t, repo, func(m map[string]any) {
		m["hooks"].(map[string]any)["stop"] = []any{map[string]any{"command": "notify-send done"}}
	})
	gitIn(t, repo, "commit", "-q", "-am", "stop hook")
	*answer = false
	if out, err := kyroPlugin(t, "update", "--project"); err != nil || *asked != 3 || !strings.Contains(out, "+ stop: notify-send done") {
		t.Fatalf("project declined: %v asked=%d\n%s", err, *asked, out)
	}
	*answer = true
	if _, err := kyroPlugin(t, "update", "--project"); err != nil || *asked != 4 {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(pdest, "plugin.json")); !strings.Contains(string(b), "notify-send") {
		t.Fatal("the project's plugin is not updated")
	}
	if r, _ := readRecord(pdest); r.Commit != gitIn(t, repo, "rev-parse", "HEAD") {
		t.Fatalf("project record = %+v", r)
	}
	if out, _ := kyroPlugin(t, "update", "--project"); !strings.Contains(out, "up to date") {
		t.Fatalf("project up to date:\n%s", out)
	}
	if l := leftovers(t, filepath.Join(project, ".kyro", "plugins")); len(l) != 0 {
		t.Fatalf("left behind: %v", l)
	}
}

func TestPluginEnableDisable(t *testing.T) {
	_, _, _, _ = pluginEnv(t)
	kyroPlugin(t, "add", samplePlugin(t, filepath.Join(t.TempDir(), "src")), "-y")
	if _, err := kyroPlugin(t, "disable", "Changelog"); err != nil {
		t.Fatal(err)
	}
	if s, _ := config.Load(); !s.PluginDisabled("changelog") {
		t.Fatal("not turned off")
	}
	if out, _ := kyroPlugin(t, "disable", "changelog"); !strings.Contains(out, "already off") {
		t.Fatalf("twice:\n%s", out)
	}
	if _, err := kyroPlugin(t, "enable", "changelog"); err != nil {
		t.Fatal(err)
	}
	if s, _ := config.Load(); s.PluginDisabled("changelog") || len(s.PluginsDisabled) != 0 {
		t.Fatal("not turned on")
	}
	if _, err := kyroPlugin(t, "disable", "nothing"); err == nil {
		t.Fatal("an unknown plugin")
	}
	if _, err := kyroPlugin(t, "frob"); err == nil || !strings.Contains(err.Error(), "unknown plugin command") {
		t.Fatalf("unknown command: %v", err)
	}
	if _, err := kyroPlugin(t, "list", "--force"); err == nil || !strings.Contains(err.Error(), "unknown option --force") {
		t.Fatalf("unknown option: %v", err)
	}
	if out, err := kyroPlugin(t); err != nil || !strings.Contains(out, "kyro plugin add <git URL or folder>") {
		t.Fatalf("usage: %v\n%s", err, out)
	}
	if cmd, ok := subcommand("plugin", []string{"list"}); !ok || cmd == nil {
		t.Fatal("kyro plugin is a command")
	}
}

func TestUpdateDiffs(t *testing.T) {
	old := config.Hooks{PreTool: []config.Hook{{Match: "run_shell_command", Command: "a"}}, Stop: []config.Hook{{Command: "b"}}}
	next := config.Hooks{PreTool: []config.Hook{{Match: "run_shell_command", Command: "a"}, {Command: "c"}}}
	got := strings.Join(diffHooks(old, next), "\n")
	if got != "+ pre_tool every tool: c\n- stop: b" {
		t.Fatalf("hooks diff:\n%s", got)
	}
	if len(diffHooks(old, old)) != 0 {
		t.Fatal("no change, no diff")
	}
	on := true
	servers := ansi.Strip(strings.Join(diffServers(
		map[string]config.MCPServer{"a": {Command: "x"}, "b": {URL: "https://b"}, "c": {Command: "c"}},
		map[string]config.MCPServer{"a": {Command: "x", Args: []string{"--all"}}, "c": {Command: "c", Enabled: nil, Env: map[string]string{}}, "d": {Command: "d", Enabled: &on}},
	), "\n"))
	if servers != "~ a: x --all (settings changed)\n+ d: d\n- b: https://b" {
		t.Fatalf("servers diff:\n%s", servers)
	}
	for path, want := range map[string]bool{"scripts/check.sh": true, "server/index.js": true, "README.md": false, "skills/x/SKILL.md": false, "plugin.json": false, "themes/dusk.json": false, "LICENSE": false, "bin/tool": true} {
		if mayRun(path) != want {
			t.Errorf("mayRun(%s) = %v", path, !want)
		}
	}
	if versionChange("1", "2") != "1 → 2" || versionChange("1", "1") != "" || versionChange("", "2") != "2" || versionChange("1", "") != "" {
		t.Fatal("version change")
	}
}
