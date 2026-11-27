package tui

import (
	"strings"
	"testing"
)

func TestTerminalSetupText(t *testing.T) {
	cases := []struct {
		vars map[string]string
		goos string
		want []string
	}{
		{map[string]string{"TERM_PROGRAM": "vscode"}, "linux", []string{"VS Code or Cursor: add to keybindings.json (Ctrl+Shift+P,", `"key": "shift+enter"`, `"text": "\u001b\r"`, `"when": "terminalFocus"`}},
		{map[string]string{"TERM_PROGRAM": "vscode"}, "windows", []string{"keybindings.json (Ctrl+Shift+P,"}},
		{map[string]string{"TERM_PROGRAM": "vscode"}, "darwin", []string{"keybindings.json (Cmd+Shift+P,", `"key": "shift+enter"`}},
		{map[string]string{"TERM_PROGRAM": "vscode", "SSH_CONNECTION": "1 2 3 4"}, "linux", []string{"keybindings.json (Ctrl+Shift+P, or Cmd+Shift+P on a Mac,", `"key": "shift+enter"`}},
		{map[string]string{"TERM_PROGRAM": "vscode", "SSH_TTY": "/dev/pts/3"}, "linux", []string{"(Ctrl+Shift+P, or Cmd+Shift+P on a Mac,"}},
		{map[string]string{"TERM_PROGRAM": "vscode", "SSH_CONNECTION": "1 2 3 4"}, "windows", []string{"(Ctrl+Shift+P, or Cmd+Shift+P on a Mac,"}},
		{map[string]string{"TERM_PROGRAM": "vscode", "SSH_CONNECTION": "10.0.0.5 51234 10.0.0.9 22"}, "darwin", []string{"keybindings.json (Ctrl+Shift+P, or Cmd+Shift+P on a Mac,", `"key": "shift+enter"`}},
		{map[string]string{"TERM_PROGRAM": "vscode", "SSH_TTY": "/dev/ttys004"}, "darwin", []string{"(Ctrl+Shift+P, or Cmd+Shift+P on a Mac,"}},
		{map[string]string{"TERM_PROGRAM": "vscode", "REMOTE_CONTAINERS": "true"}, "linux", []string{"keybindings.json (Ctrl+Shift+P, or Cmd+Shift+P on a Mac,", `"key": "shift+enter"`}},
		{map[string]string{"TERM_PROGRAM": "vscode", "CODESPACES": "true"}, "linux", []string{"keybindings.json (Ctrl+Shift+P, or Cmd+Shift+P on a Mac,", `"key": "shift+enter"`}},
		{map[string]string{"TERM_PROGRAM": "vscode", "REMOTE_CONTAINERS": "false"}, "linux", []string{"keybindings.json (Ctrl+Shift+P,"}},
		{map[string]string{"TERM_PROGRAM": "vscode", "CODESPACES": "false"}, "darwin", []string{"keybindings.json (Cmd+Shift+P,"}},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, "darwin", []string{"iTerm2: Settings → Profiles → Keys → Key Mappings → +: Shift+Return, action Send Hex Codes, 0x1b 0x0d."}},
		{map[string]string{"LC_TERMINAL": "iTerm2", "TERM_PROGRAM": "tmux"}, "darwin", []string{"iTerm2:"}},
		{map[string]string{"TERM_PROGRAM": "WezTerm"}, "linux", []string{`config.keys = { { key = "Enter", mods = "SHIFT", action = wezterm.action.SendString "\x1b\r" } }`}},
		{map[string]string{"TERM_PROGRAM": "ghostty"}, "darwin", []string{`keybind = shift+enter=text:\x1b\r`}},
		{map[string]string{"TERM": "xterm-ghostty"}, "linux", []string{"Ghostty:"}},
		{map[string]string{"TERM": "xterm-kitty"}, "linux", []string{`map shift+enter send_text all \x1b\r`}},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, "darwin", []string{`Terminal cannot tell Shift+Return apart: use ctrl+j, or type \ then Return.`}},
		{map[string]string{"WT_SESSION": "4c1e"}, "windows", []string{"Windows Terminal: Shift+Enter already makes a new line."}},
		{map[string]string{"WT_SESSION": "4c1e", "TERM": "xterm-256color"}, "linux", []string{"Windows Terminal (WSL)", "settings.json", `"actions"`, `{ "command": { "action": "sendInput", "input": "\u001b\r" }, "keys": "shift+enter" }`, "ctrl+j"}},
		{map[string]string{}, "windows", []string{"Shift+Enter already makes a new line."}},
		{map[string]string{"TERM": "xterm-256color"}, "linux", []string{`Kyro does not know this terminal: ctrl+j, or \ then Enter, make a new line everywhere.`}},
	}
	for _, c := range cases {
		got := terminalSetupFor(fakeGetenv(c.vars), c.goos)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%v on %s: %q lacks %q", c.vars, c.goos, got, w)
			}
		}
		if c.goos != "windows" && strings.Contains(got, "already") {
			t.Errorf("%v on %s: Shift+Enter is a plain Enter there: %q", c.vars, c.goos, got)
		}
		local := c.vars["SSH_CONNECTION"] == "" && c.vars["SSH_TTY"] == "" &&
			c.vars["REMOTE_CONTAINERS"] != "true" && c.vars["CODESPACES"] != "true"
		if c.goos == "darwin" && local && strings.Contains(got, "Ctrl+Shift+P") {
			t.Errorf("%v on darwin: the keyboard is on this Mac, so the palette is Cmd+Shift+P: %q", c.vars, got)
		}
		if c.vars["TERM_PROGRAM"] == "vscode" && !local && !strings.Contains(got, "Ctrl+Shift+P, or Cmd+Shift+P on a Mac") {
			t.Errorf("%v on %s: the keyboard is on another machine, so both palette keys are named: %q", c.vars, c.goos, got)
		}
		if c.goos != "darwin" && local && strings.Contains(got, "Cmd+Shift+P") {
			t.Errorf("%v on %s: the keyboard is on this machine, so the palette is Ctrl+Shift+P: %q", c.vars, c.goos, got)
		}
		if strings.ContainsAny(got, "\u2013\u2014") {
			t.Errorf("a long dash in %q", got)
		}
	}
}
