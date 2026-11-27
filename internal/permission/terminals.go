package permission

import "strings"

// tmuxCommands are tmux's commands; tmux takes any of them cut short to
// the start of one only.
var tmuxCommands = strings.Fields(`attach-session bind-key break-pane capture-pane choose-buffer choose-client
	choose-tree clear-history clear-prompt-history clock-mode command-prompt confirm-before copy-mode customize-mode
	delete-buffer detach-client display-menu display-message display-popup display-panes find-window has-session if-shell
	join-pane kill-pane kill-server kill-session kill-window last-pane last-window link-window list-buffers list-clients
	list-commands list-keys list-panes list-sessions list-windows load-buffer lock-client lock-server lock-session
	move-pane move-window new-session new-window next-layout next-window paste-buffer pipe-pane previous-layout
	previous-window refresh-client rename-session rename-window resize-pane resize-window respawn-pane respawn-window
	rotate-window run-shell save-buffer select-layout select-pane select-window send-keys send-prefix server-access
	set-buffer set-environment set-hook set-option set-window-option show-buffer show-environment show-hooks
	show-messages show-options show-prompt-history show-window-options source-file split-window start-server
	suspend-client swap-pane swap-window switch-client unbind-key unlink-window wait-for`)

// tmuxAliases are tmux's short names for its commands.
var tmuxAliases = map[string]string{"attach": "attach-session", "bind": "bind-key", "breakp": "break-pane",
	"capturep": "capture-pane", "clearhist": "clear-history", "clearphist": "clear-prompt-history", "confirm": "confirm-before",
	"deleteb": "delete-buffer", "detach": "detach-client", "menu": "display-menu", "display": "display-message",
	"popup": "display-popup", "displayp": "display-panes", "findw": "find-window", "has": "has-session", "if": "if-shell",
	"joinp": "join-pane", "killp": "kill-pane", "killw": "kill-window", "lastp": "last-pane", "last": "last-window",
	"linkw": "link-window", "lsb": "list-buffers", "lsc": "list-clients", "lscm": "list-commands", "lsk": "list-keys",
	"lsp": "list-panes", "ls": "list-sessions", "lsw": "list-windows", "loadb": "load-buffer", "lockc": "lock-client",
	"lock": "lock-server", "locks": "lock-session", "movep": "move-pane", "movew": "move-window", "new": "new-session",
	"neww": "new-window", "nextl": "next-layout", "next": "next-window", "pasteb": "paste-buffer", "pipep": "pipe-pane",
	"prevl": "previous-layout", "prev": "previous-window", "refresh": "refresh-client", "rename": "rename-session",
	"renamew": "rename-window", "resizep": "resize-pane", "resizew": "resize-window", "respawnp": "respawn-pane",
	"respawnw": "respawn-window", "rotatew": "rotate-window", "run": "run-shell", "saveb": "save-buffer",
	"selectl": "select-layout", "selectp": "select-pane", "selectw": "select-window", "send": "send-keys",
	"setb": "set-buffer", "setenv": "set-environment", "set": "set-option", "setw": "set-window-option",
	"showb": "show-buffer", "showenv": "show-environment", "show": "show-options", "showmsgs": "show-messages",
	"showphist": "show-prompt-history", "showw": "show-window-options", "source": "source-file", "splitw": "split-window",
	"start": "start-server", "suspendc": "suspend-client", "swapp": "swap-pane", "swapw": "swap-window",
	"switchc": "switch-client", "unbind": "unbind-key", "unlinkw": "unlink-window", "wait": "wait-for"}

// tmuxPlain are the tmux commands that only show, move, name or wait for
// sessions, windows and panes.
var tmuxPlain = set("attach-session", "break-pane", "capture-pane", "clear-history", "clear-prompt-history", "clock-mode",
	"copy-mode", "delete-buffer", "detach-client", "display-message", "display-panes", "find-window", "has-session",
	"join-pane", "last-pane", "last-window", "link-window", "list-buffers", "list-clients", "list-commands", "list-keys",
	"list-panes", "list-sessions", "list-windows", "move-pane", "move-window", "next-layout", "next-window",
	"previous-layout", "previous-window", "refresh-client", "rename-session", "rename-window", "resize-pane",
	"resize-window", "rotate-window", "select-layout", "select-pane", "select-window", "send-prefix", "set-buffer",
	"show-buffer", "show-environment", "show-hooks", "show-messages", "show-options", "show-prompt-history",
	"show-window-options", "start-server", "suspend-client", "swap-pane", "swap-window", "switch-client", "unbind-key",
	"unlink-window", "wait-for")

// tmuxSpecs are how the tmux commands Kyro reads take their options.
var tmuxSpecs = map[string]wrapSpec{
	"new-session":       {flags: "AdDEPX", valued: "cefFnstxy"},
	"new-window":        {flags: "abdkPS", valued: "ceFnt"},
	"split-window":      {flags: "bdfhIPvZ", valued: "ceFlpt"},
	"respawn-pane":      {flags: "k", valued: "cet"},
	"respawn-window":    {flags: "k", valued: "cet"},
	"run-shell":         {flags: "bC", valued: "cdst"},
	"pipe-pane":         {flags: "IOo", valued: "t"},
	"send-keys":         {flags: "FHKlMRX", valued: "cNt"},
	"save-buffer":       {flags: "a", valued: "b"},
	"load-buffer":       {flags: "w", valued: "bt"},
	"set-option":        {flags: "aFgopqsuUw", valued: "t"},
	"set-window-option": {flags: "aFgoqu", valued: "t"},
}

// tmuxOptionRuns are the tmux options whose value is a command tmux runs,
// and tmuxHookStarts the starts of its hooks' names (also set with set-option).
var (
	tmuxOptionRuns = strings.Fields(`default-command default-shell copy-command command-alias editor lock-command
		command-error pane-died pane-exited pane-focus-in pane-focus-out pane-mode-changed pane-set-clipboard
		pane-title-changed window-layout-changed window-linked window-pane-changed window-renamed window-resized
		window-unlinked`)
	tmuxHookStarts = []string{"after-", "alert-", "client-", "session-"}
)

// tmuxCommand is the command a tmux command name stands for: an alias, the
// name in full, or the start of one name only; "" for none.
func tmuxCommand(name string) string {
	if full, ok := tmuxAliases[name]; ok {
		return full
	}
	found := ""
	for _, c := range tmuxCommands {
		if c == name {
			return c
		}
		if strings.HasPrefix(c, name) {
			if found != "" {
				return ""
			}
			found = c
		}
	}
	return found
}

// tmux judges tmux [options] [command [flags]] [\; command...]: -c's shell
// line; the command new-session, new-window, split-window and respawn-pane
// or -window run (one word is a shell line); run-shell's and pipe-pane's
// shell lines; the keys send-keys types, read as a shell line; the file
// save-buffer writes. tmux runs them in its server, with the server's
// variables, and in a folder of the session's unless -c names one
// (new-session: here). What Kyro cannot follow is unclear: a format
// holding #(...), which runs a shell command, or a modifier (#{E:@a},
// #{T:@a}, #{s/a/b/:@a}), which may read a value as a format again; a word
// Kyro cannot read, which may be a format; a shell line or folder holding
// any format (#{...}, #S), which tmux replaces first, and an option's
// value added to or expanded, which may become one; a socket name holding
// "/"; a configuration file, also one the line reaches through HOME or
// XDG_CONFIG_HOME (see startupVars); control mode given input, whose every
// line is a tmux command; key bindings, hooks, options that hold commands
// and the commands Kyro does not read. -S's socket replaces the file
// there, as rm -f would.
func (cl *classifier) tmux(args []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	for _, a := range args {
		if !a.known || tmuxExpands(a.val) {
			return unclear
		}
	}
	opts, rest, ok := cl.wrapOptions(args, wrapSpec{flags: "2CDdhlNquUvV", valued: "cfLST"})
	if !ok || cl.startupCode(cx) {
		return unclear
	}
	for _, f := range optVals(opts, "-f") {
		if f.val != "/dev/null" {
			return unclear // a configuration file holds tmux commands
		}
	}
	for _, l := range optVals(opts, "-L") {
		if strings.Contains(l.val, "/") {
			return unclear // a socket's name, joined to tmux's folder: ../ leads out of it
		}
	}
	if _, given, _ := cl.stdinText(cx); given && optHas(opts, "-C") {
		return unclear
	}
	risk := CatShell
	for _, s := range optVals(opts, "-S") {
		risk = stricter(risk, cl.rm([]arg{{val: "-f", known: true}, s}, cx.sc).cat)
	}
	for _, c := range optVals(opts, "-c") {
		if strings.Contains(c.val, "#") {
			return unclear
		}
		cl.shellIn(c.val, cx)
		return result{cat: risk}
	}
	if optHas(opts, "-V", "-h") {
		return result{cat: CatShell, ro: true}
	}
	for len(rest) > 0 {
		// A word ending in ; ends the command (\; is a ; of its own).
		var cmd []arg
		for len(rest) > 0 {
			a := rest[0]
			rest = rest[1:]
			if strings.HasSuffix(a.val, ";") && !strings.HasSuffix(a.val, `\;`) {
				if v := strings.TrimSuffix(a.val, ";"); v != "" {
					cmd = append(cmd, arg{val: v, known: true, word: a.word})
				}
				break
			}
			cmd = append(cmd, a)
		}
		if len(cmd) == 0 {
			continue
		}
		r := cl.tmuxOne(cmd, cx)
		if r.cat == CatUnclear {
			return unclear
		}
		risk = stricter(risk, r.cat)
	}
	return result{cat: risk}
}

// tmuxExpands reports a word holding a tmux format that runs a shell
// command (#(...)) or that has a modifier (#{E:...}: a ":" inside the
// braces).
func tmuxExpands(v string) bool {
	if strings.Contains(v, "#(") {
		return true
	}
	for {
		i := strings.Index(v, "#{")
		if i < 0 {
			return false
		}
		v = v[i+2:]
		end := strings.IndexByte(v, '}')
		if end < 0 {
			end = len(v)
		}
		if strings.Contains(v[:end], ":") {
			return true
		}
	}
}

// tmuxOne judges one tmux command (see tmux).
func (cl *classifier) tmuxOne(cmd []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	name := tmuxCommand(cmd[0].val)
	switch {
	case name == "":
		return unclear
	case strings.HasPrefix(name, "kill-"):
		return result{cat: CatStop}
	case tmuxPlain[name]:
		return result{cat: CatShell}
	}
	spec, ok := tmuxSpecs[name]
	if !ok {
		return unclear
	}
	opts, rest, ok := cl.wrapOptions(cmd[1:], spec)
	if !ok {
		return unclear
	}
	// Where the server runs it: a folder of the session's unless -c names
	// one, with the server's variables.
	c, s := *cx, *cx.sc
	if name != "new-session" {
		s.known = false
	}
	c.sc = &s
	at := &c
	for _, d := range optVals(opts, "-c") {
		switch {
		case name == "send-keys": // its -c names a client
		case strings.Contains(d.val, "#"): // a format: a folder tmux chooses
			at = cl.inFolder(cx, arg{})
		default:
			at = cl.inFolder(cx, d)
		}
	}
	for _, e := range optVals(opts, "-e") {
		if n, _, _ := strings.Cut(e.val, "="); riskyVars[n] || codeVar(n) || startupVar(n) {
			return unclear
		}
	}
	shellLine := func(code arg) result {
		if strings.Contains(code.val, "#") {
			return unclear
		}
		cl.freshEnv(func() result {
			cl.shellIn(code.val, at)
			return result{}
		})
		return result{cat: CatShell}
	}
	switch name {
	case "new-session", "new-window", "split-window", "respawn-pane", "respawn-window":
		switch {
		case len(rest) == 0:
			return result{cat: CatShell} // the user's shell
		case len(rest) == 1:
			return shellLine(rest[0])
		}
		r := cl.freshEnv(func() result {
			r, _ := cl.inner(rest, 0, at, false)
			return r
		})
		if !plainWords(rest) {
			// Older tmux joins the words and runs them through a shell.
			var parts []string
			for _, a := range rest {
				parts = append(parts, a.val)
			}
			r = stricterReading(r, shellLine(arg{val: strings.Join(parts, " "), known: true}))
		}
		return r
	case "run-shell", "pipe-pane":
		if optHas(opts, "-C", "-I") || len(rest) > 1 {
			return unclear // a tmux command, or its output typed into the pane
		}
		if len(rest) == 0 {
			return result{cat: CatShell}
		}
		return shellLine(rest[0])
	case "send-keys":
		return cl.sendKeys(opts, rest, at)
	case "save-buffer":
		if len(rest) != 1 {
			return unclear
		}
		if rest[0].val == "-" {
			return result{cat: CatShell}
		}
		return result{cat: cl.writeCat(rest[0], cx.sc)}
	case "load-buffer":
		if len(rest) == 1 && cl.secretArg(rest[0], cx.sc) {
			return result{cat: CatSecrets}
		}
		return result{cat: CatShell}
	case "set-option", "set-window-option":
		if len(rest) == 0 || optHas(opts, "-a", "-F") {
			// A value added to (-a) or expanded now (-F) may become a format
			// that runs a command.
			return unclear
		}
		opt, _, _ := strings.Cut(rest[0].val, "[") // an array's item: command-alias[1]
		for _, n := range tmuxOptionRuns {
			if strings.HasPrefix(n, opt) {
				return unclear
			}
		}
		for _, p := range tmuxHookStarts {
			if strings.HasPrefix(opt, p) || strings.HasPrefix(p, opt) {
				return unclear
			}
		}
		return result{cat: CatShell}
	}
	return unclear
}

// tmuxKeyNames are the keys send-keys takes by name (in lower case, as
// tmux reads them in any case).
var tmuxKeyNames = set("f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12", "ic", "insert", "dc",
	"delete", "home", "end", "npage", "pagedown", "pgdn", "ppage", "pageup", "pgup", "btab", "space", "bspace", "enter",
	"escape", "tab", "up", "down", "left", "right", "any")

// sendKeys judges tmux send-keys: the text it types into the pane is read
// as a shell line, Enter (C-m, C-j) ending it, as a shell there runs it.
// C-c stops what runs there. Other keys (completion, history, editing),
// keys by number, copy-mode commands and formats are unclear, and so is
// typed text that holds a control character (a carriage return is Enter,
// a backspace erases), a line starting with ":", which an editor in the
// pane reads as its own command, and a line that the shell there expands
// from its history ("!", a leading "^").
func (cl *classifier) sendKeys(opts []opt, keys []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	if optHas(opts, "-F", "-H", "-K", "-X") {
		return unclear
	}
	literal := optHas(opts, "-l")
	risk := CatShell
	var typed strings.Builder
	for _, k := range keys {
		v := k.val
		if literal || len(v) == 1 {
			typed.WriteString(v)
			continue
		}
		if strings.HasPrefix(v, "0x") {
			return unclear
		}
		key, ctrl, mods := v, false, false
		for {
			switch {
			case len(key) > 2 && key[1] == '-' && strings.IndexByte("CcMmSs", key[0]) >= 0:
				ctrl, mods = ctrl || key[0] == 'C' || key[0] == 'c', true
				key = key[2:]
				continue
			case len(key) > 1 && key[0] == '^':
				ctrl, mods = true, true
				key = key[1:]
				continue
			}
			break
		}
		lower := strings.ToLower(key)
		named := tmuxKeyNames[lower] || strings.HasPrefix(lower, "kp") || strings.HasPrefix(lower, "mouse") ||
			strings.HasPrefix(lower, "wheel") || strings.HasPrefix(lower, "double") || strings.HasPrefix(lower, "triple")
		switch {
		case len(key) == 1 && ctrl && (lower == "m" || lower == "j") || lower == "enter" && !mods:
			typed.WriteString("\n")
		case len(key) == 1 && ctrl && lower == "c":
			risk = CatStop
		case lower == "space" && !mods:
			typed.WriteString(" ")
		case len(key) == 1 && mods || named:
			return unclear
		default:
			typed.WriteString(v) // not a key: typed as it is
		}
	}
	text := typed.String()
	for _, l := range strings.Split(text, "\n") {
		for _, b := range []byte(l) {
			if b < 0x20 || b == 0x7f {
				return unclear
			}
		}
		if l = strings.TrimSpace(l); strings.HasPrefix(l, ":") || strings.HasPrefix(l, "^") || strings.Contains(l, "!") {
			return unclear
		}
	}
	cl.freshEnv(func() result {
		cl.shellIn(text, cx)
		return result{}
	})
	return result{cat: risk}
}

// screen judges screen [options] [command [args]]: the command runs in a
// new window, here; with no command, the shell -s names (else the user's).
// -r, -R, -x and -d (without -m) first take a session's name. -X and -Q
// give a running session a command: quit and kill stop it, the others are
// unclear. A configuration file other than /dev/null is unclear, also one
// the line reaches through HOME, SCREENRC or SYSSCREENRC (see
// startupVars); -L and -Logfile write the log.
func (cl *classifier) screen(args []arg, cx *cmdCtx) result {
	unclear := result{cat: CatUnclear}
	if cl.startupCode(cx) {
		return unclear
	}
	risk := CatShell
	var shell *arg
	attach, detach, mode := false, false, false
	i := 0
words:
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return unclear
		}
		v := a.val
		switch {
		case v == "--":
			i++
			break words
		case v == "-" || !strings.HasPrefix(v, "-"):
			break words
		case v == "-ls" || v == "-list" || v == "-wipe" || v == "-v" || v == "--version" || v == "--help":
			return result{cat: CatShell}
		case v == "-ln" || v == "-fn" || v == "-fa":
			continue
		case v == "-Logfile":
			if i+1 == len(args) {
				return unclear
			}
			i++
			risk = stricter(risk, cl.writeCat(args[i], cx.sc))
			continue
		}
		for j := 1; j < len(v); j++ {
			c := v[j]
			switch {
			case c == 'X' || c == 'Q':
				return cl.screenCommand(args[i+1:])
			case c == 'r' || c == 'R' || c == 'x':
				attach = true
			case c == 'd' || c == 'D':
				detach = true
			case c == 'm':
				mode = true
			case c == 'L':
				risk = stricter(risk, cl.writeCat(arg{val: "screenlog.0", known: true}, cx.sc))
			case strings.IndexByte("aAfilOqU46", c) >= 0:
			case strings.IndexByte("cehpsStT", c) >= 0:
				val := arg{val: v[j+1:], known: true, word: a.word}
				if val.val == "" {
					if i+1 == len(args) {
						return unclear
					}
					i++
					val = args[i]
				}
				switch c {
				case 'c':
					if !val.known || val.val != "/dev/null" {
						return unclear // a configuration file runs commands
					}
				case 's':
					shell = &val
				}
				j = len(v)
			default:
				return unclear
			}
		}
	}
	rest := args[i:]
	if (attach || detach && !mode) && len(rest) > 0 {
		rest = rest[1:] // the session's name
	}
	var r result
	switch {
	case len(rest) > 0:
		r, _ = cl.inner(rest, 0, cx, false)
	case shell != nil:
		if !shell.known {
			return unclear
		}
		sh := *shell
		sh.val = strings.TrimPrefix(sh.val, "-")
		r, _ = cl.inner([]arg{sh}, 0, cx, false)
	default:
		r = result{cat: CatShell}
	}
	r.cat, r.ro = stricter(r.cat, risk), false
	return r
}

// screenCommand judges the command screen -X gives a running session.
func (cl *classifier) screenCommand(args []arg) result {
	if len(args) == 0 || !args[0].known {
		return result{cat: CatUnclear}
	}
	switch args[0].val {
	case "quit", "kill":
		return result{cat: CatStop}
	case "detach", "select", "title", "windows", "info", "redisplay", "clear", "sessionname":
		return result{cat: CatShell}
	}
	return result{cat: CatUnclear}
}
