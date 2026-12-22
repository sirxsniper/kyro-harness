package permission

import "testing"

// kyro mcp add and remove change Kyro's settings, and what they add runs at
// every start: asked every time in every mode, as writing settings.json is.
func TestKyroMCPIsAskedLikeTheSettingsFile(t *testing.T) {
	for _, m := range []Mode{Ask, Auto, Full} {
		c := checker(m, Rules{Allow: []string{"run_shell_command", "Bash(kyro mcp *)"}})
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
		} {
			if v := c.Shell(line); v.Decision != AskUser {
				t.Errorf("%v: %s: %v %s (%s)", m, line, v.Decision, v.Category, v.Reason)
			}
		}
		if v := c.Shell("kyro mcp add x -- rm -rf /"); v.Decision == Allow {
			t.Errorf("%v: %v %s", m, v.Decision, v.Category)
		}
	}
	for _, line := range []string{"kyro mcp list", "kyro mcp doctor x", "kyro mcp", "kyro sessions", "kyro -p mcp"} {
		if v := checker(Auto, Rules{}).Shell(line); v.Category != CatShell || v.Decision != Allow {
			t.Errorf("%s: %v %s (%s)", line, v.Decision, v.Category, v.Reason)
		}
	}
}
