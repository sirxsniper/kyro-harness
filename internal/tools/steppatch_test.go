package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// A secrets file the workflow adds, changes or removes is named in the
// patch with what happened to it, and its contents, old or new, are not
// there. A template keeps its contents.
func TestWorkflowPatchNamesSecretsFilesOnly(t *testing.T) {
	root := gitProject(t, map[string]string{
		"app.py":                 "import os\n",
		"config/.env":            "DB_PASSWORD=old-Pa55word\n",
		"deploy/.env.production": "OLD_KEY=sk_old_0123456789\n",
		".env.example":           "STRIPE_SECRET_KEY=\n",
	})
	env := diffEnv(t, root)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Take payments"})
	write(t, root, ".env", "STRIPE_SECRET_KEY=sk_live_51HxQabcdefSECRET\n")
	write(t, root, "app.py", "import os\nkey = os.environ[\"STRIPE_SECRET_KEY\"]\n")
	write(t, root, "config/.env", "DB_PASSWORD=new-Pa55word\n")
	write(t, root, ".env.example", "STRIPE_SECRET_KEY=\nDEBUG=0\n")
	os.Remove(filepath.Join(root, "deploy/.env.production"))
	os.MkdirAll(filepath.Join(root, "certs"), 0o755)
	write(t, root, "certs/server.key", "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n")
	brief := workflowBrief(context.Background(), env)
	if !strings.Contains(brief, ", 6 files, +2 −0. Read it with read_file.") {
		t.Fatalf("every file counts, a secret's lines do not:\n%s", brief)
	}
	p := patchIn(t, brief)
	for _, want := range []string{
		"diff --git a/.env b/.env\n(a secrets file: added, contents left out)\n",
		"diff --git a/config/.env b/config/.env\n(a secrets file: changed, contents left out)\n",
		"diff --git a/deploy/.env.production b/deploy/.env.production\n(a secrets file: removed, contents left out)\n",
		"diff --git a/certs/server.key b/certs/server.key\n(a secrets file: added, contents left out)\n",
		"+key = os.environ[\"STRIPE_SECRET_KEY\"]\n",
		"diff --git a/.env.example b/.env.example\n",
		"+DEBUG=0\n",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("%q is not in:\n%s", want, p)
		}
	}
	for _, secret := range []string{"sk_live_51HxQabcdefSECRET", "Pa55word", "sk_old_0123456789", "MIIEvQIBADANBgkq", "PRIVATE KEY"} {
		if strings.Contains(p, secret) {
			t.Fatalf("%q reached the patch:\n%s", secret, p)
		}
	}
	if strings.Count(p, "\nindex ") != 2 {
		t.Fatalf("a secrets file keeps no blob ids:\n%s", p)
	}
}

// A rule the user always allows during a workflow is saved by Kyro, not
// made by the workflow: neither the rules file nor the line Kyro adds to
// .gitignore for it is in the patch, in a folder that is not a repository
// or in one that is.
func TestWorkflowPatchLeavesOutTheLocalRules(t *testing.T) {
	t.Run("no repository", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "tags.py", "a\n")
		env := diffEnv(t, root)
		run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"})
		if err := config.AddProjectAllow(root, "Bash(npm test)"); err != nil {
			t.Fatal(err)
		}
		if b := workflowBrief(context.Background(), env); !strings.Contains(b, "- This workflow has changed nothing yet.\n") {
			t.Fatalf("a saved rule is not the change:\n%s", b)
		}
		write(t, root, "tags.py", "a\nb\n")
		brief := workflowBrief(context.Background(), env)
		if !strings.Contains(brief, ", 1 file, +1 −0. Read it with read_file.") {
			t.Fatalf("%s", brief)
		}
		if p := patchIn(t, brief); strings.Contains(p, "settings.local.json") || !strings.Contains(p, "diff --git a/tags.py b/tags.py") {
			t.Fatalf("%s", p)
		}
	})
	t.Run("repository", func(t *testing.T) {
		root := gitProject(t, map[string]string{"tags.py": "a\n"})
		env := diffEnv(t, root)
		run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"})
		write(t, root, "tags.py", "a\nb\n")
		if err := config.AddProjectAllow(root, "Bash(npm test)"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(root, ".gitignore")); string(b) != ".kyro/settings.local.json\n" {
			t.Fatalf("Kyro lists the rules file in .gitignore: %q", b)
		}
		brief := workflowBrief(context.Background(), env)
		if !strings.Contains(brief, ", 1 file, +1 −0. Read it with read_file.") {
			t.Fatalf("%s", brief)
		}
		if p := patchIn(t, brief); strings.Contains(p, "settings.local.json") || strings.Contains(p, ".gitignore") {
			t.Fatalf("%s", p)
		}
		// The workflow's own line in .gitignore is its change.
		write(t, root, ".gitignore", ".kyro/settings.local.json\ndist/\n")
		brief = workflowBrief(context.Background(), env)
		if !strings.Contains(brief, ", 2 files, +2 −0. Read it with read_file.") {
			t.Fatalf("%s", brief)
		}
		if p := patchIn(t, brief); !strings.Contains(p, "--- /dev/null\n+++ b/.gitignore\n@@ -0,0 +1 @@\n+dist/\n") || strings.Contains(p, "settings.local.json") {
			t.Fatalf("%s", p)
		}
	})
	t.Run("repository, .gitignore with no final newline", func(t *testing.T) {
		root := gitProject(t, map[string]string{"tags.py": "a\n", ".gitignore": "node_modules"})
		env := diffEnv(t, root)
		run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"})
		write(t, root, "tags.py", "a\nb\n")
		if err := config.AddProjectAllow(root, "Bash(npm test)"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(root, ".gitignore")); string(b) != "node_modules\n.kyro/settings.local.json\n" {
			t.Fatalf("Kyro ends the last line before its own: %q", b)
		}
		brief := workflowBrief(context.Background(), env)
		if !strings.Contains(brief, ", 1 file, +1 −0. Read it with read_file.") {
			t.Fatalf("the newline Kyro added is not the change:\n%s", brief)
		}
		if p := patchIn(t, brief); strings.Contains(p, "settings.local.json") || strings.Contains(p, ".gitignore") {
			t.Fatalf("%s", p)
		}
		// A line the workflow adds after Kyro's needs that newline.
		write(t, root, ".gitignore", "node_modules\n.kyro/settings.local.json\ndist/\n")
		brief = workflowBrief(context.Background(), env)
		if !strings.Contains(brief, ", 2 files, +3 −1. Read it with read_file.") {
			t.Fatalf("%s", brief)
		}
		want := "@@ -1 +1,2 @@\n-node_modules\n\\ No newline at end of file\n+node_modules\n+dist/\n"
		if p := patchIn(t, brief); !strings.Contains(p, want) || strings.Contains(p, "settings.local.json") {
			t.Fatalf("%s", p)
		}
	})
}

// Taking Kyro's .gitignore line out leaves a patch that applies and gives
// the file as it would be without that line, hunk counts and all; a part
// with nothing else in it goes.
func TestDropAddedLine(t *testing.T) {
	var long []string
	for _, w := range strings.Fields("a b c d e f g h i j k l m n o p q r s t u v w x y") {
		long = append(long, w+"/")
	}
	join := func(ls ...string) string {
		if len(ls) == 0 {
			return ""
		}
		return strings.Join(ls, "\n") + "\n"
	}
	ins := func(ls []string, at int, l string) []string {
		return append(append(append([]string{}, ls[:at]...), l), ls[at:]...)
	}
	entry := localRulesFile
	edited := append([]string{}, long...)
	edited[20] = "U/"
	edited = ins(edited, 2, "dist/")
	far := append([]string{}, long...)
	far[1] = "B/"
	for _, c := range []struct {
		name               string
		old, with, without string // "-" for no file
		empty              bool
		// near says the line shares a hunk with another change: the hunk
		// may keep more lines around the change than git would write.
		near bool
	}{
		{name: "beside other changes", old: join(long...), with: join(ins(edited, 12, entry)...), without: join(edited...)},
		{name: "after the last line", old: join(long...), with: join(append(append([]string{}, edited...), entry)...), without: join(edited...), near: true},
		{name: "first in the file", old: join(long...), with: join(ins(edited, 0, entry)...), without: join(edited...)},
		{name: "in place of a line", old: "a/\n", with: join(entry), without: ""},
		{name: "beside a new line", old: "-", with: join("dist/", entry), without: join("dist/")},
		{name: "alone", old: join(long...), with: join(append(append([]string{}, long...), entry)...), empty: true},
		{name: "alone in a new file", old: "-", with: join(entry), empty: true},
		// Kyro adds a newline to a last line that has none before its own.
		{name: "after a last line with no newline", old: "a/\nb/", with: join("a/", "b/", entry), empty: true},
		{name: "after a last line with no newline, the line before it changed", old: "a/\nb/\nc/", with: join("a/", "B/", "c/", entry), without: "a/\nB/\nc/"},
		{name: "after a last line with no newline, a change near it", old: "a/\nb/\nc/\nd/\ne/", with: join("a/", "B/", "c/", "d/", "e/", entry), without: "a/\nB/\nc/\nd/\ne/"},
		{name: "after a last line with no newline, a change far from it", old: strings.Join(long, "\n"), with: join(append(append([]string{}, far...), entry)...), without: strings.Join(far, "\n")},
		{name: "after a last line with no newline, a line added after it", old: "a/\nb/", with: join("a/", "b/", entry, "dist/"), without: join("a/", "b/", "dist/")},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			s := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
			if !s.Available() {
				t.Skip("git not installed")
			}
			gi := filepath.Join(root, ".gitignore")
			if c.old != "-" {
				os.WriteFile(gi, []byte(c.old), 0o644)
			}
			base := s.Tree()
			os.WriteFile(gi, []byte(c.with), 0o644)
			patch, err := s.Diff(context.Background(), base)
			if err != nil || !strings.Contains(patch, "+"+entry+"\n") {
				t.Fatalf("%q %v", patch, err)
			}
			got := dropAddedLine(patch, entry)
			if c.empty {
				if got != "" {
					t.Fatalf("nothing is left:\n%s", got)
				}
				return
			}
			if strings.Contains(got, entry) {
				t.Fatalf("%s", got)
			}
			dir := t.TempDir()
			if c.old != "-" {
				os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(c.old), 0o644)
			}
			cmd := exec.Command("git", "apply", "-")
			cmd.Dir, cmd.Stdin = dir, strings.NewReader(got)
			cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "HOME="+t.TempDir())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("does not apply: %v\n%s\n%s", err, out, got)
			}
			if b, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(b) != c.without {
				t.Fatalf("applied: %q, want %q\n%s", b, c.without, got)
			}
			os.WriteFile(gi, []byte(c.without), 0o644)
			want, _ := s.Diff(context.Background(), base)
			if !c.near && noIndex(got) != noIndex(want) {
				t.Fatalf("got:\n%s\nwant, as git writes it:\n%s", got, want)
			}
		})
	}
	same := "diff --git a/.gitignore b/.gitignore\nindex 1..2 100644\n--- a/.gitignore\n+++ b/.gitignore\n@@ -1 +1,2 @@\n a/\n+b/\n"
	if got := dropAddedLine(same, entry); got != same {
		t.Fatalf("a part without the line is kept as it is:\n%s", got)
	}
}

func noIndex(patch string) string {
	var ls []string
	for _, l := range strings.Split(patch, "\n") {
		if !strings.HasPrefix(l, "index ") {
			ls = append(ls, l)
		}
	}
	return strings.Join(ls, "\n")
}

// A file's path is read from its "diff --git" line, with spaces in it or
// quoted as git quotes unusual names.
func TestPatchName(t *testing.T) {
	for line, want := range map[string]string{
		"diff --git a/app.py b/app.py\n":                          "app.py",
		"diff --git a/my notes/a b.env b/my notes/a b.env\n":      "my notes/a b.env",
		"diff --git a/b b/b\n":                                    "b",
		`diff --git "a/cl\303\251.pem" "b/cl\303\251.pem"` + "\n": "clé.pem",
		`diff --git "a/tab\there" "b/tab\there"`:                  "tab\there",
	} {
		if got, ok := patchName(line); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", line, got, ok, want)
		}
	}
	for _, line := range []string{"index 1..2\n", "diff --git a/x b/y\n", "diff --git \"a/x\n"} {
		if got, ok := patchName(line); ok {
			t.Errorf("%q: %q", line, got)
		}
	}
	p := stepPatch("diff --git \"a/cl\\303\\251.pem\" \"b/cl\\303\\251.pem\"\nnew file mode 100644\nindex 0000000..1111111\n--- /dev/null\n+++ \"b/cl\\303\\251.pem\"\n@@ -0,0 +1 @@\n+KEYDATA\n")
	if strings.Contains(p, "KEYDATA") || !strings.Contains(p, "(a secrets file: added, contents left out)") {
		t.Fatalf("%s", p)
	}
}
