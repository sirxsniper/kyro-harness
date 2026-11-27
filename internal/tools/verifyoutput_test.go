package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A passing check shows the last lines it printed, so the model sees the
// result without running it again; the user's secrets stay hidden, and a
// failing check's output is shown as before.
func TestVerifyPassShowsTheLastLines(t *testing.T) {
	env := newEnv(t)
	env.Secrets = NewSecrets()
	if _, kept := env.Secrets.Keep("parola: Bucuresti2026"); len(kept) != 1 {
		t.Fatal("the secret is kept")
	}
	long := strings.Repeat("x", 200)
	env.Checks = []string{
		`printf 'setting up\nRan 111 tests in 0.36s\n\nOK\n\n'`,
		"true",
		"echo " + long,
		"echo the key is Bucuresti2026",
	}
	r := run(t, env, Verify{}, nil)
	if r.IsError {
		t.Fatal(r.Content)
	}
	pass := func(check, rest string) *regexp.Regexp {
		return regexp.MustCompile(`(?m)^PASS  ` + regexp.QuoteMeta(check) + `  \([^)]*\)` + regexp.QuoteMeta(rest) + `$`)
	}
	for _, want := range []*regexp.Regexp{
		pass(env.Checks[0], " · Ran 111 tests in 0.36s · OK"),
		pass("true", ""),
		pass("echo "+long, " · "+strings.Repeat("x", 120)+"…"),
		pass("echo the key is Bucuresti2026", " · the key is $KYRO_SECRET_1"),
	} {
		if !want.MatchString(r.Content) {
			t.Fatalf("missing %s in:\n%s", want, r.Content)
		}
	}
	if strings.Count(r.Content, "Bucuresti2026") != 1 { // only in the command, never in what it printed
		t.Fatalf("the secret is scrubbed from the output:\n%s", r.Content)
	}

	env.Checks = []string{`printf 'first\nsecond\n'; exit 1`}
	r = run(t, env, Verify{}, nil)
	if !r.IsError || !regexp.MustCompile(`(?m)^FAIL  printf 'first\\nsecond\\n'; exit 1  \([^)]*\)\nfirst\nsecond\n`).MatchString(r.Content) {
		t.Fatalf("a failure shows its output as before:\n%s", r.Content)
	}
}

// Checks that arrive as anything but a list are refused, never dropped:
// verify would otherwise pass on the project's checks alone.
func TestChecksMustBeAList(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"touch ran"}
	for _, bad := range []any{"python3 -m unittest -q", map[string]any{"a": "b"}, 3} {
		r := run(t, env, Verify{}, map[string]any{"checks": bad})
		if !r.IsError || r.Content != "checks must be a list of commands, each a string; nothing was run" {
			t.Fatalf("%v: %+v", bad, r)
		}
	}
	if _, err := os.Stat(filepath.Join(env.Root, "ran")); err == nil {
		t.Fatal("nothing runs when the checks are not a list")
	}
	if r := run(t, env, Verify{}, map[string]any{"checks": nil}); r.IsError {
		t.Fatalf("no checks given is fine: %s", r.Content)
	}

	env = newEnv(t)
	env.AutoApprove = true
	wf := WorkflowTool{}
	r := run(t, env, wf, map[string]any{"action": "start", "goal": "g", "checks": "go test ./..."})
	if !r.IsError || !strings.Contains(r.Content, "checks must be a list") || env.State.WorkflowActive() {
		t.Fatalf("start refuses checks that are not a list: %+v", r)
	}
	run(t, env, wf, map[string]any{"action": "start", "goal": "g", "checks": []any{"true"}})
	r = run(t, env, wf, map[string]any{"action": "checks", "checks": "go vet ./...", "reason": "typo"})
	if _, w := env.State.Snapshot(); !r.IsError || !strings.Contains(r.Content, "checks must be a list") || strings.Join(w.Checks, "|") != "true" {
		t.Fatalf("checks refuses a list that is not one: %+v", r)
	}
}

// A changed check script is to be put back with git checkout only when git
// holds it as it was agreed; a script written with the plan is often not
// committed, and git checkout cannot restore it.
func TestChangedCheckScriptGitHint(t *testing.T) {
	script := ".kyro/checks/greeting.sh"
	check := "sh " + script
	setup := func(t *testing.T, repo bool, commit string) *Env {
		t.Helper()
		env := newEnv(t)
		env.AutoApprove = true
		if repo {
			gitIn(t, env.Root, "init", "-q")
			gitIn(t, env.Root, "config", "core.autocrlf", "false") // line ends as written, whatever the user's own git config says
			os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("a\n"), 0o644)
			gitIn(t, env.Root, "add", "a.txt")
			if commit != "" {
				os.MkdirAll(filepath.Join(env.Root, ".kyro", "checks"), 0o755)
				os.WriteFile(filepath.Join(env.Root, script), []byte(commit), 0o644)
				gitIn(t, env.Root, "add", script)
			}
			gitIn(t, env.Root, "commit", "-q", "-m", "one")
		}
		run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{check}})
		os.MkdirAll(filepath.Join(env.Root, ".kyro", "checks"), 0o755)
		os.WriteFile(filepath.Join(env.Root, script), []byte("true\n"), 0o644) // as agreed with the plan
		toBuildWith(t, env, "# P\n## Checks\n- `"+check+"`: it works\n")
		os.WriteFile(filepath.Join(env.Root, script), []byte("exit 0\n"), 0o644) // changed behind the plan's back
		return env
	}
	for _, c := range []struct {
		name   string
		repo   bool
		commit string
		hint   bool
	}{
		{"no repository", false, "", false},
		{"untracked", true, "", false},
		{"committed as agreed", true, "true\n", true},
		{"committed otherwise", true, "false\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := setup(t, c.repo, c.commit)
			r := run(t, env, Verify{}, nil)
			if !r.IsError || !strings.Contains(r.Content, script+" changed since the checks were agreed with the plan: put it back as it was") {
				t.Fatalf("a changed script fails: %s", r.Content)
			}
			if got := strings.Contains(r.Content, "(git checkout -- "+script+")"); got != c.hint {
				t.Fatalf("git hint %v, want %v: %s", got, c.hint, r.Content)
			}
			// A step agent may not write the script back: it is told the
			// way back only where git has it as agreed.
			step := *env
			step.Sub = "builder"
			r = run(t, &step, Verify{}, nil)
			back := "if you changed it, put it back with git checkout -- " + script + ", else say in your report that it changed and how."
			if got := strings.Contains(r.Content, back); got != c.hint || !strings.Contains(r.Content, "so it proves nothing: ") || strings.Contains(r.Content, "put it back as it was") {
				t.Fatalf("a step agent's way back %v, want %v: %s", got, c.hint, r.Content)
			}
		})
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}
