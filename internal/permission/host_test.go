package permission

import (
	"strings"
	"testing"
)

func hostChecker(mode Mode) *Checker {
	return &Checker{Root: "/home/me/proj", Home: "/home/me", Mode: mode, Host: "root@pve1", HostRoot: "/etc/pve", HostHome: "/root"}
}

func TestHostCommandsJudgedAsLocal(t *testing.T) {
	c := hostChecker(Auto)
	// The remote command itself is judged, never "ssh" as a whole.
	if v := c.Tool("run_shell_command", map[string]any{"command": "cat /etc/pve/storage.cfg"}); v.Decision != Allow {
		t.Fatalf("a read on the host: %+v", v)
	}
	if v := c.Tool("run_shell_command", map[string]any{"command": "rm -rf /"}); v.Decision != Deny {
		t.Fatalf("a disaster on the host: %+v", v)
	}
	if v := c.Tool("run_shell_command", map[string]any{"command": "rm /etc/hosts"}); v.Decision != AskUser {
		t.Fatalf("a delete outside the host folder: %+v", v)
	}
	// Paths are the host's: inside its folder an edit is allowed in Auto,
	// outside it asks.
	if v := c.Tool("edit", map[string]any{"file_path": "/etc/pve/user.cfg"}); v.Decision != Allow {
		t.Fatalf("an edit in the host folder: %+v", v)
	}
	if v := c.Tool("write_file", map[string]any{"file_path": "/etc/ssh/sshd_config"}); v.Decision != AskUser {
		t.Fatalf("a write outside the host folder: %+v", v)
	}
	if v := c.Tool("read_file", map[string]any{"file_path": "~/.ssh/id_ed25519"}); v.Decision != AskUser {
		t.Fatalf("a key on the host: %+v", v)
	}
}

func TestHostRulesArePerHost(t *testing.T) {
	c := hostChecker(Auto)
	args := map[string]any{"command": "systemctl restart pveproxy"}
	if v := c.Tool("run_shell_command", args); v.Decision != AskUser {
		t.Fatalf("before the rule: %+v", v)
	}
	rules, label := c.Remember("run_shell_command", args)
	if len(rules) == 0 || !strings.Contains(label, "on root@pve1") {
		t.Fatalf("remember: %v %q", rules, label)
	}
	for _, r := range rules {
		if !strings.HasPrefix(r, "@root@pve1 ") {
			t.Fatalf("rule %q is not kept for the host", r)
		}
	}
	c.Rules.Allow = append(c.Rules.Allow, rules...)
	if v := c.Tool("run_shell_command", args); v.Decision != Allow {
		t.Fatalf("after the rule, on the host: %+v", v)
	}
	// Another host, and this machine, still ask.
	other := *c
	other.Host = "root@nas"
	if v := other.Tool("run_shell_command", args); v.Decision != AskUser {
		t.Fatalf("another host: %+v", v)
	}
	local := *c
	local.Host = ""
	if v := local.Tool("run_shell_command", args); v.Decision != AskUser {
		t.Fatalf("this machine: %+v", v)
	}
	// A rule that blocks holds on the host too.
	c.Rules.Deny = []string{"run_shell_command(reboot)"}
	if v := c.Tool("run_shell_command", map[string]any{"command": "reboot"}); v.Decision != Deny {
		t.Fatalf("a blocked command on the host: %+v", v)
	}
}

func TestHostModeLeavesOtherToolsLocal(t *testing.T) {
	c := hostChecker(Auto)
	// verify runs its checks on this machine, judged with its paths.
	local := hostChecker(Auto)
	local.Host = ""
	a := c.Tool("web_fetch", map[string]any{"url": "file:///home/me/proj/x.txt"})
	b := local.Tool("web_fetch", map[string]any{"url": "file:///home/me/proj/x.txt"})
	if a.Decision != b.Decision || a.Category != b.Category {
		t.Fatalf("a local tool judged differently in host mode: %+v vs %+v", a, b)
	}
}
