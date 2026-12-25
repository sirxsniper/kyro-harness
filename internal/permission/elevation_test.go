package permission

import "testing"

// Windows' own sudo (sudo.exe of Windows 11) runs its command as an
// administrator, as gsudo does: asked in every mode, with the command,
// which is judged too. On Windows every sudo is Windows', in Git Bash too,
// which has none of its own, whatever it runs (npm, node, git). A command
// that says more (an account changed, a process of another program
// stopped) is asked that. sudo config only sets sudo up. Linux's and
// macOS's sudo, PowerShell's on them too, is left to the mode as before.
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
		`sudo npm install -g pnpm`:                                  `Run "npm install -g pnpm" as an administrator?`,
		`sudo node build.js`:                                        `Run "node build.js" as an administrator?`,
		`sudo python build.py`:                                      `Run "python build.py" as an administrator?`,
		`sudo git config --system core.longpaths true`:              `Run "git config --system core.longpaths true" as an administrator?`,
		`sudo -u bob whoami`:                                        `Run "whoami" as an administrator?`,
		`sudo ls`:                                                   `Run "ls" as an administrator?`,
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
	onHost(t, "linux")
	if v := checker(Full, Rules{}).Shell(`sudo cmd /c whoami`); v.Decision != Allow || v.Category == CatRunAs {
		t.Errorf("Linux's sudo: %+v", v)
	}
	for host, cmds := range map[string][]string{
		"linux":  {`sudo apt update`, `pwsh -c "sudo apt update"`, `pwsh -Command "sudo -u bob whoami"`},
		"darwin": {`sudo ls`, `pwsh -c "sudo ls"`},
	} {
		onHost(t, host)
		ps := checker(Full, Rules{})
		ps.PowerShell = true
		for _, c := range []*Checker{checker(Full, Rules{}), ps} {
			for _, cmd := range cmds {
				if v := c.Shell(cmd); v.Decision != Allow || v.Category != CatSystem || v.Ask != "" {
					t.Errorf("%q on %s (PowerShell %v): %+v", cmd, host, c.PowerShell, v)
				}
			}
		}
		if v := checker(Ask, Rules{}).Shell(`pwsh -c "sudo apt update"`); v.Decision != AskUser || v.Category != CatSystem || v.Ask != "" {
			t.Errorf("PowerShell's sudo on %s in Ask: %+v", host, v)
		}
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
// Its first word is a program, as cmd /c reads it, not PowerShell's alias:
// sc there is sc.exe, not Set-Content.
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
		`wmic process call create "sc create kx binPath= C:\kx.exe"`:                                                                                          `Run "C:\kx.exe" as SYSTEM, as a service?`,
		`Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine='sc create kx binPath= C:\kx.exe'}`:                            `Run "C:\kx.exe" as SYSTEM, as a service?`,
		`powershell -c "([wmiclass]'Win32_Process').Create('sc config kx binPath= C:\kx.exe')"`:                                                               `Run "C:\kx.exe" as SYSTEM, as a service?`,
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
		`([wmiclass]'Win32_Process').Create('net user bob x')`:                                                                     `Change the account bob's password?`,
		`Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine='net user bob x'}`:                  `Change the account bob's password?`,
		`Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine='sc create kx binPath= C:\kx.exe'}`: `Run "C:\kx.exe" as SYSTEM, as a service?`,
		`([wmiclass]'Win32_Process').Create('sc create kx binPath= C:\kx.exe')`:                                                    `Run "C:\kx.exe" as SYSTEM, as a service?`,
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

// Code that starts a program as an administrator, through ShellExecute
// with the runas verb (Shell.Application's or Windows') or a .NET
// ProcessStartInfo whose Verb is runas, asks as a run as another user does,
// with the program when it is written out; that program is judged too.
func TestShellExecuteRunAsRunsAsAnAdministrator(t *testing.T) {
	onHost(t, "windows")
	check := projectWith(t, map[string]string{
		"up.vbs":  "Set sh = CreateObject(\"Shell.Application\")\r\nsh.ShellExecute \"cmd.exe\", \"/c net user bob x\", \"\", \"runas\", 1\r\n",
		"up.py":   "import ctypes, sys\nctypes.windll.shell32.ShellExecuteW(None, 'runas', sys.executable, ' '.join(sys.argv), None, 1)\n",
		"up.js":   "const winax = require('winax');\nnew winax.Object('Shell.Application').ShellExecute('cmd.exe', '/c whoami', '', 'runas', 1);\n",
		"up.ps1":  "$psi = New-Object System.Diagnostics.ProcessStartInfo\r\n$psi.FileName = 'powershell.exe'\r\n$psi.Arguments = '-File setup.ps1'\r\n$psi.Verb = 'runas'\r\n[System.Diagnostics.Process]::Start($psi)\r\n",
		"open.py": "import ctypes\n# ShellExecuteW(None, 'runas', ...) would ask for rights; this opens the page only\nctypes.windll.shell32.ShellExecuteW(None, 'open', 'https://example.com', None, None, 1)\n",
		"doc.py":  "def elevate():\n    \"\"\"Use ShellExecute(0, 'runas', 'cmd.exe') when rights are needed.\"\"\"\n    return None\n",
	})
	for cmd, ask := range map[string]string{
		`powershell -c "(New-Object -ComObject Shell.Application).ShellExecute('cmd.exe', '/c whoami', '', 'runas')"`:                              `Run "cmd.exe /c whoami" as an administrator?`,
		`powershell -c "$psi = New-Object System.Diagnostics.ProcessStartInfo 'cmd.exe'; $psi.Verb = 'runas'; [Diagnostics.Process]::Start($psi)"`: `Run "cmd.exe" as an administrator?`,
		`cscript //nologo up.vbs`: `Run "cmd.exe /c net user bob x" as an administrator?`,
		`python up.py`:            `Run a program as an administrator?`,
		`node up.js`:              `Run "cmd.exe /c whoami" as an administrator?`,
		`powershell -File up.ps1`: `Run "powershell.exe -File setup.ps1" as an administrator?`,
		`python -c "import ctypes; ctypes.windll.shell32.ShellExecuteW(None, 'runas', 'cmd.exe', '/c whoami', None, 1)"`: `Run "cmd.exe /c whoami" as an administrator?`,
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Category != CatRunAs || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	ps := check(Full)
	ps.PowerShell = true
	if v := ps.Shell(`$sh = New-Object -ComObject Shell.Application; $sh.ShellExecute('notepad.exe', '', '', 'runas')`); v.Decision != AskUser || v.Ask != `Run "notepad.exe" as an administrator?` {
		t.Errorf("in PowerShell: %+v", v)
	}
	judgedAsBefore(t, check, false, `python open.py`, `python doc.py`,
		`powershell -c "(New-Object -ComObject Shell.Application).ShellExecute('notepad.exe')"`)
}
