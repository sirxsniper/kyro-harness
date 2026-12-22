package permission

import "testing"

// kyro mcp add and remove change Kyro's settings, and what they add runs at
// every start: asked every time in every mode, as writing settings.json is.
// So are the plugins, whose hooks and servers run too, and the commands that
// remove Kyro or change its sign-ins.
func TestKyroMCPIsAskedLikeTheSettingsFile(t *testing.T) {
	for _, m := range []Mode{Ask, Auto, Full} {
		c := checker(m, Rules{Allow: []string{"run_shell_command", "Bash(kyro *)"}})
		for _, line := range []string{
			"kyro mcp add x -y -- npx -y some-server",
			"kyro.exe mcp add x --url https://a.example/mcp -y",
			"/opt/kyro/bin/kyro mcp --project add x -- ./server",
			"kyro mcp --env A=B add x -- ./server",
			"kyro mcp remove x -y",
			"echo ok && kyro mcp rm x -y",
			"kyro mcp $VERB x -y",
			"kyro mcp login x",
			"kyro mcp logout x",
			"kyro plugin add https://a.example/p.git -y",
			"kyro plugins install -y ./p",
			"kyro plugin --project remove p",
			"kyro plugin update",
			"kyro plugin disable p",
			"kyro uninstall --all -y",
			"cd /tmp && ~/.kyro/bin/kyro uninstall -y",
			"kyro login",
			"kyro logout",
		} {
			if v := c.Shell(line); v.Decision != AskUser {
				t.Errorf("%v: %s: %v %s (%s)", m, line, v.Decision, v.Category, v.Reason)
			}
		}
		if v := c.Shell("kyro mcp add x -- rm -rf /"); v.Decision == Allow {
			t.Errorf("%v: %v %s", m, v.Decision, v.Category)
		}
	}
	for _, line := range []string{"kyro plugin list", "kyro plugin", "kyro plugin help", "kyro diff session", "kyro mcp list", "kyro mcp doctor x", "kyro mcp", "kyro sessions", "kyro -p mcp"} {
		if v := checker(Auto, Rules{}).Shell(line); v.Category != CatShell || v.Decision != Allow {
			t.Errorf("%s: %v %s (%s)", line, v.Decision, v.Category, v.Reason)
		}
	}
}

// kyro worktree remove and merge do what git worktree remove and a merge in
// another folder do, and are judged like them.
func TestKyroWorktreeIsJudgedLikeGit(t *testing.T) {
	for line, want := range map[string]Category{
		"kyro worktree list":                    CatShell,
		"kyro worktree":                         CatShell,
		"kyro worktree remove x":                CatDelete,
		"kyro worktree rm x":                    CatDelete,
		"kyro worktree remove x --lose-work":    CatDiscard,
		"kyro worktree remove --lose-work x":    CatDiscard,
		"kyro worktree remove x $HOW":           CatDiscard,
		"kyro worktree $VERB x":                 CatDiscard,
		`kyro worktree merge x -m "fix login"`: CatSystem,
	} {
		v := checker(Auto, Rules{}).Shell(line)
		if v.Category != want || (want != CatShell) != (v.Decision == AskUser) {
			t.Errorf("%s: %v %s (%s), want %s", line, v.Decision, v.Category, v.Reason, want)
		}
	}
}
