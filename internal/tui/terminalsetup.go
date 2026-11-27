package tui

import (
	"os"
	"runtime"
)

// TerminalSetupText is how to make Shift+Enter a new line in the terminal
// Kyro runs in: a few lines to copy into its settings. Kyro changes none of
// the terminal's files itself.
func TerminalSetupText() string { return terminalSetupFor(os.Getenv, runtime.GOOS) }

func terminalSetupFor(getenv func(string) string, goos string) string {
	const everywhere = "ctrl+j, or \\ then Enter, make a new line in every terminal."
	prog, termName := getenv("TERM_PROGRAM"), getenv("TERM")
	switch {
	case prog == "vscode":
		// The palette key belongs to the machine with the keyboard. Over
		// Remote-SSH, in a Dev Container or in a Codespace the keyboard is on
		// another machine, which may or may not be a Mac, so both keys are
		// named.
		palette := "Ctrl+Shift+P"
		switch {
		case vscodeRemote(getenv):
			palette = "Ctrl+Shift+P, or Cmd+Shift+P on a Mac"
		case goos == "darwin":
			palette = "Cmd+Shift+P"
		}
		return "VS Code or Cursor: add to keybindings.json (" + palette + ", \"Preferences: Open Keyboard Shortcuts (JSON)\"):\n" +
			"{ \"key\": \"shift+enter\", \"command\": \"workbench.action.terminal.sendSequence\", \"args\": { \"text\": \"\\u001b\\r\" }, \"when\": \"terminalFocus\" }\n" +
			everywhere
	case prog == "iTerm.app" || getenv("LC_TERMINAL") == "iTerm2":
		return "iTerm2: Settings → Profiles → Keys → Key Mappings → +: Shift+Return, action Send Hex Codes, 0x1b 0x0d.\n" + everywhere
	case prog == "WezTerm":
		return "WezTerm: add to your wezterm.lua:\n" +
			"config.keys = { { key = \"Enter\", mods = \"SHIFT\", action = wezterm.action.SendString \"\\x1b\\r\" } }\n" +
			everywhere
	case prog == "ghostty" || termName == "xterm-ghostty":
		return "Ghostty: add to your config file:\nkeybind = shift+enter=text:\\x1b\\r\n" + everywhere
	case termName == "xterm-kitty" || getenv("KITTY_WINDOW_ID") != "":
		return "kitty: add to kitty.conf:\nmap shift+enter send_text all \\x1b\\r\n" + everywhere
	case prog == "Apple_Terminal":
		return "Terminal cannot tell Shift+Return apart: use ctrl+j, or type \\ then Return."
	case getenv("WT_SESSION") != "" && goos == "windows":
		return "Windows Terminal: Shift+Enter already makes a new line."
	case getenv("WT_SESSION") != "":
		// Kyro in WSL reads what the terminal sends, and Windows Terminal
		// sends Shift+Enter as a plain Enter.
		return "Windows Terminal (WSL): add to settings.json (Ctrl+Shift+, opens it), under \"actions\":\n" +
			"{ \"command\": { \"action\": \"sendInput\", \"input\": \"\\u001b\\r\" }, \"keys\": \"shift+enter\" }\n" +
			everywhere
	case goos == "windows" && prog == "":
		return "The Windows console: Shift+Enter already makes a new line."
	}
	return "Kyro does not know this terminal: ctrl+j, or \\ then Enter, make a new line everywhere."
}

// vscodeRemote reports whether a VS Code or Cursor terminal runs away from
// the keyboard: over SSH, in a Dev Container or in a GitHub Codespace.
func vscodeRemote(getenv func(string) string) bool {
	return getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" ||
		getenv("REMOTE_CONTAINERS") == "true" || getenv("CODESPACES") == "true"
}
