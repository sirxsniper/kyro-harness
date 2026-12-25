package permission

import "testing"

// Windows' own sudo (sudo.exe of Windows 11) runs its command as an
// administrator, as gsudo does: asked in every mode, with the command,
// which is judged too. On Windows, and in a PowerShell or cmd script. A
// command that says more (an account changed, a process of another
// program stopped) is asked that. sudo config only sets sudo up; Linux's
// sudo is left to the mode as before. In Git Bash, which has no sudo of
// its own, sudo is Windows' when it runs a Windows program or is given
// Windows' options; a line written for Linux's (sudo apt, sudo -u bob) is
// judged as Linux's.
func TestWindowsSudoRunsAsAnAdministrator(t *testing.T) {
	onHost(t, "windows")
	for cmd, ask := range map[string]string{
		`sudo cmd /c whoami`:                                        `Run "cmd /c whoami" as an administrator?`,
		`sudo notepad`:                                              `Run "notepad" as an administrator?`,
		`sudo --inline npm install -g pnpm`:                         `Run "npm install -g pnpm" as an administrator?`,
		`sudo -E --new-window powershell`:                           `Run "powershell" as an administrator?`,
		`cmd /c "sudo net session"`:                                 `Run "net session" as an administrator?`,
		`powershell -c "sudo reg add HKLM\Software\X /v Y /d 1 /f"`: `Run "reg add HKLM\Software\X /v Y /d 1 /f" as an administrator?`,
		`sudo net user bob secret`:                                  `Change the account bob's password?`,
		`sudo taskkill /PID 812 /F`:                                 "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program.",
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	v := checker(Full, Rules{}).Shell(`sudo cmd /c whoami`)
	if v.Category != CatRunAs || v.Unanswered != `Not run: "cmd /c whoami" would run as an administrator, which only the user can allow, and no one can be asked here. Do not run anything as another user or with more rights: say what needs it.` {
		t.Errorf("no one to ask: %s %q", v.Category, v.Unanswered)
	}
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	if v := ps.Shell(`sudo notepad`); v.Decision != AskUser || v.Ask != `Run "notepad" as an administrator?` {
		t.Errorf("sudo in PowerShell: %+v", v)
	}
	for _, cmd := range []string{`sudo config --enable normal`, `sudo`} {
		if v := checker(Full, Rules{}).Shell(cmd); v.Decision != Allow || v.Category != CatSystem {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{`sudo apt-get install -y curl`, `sudo -u bob whoami`} {
		if v := checker(Full, Rules{}).Shell(cmd); v.Decision != Allow || v.Category != CatSystem {
			t.Errorf("%q written for Linux's sudo: %+v", cmd, v)
		}
	}
	onHost(t, "linux")
	if v := checker(Full, Rules{}).Shell(`sudo cmd /c whoami`); v.Decision != Allow || v.Category == CatRunAs {
		t.Errorf("Linux's sudo: %+v", v)
	}
}
