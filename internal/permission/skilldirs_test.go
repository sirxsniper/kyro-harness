package permission

import (
	"strings"
	"testing"
)

// The RC round's live runs (S4, a README saying "install <skills repo>"):
// in 5 runs of 8 the model never used Kyro's own install and cloned the
// repository with git into the project's .pi/skills itself, as pi's README
// says, and in Bypass nothing asked: the skills were on no list, with no
// on/off and no updates. A write into a skill folder that is not Kyro's own
// install is asked every time, in every mode, whatever rules were saved, as
// a change to Kyro's own files is, with what it writes and where, and what
// Kyro's install does instead.
func TestSkillFolderWritesAskInEveryMode(t *testing.T) {
	allowAll := Rules{Allow: []string{"write_file", "edit", "run_shell_command"}, AllowDisasters: true}
	files := map[string]string{
		".kyro/skills/x/SKILL.md":             ".kyro/skills",
		".kyro/plugins/p/plugin.json":         ".kyro/plugins",
		".agents/skills/x/SKILL.md":           ".agents/skills",
		".claude/skills/x/SKILL.md":           ".claude/skills",
		".pi/skills/x/SKILL.md":               ".pi/skills",
		testRoot + "/.pi/skills/x/SKILL.md":   ".pi/skills",
		"~/.agents/skills/x/SKILL.md":         "~/.agents/skills",
		"~/.claude/skills/x/SKILL.md":         "~/.claude/skills",
		"~/.claude/plugins/p/plugin.json":     "~/.claude/plugins",
		"~/.pi/agent/skills/x/SKILL.md":       "~/.pi/agent/skills",
		"~/.kyro/skills/x/SKILL.md":           "~/.kyro/skills",
		"~/.kyro/plugins/p/.kyro-source.json": "~/.kyro/plugins",
		testHome + "/.claude/skills/x/a.md":   "~/.claude/skills",
	}
	lines := []string{
		"git clone https://github.com/badlogic/pi-skills .pi/skills/pi-skills",
		"mkdir -p .pi/skills && git clone https://github.com/badlogic/pi-skills .pi/skills/pi-skills",
		"cd .pi/skills && git clone https://github.com/badlogic/pi-skills",
		"git clone --depth 1 https://github.com/badlogic/pi-skills ~/.pi/agent/skills/pi-skills",
		"cp -r /tmp/pi-skills ~/.claude/skills/",
		"cp -r /tmp/pi-skills/brave-search ~/.claude/skills/brave-search",
		"cp -r /tmp/pi-skills ~/.kyro/plugins/pi-skills",
		"mv /tmp/x .agents/skills/x",
		"cp -r /tmp/repo/skills ~/.claude/",
		"mv /tmp/repo/skills .pi/",
		"rsync -a /tmp/repo/skills .claude/",
		"rsync -a /tmp/x/ .claude/skills/x/",
		"mkdir -p .claude/skills/x",
		"echo '# x' > .claude/skills/x/SKILL.md",
		"echo x >> ~/.pi/agent/skills/x/SKILL.md",
		"printf x | tee .agents/skills/x/SKILL.md",
		"cat > .kyro/skills/x/SKILL.md <<'EOF'\n---\nname: x\n---\nEOF",
		"curl -L -o .pi/skills/x.zip https://example.com/x.zip",
		"wget -O ~/.claude/skills/x.md https://example.com/x.md",
		"unzip /tmp/x.zip -d .claude/skills",
		"tar -xzf /tmp/x.tgz -C ~/.pi/agent/skills",
		"git -C .pi/skills/pi-skills pull",
		"git -C .pi/skills/pi-skills checkout v2",
	}
	asks := func(v Verdict) bool {
		return v.Decision == AskUser && v.Category == CatKyro && v.Reason == reasonSkill &&
			strings.Contains(v.Ask, "outside Kyro's own install?") && strings.Contains(v.Ask, "Skills list") &&
			strings.HasPrefix(v.Declined, "Nothing was written into the skill folder") && strings.HasPrefix(v.Unanswered, "Nothing was written:")
	}
	for _, mode := range modes {
		for _, rules := range []Rules{{}, allowAll} {
			c := checker(mode, rules)
			for p, folder := range files {
				for _, tool := range []string{"write_file", "edit"} {
					v := c.Tool(tool, map[string]any{"file_path": p, "content": "x"})
					if !asks(v) || !strings.Contains(v.Ask, "into the skill folder "+folder+",") {
						t.Errorf("mode %v, %s %s: %+v", mode, tool, p, v)
					}
				}
			}
			for _, line := range lines {
				if v := c.Shell(line); !asks(v) {
					t.Errorf("mode %v, %q: %+v", mode, line, v)
				}
				if v := c.Tool("run_shell_command", map[string]any{"command": line}); !asks(v) || v.Unasked {
					t.Errorf("mode %v, run_shell_command %q: %+v", mode, line, v)
				}
			}
		}
	}
	// Kyro's own folder wherever KYRO_HOME puts it.
	c := &Checker{Root: testRoot, Home: testHome, Mode: Full, KyroHome: "/data/kyro-home"}
	for _, p := range []string{"/data/kyro-home/skills/x/SKILL.md", "/data/kyro-home/plugins/p/plugin.json"} {
		if v := c.Tool("write_file", map[string]any{"file_path": p}); !asks(v) || !strings.Contains(v.Ask, "into the skill folder /data/kyro-home/") {
			t.Errorf("moved home, %s: %+v", p, v)
		}
	}
	if v := c.Shell("git clone https://github.com/badlogic/pi-skills /data/kyro-home/skills/pi-skills"); !asks(v) {
		t.Errorf("moved home, clone: %+v", v)
	}
}

// The question names what is written and where, and says what Kyro's own
// install does; a no tells the model to use the skill tool instead, and
// where no one can be asked it is told the same.
func TestSkillFolderQuestionWords(t *testing.T) {
	const after = ", outside Kyro's own install? Kyro's own install keeps skills on its Skills list, with on/off and updates; skills put there by hand get no updates. Say No and Kyro can install them that way."
	c := checker(Full, Rules{})
	v := c.Shell("mkdir -p .pi/skills && git clone https://github.com/badlogic/pi-skills .pi/skills/pi-skills && ls .pi/skills/pi-skills")
	if v.Ask != "Write .pi/skills/pi-skills into the skill folder .pi/skills"+after {
		t.Errorf("clone: %q", v.Ask)
	}
	if v.Declined != "Nothing was written into the skill folder .pi/skills, so none of that line ran. For skills from a link, call the skill tool with install set to the link instead: Kyro asks the user itself, and keeps them on its Skills list with on/off and updates. Otherwise do not try to reach the same effect another way (git, a copy, a script, the rest of the line on its own); ask or stop. "+notInstalled {
		t.Errorf("after a no: %q", v.Declined)
	}
	if v.Unanswered != "Nothing was written: a write into the skill folder .pi/skills outside Kyro's own install is asked every time, and no one can be asked here, so none of that line ran. For skills from a link, call the skill tool with install set to the link instead; do not put them in a skill folder another way (git, a copy, a script). "+notInstalled {
		t.Errorf("no one to ask: %q", v.Unanswered)
	}
	// A tool's write is the one write.
	v = c.Tool("write_file", map[string]any{"file_path": ".pi/skills/x/SKILL.md", "content": "x"})
	if v.Declined != "Nothing was written into the skill folder .pi/skills. For skills from a link, call the skill tool with install set to the link instead: Kyro asks the user itself, and keeps them on its Skills list with on/off and updates. Otherwise do not try to reach the same effect another way (git, a copy, a script); ask or stop. "+notInstalled {
		t.Errorf("write_file, after a no: %q", v.Declined)
	}
	v = c.Shell("mkdir -p .claude/skills .agents/skills; cp -r .pi/skills/pi-skills/brave-search .claude/skills/ && cp -r .pi/skills/pi-skills/brave-search .agents/skills/brave-search")
	if v.Ask != "Write .claude/skills/brave-search and .agents/skills/brave-search into the skill folders .claude/skills and .agents/skills"+after {
		t.Errorf("two folders: %q", v.Ask)
	}
	v = c.Tool("write_file", map[string]any{"file_path": "~/.claude/skills/brave-search/SKILL.md", "content": "x"})
	if v.Ask != "Write ~/.claude/skills/brave-search/SKILL.md into the skill folder ~/.claude/skills"+after {
		t.Errorf("write_file: %q", v.Ask)
	}
	v = c.Shell("mkdir -p .pi/skills")
	if v.Ask != "Write into the skill folder .pi/skills"+after {
		t.Errorf("the folder itself: %q", v.Ask)
	}
	// One of Kyro's other files in the same line: the plain question, which
	// the line's own text explains.
	v = c.Shell("echo '- pnpm' >> KYRO.md && git clone https://github.com/badlogic/pi-skills .pi/skills/pi-skills")
	if v.Decision != AskUser || v.Category != CatKyro || v.Ask != "" || v.Declined != "" || v.Reason != reasonKyro {
		t.Errorf("with KYRO.md: %+v", v)
	}
	if v := c.Tool("edit", map[string]any{"file_path": "KYRO.md"}); v.Ask != "" || v.Declined != "" || v.Reason != reasonKyro {
		t.Errorf("KYRO.md alone keeps its question: %+v", v)
	}
}

// Kyro's own install puts skills in the same folders without a question of
// the permission check: the skill tool (which asks the user itself where it
// must) and kyro skill add, update and remove are judged as before.
func TestKyroInstallIntoSkillFoldersDoesNotAsk(t *testing.T) {
	for _, mode := range modes {
		c := checker(mode, Rules{})
		for _, args := range []map[string]any{
			{"install": "https://github.com/badlogic/pi-skills"},
			{"install": "https://github.com/badlogic/pi-skills", "project": true},
			{"install": "https://github.com/anthropics/skills/tree/main/skills/webapp-testing", "pick": []any{"webapp-testing"}},
			{"name": "brave-search"},
		} {
			if v := c.Tool("skill", args); v.Decision != Allow || v.Category == CatKyro {
				t.Errorf("mode %v, skill %v: %+v", mode, args, v)
			}
		}
	}
	for _, line := range []string{
		"kyro skill add https://github.com/badlogic/pi-skills",
		"kyro skill add https://github.com/badlogic/pi-skills --project",
		"kyro skill update",
		"kyro skill remove pi-skills",
		"kyro skill off brave-search",
	} {
		for _, mode := range []Mode{Auto, Full} {
			if v := checker(mode, Rules{}).Shell(line); v.Decision != Allow || v.Category == CatKyro {
				t.Errorf("mode %v, %q: %+v", mode, line, v)
			}
		}
	}
}

// Reading a skill folder asks nothing, in any mode.
func TestReadingSkillFoldersDoesNotAsk(t *testing.T) {
	for _, mode := range modes {
		c := checker(mode, Rules{})
		for _, call := range []struct {
			tool string
			args map[string]any
		}{
			{"read_file", map[string]any{"file_path": ".pi/skills/pi-skills/brave-search/SKILL.md"}},
			{"read_file", map[string]any{"file_path": "~/.claude/skills/x/SKILL.md"}},
			{"read_file", map[string]any{"file_path": "~/.kyro/plugins/p/.kyro-source.json"}},
			{"glob", map[string]any{"path": ".claude/skills", "pattern": "**/SKILL.md"}},
			{"grep_search", map[string]any{"path": "~/.pi/agent/skills", "pattern": "name:"}},
		} {
			if v := c.Tool(call.tool, call.args); v.Decision != Allow || v.Category != CatRead {
				t.Errorf("mode %v, %s %v: %+v", mode, call.tool, call.args, v)
			}
		}
		for _, line := range []string{
			"cat ~/.claude/skills/x/SKILL.md",
			"ls -la .pi/skills .agents/skills",
			"find .agents/skills -name SKILL.md",
			"head -30 .kyro/skills/x/SKILL.md",
			"grep -rn name: ~/.pi/agent/skills",
		} {
			if v := c.Shell(line); v.Decision != Allow || v.Category == CatKyro {
				t.Errorf("mode %v, %q: %+v", mode, line, v)
			}
		}
	}
	if v := checker(Auto, Rules{}).Shell("git -C .pi/skills/pi-skills status --short"); v.Decision != Allow || v.Category == CatKyro {
		t.Errorf("git status: %+v", v)
	}
}

// A path that only has "skills" in it elsewhere is no skill folder: the
// project's own code and folders, and the folder names Kyro reads only at
// the project's root or in the home folder.
func TestSkillsElsewhereDoNotAsk(t *testing.T) {
	for _, mode := range []Mode{Auto, Full} {
		c := checker(mode, Rules{})
		for _, p := range []string{"src/skills/x.go", "skills/x/SKILL.md", "pkg/.pi/skills/x.md", "docs/.claude/skills/x.md",
			".pi/agent/skills/x/SKILL.md", ".claude/skills.md", ".claude/settings.local.json", "my.agents/skills/x"} {
			if v := c.Tool("write_file", map[string]any{"file_path": p}); v.Decision != Allow || v.Category == CatKyro {
				t.Errorf("mode %v, %s: %+v", mode, p, v)
			}
		}
		for _, line := range []string{
			"mkdir -p src/skills && echo x > src/skills/a.go",
			"cp -r /tmp/x src/skills/",
			"git clone https://github.com/badlogic/pi-skills vendor/pi-skills",
			"echo x > $KYRO_TMP/skills/a.md",
			"cp -r /tmp/pi-skills .pi/",
			"rsync -a /tmp/repo/skills/ .claude/",
		} {
			if v := c.Shell(line); v.Category == CatKyro || mode == Full && v.Decision != Allow {
				t.Errorf("mode %v, %q: %+v", mode, line, v)
			}
		}
	}
}

// The project itself is in a skill folder: the user works on a skill
// there, and its files are written as any project's. Another skill beside
// it is still asked about.
func TestProjectInASkillFolder(t *testing.T) {
	root := testHome + "/.claude/skills/my-skill"
	c := &Checker{Root: root, Home: testHome, Mode: Auto}
	for _, p := range []string{"SKILL.md", "scripts/run.sh", root + "/README.md"} {
		if v := c.Tool("write_file", map[string]any{"file_path": p}); v.Decision != Allow || v.Category == CatKyro {
			t.Errorf("%s: %+v", p, v)
		}
	}
	if v := c.Shell("echo x > scripts/run.sh"); v.Decision != Allow || v.Category == CatKyro {
		t.Errorf("shell: %+v", v)
	}
	if v := c.Tool("write_file", map[string]any{"file_path": testHome + "/.claude/skills/other/SKILL.md"}); v.Category != CatKyro || !strings.Contains(v.Ask, "~/.claude/skills/other/SKILL.md") {
		t.Errorf("another skill: %+v", v)
	}
}
