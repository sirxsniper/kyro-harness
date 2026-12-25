package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A script the model wrote in the project and the line runs is read for
// what it stops and runs as another user: a stop of another program, or a
// task to run as SYSTEM, in it is asked about as the same command in the
// line is. Nothing else in it changes the line's category, and a script
// elsewhere, or too large, is not read. The scripts are written here and
// judged, never run.
func TestScriptsTheLineRunsAreRead(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	write := func(dir, name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(p)
	}
	write(root, "k.bat", "@echo off\r\nrem stop the tunnel\r\n:again\r\ntaskkill /PID 812 /F\r\n")
	write(root, "k.sh", "#!/bin/sh\nnpm run build\ntaskkill //PID 812 //F\n")
	write(root, "k.ps1", "if ($true) { Stop-Process -Id 812 -Force }\n")
	write(root, "task.bat", "schtasks /create /tn x /tr notepad.exe /sc onlogon /ru SYSTEM\n")
	write(root, "own.bat", "taskkill /PID 4100 /F\r\nnpm run build\r\n")
	write(root, "build.sh", "npm ci\nnpm run build\nkill 4100\n")
	write(root, "big.bat", "taskkill /PID 812 /F\r\n"+strings.Repeat("rem padding\r\n", 6000))
	elsewhere := write(other, "k.sh", "taskkill //PID 812 //F\n")
	kbat := write(root, "k2.bat", "taskkill /IM ssh.exe /F\r\n")
	check := func(m Mode) *Checker {
		return &Checker{Root: root, Home: testHome, Mode: m, Procs: func() ([]Proc, error) { return fakeTable, nil }}
	}
	ssh := "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program."
	for cmd, ask := range map[string]string{
		`cmd //c k.bat`:          ssh,
		`cmd /c "k.bat"`:         ssh,
		`./k.bat`:                ssh,
		`bash k.sh`:              ssh,
		`sh ./k.sh`:              ssh,
		`source k.sh`:            ssh,
		`powershell -File k.ps1`: ssh,
		`pwsh ./k.ps1`:           ssh,
		`schtasks /create /tn k /tr ` + kbat + ` /sc once /st 23:59`: ssh,
		`./task.bat`: `Run "notepad.exe" as SYSTEM, from a scheduled task?`,
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	base := func(cmd string) Category { return checker(Full, Rules{}).Shell(cmd).Category }
	for _, cmd := range []string{`./own.bat`, `bash build.sh`, `bash ` + elsewhere, `cmd /c big.bat`} {
		v := check(Full).Shell(cmd)
		if v.Decision != Allow || v.Category == CatOtherStop || v.Category == CatRunAs {
			t.Errorf("%q: %+v", cmd, v)
		}
		if b := base(cmd); cmd == `bash build.sh` && v.Category != b {
			t.Errorf("%q: category %s, %s without reading it", cmd, v.Category, b)
		}
	}
}
