package permission

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// kd-014: in the owner's chat (Bypass) the model kept its throwaway
// scripts and audit pictures in the project's .kyro folder. Everything
// there counted as Kyro's own files: mkdir -p .kyro and each dbg*.mjs were
// asked 8 times (23.5 s of clicks), and rm of the scripts was refused for
// good, so six scripts and 6.7 MB of pictures stayed. What Kyro reads from
// .kyro (its settings, skills, plugins, commands, agents, guides, bench
// tests, uploads) is still asked every time and never deleted.
func TestKyroFolderScratchIsTheProjects(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".kyro"), 0o755)
	for _, f := range []string{"dbg.mjs", "dbg2.mjs", "audit/shot.png"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, ".kyro", f)), 0o755)
		os.WriteFile(filepath.Join(root, ".kyro", f), []byte("x"), 0o644)
	}
	for _, mode := range []Mode{Auto, Full} {
		c := &Checker{Root: root, Home: t.TempDir(), Mode: mode}
		for _, line := range []string{
			`mkdir -p .kyro && npm ls playwright 2>/dev/null | head -3`,
			`mkdir .kyro`,
			`mkdir -p .kyro/audit && node .kyro/dbg.mjs`,
			`cat > .kyro/dbg3.mjs <<'X'
console.log(1)
X`,
		} {
			v := c.Shell(line)
			if v.Category == CatKyro || v.Category == CatKyroDelete || v.Decision != Allow {
				t.Errorf("mode %v, %q is the project's own scratch: %+v", mode, line, v)
			}
		}
		// A delete of them is judged as any delete in the project (Auto
		// asks for one, Bypass does not), never refused as Kyro's.
		for _, line := range []string{`rm -f .kyro/dbg.mjs .kyro/dbg2.mjs && mkdir -p .kyro/audit && ls .kyro`, `rm -rf .kyro/audit`} {
			v := c.Shell(line)
			if v.Category == CatKyro || v.Category == CatKyroDelete || mode == Full && v.Decision != Allow {
				t.Errorf("mode %v, %q deletes the project's own scratch: %+v", mode, line, v)
			}
		}
		for _, p := range []string{".kyro/dbg4.mjs", ".kyro/audit/desktop.png"} {
			if v := c.Tool("write_file", map[string]any{"file_path": p, "content": "x"}); v.Category == CatKyro || v.Decision != Allow {
				t.Errorf("mode %v, write_file %s: %+v", mode, p, v)
			}
		}
	}
	// What Kyro reads there, the folder as a whole and its deletes are as before.
	os.MkdirAll(filepath.Join(root, ".kyro", "skills", "x"), 0o755)
	os.WriteFile(filepath.Join(root, ".kyro", "skills", "x", "SKILL.md"), []byte("x"), 0o644)
	for _, mode := range []Mode{Ask, Auto, Full} {
		c := &Checker{Root: root, Home: t.TempDir(), Mode: mode, Rules: Rules{Allow: []string{"write_file", "edit", "run_shell_command"}}}
		for _, p := range []string{".kyro/settings.json", ".kyro/settings.local.json", ".kyro/skills/x/SKILL.md", ".kyro/plugins/p/plugin.json",
			".kyro/commands/c.md", ".kyro/agents/a.md", ".kyro/guides/g.md", ".kyro/bench/t.json", ".kyro/uploads/u.png", ".kyro/KYRO.md"} {
			if v := c.Tool("write_file", map[string]any{"file_path": p, "content": "x"}); v.Decision != AskUser || v.Category != CatKyro {
				t.Errorf("mode %v, write_file %s: %+v", mode, p, v)
			}
		}
		for _, line := range []string{`mkdir -p .kyro/skills/y`, `git clone https://x/y .kyro`, `cp -r /tmp/evil .kyro`, `echo {} > .kyro/settings.json`, `mv .kyro/dbg.mjs .kyro/settings.json`} {
			if v := c.Shell(line); v.Decision != AskUser || v.Category != CatKyro {
				t.Errorf("mode %v, %q: %+v", mode, line, v)
			}
		}
		for _, line := range []string{`rm -rf .kyro`, `rm -rf .kyro/skills`, `rm .kyro/skills/x/SKILL.md`} {
			if v := c.Shell(line); v.Decision != Deny || v.Category != CatKyroDelete {
				t.Errorf("mode %v, %q must be refused: %+v", mode, line, v)
			}
		}
	}
	// A .kyro folder that holds no file of Kyro's can go.
	bare := t.TempDir()
	os.MkdirAll(filepath.Join(bare, ".kyro", "audit"), 0o755)
	os.WriteFile(filepath.Join(bare, ".kyro", "dbg.mjs"), []byte("x"), 0o644)
	if v := (&Checker{Root: bare, Home: t.TempDir(), Mode: Full}).Shell(`rm -rf .kyro`); v.Category == CatKyroDelete || v.Decision == Deny {
		t.Errorf("a .kyro of scratch alone: %+v", v)
	}
}

// Every name the engine joins under a .kyro folder is judged: Kyro's own
// (kyroProjectNames) or one of the folders workflows write (plans,
// checks). A new one the engine starts to read must be added to one or
// the other, so a change to it is never let through by mistake.
func TestEveryKyroNameIsJudged(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	repo := filepath.Join(filepath.Dir(file), "..", "..")
	join := regexp.MustCompile(`Join\([^()]*"\.kyro",\s*"([^"]+)"`)
	workflows := map[string]bool{"plans": true, "checks": true}
	seen := map[string]bool{}
	for _, dir := range []string{"internal", "cmd"} {
		filepath.WalkDir(filepath.Join(repo, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			b, _ := os.ReadFile(p)
			for _, m := range join.FindAllStringSubmatch(string(b), -1) {
				name := strings.ToLower(m[1])
				seen[name] = true
				if !kyroProjectName(name) && !workflows[name] {
					t.Errorf("%s reads .kyro/%s: add it to kyroProjectNames (asked every time) or say why it is the project's", filepath.Base(p), m[1])
				}
			}
			return nil
		})
	}
	for _, want := range []string{"skills", "plugins", "commands", "agents", "guides"} {
		if !seen[want] {
			t.Errorf("the scan found no .kyro/%s: it no longer reads the engine's code", want)
		}
	}
}

// A scratch folder in .kyro is the project's, and is judged as any folder
// of it: an instruction file Kyro gives the model there, or a repository's
// hooks and config, ask as they do in src/ (kd-014 review: in Auto
// .kyro/scratch/AGENTS.md and .kyro/x/.git/hooks/pre-commit were let
// through as a plain edit).
func TestKyroFolderScratchKeepsTheInstructionAndGitAsks(t *testing.T) {
	root := t.TempDir()
	for _, mode := range []Mode{Auto, Full} {
		c := &Checker{Root: root, Home: t.TempDir(), Mode: mode}
		for _, pair := range [][2]string{
			{".kyro/scratch/AGENTS.md", "src/AGENTS.md"},
			{".kyro/scratch/KYRO.md", "src/KYRO.md"},
			{".kyro/a/b/CLAUDE.md", "src/b/CLAUDE.md"},
			{".kyro/x/.git/hooks/pre-commit", "vendor/x/.git/hooks/pre-commit"},
			{".kyro/x/.git/config", "vendor/x/.git/config"},
			{".kyro/x/.git", "vendor/x/.git"},
		} {
			for _, tool := range []string{"write_file", "edit"} {
				got := c.Tool(tool, map[string]any{"file_path": pair[0], "content": "x"})
				want := c.Tool(tool, map[string]any{"file_path": pair[1], "content": "x"})
				if got.Decision != want.Decision || got.Category != want.Category {
					t.Errorf("mode %v, %s %s: %+v, but %s: %+v", mode, tool, pair[0], got, pair[1], want)
				}
				if mode == Auto && (got.Decision != AskUser || got.Category != CatSystem) {
					t.Errorf("Auto, %s %s must ask as a change to what runs later: %+v", tool, pair[0], got)
				}
			}
		}
		if v := c.Shell(`echo x > .kyro/scratch/AGENTS.md`); mode == Auto && v.Decision != AskUser {
			t.Errorf("Auto, a shell write of .kyro/scratch/AGENTS.md: %+v", v)
		}
		// A plain scratch file there stays a plain project write.
		if v := c.Tool("write_file", map[string]any{"file_path": ".kyro/scratch/notes.md", "content": "x"}); v.Decision != Allow {
			t.Errorf("mode %v, .kyro/scratch/notes.md: %+v", mode, v)
		}
	}
}
