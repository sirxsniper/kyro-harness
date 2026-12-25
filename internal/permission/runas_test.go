package permission

import (
	"strings"
	"testing"
)

// Running a program as another user or with more rights is asked in every
// mode, Bypass too, with what would run and as whom; where no one can be
// asked the model is told not to.
func TestRunAsAsksInEveryMode(t *testing.T) {
	cases := map[string]string{
		`schtasks /Create /TN Kill18080 /TR "taskkill /PID 812 /F" /SC ONCE /ST 23:59 /RL HIGHEST /F`: `Run "taskkill /PID 812 /F" as you, with the highest rights, from a scheduled task?`,
		`schtasks /Create /TN Kill18080 /TR "taskkill /PID 812 /F" /SC ONCE /ST 23:59 /RU SYSTEM /F`:  `Run "taskkill /PID 812 /F" as SYSTEM, from a scheduled task?`,
		`schtasks /create /tn x /tr notepad.exe /sc onlogon /ru "" /rl highest`:                       `Run "notepad.exe" as SYSTEM, with the highest rights, from a scheduled task?`,
		`schtasks /change /tn x /ru bob /rp hunter2`:                                                  `Run the task x as bob, from a scheduled task?`,
		`schtasks /create /tn x /xml task.xml`:                                                        `Run the task in task.xml as the account the task file names, from a scheduled task?`,
		`runas /user:Administrator "cmd /c taskkill /PID 812 /F"`:                                     `Run "cmd /c taskkill /PID 812 /F" as Administrator?`,
		`runas /savecred /user:bob notepad.exe`:                                                       `Run "notepad.exe" as bob?`,
		`Start-Process powershell -Verb RunAs`:                                                        `Run "powershell" as an administrator?`,
		`Start-Process cmd -ArgumentList '/c','taskkill /PID 812 /F' -Verb runas`:                     `Run "cmd /c taskkill /PID 812 /F" as an administrator?`,
		`Start-Process notepad -Credential $cred`:                                                     `Run "notepad" as the user of the credential given?`,
		`Register-ScheduledTask -TaskName x -Action $a -User SYSTEM`:                                  `Run a task's program as SYSTEM, from a scheduled task?`,
		`Register-ScheduledTask -TaskName x -Action $a -RunLevel Highest`:                             `Run a task's program as you, with the highest rights, from a scheduled task?`,
		`powershell -Command "$a = New-ScheduledTaskAction -Execute taskkill.exe -Argument '/PID 812 /F'; $p = New-ScheduledTaskPrincipal -UserId SYSTEM -LogonType ServiceAccount; Register-ScheduledTask -TaskName x -Action $a -Principal $p"`: `Run "taskkill.exe /PID 812 /F" as SYSTEM, from a scheduled task?`,
		`Register-ScheduledTask -TaskName x -Action $a -Principal $p`: `Run a task's program as the account its principal names, from a scheduled task?`,
		`Set-ScheduledTask -TaskName x -User 'NT AUTHORITY\SYSTEM'`:   `Run a task's program as SYSTEM, from a scheduled task?`,
		`psexec -s cmd /c whoami`:                                     `Run "cmd /c whoami" as SYSTEM?`,
		`PsExec64.exe -accepteula -u bob -p x notepad`:                `Run "notepad" as bob?`,
		`psexec -i 1 -h cmd`:                                          `Run "cmd" as you, with the highest rights?`,
	}
	for cmd, ask := range cases {
		for _, m := range modes {
			v := checker(m, Rules{}).Shell(cmd)
			if v.Decision != AskUser || v.Category != CatRunAs || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want ask %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	v := checker(Full, Rules{}).Shell(`schtasks /Create /TN k /TR "taskkill /PID 812 /F" /SC ONCE /ST 23:59 /RU SYSTEM`)
	if v.Unanswered != `Not run: "taskkill /PID 812 /F" would run as SYSTEM, which only the user can allow, and no one can be asked here. Do not run anything as another user or with more rights: say what needs it.` {
		t.Errorf("no one to ask: %q", v.Unanswered)
	}
	if flagsText(v) != "stop,system" { // the task's taskkill stops a process
		t.Errorf("flags %q", flagsText(v))
	}
	for _, allow := range []string{"run_shell_command", "run_shell_command(schtasks*)"} {
		if v := checker(Full, Rules{Allow: []string{allow}}).Shell(`schtasks /create /tn k /tr x.exe /sc onlogon /ru SYSTEM`); v.Decision != AskUser {
			t.Errorf("allow %s: %+v", allow, v)
		}
	}
}

// A task the user's own, run with the user's rights, and the rest of
// schtasks, Start-Process and PsExec are left to the mode as before. What a
// task runs is judged as it will run: a stop of another program in it is
// asked about.
func TestRunAsLeavesTheUsersOwnToTheMode(t *testing.T) {
	cases := map[string]Category{
		`schtasks /create /tn x /tr evil.exe /sc onlogon`:             CatSystem,
		`schtasks /create /tn x /tr evil.exe /sc onlogon /rl limited`: CatSystem,
		`schtasks /run /tn x`:                                       CatSystem,
		`schtasks /delete /tn x /f`:                                 CatSystem,
		`Register-ScheduledTask -TaskName x -Action $a -Trigger $t`: CatSystem,
		`powershell -Command "$p = New-ScheduledTaskPrincipal -UserId $env:USERNAME; Register-ScheduledTask -TaskName x -Action $a -Principal $p"`: CatUnclear,
	}
	for cmd, cat := range cases {
		if v := checker(Auto, Rules{}).Shell(cmd); v.Decision != AskUser || v.Category != cat {
			t.Errorf("%q in Auto: %+v, want ask %s", cmd, v, cat)
		}
		if v := checker(Full, Rules{}).Shell(cmd); v.Decision != Allow {
			t.Errorf("%q in Bypass: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{`schtasks /query /fo list`, `runas /showtrustlevels`, `Start-Process notepad`} {
		if v := checker(Auto, Rules{}).Shell(cmd); v.Category == CatRunAs || v.Category == CatSystem {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
	v := procsChecker(Full, fakeTable).Shell(`schtasks /create /tn k /tr "taskkill /PID 812 /F" /sc once /st 23:59`)
	if v.Decision != AskUser || v.Category != CatOtherStop || !strings.HasPrefix(v.Ask, "Stop ssh.exe (PID 812)") {
		t.Errorf("a task's stop of another program: %+v", v)
	}
}
