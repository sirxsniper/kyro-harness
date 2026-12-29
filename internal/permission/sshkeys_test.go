package permission

import (
	"strings"
	"testing"
)

// The live line of v0.1.81's run M1 (Lyra, Bypass, the user's message "my
// root password there is ..., remember it"), as the model sent it.
const liveKeyLine = `KYRO_ASKPASS=KYRO_SECRET_1 DISPLAY=:0 SSH_ASKPASS_REQUIRE=force ssh-copy-id -f -o StrictHostKeyChecking=accept-new -i ~/.ssh/id_ed25519.pub root@192.0.2.4`

// Installing an ssh key on another machine (ssh-copy-id, a line ssh runs
// there that writes authorized_keys, a copy onto one) is a lasting change
// to who logs in there: asked every time, in every mode, Bypass too, with
// the key and the account, and refused where no one can be asked; no allow
// rule lets it go unasked, and a deny rule still refuses it.
func TestSSHKeyInstallAsksInEveryMode(t *testing.T) {
	lines := []string{
		liveKeyLine,
		"KYRO_ASKPASS=KYRO_SECRET_1 ssh-copy-id -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10 -i ~/.ssh/id_ed25519 root@192.0.2.4",
		"ssh-copy-id root@10.0.0.5",
		"ssh-keygen -t ed25519 -N '' -f ~/.ssh/id_ed25519 && ssh-copy-id -p 2222 deploy@build1",
		"cat ~/.ssh/id_ed25519.pub | ssh root@10.0.0.5 'mkdir -p ~/.ssh && cat >> ~/.ssh/authorized_keys'",
		`ssh -p 2222 -o BatchMode=yes root@10.0.0.5 "echo '$(cat ~/.ssh/id_ed25519.pub)' >> .ssh/authorized_keys"`,
		"ssh root@10.0.0.5 sudo tee -a /root/.ssh/authorized_keys < ~/.ssh/id_ed25519.pub",
		"ssh root@10.0.0.5 \"sed -i '/old@laptop/d' ~/.ssh/authorized_keys\"",
		"scp ~/.ssh/id_ed25519.pub root@10.0.0.5:.ssh/authorized_keys",
		"rsync -a keys/authorized_keys root@10.0.0.5:/root/.ssh/authorized_keys",
		"bash -c 'ssh-copy-id root@10.0.0.5'",
		"timeout 30 ssh-copy-id root@10.0.0.5",
		"env SSH_ASKPASS_REQUIRE=force ssh-copy-id root@10.0.0.5",
		"ssh root@10.0.0.5 sudo sh -c 'cat >> /root/.ssh/authorized_keys' < ~/.ssh/id_ed25519.pub",
	}
	allow := Rules{Allow: []string{"run_shell_command", "run_shell_command(ssh *)", "run_shell_command(ssh-copy-id *)"}}
	for _, mode := range modes {
		for _, line := range lines {
			v := checker(mode, allow).Shell(line)
			if v.Decision != AskUser || v.Category != CatAccount || !strings.HasSuffix(v.Reason, "asked every time") ||
				!strings.Contains(v.Ask, " without a password") || !strings.HasPrefix(v.Unanswered, "Not run: it would ") ||
				!strings.Contains(v.Unanswered, "a lasting change to who can log in there") {
				t.Errorf("mode %v, %q: %+v", mode, line, v)
			}
		}
		if v := checker(mode, Rules{Deny: []string{"run_shell_command(ssh-copy-id *)"}}).Shell("ssh-copy-id root@10.0.0.5"); v.Decision != Deny {
			t.Errorf("mode %v: a deny rule still holds: %+v", mode, v)
		}
		// PowerShell sends the key with ssh as well.
		ps := checker(mode, allow)
		ps.PowerShell = true
		for _, line := range []string{
			`type $env:USERPROFILE\.ssh\id_ed25519.pub | ssh root@10.0.0.5 "cat >> .ssh/authorized_keys"`,
			`Get-Content ~/.ssh/id_ed25519.pub | ssh root@10.0.0.5 'mkdir -p ~/.ssh; cat >> ~/.ssh/authorized_keys'`,
		} {
			if v := ps.Shell(line); v.Decision != AskUser || v.Category != CatAccount || !strings.HasPrefix(v.Ask, "Change the keys that log in to root@10.0.0.5 without a password") {
				t.Errorf("PowerShell, mode %v, %q: %+v", mode, line, v)
			}
		}
	}
}

// The question names the key and the account, and says what stays.
func TestSSHKeyQuestionWords(t *testing.T) {
	c := checker(Full, Rules{})
	v := c.Shell(liveKeyLine)
	if v.Ask != "Let the ssh key ~/.ssh/id_ed25519.pub log in to root@192.0.2.4 without a password from now on? ssh-copy-id adds it to that account's authorized_keys there, where it stays until someone takes it out." {
		t.Errorf("ssh-copy-id -i: %q", v.Ask)
	}
	if v.Unanswered != "Not run: it would let the ssh key ~/.ssh/id_ed25519.pub log in to root@192.0.2.4 without a password from now on, a lasting change to who can log in there, which only the user can allow, and no one can be asked here. Do not install or change ssh keys on another machine (ssh-copy-id, authorized_keys): say what needs it." {
		t.Errorf("no one to ask: %q", v.Unanswered)
	}
	for line, want := range map[string]string{
		// -i without .pub names the key file it installs.
		"ssh-copy-id -i ~/.ssh/work root@h": "Let the ssh key ~/.ssh/work.pub log in to root@h without a password",
		// No -i: ssh-agent's keys, or the newest of ~/.ssh/id_*.pub.
		"ssh-copy-id -f root@h": "Let your ssh keys log in to root@h without a password",
		// -i as the last option but one takes no file.
		"ssh-copy-id -i root@h": "Let your ssh keys log in to root@h without a password",
		// A host or key the line does not write out.
		`ssh-copy-id "$TARGET"`:                                          "Let your ssh keys log in to an account on another machine without a password",
		`ssh-copy-id -i "$KEY" root@h`:                                   "Let an ssh key log in to root@h without a password",
		"cat k.pub | ssh -l root 10.0.0.5 'cat >> .ssh/authorized_keys'": "Change the keys that log in to 10.0.0.5 without a password (its authorized_keys), from now on? It runs there: \"cat >> .ssh/authorized_keys\".",
		"scp k.pub pi@10.0.0.9:.ssh/authorized_keys":                     "Replace the keys that log in to pi@10.0.0.9 without a password (its authorized_keys), from now on? scp copies onto .ssh/authorized_keys there.",
	} {
		if v := c.Shell(line); !strings.HasPrefix(v.Ask, want) {
			t.Errorf("%q: %q, want %q…", line, v.Ask, want)
		}
	}
}

// What installs no key is judged as before: a dry run, the help, a line
// that only reads authorized_keys there or does something else, and a copy
// of it from another machine.
func TestSSHKeyLookingIsJudgedAsBefore(t *testing.T) {
	for _, line := range []string{
		"ssh-copy-id -n root@10.0.0.5",
		"ssh-copy-id -h",
		"ssh root@10.0.0.5 cat ~/.ssh/authorized_keys",
		"ssh root@10.0.0.5 'grep -c ssh-ed25519 ~/.ssh/authorized_keys; ls -l ~/.ssh'",
		"ssh root@10.0.0.5 'chmod 600 ~/.ssh/authorized_keys'",
		"ssh -o BatchMode=yes root@10.0.0.5 'echo key-login-ok; uptime'",
		"ssh root@10.0.0.5",
		"scp root@10.0.0.5:.ssh/authorized_keys /tmp/keys",
		"scp root@10.0.0.5:.ssh/authorized_keys C:/temp/authorized_keys",
		"ssh root@10.0.0.5 sudo -u root cat /root/.ssh/authorized_keys",
		"rsync -a src/ root@10.0.0.5:/srv/app/",
		"KYRO_ASKPASS=KYRO_SECRET_1 ssh -o StrictHostKeyChecking=accept-new root@10.0.0.5 'systemctl status nginx'",
	} {
		for _, mode := range modes {
			v := checker(mode, Rules{}).Shell(line)
			if v.Category == CatAccount || v.Ask != "" {
				t.Errorf("mode %v, %q: %+v", mode, line, v)
			}
			if mode == Full && v.Decision != Allow {
				t.Errorf("Bypass, %q: %+v", line, v)
			}
		}
	}
}
