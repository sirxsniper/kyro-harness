package permission

import (
	"strings"
	"testing"
)

func TestCheckRule(t *testing.T) {
	names := []string{"read_file", "edit", "write_file", "web_fetch", "run_shell_command", "todo_write", "try_checks", "lsp"}
	meant := func(s string) (string, bool) {
		n, ok := map[string]string{"bash": "run_shell_command"}[strings.ToLower(s)]
		return n, ok
	}
	for _, c := range []struct {
		rule  string
		allow bool
		host  string
		want  string // the rule kept, or with "!" a part of the refusal
	}{
		{" run_shell_command(npm test*) ", true, "", "run_shell_command(npm test*)"},
		{"edit", true, "", "edit"},
		{"*", false, "", "*"},
		{"*_file(*.env)", false, "", "*_file(*.env)"},
		{"github__create_issue", true, "", "github__create_issue"},
		{"github__*", false, "", "github__*"},
		{"Kind(edit project)", true, "", "Kind(edit project)"},
		{"Kind(web)", true, "", "Kind(web)"},
		{"Kind(leave git push)", true, "", "Kind(leave git push)"},
		{"@Root@PVE1 run_shell_command(uptime)", true, "root@pve1", "@root@pve1 run_shell_command(uptime)"},
		{"@root@pve1 Kind(edit project)", true, "root@pve1", "@root@pve1 Kind(edit project)"},
		{"run_shell_command(reboot*)", false, "root@pve1", "run_shell_command(reboot*)"},
		{"web_fetch", true, "root@pve1", "web_fetch"},
		{"*", true, "root@pve1", "*"},

		{"  ", true, "", "!it is empty"},
		{"Bash(npm test)", true, "", "!its own is run_shell_command"},
		{"run_shel_command(rm*)", false, "", "!has no tool run_shel_command"},
		{"run_shell_command(npm test", true, "", "!write it as a tool"},
		{"run_shell_command()", false, "", "!brackets are empty"},
		{"todo_write(x)", false, "", "!takes no brackets"},
		{"try_checks(x)", false, "", "!takes no brackets"},
		{"github__create_issue(x)", false, "", "!takes no brackets"},
		{"Kind(leave git push)", false, "", "!only allows"},
		{"Kind(leave)", true, "", "!no such kind"},
		{"Kind(disaster rm)", true, "", "!no such kind"},
		{"Kind(kyro x)", true, "", "!no such kind"},
		{"Kind(web", true, "", "!ends with its bracket"},
		{"@root@pve1 edit", true, "", "!give --host too"},
		{"@root@pve2 edit", false, "root@pve1", "!works on root@pve1"},
		{"@root@pve1", false, "root@pve1", "!names no tool"},
		{"@root@pve1 web_fetch", false, "root@pve1", "!does not work on the host"},
		{"run_shell_command(uptime)", true, "root@pve1", "!write @root@pve1 run_shell_command(uptime)"},
		{"Kind(edit project)", true, "root@pve1", "!write @root@pve1 Kind(edit project)"},
	} {
		got, err := CheckRule(c.rule, c.allow, c.host, names, meant)
		if part, refused := strings.CutPrefix(c.want, "!"); refused {
			if err == nil || !strings.Contains(err.Error(), part) {
				t.Errorf("%q: %q, %v; want a refusal with %q", c.rule, got, err, part)
			}
		} else if err != nil || got != c.want {
			t.Errorf("%q: %q, %v; want %q", c.rule, got, err, c.want)
		}
	}
}

// A Kyro in a Kyro never gives a session rules, a mode or programs its own
// lacks without a question; in Bypass it could do all of it by itself.
func TestANestedKyroWithFewerChecksIsAsked(t *testing.T) {
	for _, line := range []string{
		`kyro -p "x" --allow "run_shell_command(npm *)"`, `kyro -p "x" --allow=edit`, `kyro -p "x" -allow edit`,
		`kyro -p "x" --mcp servers.json`, `kyro -p "x" --mode bypass`, `kyro -p "x" --mode=full`, `kyro --rc --bypass "x"`,
		`kyro -p "x" --trust`, `cd sub && kyro -p "x" --mode "$(cat mode)"`,
	} {
		if v := checker(Auto, Rules{}).Shell(line); v.Decision != AskUser {
			t.Errorf("auto: %s: %v %s", line, v.Decision, v.Category)
		}
		if v := checker(Full, Rules{}).Shell(line); v.Decision != Allow {
			t.Errorf("bypass: %s: %v %s", line, v.Decision, v.Category)
		}
	}
	for _, line := range []string{`kyro -p "x"`, `kyro -p "x" --mode auto`, `kyro -p "x" --deny edit --schema a.json`, `kyro sessions`} {
		if v := checker(Auto, Rules{}).Shell(line); v.Decision != Allow {
			t.Errorf("auto: %s: %v %s", line, v.Decision, v.Category)
		}
	}
}
