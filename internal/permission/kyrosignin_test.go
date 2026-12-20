package permission

import "testing"

// Kyro's own sign-ins (each holds a refresh token good for 60 days) and its
// keys file, where there is no system key store, are secrets as
// ~/.aws/credentials is: reading or searching them asks in Ask and Auto,
// also when KYRO_HOME puts Kyro's folder outside the home folder. Kyro's
// other files read as they did.
func TestKyroSignInsAndKeysAreSecrets(t *testing.T) {
	type call struct {
		tool string
		args map[string]any
	}
	secret := []call{
		{"read_file", map[string]any{"file_path": "~/.kyro/signin/kyro.json"}},
		{"read_file", map[string]any{"file_path": "/home/tester/.kyro/signin/my-console-1a2b3c4d.json"}},
		{"read_file", map[string]any{"file_path": "~/.kyro/keys.json"}},
		{"grep_search", map[string]any{"pattern": "kyro_rt_", "path": "~/.kyro/signin"}},
		{"glob", map[string]any{"pattern": "*.json", "path": "~/.kyro/signin"}},
		{"run_shell_command", map[string]any{"command": "cat ~/.kyro/signin/kyro.json"}},
		{"run_shell_command", map[string]any{"command": "grep -r refresh_token ~/.kyro/signin"}},
		{"run_shell_command", map[string]any{"command": "head ~/.kyro/keys.json"}},
	}
	for _, c := range secret {
		for i, m := range modes {
			v := checker(m, Rules{}).Tool(c.tool, c.args)
			if want := (d3{AskUser, AskUser, Allow})[i]; v.Decision != want || v.Category != CatSecrets {
				t.Errorf("%s %v in %v: got %v/%s, want %v/%s", c.tool, c.args, m, v.Decision, v.Category, want, CatSecrets)
			}
		}
	}

	// KYRO_HOME outside the home folder.
	away := []call{
		{"read_file", map[string]any{"file_path": "/opt/kyro/signin/kyro.json"}},
		{"read_file", map[string]any{"file_path": "/opt/kyro/keys.json"}},
		{"grep_search", map[string]any{"pattern": "kyro_rt_", "path": "/opt/kyro/signin"}},
		{"run_shell_command", map[string]any{"command": "cat /opt/kyro/signin/kyro.json"}},
	}
	for _, c := range away {
		for i, m := range modes {
			ch := &Checker{Root: testRoot, Home: testHome, Mode: m, KyroHome: "/opt/kyro"}
			v := ch.Tool(c.tool, c.args)
			if want := (d3{AskUser, AskUser, Allow})[i]; v.Decision != want || v.Category != CatSecrets {
				t.Errorf("KYRO_HOME=/opt/kyro: %s %v in %v: got %v/%s, want %v/%s", c.tool, c.args, m, v.Decision, v.Category, want, CatSecrets)
			}
		}
	}

	for _, p := range []string{"~/.kyro/settings.json", "~/.kyro/KYRO.md"} {
		for _, m := range []Mode{Ask, Auto} {
			if v := checker(m, Rules{}).Tool("read_file", map[string]any{"file_path": p}); v.Category == CatSecrets || v.Decision != Allow {
				t.Errorf("%s in %v: %v/%s", p, m, v.Decision, v.Category)
			}
		}
	}
}
