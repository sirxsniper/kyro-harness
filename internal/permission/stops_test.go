package permission

import (
	"errors"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Kyro Desktop's every-time card says why it asks on the line above
// ("stops a program Kyro did not start"), so the question names what would
// stop (design spec 8g); Kyro Code's question is as it was.
func TestStopAskInKyroDesktopsWords(t *testing.T) {
	one, two := []Proc{{PID: 25360, Name: "notepad.exe"}}, []Proc{{PID: 812, Name: "ssh.exe"}, {PID: 900, Name: "nginx.exe"}}
	if got := stopAsk(one); got != "Stop notepad.exe (PID 25360), which Kyro did not start? It belongs to another program." {
		t.Fatalf("Kyro Code: %q", got)
	}
	product.Set(product.KyroDesktop)
	t.Cleanup(func() { product.Set(product.KyroCode) })
	if got := stopAsk(one); got != "It would stop: notepad.exe (pid 25360), which another program started." {
		t.Fatalf("Kyro Desktop: %q", got)
	}
	if got := stopAsk(two); got != "It would stop: ssh.exe (pid 812) and nginx.exe (pid 900), which other programs started." {
		t.Fatalf("Kyro Desktop, two: %q", got)
	}
}

// A table of processes, as Checker.Procs gives it: the user's ssh tunnel
// and nginx, a php server the user started before Kyro, and Kyro's own
// php servers and node. Nothing here is a real process: the commands are
// judged, never run.
var fakeTable = []Proc{
	{PID: 812, Name: "ssh.exe"},
	{PID: 4100, Name: "php.exe", Own: true},
	{PID: 4104, Name: "php.exe", Own: true},
	{PID: 5000, Name: "php.exe"},
	{PID: 6000, Name: "node.exe", Own: true},
	{PID: 7000, Name: "node", Cmd: "node server.js --port 3000", Own: true},
	{PID: 7100, Name: "nginx", Cmd: "nginx: master process /usr/sbin/nginx"},
}

func procsChecker(m Mode, table []Proc) *Checker {
	c := checker(m, Rules{})
	c.Procs = func() ([]Proc, error) { return table, nil }
	return c
}

// A stop whose target written out is a program Kyro did not start is asked
// in every mode, Bypass too, with what it would stop; where no one can be
// asked the model is told to leave it running and take another port.
func TestStopOfAnotherProgramAsksInEveryMode(t *testing.T) {
	onHost(t, "linux")
	ssh := "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program."
	cases := map[string]string{
		`taskkill /PID 812 /F`:                           ssh,
		`taskkill //PID 812 //F`:                         ssh,
		`taskkill /F /FI "PID eq 812"`:                   ssh,
		`taskkill /F /FI "PID gt 811" /FI "PID lt 813"`:  ssh,
		`taskkill /F /IM ssh.exe`:                        ssh,
		`taskkill /F /IM ss*`:                            ssh,
		`cmd /c taskkill /PID 812 /F`:                    ssh,
		`tskill 812`:                                     ssh,
		`tskill ssh`:                                     ssh,
		`kill 812`:                                       ssh,
		`kill -9 812`:                                    ssh,
		`kill -s KILL 812`:                               ssh,
		`kill -TERM -- -812`:                             ssh,
		`kill -f 812`:                                    ssh,
		`kill 4100 812`:                                  ssh,
		`timeout 5 kill 812`:                             ssh,
		`Stop-Process -Id 812 -Force`:                    ssh,
		`Stop-Process 812`:                               ssh,
		`Stop-Process -Id 0x32C -Force`:                  ssh,
		`Stop-Process -Id 812.0 -Force`:                  ssh,
		`powershell -c "Stop-Process -Id @(812) -Force"`: ssh,
		`Stop-Process -Id 812 -Force -WhatIf:$false`:     ssh,
		`powershell -c "Get-Process | Where-Object { $_.Name -eq \"ssh\" } | Stop-Process"`: ssh,
		`powershell -c "Get-Process | Where-Object Id -eq 812 | Stop-Process"`:              ssh,
		`pwsh -c "Get-Process | ? { $_.Name -like 'ss*' } | spps"`:                          ssh,
		`Get-Process | Where-Object -Property Id -EQ -Value 812 | Stop-Process -Force`:      ssh,
		`pwsh -c "gps -Id 0x32c | spps"`:                                                    ssh,
		`pwsh -c "spps -Name ssh"`:                                                          ssh,
		`powershell -Command "Stop-Process -Name ssh -Force"`:                               ssh,
		`pwsh -c "kill 812"`:             ssh,
		`Get-Process ssh | Stop-Process`: ssh,
		`Get-Process -Id 812 | Where-Object { $_.CPU -gt 1 } | Stop-Process -Force`: ssh,
		`wmic process where processid=812 delete`:                                   ssh,
		`wmic process where "name='ssh.exe'" call terminate`:                        ssh,
		`taskkill /IM php.exe /F`:                                                   "Stop php.exe (PID 5000), which Kyro did not start? It belongs to another program.",
		`pkill nginx`:                                                               "Stop nginx (PID 7100), which Kyro did not start? It belongs to another program.",
		`pkill -f "nginx: master"`:                                                  "Stop nginx (PID 7100), which Kyro did not start? It belongs to another program.",
		`killall nginx`:                                                             "Stop nginx (PID 7100), which Kyro did not start? It belongs to another program.",
		`kill -9 -1`:                                                                "Stop ssh.exe (PID 812), php.exe (PID 5000) and nginx (PID 7100), which Kyro did not start? They belong to other programs.",
	}
	for cmd, ask := range cases {
		for _, m := range modes {
			v := procsChecker(m, fakeTable).Shell(cmd)
			if v.Decision != AskUser || v.Category != CatOtherStop || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want ask %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
			if flagsText(v) != "stop" {
				t.Errorf("%q: flags %q", cmd, flagsText(v))
			}
		}
	}
	v := procsChecker(Full, fakeTable).Shell(`taskkill /PID 812 /F`)
	if v.Unanswered != "Not run: ssh.exe (PID 812) was not started by Kyro: leave it running. A port it holds is taken: use another port." {
		t.Errorf("no one to ask: %q", v.Unanswered)
	}
	if v.Reason != reasonOtherStop {
		t.Errorf("reason %q", v.Reason)
	}
	v = procsChecker(Full, fakeTable).Shell(`taskkill /IM php.exe /PID 812`)
	if !strings.HasPrefix(v.Unanswered, "Not run: php.exe (PID 5000) and ssh.exe (PID 812) were not started by Kyro: leave them running.") {
		t.Errorf("no one to ask, two: %q", v.Unanswered)
	}
}

// Kyro's own processes are stopped as before: a PID or name it started, a
// job, and what it cannot read ($!, $pid, a pipe from lsof) are left to the
// mode, as are a PID that does not run, a service, and a process list that
// cannot be read.
func TestStopOfOwnOrUnknownLeftToTheMode(t *testing.T) {
	onHost(t, "linux")
	own := []string{
		`taskkill /PID 4100 /F`,
		`taskkill /F /T /PID 4100 /PID 4104`,
		`Stop-Process -Id 4104`,
		`kill 4100`,
		`kill -9 6000`,
		`kill %1`,
		`kill $!`,
		`php -S localhost:18081 -t public & pid=$!; sleep 1; curl -s localhost:18081; kill $pid`,
		`taskkill /IM node.exe /F`,
		`Stop-Process -Name node`,
		`pkill -f "node server.js"`,
		`killall node`,
		`taskkill /PID $pid /F`,
		`Stop-Process -Id $p.Id`,
		`kill $(lsof -t -i:18080)`,
		`netstat -ano | grep 18080 | awk '{print $5}' | xargs kill`,
		`lsof -ti:18080 | xargs kill -9`,
		`Get-NetTCPConnection -LocalPort 18080 | Stop-Process`,
		`Get-Process | Where-Object { $_.Id -eq $pid } | Stop-Process`,
		`Get-Process | Where-Object Id -eq 4100 | Stop-Process`,
		`Get-Process php | Where-Object { $_.Id -eq 4100 } | Stop-Process`,
		`Get-Process | Sort-Object CPU -Descending | Select-Object -First 1 | Stop-Process`,
		`Get-Process | Where-Object { $_.CPU -gt 100 } | Stop-Process`,
		`kill 99999`,
		`taskkill /IM nothing.exe`,
		`taskkill /S otherpc /PID 812`,
		`Stop-Process -Id 812 -WhatIf`,
		`Stop-Process -Id 812 -wh:$true`,
		`Stop-Process -Id @($p.Id) -Force`,
		`Stop-Service spooler`,
		`wmic process where processid=4100 delete`,
	}
	for _, cmd := range own {
		auto, full := procsChecker(Auto, fakeTable).Shell(cmd), procsChecker(Full, fakeTable).Shell(cmd)
		if full.Decision != Allow || auto.Category == CatOtherStop || auto.Ask != "" {
			t.Errorf("%q: Auto %v %s %q, Bypass %v %s", cmd, auto.Decision, auto.Category, auto.Ask, full.Decision, full.Category)
		}
	}
	if v := procsChecker(Full, fakeTable).Shell(`Get-Process | Stop-Process`); v.Decision != AskUser || v.Category != CatOtherStop {
		t.Errorf("every process: %+v", v)
	}
	if v := procsChecker(Auto, fakeTable).Shell(`kill 4100`); v.Decision != AskUser || v.Category != CatStop {
		t.Errorf("Auto still asks before stopping: %+v", v)
	}
	failing := checker(Full, Rules{})
	failing.Procs = func() ([]Proc, error) { return nil, errors.New("no process list") }
	for _, c := range []*Checker{failing, checker(Full, Rules{})} {
		if v := c.Shell(`taskkill /PID 812 /F`); v.Decision != Allow || v.Category != CatStop {
			t.Errorf("without a process list: %+v", v)
		}
	}
}

// No saved rule lets a stop of another program run unasked, and a deny
// rule still refuses it. The list is read once for a call, its Bypass
// judgement and Auto's together, and only for a stop that names a target.
func TestStopOfAnotherProgramRules(t *testing.T) {
	for _, allow := range []string{"run_shell_command", "run_shell_command(taskkill*)", "Kind(stop taskkill)"} {
		c := procsChecker(Full, fakeTable)
		c.Rules.Allow = []string{allow}
		if v := c.Shell(`taskkill /PID 812 /F`); v.Decision != AskUser {
			t.Errorf("allow %s: %+v", allow, v)
		}
	}
	c := procsChecker(Full, fakeTable)
	c.Rules.Deny = []string{"run_shell_command(taskkill*)"}
	if v := c.Shell(`taskkill /PID 812 /F`); v.Decision != Deny {
		t.Errorf("deny: %+v", v)
	}
	n := 0
	c = checker(Full, Rules{})
	c.Procs = func() ([]Proc, error) { n++; return fakeTable, nil }
	v := c.Tool("run_shell_command", map[string]any{"command": "taskkill /PID 812 /F"})
	if v.Decision != AskUser || v.Unasked || n != 1 {
		t.Errorf("Tool in Bypass: %+v, the list read %d times", v, n)
	}
	n = 0
	c.Tool("run_shell_command", map[string]any{"command": "npm test && kill $!"})
	if n != 0 {
		t.Errorf("the list was read for a line without a target written out: %d", n)
	}
}

// The way each stop command names its targets.
func TestStopTargets(t *testing.T) {
	onHost(t, "linux")
	pids := func(cmd string) string {
		var out []string
		for _, f := range Classify(cmd, testRoot, testHome) {
			for _, p := range fakeTable {
				for _, s := range f.stops {
					if s.hits(p) {
						out = append(out, p.Name)
					}
				}
			}
		}
		return strings.Join(out, ",")
	}
	for cmd, want := range map[string]string{
		`kill -l 9`:                             "",
		`kill -0 812`:                           "",
		`kill -p php`:                           "",
		`pkill -x node`:                         "node.exe,node",
		`pkill -i NGINX`:                        "nginx",
		`pkill -u 1000`:                         "ssh.exe,php.exe,php.exe,php.exe,node.exe,node,nginx",
		`pkill -F /run/x.pid`:                   "",
		`pkill -P 4100`:                         "php.exe",
		`pkill -P 4100,812 php`:                 "ssh.exe,php.exe",
		`pkill --parent=812`:                    "ssh.exe",
		`pkill -s 812`:                          "ssh.exe",
		`pkill -g0 node`:                        "",
		`pkill -P $$`:                           "",
		`pkill -P "$pid" php`:                   "",
		`pkill -U 1000 php`:                     "php.exe,php.exe,php.exe",
		`pkill -v node`:                         "ssh.exe,php.exe,php.exe,php.exe,node.exe,node,nginx",
		`pkill -9 -f node`:                      "node",
		`killall -r 'ngi.x'`:                    "nginx",
		`killall -l`:                            "",
		`killall -I PHP`:                        "php.exe,php.exe,php.exe",
		`taskkill /FI "IMAGENAME eq node.exe"`:  "node.exe,node",
		`taskkill /FI "USERNAME eq bob"`:        "ssh.exe,php.exe,php.exe,php.exe,node.exe,node,nginx",
		`taskkill /FI "USERNAME eq %USERNAME%"`: "",
		`taskkill /FI "PID eq $pid" /F`:         "",
		`taskkill /F /FI "PID gt 811" /FI "PID lt 813"`:            "ssh.exe",
		`taskkill /F /FI "PID ne 4100" /IM php.exe`:                "php.exe,php.exe",
		`taskkill /F /FI "IMAGENAME ne php.exe" /FI "PID ge 6000"`: "node.exe,node,nginx",
		`taskkill /FI "PID le 812" /FI "SESSION eq 0"`:             "ssh.exe",
		`taskkill /IM php.exe /FI "WINDOWTITLE eq dev*"`:           "php.exe,php.exe,php.exe",
		`Stop-Process -Name php*`:                                  "php.exe,php.exe,php.exe",
		`pwsh -c "gps node | spps"`:                                "node.exe,node",
		`wmic process where "name like 'ph%'" delete`:              "php.exe,php.exe,php.exe",
		`wmic process where processid=812 get name`:                "",
		`wmic /node:otherpc process where processid=812 delete`:    "",
	} {
		if got := pids(cmd); got != want {
			t.Errorf("%s: %q, want %q", cmd, got, want)
		}
	}
}

// In Git Bash kill takes the shell's own PIDs, not Windows': a number names
// no process Kyro can check, and is left to the mode, but with -f or -W,
// which take Windows' PIDs.
func TestGitBashKillTakesItsOwnPIDs(t *testing.T) {
	onHost(t, "windows")
	if v := procsChecker(Full, fakeTable).Shell(`kill 812`); v.Decision != Allow || v.Category != CatStop {
		t.Errorf("kill 812 in Git Bash: %+v", v)
	}
	for _, cmd := range []string{`kill -f 812`, `kill -W 812`, `/usr/bin/kill -fW 812`, `kill -Wf -9 812`, `kill --forc 812`, `kill --winp 812`, `kill -s KILL -f 812`, `taskkill /PID 812 /F`, `pwsh -c "kill 812"`, `spps -Name ssh`, `gps ssh | spps`} {
		if v := procsChecker(Full, fakeTable).Shell(cmd); v.Decision != AskUser || v.Category != CatOtherStop {
			t.Errorf("%s in Git Bash: %+v", cmd, v)
		}
	}
}

// pkill -P stops a parent's children: $$ is the line's own shell, whose
// children are Kyro's own, and a parent written out is judged as its
// children are, by whether Kyro started it. Only a user or a group named
// without a pattern reaches every process.
func TestPkillParentIsItsChildren(t *testing.T) {
	onHost(t, "linux")
	for _, cmd := range []string{
		`npm run dev & sleep 5; curl -s localhost:3000; pkill -P $$`,
		`trap 'pkill -P $$' EXIT; npm test`,
		`pkill -P 4100`,
		`pkill -P $$ php`,
		`pkill -9 -P "$server_pid"`,
	} {
		if v := procsChecker(Full, fakeTable).Shell(cmd); v.Decision != Allow || v.Category == CatOtherStop {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
	if v := procsChecker(Full, fakeTable).Shell(`pkill -P 812`); v.Decision != AskUser || v.Ask != "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program." {
		t.Errorf("the children of another program: %+v", v)
	}
	if v := procsChecker(Full, fakeTable).Shell(`pkill -u 1000`); v.Decision != AskUser || v.Category != CatOtherStop {
		t.Errorf("a user's every process: %+v", v)
	}
}

// pkill -f matches command lines: a process whose command line the system
// does not give (another user's on macOS) is not matched by a word of the
// pattern found in its name.
func TestPkillFullNeedsTheCommandLine(t *testing.T) {
	onHost(t, "darwin")
	table := []Proc{{PID: 4100, Name: "php", Cmd: "php -S localhost:8000", Own: true}, {PID: 5100, Name: "Python"}, {PID: 5200, Name: "node"}}
	for _, cmd := range []string{`pkill -f "python -m http.server"`, `pkill -f "node server.js"`, `pkill -f php`} {
		if v := procsChecker(Full, table).Shell(cmd); v.Decision != Allow || v.Category != CatStop {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
	table = append(table, Proc{PID: 5300, Name: "Python", Cmd: "/usr/bin/python3 -m http.server 8000"})
	if v := procsChecker(Full, table).Shell(`pkill -f "python3 -m http.server"`); v.Decision != AskUser || v.Ask != "Stop Python (PID 5300), which Kyro did not start? It belongs to another program." {
		t.Errorf("a command line the system gives: %+v", v)
	}
}

// Where Kyro's shell is PowerShell (Windows without Git Bash), kill is
// Stop-Process and takes Windows' PIDs: it is checked as Stop-Process is.
func TestPowerShellKillIsStopProcess(t *testing.T) {
	onHost(t, "windows")
	ps := func(m Mode) *Checker {
		c := procsChecker(m, fakeTable)
		c.PowerShell = true
		return c
	}
	for _, cmd := range []string{`kill 812`, `kill -Id 812 -Force`, `kill -Name ssh`, `npm test; kill 812`} {
		for _, m := range modes {
			if v := ps(m).Shell(cmd); v.Decision != AskUser || v.Category != CatOtherStop {
				t.Errorf("%q in %v: %+v", cmd, m, v)
			}
		}
	}
	for _, cmd := range []string{`kill 4100`, `kill -Id $p.Id`, `Stop-Process -Id 4104 -Force`} {
		if v := ps(Full).Shell(cmd); v.Decision != Allow || v.Category != CatStop {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
	if v := procsChecker(Full, fakeTable).Shell(`kill 812`); v.Decision != Allow {
		t.Errorf("Git Bash's kill takes its own PIDs: %+v", v)
	}
}

// A program named by its Windows path, with \ between its folders, is the
// program it names, in Git Bash and in cmd or PowerShell.
func TestWindowsPathNamesTheProgram(t *testing.T) {
	onHost(t, "windows")
	for cmd, ask := range map[string]string{
		`"C:\Windows\System32\taskkill.exe" //PID 812 //F`:                                         "Stop ssh.exe (PID 812)",
		`C:\\Windows\\System32\\taskkill.exe //PID 812 //F`:                                        "Stop ssh.exe (PID 812)",
		`cmd /c "C:\Windows\System32\taskkill.exe /PID 812 /F"`:                                    "Stop ssh.exe (PID 812)",
		`powershell -c "C:\Windows\System32\taskkill.exe /PID 812 /F"`:                             "Stop ssh.exe (PID 812)",
		`"C:\Windows\System32\schtasks.exe" /Create /TN k /TR x.exe /SC ONCE /ST 23:59 /RU SYSTEM`: `Run "x.exe" as SYSTEM, from a scheduled task?`,
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || !strings.HasPrefix(v.Ask, ask) {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	if v := procsChecker(Full, fakeTable).Shell(`"C:\Windows\System32\taskkill.exe" //PID 4100 //F`); v.Decision != Allow || v.Category != CatStop {
		t.Errorf("a stop of Kyro's own: %+v", v)
	}
}

// cmd runs the line after /c also when it is joined to it.
func TestCmdLineJoinedToItsSwitch(t *testing.T) {
	onHost(t, "windows")
	for _, cmd := range []string{`cmd /ctaskkill /PID 812 /F`, `cmd //ctaskkill //PID 812`, `cmd /d /Ktaskkill /PID 812`, `cmd /c"taskkill /PID 812 /F"`} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Category != CatOtherStop {
				t.Errorf("%q in %v: %+v", cmd, m, v)
			}
		}
	}
	if v := procsChecker(Full, fakeTable).Shell(`cmd /cnpm test`); v.Decision != Allow || v.Category != CatShell {
		t.Errorf("cmd /cnpm test: %+v", v)
	}
}

// A process ended through CIM or WMI, by its Terminate method or by
// removing its Win32_Process instance, is a stop: of the processes the
// query, the filter or the path names, or every process without one.
func TestCimAndWmiStops(t *testing.T) {
	onHost(t, "windows")
	ssh := "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program."
	for cmd, ask := range map[string]string{
		`powershell -c "Get-CimInstance Win32_Process -Filter 'ProcessId = 812' | Invoke-CimMethod -MethodName Terminate"`: ssh,
		`powershell -c "Get-CimInstance Win32_Process -Filter 'ProcessId = 812' | Remove-CimInstance"`:                     ssh,
		`powershell -c "Get-WmiObject Win32_Process -Filter 'ProcessId=812' | Invoke-WmiMethod -Name Terminate"`:           ssh,
		`powershell -c "gwmi -Class Win32_Process -Filter \"Name='ssh.exe'\" | Remove-WmiObject"`:                          ssh,
		`Invoke-CimMethod -Query "SELECT * FROM Win32_Process WHERE Name='ssh.exe'" -MethodName Terminate`:                 ssh,
		`Invoke-WmiMethod -Path "Win32_Process.Handle='812'" -Name Terminate`:                                              ssh,
		`wmic path win32_process where processid=812 delete`:                                                               ssh,
		`wmic path Win32_Process where "ProcessId=812" call terminate`:                                                     ssh,
		`Get-CimInstance Win32_Process -Filter "Name='php.exe'" | Invoke-CimMethod -MethodName Terminate`:                  "Stop php.exe (PID 5000), which Kyro did not start? It belongs to another program.",
		`wmic process delete`: "Stop ssh.exe (PID 812), php.exe (PID 5000) and nginx (PID 7100), which Kyro did not start? They belong to other programs.",
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Category != CatOtherStop || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	for _, cmd := range []string{
		`Get-CimInstance Win32_Process -Filter 'ProcessId = 4100' | Invoke-CimMethod -MethodName Terminate`,
		`Get-CimInstance Win32_Process -Filter "CommandLine like '%server.js%'" | Invoke-CimMethod -MethodName Terminate`,
		`Get-CimInstance Win32_Process -Filter "ProcessId = $pid" | Remove-CimInstance`,
	} {
		if v := procsChecker(Full, fakeTable).Shell(cmd); v.Decision != Allow || v.Category != CatStop {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
	if v := procsChecker(Auto, fakeTable).Shell(`Get-CimInstance Win32_Service -Filter "Name='x'" | Invoke-CimMethod -MethodName StopService`); v.Category == CatOtherStop || v.Category == CatStop {
		t.Errorf("another class's method: %+v", v)
	}
	if v := procsChecker(Auto, fakeTable).Shell(`Get-CimInstance Win32_Share -Filter "Name='x'" | Remove-CimInstance`); v.Decision != AskUser || v.Category != CatSystem {
		t.Errorf("another class's removal: %+v", v)
	}
}

// A PowerShell or cmd script bash cannot parse is judged in pieces for
// what it stops and runs as another user: each ( ) and { } group on its
// own, the rest with the call operator & left out, and a .Kill() of a
// process it names written out. The script stays unclear otherwise.
func TestScriptsInPiecesStillAsk(t *testing.T) {
	onHost(t, "windows")
	ssh := "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program."
	for cmd, ask := range map[string]string{
		`powershell -c "& taskkill /PID 812 /F"`:                                                                                                      ssh,
		`powershell -c "& 'C:\Windows\System32\taskkill.exe' /PID 812 /F"`:                                                                            ssh,
		`powershell -c "Stop-Process -Id 812 -Force; Write-Output (Get-Date)"`:                                                                        ssh,
		`powershell -c "if ($true) { Stop-Process -Id 812 -Force }"`:                                                                                  ssh,
		`powershell -c "Stop-Process -InputObject (Get-Process -Id 812)"`:                                                                             ssh,
		`powershell -c "Stop-Process (Get-Process ssh) -Force"`:                                                                                       ssh,
		`cmd /c "wmic process where (processid=812) delete"`:                                                                                          ssh,
		`cmd /c "if exist x.txt (taskkill /PID 812 /F)"`:                                                                                              ssh,
		`powershell -c "(Get-Process -Id 812).Kill()"`:                                                                                                ssh,
		`powershell -c "[Diagnostics.Process]::GetProcessById(812).Kill()"`:                                                                           ssh,
		`powershell -c "$p = Get-Process -Id 812; $p.Kill()"`:                                                                                         ssh,
		`powershell -c "Get-Process ssh | ForEach-Object { $_.Kill() }"`:                                                                              ssh,
		`powershell -c "(Get-WmiObject Win32_Process -Filter 'ProcessId=812').Terminate()"`:                                                           ssh,
		`powershell -c "Register-ScheduledTask -TaskName k -Action (New-ScheduledTaskAction -Execute taskkill -Argument '/PID 812 /F') -User SYSTEM"`: `Run "taskkill /PID 812 /F" as SYSTEM, from a scheduled task?`,
		`powershell -c "Start-Process cmd -Credential (Get-Credential)"`:                                                                              `Run "cmd" as the user of the credential given?`,
		`powershell -c "if (Test-Path x) { Start-Process cmd -Verb RunAs }"`:                                                                          `Run "cmd" as an administrator?`,
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	for _, cmd := range []string{
		`powershell -c "Stop-Process -Id 4100 -Force; Write-Output (Get-Date)"`,
		`powershell -c "if ($p) { Stop-Process -Id $p.Id -Force }"`,
		`powershell -c "(Get-Process -Id 4100).Kill()"`,
		`powershell -c "$s = Start-Process php -ArgumentList '-S','127.0.0.1:18080' -PassThru; Start-Sleep 2; $s.Kill()"`,
		`powershell -c "foreach ($f in (Get-ChildItem *.log)) { Remove-Item $f }"`,
	} {
		if v := procsChecker(Full, fakeTable).Shell(cmd); v.Decision != Allow || v.Category != CatUnclear {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
}

// eval and Invoke-Expression run the text they are given: written out, it
// is judged as it runs, and the call stays unclear.
func TestEvalOfWrittenOutText(t *testing.T) {
	onHost(t, "windows")
	for _, cmd := range []string{
		`eval "taskkill //PID 812 //F"`,
		`eval 'kill -f 812'`,
		`eval taskkill //IM ssh.exe`,
		`powershell -c "iex 'Stop-Process -Id 812 -Force'"`,
		`powershell -c "Invoke-Expression 'taskkill /PID 812 /F'"`,
		`powershell -c "Invoke-Expression -Command 'spps -Name ssh'"`,
	} {
		for _, m := range modes {
			if v := procsChecker(m, fakeTable).Shell(cmd); v.Decision != AskUser || v.Category != CatOtherStop {
				t.Errorf("%q in %v: %+v", cmd, m, v)
			}
		}
	}
	for _, cmd := range []string{`eval "$(ssh-agent -s)"`, `eval 'kill -f 4100'`, `eval "$cmd"`, `powershell -c "iex 'Stop-Process -Id 4100'"`} {
		if v := procsChecker(Full, fakeTable).Shell(cmd); v.Decision != Allow || v.Category != CatUnclear {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
}
