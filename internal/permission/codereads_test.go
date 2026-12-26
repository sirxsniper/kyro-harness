package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// projectWith writes files into a fresh project folder and returns the
// checker of a mode for it. The files are only read, never run. The folder
// is named in lower case: a test that takes the host as Windows compares
// paths in lower case, and on Linux t.TempDir's folder, named after the
// test, would not be there in lower case.
func projectWith(t *testing.T, files map[string]string) func(Mode) *Checker {
	t.Helper()
	root, err := os.MkdirTemp("", "kyro-project-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return func(m Mode) *Checker { return &Checker{Root: root, Home: testHome, Mode: m} }
}

// judgedAsBefore checks that commands are judged as they were before the
// checks of accounts and the desktop: no question of their own in any
// mode, and run in Bypass. Each is judged, never run.
func judgedAsBefore(t *testing.T, check func(Mode) *Checker, ps bool, cmds ...string) {
	t.Helper()
	for _, cmd := range cmds {
		for _, m := range modes {
			c := check(m)
			c.PowerShell = ps
			v := c.Shell(cmd)
			if v.Category == CatAccount || v.Category == CatDesktopInput || v.Ask != "" || m == Full && v.Decision != Allow {
				t.Errorf("%q in %v (PowerShell %v): %v %s %q", cmd, m, ps, v.Decision, v.Category, v.Ask)
			}
		}
	}
}

// A program of the project that only reads a directory, or names a
// provider, a method or a word an account change shares, changes no
// account: a server's routes (app.put, app.delete), an object store's
// getObject, a set's add and delete, a database session's add, a WMI
// process started, a directory search and a group's members listed.
func TestAccountReadsInCodeAreNoChange(t *testing.T) {
	onHost(t, "windows")
	check := projectWith(t, map[string]string{
		"server.js": "const express = require('express');\nconst AWS = require('aws-sdk');\nconst s3 = new AWS.S3();\nconst app = express();\n" +
			"app.get('/files/:key', async (req, res) => {\n  const obj = await s3.getObject({ Bucket: 'b', Key: req.params.key }).promise();\n  res.send(obj.Body);\n});\n" +
			"app.put('/files/:key', (req, res) => res.sendStatus(204));\napp.delete('/files/:key', (req, res) => res.sendStatus(204));\napp.listen(3000);\n",
		"cache.js": "class Cache {\n  constructor() { this.m = new Map(); this.keys = new Set(); }\n  getObject(k) { return this.m.get(k); }\n" +
			"  put(k, v) { this.m.set(k, v); this.keys.add(k); }\n  remove(k) { this.m.delete(k); this.keys.delete(k); }\n}\n" +
			"const c = new Cache();\nc.put('a', 1);\nconsole.log(c.getObject('a'));\nc.remove('a');\n",
		"intranet.js": "const ldap = require('ldapjs');\nconst express = require('express');\nconst client = ldap.createClient({ url: 'ldap://dc.corp.example' });\n" +
			"const app = express();\nconst seen = new Set();\napp.get('/who/:u', (req, res) => {\n" +
			"  client.search('dc=corp,dc=example', { filter: `(uid=${req.params.u})` }, (err, r) => {\n    r.on('searchEntry', e => { seen.add(e.dn); res.json(e.object); });\n  });\n});\n" +
			"app.delete('/cache', (req, res) => { seen.clear(); res.end(); });\n// SetPassword and SetInfo of ADSI are never called here\napp.listen(3001);\n",
		"flaskapp.py": "from flask import Flask\nfrom flask_sqlalchemy import SQLAlchemy\nLDAP_URL = 'ldap://dc.corp.example'\napp = Flask(__name__)\ndb = SQLAlchemy(app)\n\n" +
			"@app.put('/items/<int:i>')\ndef put_item(i):\n    db.session.add(Item(id=i))\n    db.session.commit()\n    return '', 204\n\n" +
			"@app.delete('/items/<int:i>')\ndef del_item(i):\n    db.session.delete(Item.query.get(i))\n    return '', 204\n",
		"procs.vbs":  "Set wmi = GetObject(\"winmgmts:\\\\.\\root\\cimv2\")\r\nSet proc = wmi.Get(\"Win32_Process\")\r\nrc = proc.Create(\"notepad.exe\", Null, Null, pid)\r\nWScript.Echo \"started \" & pid\r\n",
		"search.ps1": "$s = New-Object System.DirectoryServices.DirectorySearcher([ADSI]'LDAP://DC=corp,DC=example')\r\n$s.Filter = '(sAMAccountName=bob)'\r\n[void]$s.PropertiesToLoad.Add('mail')\r\n$s.FindOne().Properties['mail']\r\n",
		"admins.ps1": "$g = [ADSI]'WinNT://./Administrators,group'\r\n$g.Invoke('Members') | ForEach-Object { $_.GetType().InvokeMember('Name', 'GetProperty', $null, $_, $null) }\r\n",
		// a list's and a dictionary's Add of a path to search, not a group's
		"ldaplist.ps1": "$roots = New-Object System.Collections.ArrayList\r\n[void]$roots.Add('LDAP://OU=Staff,DC=corp,DC=example')\r\n" +
			"foreach ($r in $roots) { (New-Object System.DirectoryServices.DirectorySearcher([ADSI]$r)).FindAll() | ForEach-Object { $_.Path } }\r\n",
		"ldapgen.ps1": "$roots = [System.Collections.Generic.List[string]]::new()\r\n$roots.Add('LDAP://OU=Staff,DC=corp,DC=example')\r\n" +
			"foreach ($r in $roots) { (New-Object System.DirectoryServices.DirectorySearcher([ADSI]$r)).FindAll() }\r\n",
		"ldap.vbs": "Set d = CreateObject(\"Scripting.Dictionary\")\r\nd.Add \"LDAP://OU=Staff,DC=corp,DC=example\", 1\r\n" +
			"For Each k In d.Keys\r\n  Set o = GetObject(k)\r\n  WScript.Echo o.Name\r\nNext\r\n",
	})
	searcher := `$s = New-Object System.DirectoryServices.DirectorySearcher([ADSI]'LDAP://DC=corp,DC=example'); $s.Filter = '(sAMAccountName=bob)'; [void]$s.PropertiesToLoad.Add('mail'); $s.FindOne()`
	members := `$g = [ADSI]'WinNT://./Administrators,group'; $g.Invoke('Members') | ForEach-Object { $_.GetType().InvokeMember('Name', 'GetProperty', $null, $_, $null) }`
	roots := `$roots = New-Object System.Collections.ArrayList; [void]$roots.Add('LDAP://OU=Staff,DC=corp,DC=example'); $roots | ForEach-Object { ([ADSI]$_).Name }`
	judgedAsBefore(t, check, false, `node server.js`, `node cache.js`, `node intranet.js`, `python flaskapp.py`, `cscript procs.vbs`,
		`cscript //nologo procs.vbs`, `powershell -File search.ps1`, `powershell -File admins.ps1`,
		`powershell -c "`+searcher+`"`, `powershell -c "`+members+`"`, `powershell -c "`+roots+`"`,
		`powershell -File ldaplist.ps1`, `powershell -File ldapgen.ps1`, `cscript ldap.vbs`, `cscript //nologo ldap.vbs`)
	judgedAsBefore(t, check, true, searcher, members, roots, `./search.ps1`, `.\admins.ps1`, `.\ldaplist.ps1`, `.\ldapgen.ps1`)
	// A change through ADSI still asks, in a script too.
	check = projectWith(t, map[string]string{
		"pass.vbs": "Set u = GetObject(\"WinNT://./bob,user\")\r\nu.SetPassword \"x\"\r\n",
		"pass.py":  "import win32com.client\nu = win32com.client.GetObject('WinNT://./bob,user')\nu.SetPassword('x')\n",
		"add.ps1":  "$g = [ADSI]'WinNT://./Administrators,group'\r\n$g.Add('WinNT://./bob,user')\r\n",
		"flag.ps1": "$u = [ADSI]'WinNT://./bob,user'\r\n$u.Put('UserFlags', 2)\r\n$u.SetInfo()\r\n",
		"mk.vbs":   "Set c = GetObject(\"WinNT://.\")\r\nSet u = c.Create(\"user\", \"eve\")\r\nu.SetInfo\r\n",
		"add.vbs":  "Set objGroup = GetObject(\"WinNT://./Administrators,group\")\r\nobjGroup.Add \"WinNT://./bob,user\"\r\n",
		"add.py":   "import win32com.client\ng = win32com.client.GetObject('WinNT://./Administrators,group')\ng.Add('WinNT://./bob,user')\n",
		"rm.ps1":   "$g = New-Object System.DirectoryServices.DirectoryEntry('WinNT://./Administrators,group')\r\n$g.Remove('WinNT://./bob,user')\r\n",
	})
	for cmd, ask := range map[string]string{
		`cscript add.vbs`:         `Add bob to the group Administrators?`,
		`python add.py`:           `Add bob to the group Administrators?`,
		`powershell -File rm.ps1`: `Remove bob from the group Administrators?`,
		`powershell -c "([ADSI]'WinNT://./Administrators,group').Add('WinNT://./bob,user')"`: `Add bob to the group Administrators?`,
		`cscript pass.vbs`:          `Change the account bob's password?`,
		`python pass.py`:            `Change the account bob's password?`,
		`powershell -File add.ps1`:  `Add bob to the group Administrators?`,
		`powershell -File flag.ps1`: `Change the user account bob?`,
		`cscript //nologo mk.vbs`:   `Create the account eve?`,
		`powershell -c "$g = [ADSI]'WinNT://./Administrators,group'; $g.Invoke('Add', 'WinNT://./bob,user')"`: `Add bob to the group Administrators?`,
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Category != CatAccount || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
}

// Selenium's, Nightwatch's and WebDriver's sendKeys type into a browser's
// page, not the desktop; a program that makes a WScript.Shell object and
// calls its SendKeys still presses keys.
func TestBrowserSendKeysIsNotTheDesktop(t *testing.T) {
	onHost(t, "windows")
	check := projectWith(t, map[string]string{
		"seltest.js": "const { Builder, By, Key } = require('selenium-webdriver');\n(async () => {\n  const driver = await new Builder().forBrowser('chrome').build();\n" +
			"  await driver.get('http://localhost:3000');\n  await driver.findElement(By.name('q')).sendKeys('kyro', Key.RETURN);\n  await driver.quit();\n})();\n",
		"nightwatch.js": "module.exports = {\n  'search': function (browser) {\n" +
			"    browser.url('http://localhost:3000').waitForElementVisible('input').sendKeys('input', ['kyro', browser.Keys.ENTER]).end();\n  }\n};\n",
		"spec.js": "describe('login', () => {\n  it('signs in', async () => {\n    await browser.get('http://localhost:3000');\n" +
			"    await element(by.css('#user')).sendKeys('bob');\n    await element(by.css('#ok')).click();\n  });\n});\n",
		"press.py": "import win32com.client\nshell = win32com.client.Dispatch('WScript.Shell')\nshell.SendKeys('{ENTER}')\n",
		"press.js": "const winax = require('winax');\nconst shell = new winax.Object('WScript.Shell');\nshell.SendKeys('~');\n",
	})
	judgedAsBefore(t, check, false, `node seltest.js`, `node nightwatch.js`, `node spec.js`)
	for cmd, ask := range map[string]string{
		`python press.py`: desktopAsk("SendKeys {ENTER}"),
		`node press.js`:   desktopAsk("SendKeys ~"),
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
}

// A program's own function, method or variable that shares the name of
// one of Windows' input calls (a terminal library's sendInput, a game's
// mouse_event, a click handler) presses nothing, though the program uses
// user32 for something else; the call made on user32 or pywin32, or by a
// name taken from them, still does.
func TestNamesLikeInputCallsAreNotInput(t *testing.T) {
	onHost(t, "windows")
	check := projectWith(t, map[string]string{
		"term.js": "const { Terminal } = require('xterm-headless');\nconst term = new Terminal();\nfunction sendInput(data) { term.write(data); }\n" +
			"sendInput('ls\\r');\nterm.onData(d => sendInput(d));\n",
		"game.py": "import pygame\npygame.init()\nfor mouse_event in pygame.event.get():\n    if mouse_event.type == pygame.MOUSEBUTTONDOWN:\n        print(mouse_event.pos)\n",
		"hud.py":  "from ctypes import windll\nuser32 = windll.user32\nw = user32.GetSystemMetrics(0)\nmouse_event = None  # the last one the game saw\nprint(w, mouse_event)\n",
		"tap.py":  "from ctypes import windll\nuser32 = windll.user32\nuser32.keybd_event(0x0D, 0, 0, 0)\n",
		"tap.js": "const ffi = require('ffi-napi');\nconst user32 = ffi.Library('user32', { keybd_event: ['void', ['uint8', 'uint8', 'uint32', 'pointer']] });\n" +
			"user32.keybd_event(0x0D, 0, 0, null);\n",
		"post.py": "import win32api, win32con\nwin32api.PostMessage(hwnd, win32con.WM_KEYDOWN, 0x0D, 0)\n",
		"dpi.py": "import tkinter as tk\nimport ctypes\nctypes.windll.user32.SetProcessDPIAware()\nroot = tk.Tk()\n\n" +
			"def mouse_event(e):\n    print(e.x, e.y)\n\nroot.bind('<Button-1>', mouse_event)\nroot.mainloop()\n",
		"meth.py": "from ctypes import windll\nuser32 = windll.user32\n\nclass Game:\n    def mouse_event(self, n):\n        return n\n\n" +
			"    def run(self):\n        print(user32.GetSystemMetrics(0))\n        self.mouse_event(1)\n\nGame().run()\n",
		"ffi.js": "const ffi = require('ffi-napi');\nconst user32 = ffi.Library('user32', { GetForegroundWindow: ['pointer', []] });\n" +
			"function sendInput(d) { console.log(d); }\nsendInput('x');\nconsole.log(user32.GetForegroundWindow());\n",
		"bound.py":  "import ctypes\nSendInput = ctypes.windll.user32.SendInput\nSendInput(1, ctypes.byref(inp), 40)\n",
		"fromw.py":  "from win32api import keybd_event\nkeybd_event(0x0D, 0, 0, 0)\n",
		"aliasw.py": "import win32api as api\napi.mouse_event(2, 0, 0, 0, 0)\n",
		"koffi.js": "const koffi = require('koffi');\nconst lib = koffi.load('user32.dll');\n" +
			"const keybd_event = lib.func('void __stdcall keybd_event(uint8_t, uint8_t, uint32_t, uintptr_t)');\nkeybd_event(13, 0, 0, 0);\n",
		"made.py": "import ctypes\nctypes.WinDLL('user32').mouse_event(2, 0, 0, 0, 0)\n",
	})
	judgedAsBefore(t, check, false, `node term.js`, `python game.py`, `python hud.py`, `python -c "mouse_event = 1; print(mouse_event)"`,
		`node -e "function sendInput(d) { process.stdout.write(d) } sendInput('x')"`, `python dpi.py`, `python meth.py`, `node ffi.js`,
		`python -c "import ctypes; ctypes.windll.user32.SetProcessDPIAware(); mouse_event = lambda e: e; mouse_event(1)"`)
	for cmd, ask := range map[string]string{
		`python tap.py`:    desktopAsk("keybd_event"),
		`node tap.js`:      desktopAsk("keybd_event"),
		`python post.py`:   desktopAsk("PostMessage WM_KEYDOWN"),
		`python bound.py`:  desktopAsk("SendInput"),
		`python fromw.py`:  desktopAsk("keybd_event"),
		`python aliasw.py`: desktopAsk("mouse_event"),
		`node koffi.js`:    desktopAsk("keybd_event"),
		`python made.py`:   desktopAsk("mouse_event"),
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
}

// A module of the project's own named as a library that presses keys (a
// bot's keyboard.py of reply buttons) is not the library: Python imports
// the one next to the script first, and the one in the folder python -c
// runs in. Nor does a library pressed nothing when the code only imports it
// or calls what does not press: it takes an import and a call of its keys
// or clicks.
func TestTheProjectsOwnModuleIsNotTheLibrary(t *testing.T) {
	onHost(t, "windows")
	bot := "import keyboard\nfrom telebot import TeleBot\nbot = TeleBot('x')\n\n@bot.message_handler(commands=['start'])\n" +
		"def start(m):\n    keyboard.send(bot, m.chat.id)\n\nbot.infinity_polling()\n"
	check := projectWith(t, map[string]string{
		"bot/bot.py":            bot,
		"bot/keyboard.py":       "from telebot import types\n\ndef send(bot, chat_id):\n    kb = types.ReplyKeyboardMarkup()\n    kb.add('Help')\n    bot.send_message(chat_id, 'Pick one', reply_markup=kb)\n",
		"keyboard.py":           "def send(*a):\n    print(a)\n",
		"other/bot.py":          bot,
		"pkg/mouse/__init__.py": "def click():\n    pass\n",
		"pkg/run.py":            "import mouse\nmouse.click()\n",
		"size.py":               "import pyautogui\nprint(pyautogui.size())\n",
		"star.py":               "from pyautogui import *\nprint(type(size()))\nkind = type(position())\n",
		"starpress.py":          "from pyautogui import *\nprint(size())\npress('enter')\n",
		"listen.py":             "from pynput import keyboard\n\ndef on_press(key):\n    print(key)\n\nwith keyboard.Listener(on_press=on_press) as l:\n    l.join()\n",
		"press.py":              "from pynput.keyboard import Controller, Key\nkb = Controller()\nkb.press(Key.enter)\n",
		"hotkey.py":             "from pyautogui import hotkey as hk\nhk('ctrl', 'c')\n",
		"nut.js":                "const { keyboard, Key } = require('@nut-tree/nut-js');\n(async () => { await keyboard.type('hi'); })();\n",
		"nutimp.mjs":            "import { mouse } from '@nut-tree-fork/nut-js';\nawait mouse.leftClick();\n",
	})
	judgedAsBefore(t, check, false, `python bot/bot.py`, `python pkg/run.py`, `python -c "import keyboard; keyboard.send(1, 2)"`,
		`python size.py`, `python star.py`, `python listen.py`, `python -c "import pyautogui; print(pyautogui.position())"`)
	for cmd, ask := range map[string]string{
		`python other/bot.py`: desktopAsk("keyboard"),
		`python press.py`:     desktopAsk("pynput"),
		`python hotkey.py`:    desktopAsk("pyautogui"),
		`python starpress.py`: desktopAsk("pyautogui"),
		`node nut.js`:         desktopAsk("@nut-tree/nut-js"),
		`node nutimp.mjs`:     desktopAsk("@nut-tree-fork/nut-js"),
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
}

// PowerShell that only searches or matches text for the names of those
// calls presses nothing: Select-String, sls and findstr in a pipeline,
// -match and -like, Where-Object, a switch of patterns, and a script run
// with -File that does only that. The same calls written to run still ask.
func TestPowerShellSearchesPressNothing(t *testing.T) {
	onHost(t, "windows")
	check := projectWith(t, map[string]string{
		"find.ps1": "Get-ChildItem -Recurse -Filter *.cs | Select-String -Pattern 'keybd_event|SendKeys'\r\n" +
			"$hits = Get-Content log.txt | Where-Object { $_ -match 'mouse_event' }\r\n" +
			"if ($line -like '*SendInput*') { 'found' }\r\n" +
			"Get-Content app.log | findstr keybd_event\r\n",
		"press.ps1": "Get-ChildItem | Select-String 'SendKeys'\r\nAdd-Type -AssemblyName System.Windows.Forms\r\n[System.Windows.Forms.SendKeys]::SendWait('{ENTER}')\r\n",
	})
	lines := []string{
		`Get-ChildItem -Recurse -Filter *.cs | Select-String -Pattern 'keybd_event'`,
		`gci -r | sls 'keybd_event|mouse_event'`,
		`gci -r *.ps1 | sls SendKeys]::SendWait`,
		`Get-Content log.txt | findstr mouse_event`,
		`if ($line -match 'SendInput') { $n++ }`,
		`$found = $text -like '*[System.Windows.Forms.SendKeys]::SendWait*'`,
		`$hits = $lines | Where-Object { $_ -like '*keybd_event*' }`,
		`Get-ChildItem *.ps1 | Where-Object { (Get-Content $_) -match '\.SendKeys\(' }`,
		`Get-Process | ? Name -eq keybd_event`,
		`switch -Regex ($l) { 'keybd_event' { 1 } 'SendKeys]::Send' { 2 } }`,
	}
	var wrapped []string
	for _, l := range lines {
		wrapped = append(wrapped, `powershell -c "`+l+`"`)
	}
	judgedAsBefore(t, check, false, append(wrapped, `powershell -File find.ps1`, `pwsh -NoProfile -File find.ps1`)...)
	judgedAsBefore(t, check, true, append(lines, `.\find.ps1`)...)
	for _, m := range modes {
		if v := check(m).Shell(`powershell -File press.ps1`); v.Decision != AskUser || v.Ask != desktopAsk("SendKeys {ENTER}") {
			t.Errorf("press.ps1 in %v: %v %s %q", m, v.Decision, v.Category, v.Ask)
		}
	}
	ps := check(Full)
	ps.PowerShell = true
	for cmd, ask := range map[string]string{
		`gci | sls 'x'; [System.Windows.Forms.SendKeys]::SendWait('y')`:                                                desktopAsk("SendKeys y"),
		`if ($w -match 'Calc') { $w.SendKeys('%{F4}') }`:                                                               desktopAsk("SendKeys %{F4}"),
		`Get-Content k.txt | ForEach-Object { [System.Windows.Forms.SendKeys]::SendWait($_) }`:                         desktopAsk("SendKeys"),
		`$src = '[DllImport("user32.dll")] public static extern void keybd_event(byte b, byte s, uint f, UIntPtr e);'`: desktopAsk("keybd_event"),
	} {
		if v := ps.Shell(cmd); v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != ask {
			t.Errorf("%q in PowerShell: %v %s %q, want %q", cmd, v.Decision, v.Category, v.Ask, ask)
		}
	}
}

// A dialog or a notification osascript shows, through System Events too,
// clicks nothing: the words of its text and its buttons are no click, nor
// is a comment, a script that shows one, or a Python program's help text
// that names System Events. System Events' keystroke and click still ask.
func TestDialogsAreNotClicks(t *testing.T) {
	onHost(t, "darwin")
	check := projectWith(t, map[string]string{
		"notify.sh": "#!/bin/sh\nosascript -e 'tell application \"System Events\" to display dialog \"Build done. Click OK to close.\" buttons {\"OK\"}'\n",
		"cli.py": "import click\n\n@click.command()\n@click.option('--keys', help='Keys to send with System Events keystroke')\ndef main(keys):\n" +
			"    click.echo(keys)\n\nif __name__ == '__main__':\n    main()\n",
		"allow.sh": "#!/bin/sh\nosascript -e 'tell application \"System Events\" to click button \"Allow\" of window 1 of process \"SecurityAgent\"'\n",
	})
	judgedAsBefore(t, check, false,
		`osascript -e 'display dialog "Build done. Click OK to continue." buttons {"OK"} default button "OK"'`,
		`osascript -e 'tell application "System Events" to display dialog "Click OK"'`,
		`osascript -e 'tell application "System Events" to display notification "Tests passed, click to view" with title "Kyro"'`,
		`osascript -e 'tell application "System Events"' -e '-- no keystroke or click here' -e 'display alert "Done"' -e 'end tell'`,
		`osascript -l JavaScript -e "Application('System Events').displayDialog('Press Enter or click OK')"`,
		`bash notify.sh`, `sh ./notify.sh`, `python cli.py`, `python3 cli.py --keys enter`)
	for cmd, ask := range map[string]string{
		`bash allow.sh`: desktopAsk("System Events click"),
		`osascript -e 'tell application "System Events" to keystroke "a" using command down'`: desktopAsk("System Events keystroke"),
	} {
		for _, m := range modes {
			if v := check(m).Shell(cmd); v.Decision != AskUser || v.Category != CatDesktopInput || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
}
