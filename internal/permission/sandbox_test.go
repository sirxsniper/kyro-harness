package permission

import (
	"strings"
	"testing"
)

// A command that asks to run outside the sandbox is the user's to allow,
// each time: no rule and no mode lets it through.
func TestOutsideTheSandboxIsAskedEveryTime(t *testing.T) {
	outside := func(command string) map[string]any {
		return map[string]any{"command": command, "outside_sandbox": true}
	}
	for _, m := range []Mode{Ask, Auto} {
		c := checker(m, Rules{Allow: []string{"run_shell_command", "run_shell_command(ls*)"}, Deny: []string{"run_shell_command(touch*)"}})
		c.Sandbox = true
		if v := c.Tool("run_shell_command", map[string]any{"command": "ls"}); v.Decision != Allow {
			t.Errorf("%s: inside, the sandbox changes nothing: %+v", m, v)
		}
		if v := c.Tool("run_shell_command", outside("ls")); v.Decision != AskUser || v.Category != CatUnboxed || v.Reason != reasonUnboxed {
			t.Errorf("%s: ls outside: %+v", m, v)
		}
		// Its own reason stays beside it.
		plain := checker(m, Rules{})
		plain.Sandbox = true
		if v := plain.Tool("run_shell_command", outside("sudo ls")); v.Decision != AskUser || v.Category != CatUnboxed || !strings.HasSuffix(v.Reason, ", and "+reasonUnboxed) {
			t.Errorf("%s: sudo outside: %+v", m, v)
		}
		for _, command := range []string{"touch x", "rm -rf /"} {
			in, out := c.Tool("run_shell_command", map[string]any{"command": command}), c.Tool("run_shell_command", outside(command))
			if in.Decision != Deny || out.Decision != Deny || out.Reason != in.Reason {
				t.Errorf("%s: %s is denied inside and outside: %+v %+v", m, command, in, out)
			}
		}
	}

	bypass := checker(Full, Rules{})
	bypass.Sandbox = true
	if v := bypass.Tool("run_shell_command", outside("ls")); v.Decision != Deny || !strings.Contains(v.Refusal, "no command leaves the sandbox") {
		t.Errorf("Bypass asks no one, so it refuses: %+v", v)
	}
	if v := bypass.Tool("run_shell_command", map[string]any{"command": "ls"}); v.Decision != Allow {
		t.Errorf("Bypass inside: %+v", v)
	}
}

func TestWhatCountsAsAskingToLeaveTheSandbox(t *testing.T) {
	c := checker(Auto, Rules{})
	c.Sandbox = true
	for _, say := range []any{true, "true", "yes", "TRUE", 1.0} {
		if v := c.Tool("run_shell_command", map[string]any{"command": "ls", "outside_sandbox": say}); v.Decision != AskUser {
			t.Errorf("%v (%T): %+v", say, say, v)
		}
	}
	for _, say := range []any{false, "false", "", nil} {
		if v := c.Tool("run_shell_command", map[string]any{"command": "ls", "outside_sandbox": say}); v.Decision != Allow {
			t.Errorf("%v (%T): %+v", say, say, v)
		}
	}
	// With no sandbox, or on another machine, there is nothing to leave.
	c.Sandbox = false
	if v := c.Tool("run_shell_command", map[string]any{"command": "ls", "outside_sandbox": true}); v.Decision != Allow {
		t.Errorf("no sandbox: %+v", v)
	}
}
