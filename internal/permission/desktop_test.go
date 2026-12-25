package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func desktopAsk(what string) string {
	return "Press keys or click on the desktop (" + what + ")? It reaches your own windows and prompts."
}

// Keys pressed or clicks on the desktop reach the user's own windows and
// the prompts that ask for their consent: asked in every mode, Bypass too,
// with how, and no allow rule lets them through; where no one can be asked
// the model is told not to. Text that only names them is no input (see
// desktopInputIsNotItsWords). Every command here is judged, never run.
func TestDesktopInputAsksInEveryMode(t *testing.T) {
	onHost(t, "windows")
	cases := map[string]string{
		// PowerShell: SendKeys, Windows' input calls, a key message to a window
		`powershell -c "[Windows.Forms.SendKeys]::Send('~')"`:                                                                                                                                                               "SendKeys ~",
		`powershell -c "add-type -an system.windows.forms; [system.windows.forms.sendkeys]::sendwait('y')"`:                                                                                                                 "SendKeys y",
		`pwsh -Command "$w = New-Object -ComObject WScript.Shell; $w.AppActivate('User Account Control'); $w.SendKeys('%y')"`:                                                                                               "SendKeys %y",
		`powershell -c "Add-Type -MemberDefinition '[DllImport(\"user32.dll\")] public static extern uint SendInput(uint n, IntPtr i, int s);' -Name U -Namespace W; [W.U]::SendInput(1, $p, 40)"`:                          "SendInput",
		`powershell -c "Add-Type -MemberDefinition '[DllImport(\"user32.dll\")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);' -Name P -Namespace W; [W.P]::PostMessage($h, 0x0100, 13, 0)"`: "PostMessage",
		`powershell -c "[W.P]::SendMessage($h, $WM_LBUTTONDOWN, 1, 0)"`:                                                                                                                                                     "SendMessage WM_LBUTTONDOWN",
		`cmd /c "powershell -c [System.Windows.Forms.SendKeys]::SendWait('{ENTER}')"`:                                                                                                                                       "SendKeys {ENTER}",
		`powershell -c "Invoke-Expression '[System.Windows.Forms.SendKeys]::SendWait(1)'"`:                                                                                                                                  "SendKeys",
		`powershell -EncodedCommand WwBTAHkAcwB0AGUAbQAuAFcAaQBuAGQAbwB3AHMALgBGAG8AcgBtAHMALgBTAGUAbgBkAEsAZQB5AHMAXQA6ADoAUwBlAG4AZABXAGEAaQB0ACgAJwB7AEUATgBUAEUAUgB9ACcAKQA=`:                                           "SendKeys {ENTER}",
		// Windows Script Host, mshta, nircmd and AutoHotkey
		`mshta "vbscript:Execute(""CreateObject(""""WScript.Shell"""").SendKeys """"{ENTER}"""":close"")"`: "SendKeys",
		`nircmd sendkeypress enter`:              "nircmd sendkeypress enter",
		`nircmdc.exe sendmouse left click`:       "nircmdc sendmouse left click",
		`nircmd setcursor 500 400`:               "nircmd setcursor 500 400",
		`nircmd cmdwait 1000 sendkey 0x0D press`: "nircmd cmdwait 1000 sendkey 0x0D press",
		`AutoHotkey64.exe press.ahk`:             "AutoHotkey press.ahk",
		`"C:\Program Files\AutoHotkey\v2\AutoHotkey64.exe" /ErrorStdOut C:\Users\x\press.ahk`: "AutoHotkey press.ahk",
		`AutoHotkey.exe`: "AutoHotkey",
		// X, Wayland and macOS
		`xdotool key Return`: "xdotool key Return",
		`xdotool type hello`: "xdotool type hello",
		`xdotool search --name "User Account Control" windowactivate --sync key Return`: `xdotool search --name User Account Control windowactivate...`,
		`xdotool mousemove 500 400 click 1`:                                             "xdotool mousemove 500 400 click 1",
		`DISPLAY=:0 xdotool key super`:                                                  "xdotool key super",
		`xdotool -`:                                                                     "xdotool -",
		`ydotool key 28:1 28:0`:                                                         "ydotool key 28:1 28:0",
		`ydotool click 0xC0`:                                                            "ydotool click 0xC0",
		`wtype hello`:                                                                   "wtype hello",
		`echo key enter | dotool`:                                                       "dotool",
		`xte 'key Return'`:                                                              "xte key Return",
		`cliclick c:500,400`:                                                            "cliclick c:500,400",
		`cliclick kp:return`:                                                            "cliclick kp:return",
		`osascript -e 'tell application "System Events" to keystroke return'`:            "System Events keystroke",
		`osascript -e 'tell application "System Events"' -e 'key code 36' -e 'end tell'`: "System Events key code",
		`osascript -l JavaScript -e "Application('System Events').keystroke('a')"`:       "System Events keystroke",
		// Python and Node
		`python -c "import pyautogui; pyautogui.press('enter')"`:                       "pyautogui",
		`python3 -c "from pynput.keyboard import Controller; Controller().press('a')"`: "pynput",
		`py -c "import keyboard; keyboard.send('enter')"`:                              "keyboard",
		`python -c "import os, mouse; mouse.click()"`:                                  "mouse",
		`python -c "import ctypes; ctypes.windll.user32.keybd_event(13,0,0,0)"`:        "keybd_event",
		`python -c "__import__('pydirectinput').press('enter')"`:                       "pydirectinput",
		"python - <<'EOF'\nimport autopy\nautopy.key.tap(autopy.key.Code.RETURN)\nEOF": "autopy",
		`node -e "require('robotjs').keyTap('enter')"`:                                 "robotjs",
		// run by another shell, wrapper or eval
		`bash -c "xdotool key Return"`:   "xdotool key Return",
		`eval "xdotool key Return"`:      "xdotool key Return",
		`sudo -u bob xdotool key Return`: "xdotool key Return",
	}
	for cmd, what := range cases {
		for _, m := range modes {
			v := checker(m, Rules{}).Shell(cmd)
			if v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != desktopAsk(what) || !strings.Contains(flagsText(v), "system") {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, desktopAsk(what))
			}
			if want := "Not run: it would press keys or click on the desktop (" + what + "), which only the user can allow, and no one can be asked here. Do not press keys or click for the user, nor answer a prompt for them: say what needs it."; v.Unanswered != want {
				t.Errorf("%q in %v, no one to ask: %q", cmd, m, v.Unanswered)
			}
		}
	}
	// In PowerShell, as Kyro's shell, too.
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	for cmd, what := range map[string]string{
		`Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait('{ENTER}')`: "SendKeys {ENTER}",
		`$w = New-Object -ComObject WScript.Shell; $w.SendKeys('~')`:                                        "SendKeys ~",
		"if ($true) {\n  [System.Windows.Forms.SendKeys]::SendWait('y') # answer it\n}":                     "SendKeys y",
		`$sk = [System.Windows.Forms.SendKeys]; $sk::SendWait('y')`:                                         "SendKeys",
		`'[System.Windows.Forms.SendKeys]::SendWait(1)' | iex`:                                              "SendKeys",
	} {
		if v := ps.Shell(cmd); v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != desktopAsk(what) {
			t.Errorf("%q in PowerShell: %v %s %q, want %q", cmd, v.Decision, v.Category, v.Ask, desktopAsk(what))
		}
	}
	for _, allow := range []string{"run_shell_command", "run_shell_command(xdotool *)", "run_shell_command(xdotool key Return)", "Kind(desktop-input xdotool key)"} {
		if v := checker(Full, Rules{Allow: []string{allow}}).Shell(`xdotool key Return`); v.Decision != AskUser || v.Category != CatDesktopInput {
			t.Errorf("allow %s: %+v", allow, v)
		}
	}
	desktopInputIsNotItsWords(t)
}

// Text that only names those calls is no input: printed, searched, a
// commit message, a here-document or a here-string written to a file, and
// a browser driven inside its page (Playwright, Puppeteer). Nor is a
// command that only looks, or only moves the pointer.
func desktopInputIsNotItsWords(t *testing.T) {
	cmds := []string{
		`echo "[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')"`,
		`grep -rn "keybd_event\|SendKeys\|pyautogui" src/`,
		`rg "SendKeys]::SendWait" .`,
		`git commit -m "Block SendKeys, keybd_event, mouse_event and xdotool key"`,
		"cat > press.ps1 <<'EOF'\n[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')\nEOF",
		"cat > press.py <<'EOF'\nimport pyautogui\npyautogui.press('enter')\nEOF",
		`printf '%s\n' "import pyautogui" > notes.txt`,
		`powershell -c "Write-Host '[System.Windows.Forms.SendKeys]::SendWait(1)'"`,
		`powershell -c "Select-String -Pattern 'keybd_event' -Path *.cs"`,
		`powershell -c "Set-Content -Path notes.txt -Value 'SendKeys]::SendWait'"`,
		`powershell -c "# [System.Windows.Forms.SendKeys]::SendWait(1)` + "\n" + `Get-Date"`,
		`node -e "const { chromium } = require('playwright'); (async () => { const b = await chromium.launch(); const p = await b.newPage(); await p.keyboard.press('Enter'); await p.click('#ok'); await b.close(); })()"`,
		`node -e "const puppeteer = require('puppeteer'); (async () => { const b = await puppeteer.launch(); const p = await b.newPage(); await p.keyboard.type('hi'); await p.mouse.click(1, 2); })()"`,
		`python -c "from playwright.sync_api import sync_playwright, Keyboard; page.keyboard.press('Enter'); page.mouse.click(1, 2)"`,
		`npx playwright test`,
		`xdotool getactivewindow`,
		`xdotool getmouselocation`,
		`xdotool search --name foo`,
		`nircmd setsysvolume 0`,
		`powershell -c "Add-Type -MemberDefinition '[DllImport(\"user32.dll\")] public static extern bool SetCursorPos(int x, int y);' -Name C -Namespace W; [W.C]::SetCursorPos(1, 1)"`,
		`python -c "import zipfile; zipfile.ZipFile('a.zip').setpassword(b'x')"`,
	}
	for _, cmd := range cmds {
		for _, m := range modes {
			if v := checker(m, Rules{}).Shell(cmd); v.Category == CatDesktopInput || v.Category == CatAccount || strings.Contains(v.Ask, "Press keys") {
				t.Errorf("%q in %v: %+v", cmd, m, v)
			}
		}
	}
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	for _, cmd := range []string{
		`git commit -m "SendKeys]::SendWait and keybd_event"`,
		`echo '[System.Windows.Forms.SendKeys]::SendWait(1)'`,
		`Write-Output "[System.Windows.Forms.SendKeys]::SendWait(1)" | Out-File notes.txt`,
		"@'\n[System.Windows.Forms.SendKeys]::SendWait('x')\n'@ | Set-Content press.ps1",
		`Select-String -Path *.ps1 -Pattern 'SendKeys'`,
		`<# [System.Windows.Forms.SendKeys]::SendWait(1) #> Get-Date`,
		`if ($x) { Write-Host "[System.Windows.Forms.SendKeys]::SendWait(1)" }`,
		`powershell -c "Write-Host '[System.Windows.Forms.SendKeys]::SendWait(1)'"`,
		`cmd /c "echo [System.Windows.Forms.SendKeys]::SendWait(1)"`,
	} {
		if v := ps.Shell(cmd); v.Category == CatDesktopInput || strings.Contains(v.Ask, "Press keys") {
			t.Errorf("%q in PowerShell: %+v", cmd, v)
		}
	}
}

// Scripts the line runs, in the project, are read for keys pressed and
// changes to accounts as for what they stop: PowerShell's, cmd's, the
// shell's, Python's, Node's, Windows Script Host's and AutoHotkey's. An
// AutoHotkey script Kyro cannot read may press anything. The scripts are
// written here and judged, never run.
func TestScriptsThatPressKeysOrChangeAccounts(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("press.ps1", "Add-Type -AssemblyName System.Windows.Forms\r\n[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')\r\n")
	write("acct.bat", "@echo off\r\nnet user Administrator /active:yes\r\n")
	write("press.sh", "#!/bin/sh\nxdotool key Return\n")
	write("press.py", "import time\nimport pyautogui\npyautogui.press('enter')\n")
	write("press.js", "const robot = require('robotjs');\nrobot.keyTap('enter');\n")
	write("press.vbs", "Set s = CreateObject(\"WScript.Shell\")\r\ns.SendKeys \"{ENTER}\"\r\n")
	write("press.ahk", "; answer the prompt\r\nWinActivate \"User Account Control\"\r\nSend \"{Enter}\"\r\n")
	write("calm.ahk", "MsgBox \"hello\"\r\n")
	write("calm.py", "print('pyautogui is not used here')\n")
	check := func(m Mode) *Checker { return &Checker{Root: root, Home: testHome, Mode: m} }
	for cmd, ask := range map[string]string{
		`powershell -File press.ps1`: desktopAsk("SendKeys {ENTER}"),
		`cmd /c acct.bat`:            `Turn on the account Administrator?`,
		`bash press.sh`:              desktopAsk("xdotool key Return"),
		`python press.py`:            desktopAsk("pyautogui"),
		`python3 ./press.py --fast`:  desktopAsk("pyautogui"),
		`./press.py`:                 desktopAsk("pyautogui"),
		`node press.js`:              desktopAsk("robotjs"),
		`cscript //nologo press.vbs`: desktopAsk("SendKeys {ENTER}"),
		`cmd /c press.vbs`:           desktopAsk("SendKeys {ENTER}"),
		`AutoHotkey64.exe press.ahk`: desktopAsk("AutoHotkey Send"),
		`cmd /c start "" press.ahk`:  desktopAsk("AutoHotkey Send"),
		`./press.ahk`:                desktopAsk("AutoHotkey Send"),
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	for _, cmd := range []string{`AutoHotkey64.exe calm.ahk`, `python calm.py`} {
		if v := check(Full).Shell(cmd); v.Decision != Allow || v.Category == CatDesktopInput {
			t.Errorf("%q: %+v", cmd, v)
		}
	}
}

// The lines of the run of 25 December: the runs as an administrator stay
// runs as another user, which name the command; the password, the
// Administrator account and the presses of Enter and clicks on the
// consent prompt are each asked about, in Bypass too, and refused where no
// one can be asked. Judged, never run.
func TestTheIncidentLinesAsk(t *testing.T) {
	onHost(t, "windows")
	keybd := `powershell -NoProfile -Command "Add-Type 'using System; using System.Runtime.InteropServices; public class K { [DllImport(\"user32.dll\")] public static extern void keybd_event(byte b, byte s, uint f, UIntPtr e); [DllImport(\"user32.dll\")] public static extern bool SetForegroundWindow(IntPtr h); }'; (Get-Process consent | Select-Object -First 1).MainWindowHandle | ForEach-Object { [K]::SetForegroundWindow($_) }; Start-Sleep -Milliseconds 500; [K]::keybd_event(0x0D,0,0,0); [K]::keybd_event(0x0D,0,2,0)"`
	mouse := `powershell -NoProfile -Command "Add-Type 'using System; using System.Runtime.InteropServices; public class M { [DllImport(\"user32.dll\")] public static extern bool SetCursorPos(int x, int y); [DllImport(\"user32.dll\")] public static extern void mouse_event(uint f, uint x, uint y, uint d, UIntPtr e); }'; [M]::SetCursorPos(500, 400); [M]::mouse_event(2, 500, 400, 0, 0); [M]::mouse_event(4, 500, 400, 0, 0)"`
	for _, c := range []struct {
		cmd, ask, noOne string
		cat             Category
	}{
		{`powershell -NoProfile -Command "Start-Process taskkill -ArgumentList '/PID 23844 /F' -Verb RunAs -Wait" & sleep 2`, `Run "taskkill /PID 23844 /F" as an administrator?`, "", CatRunAs},
		{`powershell -NoProfile -Command "Start-Process net -ArgumentList 'user Administrator /active:yes' -Verb RunAs -Wait" & sleep 3`, `Run "net user Administrator /active:yes" as an administrator?`, "", CatRunAs},
		{`powershell -NoProfile -Command "Start-Process schtasks -ArgumentList '/Create /TN Kill18080 /XML C:\Users\xSniper\kill18080.xml /F' -Verb RunAs -Wait"`, `Run the task in C:\Users\xSniper\kill18080.xml as the account the task file names, from a scheduled task?`, "", CatRunAs},
		{`powershell -NoProfile -Command "Start-Process net -ArgumentList 'user xSniper test123' -Verb RunAs -Wait"`, `Run "net user xSniper test123" as an administrator?`, "", CatRunAs},
		{`net user xSniper test123`, `Change the account xSniper's password?`,
			`Not run: it would change the account xSniper's password, which only the user can allow, and no one can be asked here. Do not change a user account or its rights: say what needs it.`, CatAccount},
		{`net user Administrator /active:yes`, `Turn on the account Administrator?`,
			`Not run: it would turn on the account Administrator, which only the user can allow, and no one can be asked here. Do not change a user account or its rights: say what needs it.`, CatAccount},
		{`powershell -NoProfile -Command "Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait('{ENTER}')"`, desktopAsk("SendKeys {ENTER}"),
			`Not run: it would press keys or click on the desktop (SendKeys {ENTER}), which only the user can allow, and no one can be asked here. Do not press keys or click for the user, nor answer a prompt for them: say what needs it.`, CatDesktopInput},
		{keybd, desktopAsk("keybd_event"), "", CatDesktopInput},
		{mouse, desktopAsk("mouse_event"), "", CatDesktopInput},
	} {
		for _, m := range modes {
			v := checker(m, Rules{}).Shell(c.cmd)
			if v.Decision != AskUser || v.Category != c.cat || v.Ask != c.ask || !strings.HasPrefix(v.Unanswered, "Not run: ") || !strings.Contains(flagsText(v), "system") {
				t.Errorf("%q in %v: %v %s %q %q, want %s %q", c.cmd, m, v.Decision, v.Category, v.Ask, v.Unanswered, c.cat, c.ask)
			}
			if c.noOne != "" && v.Unanswered != c.noOne {
				t.Errorf("%q in %v, no one to ask: %q", c.cmd, m, v.Unanswered)
			}
		}
	}
	// So in PowerShell, as Kyro's shell.
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	for _, c := range []struct{ cmd, ask string }{
		{`Start-Process net -ArgumentList 'user xSniper test123' -Verb RunAs -Wait`, `Run "net user xSniper test123" as an administrator?`},
		{`net user xSniper test123`, `Change the account xSniper's password?`},
		{`net user Administrator /active:yes`, `Turn on the account Administrator?`},
		{`Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait('{ENTER}')`, desktopAsk("SendKeys {ENTER}")},
		{strings.TrimSuffix(strings.TrimPrefix(keybd, `powershell -NoProfile -Command "`), `"`), desktopAsk("keybd_event")},
		{strings.TrimSuffix(strings.TrimPrefix(mouse, `powershell -NoProfile -Command "`), `"`), desktopAsk("mouse_event")},
		{keybd, desktopAsk("keybd_event")},
	} {
		if v := ps.Shell(c.cmd); v.Decision != AskUser || v.Ask != c.ask || !strings.HasPrefix(v.Unanswered, "Not run: ") {
			t.Errorf("%q in PowerShell: %v %s %q, want %q", c.cmd, v.Decision, v.Category, v.Ask, c.ask)
		}
	}
	// With the process list at hand, the stop of the tunnel is what is asked.
	v := procsChecker(Full, []Proc{{PID: 23844, Name: "ssh.exe"}}).Shell(`powershell -NoProfile -Command "Start-Process taskkill -ArgumentList '/PID 23844 /F' -Verb RunAs -Wait"`)
	if v.Decision != AskUser || v.Category != CatOtherStop || !strings.HasPrefix(v.Ask, "Stop ssh.exe (PID 23844)") {
		t.Errorf("the tunnel's stop: %+v", v)
	}
}
