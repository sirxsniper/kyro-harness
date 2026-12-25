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

// A service made, or changed to run another program, runs that program as
// SYSTEM whenever it starts (LocalSystem is a service's account by
// default), or as the account obj= or -Credential gives: asked in every
// mode, with the program, which is judged too. A service changed in
// another way changes the system, as before; in PowerShell plain sc is
// Set-Content.
func TestServicesRunTheirProgramAsSystem(t *testing.T) {
	onHost(t, "windows")
	for cmd, ask := range map[string]string{
		`sc create kx binPath= C:\x\svc.exe`:                               `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`sc config kx binPath= "C:\x\svc.exe --serve"`:                     `Run "C:\x\svc.exe --serve" as SYSTEM, as a service?`,
		`sc.exe create kx binPath= C:\x\svc.exe start= auto`:               `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`sc create kx binPath= C:\x\svc.exe obj= .\bob password= x`:        `Run "C:\x\svc.exe" as .\bob, as a service?`,
		`sc create kx binPath= C:\x\svc.exe obj= LocalSystem`:              `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`cmd /c "sc create kx binPath= C:\x\svc.exe"`:                      `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`New-Service -Name kx -BinaryPathName C:\x\svc.exe`:                `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`New-Service kx C:\x\svc.exe -StartupType Automatic`:               `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`New-Service -Name kx -BinaryPathName C:\x\svc.exe -Credential $c`: `Run "C:\x\svc.exe" as the user of the credential given, as a service?`,
		`Set-Service -Name kx -BinaryPathName C:\x\svc.exe`:                `Run "C:\x\svc.exe" as SYSTEM, as a service?`,
		`powershell -c "Set-Service kx -BinaryPathName 'C:\x\svc.exe -r'"`: `Run "C:\x\svc.exe -r" as SYSTEM, as a service?`,
		`sc create kx binPath= "cmd /c taskkill /PID 812 /F"`:              "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program.",
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	if v := checker(Full, Rules{}).Shell(`sc create kx binPath= C:\x\svc.exe`); v.Category != CatRunAs ||
		v.Unanswered != `Not run: "C:\x\svc.exe" would run as SYSTEM, which only the user can allow, and no one can be asked here. Do not run anything as another user or with more rights: say what needs it.` {
		t.Errorf("no one to ask: %s %q", v.Category, v.Unanswered)
	}
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	if v := ps.Shell(`sc.exe create kx binPath= C:\x\svc.exe`); v.Decision != AskUser || v.Category != CatRunAs {
		t.Errorf("sc.exe in PowerShell: %+v", v)
	}
	for _, c := range []struct {
		cmd string
		ps  bool
	}{
		{`sc config kx start= auto`, false}, {`sc create kx`, false}, {`Set-Service -Name kx -StartupType Manual`, false},
		{`New-Service -Name kx -BinaryPathName C:\x\svc.exe -WhatIf`, false}, {`sc create kx binPath= C:\x\svc.exe`, true},
	} {
		c0 := checker(Full, Rules{})
		c0.PowerShell = c.ps
		if v := c0.Shell(c.cmd); v.Decision != Allow || v.Category == CatRunAs {
			t.Errorf("%q (PowerShell %v): %+v", c.cmd, c.ps, v)
		}
	}
}

// A process started through WMI or CIM runs the command line it is given:
// that line is judged as the command it runs, so a change to an account, a
// run as another user or a stop of another program in it is asked about.
func TestWMIProcessesAreJudgedAsTheirCommand(t *testing.T) {
	onHost(t, "windows")
	for cmd, ask := range map[string]string{
		`wmic process call create "net user bob x"`:                                                               `Change the account bob's password?`,
		`wmic process call create "psexec -s cmd"`:                                                                `Run "cmd" as SYSTEM?`,
		`wmic process call create "taskkill /PID 812 /F"`:                                                         "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program.",
		`Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine='net user bob x'}`: `Change the account bob's password?`,
		`powershell -c "Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = 'net localgroup Administrators bob /add' }"`: `Add bob to the group Administrators?`,
		`powershell -c "([wmiclass]'Win32_Process').Create('net user Administrator /active:yes')"`:                                                            `Turn on the account Administrator?`,
		`powershell -c "([wmiclass]'\\.\root\cimv2:Win32_Process').Create('taskkill /PID 812 /F')"`:                                                           "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program.",
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	for cmd, ask := range map[string]string{
		`([wmiclass]'Win32_Process').Create('net user bob x')`:                                                    `Change the account bob's password?`,
		`Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine='net user bob x'}`: `Change the account bob's password?`,
	} {
		if v := ps.Shell(cmd); v.Decision != AskUser || v.Ask != ask {
			t.Errorf("%q in PowerShell: %v %s %q, want %q", cmd, v.Decision, v.Category, v.Ask, ask)
		}
	}
	// A process that does none of that is left to the mode, as before.
	for _, cmd := range []string{`wmic process call create "notepad.exe"`, `powershell -c "([wmiclass]'Win32_Process').Create('notepad.exe')"`} {
		if v := checker(Full, Rules{}).Shell(cmd); v.Decision != Allow || v.Ask != "" {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
}
