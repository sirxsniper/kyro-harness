package permission

import (
	"strings"
)

// ed judges ed: the file it edits, which its commands may write. A name
// starting with "!" is a shell command whose output ed reads. The commands
// it reads on standard input are followed only when each is one Kyro can
// read (see edCommand); any others, or input the line does not show, are
// unclear.
func (cl *classifier) ed(args []arg, cx *cmdCtx) result {
	r := result{cat: CatShell}
	pos, _ := positionals(args, "p", "--prompt")
	for _, p := range pos {
		if p.known && strings.HasPrefix(p.val, "!") {
			cl.shellIn(p.val[1:], cx)
			continue
		}
		r.cat = stricter(r.cat, cl.writeCat(p, cx.sc))
	}
	if text, given, known := cl.stdinText(cx); given && (!known || !edScript(text, false)) {
		r.cat = stricter(r.cat, CatUnclear)
	}
	return r
}

// vimFlags are the options of vi, vim and nvim that take no value and
// change nothing Kyro judges; e and E start ex mode, where -s means silent.
const vimFlags = "eEnNRZmMbdoOpXfvgyAHFCDxrLh0123456789"

// vim judges vi, vim, nvim and ex: the files they edit, which their
// commands may write, and the files that -w, -W, -i, -V and --startuptime
// write. Their commands (-c, --cmd, +cmd, and in ex mode the lines on
// standard input) are followed only when each is one Kyro can read (see
// edCommand). A script they source (-S, -u), keys they read (-s, or
// standard input outside ex mode), an error file whose first entry names
// the file they open (-q), a server they talk to, an option Kyro does
// not know, or start-up files in a folder the line chooses (see
// configHome) without -u NONE, -u DEFAULTS or --clean is unclear.
func (cl *classifier) vim(base string, args []arg, cx *cmdCtx) result {
	r := result{cat: CatShell}
	unclear := result{cat: CatUnclear}
	write := func(a arg) { r.cat = stricter(r.cat, cl.writeCat(a, cx.sc)) }
	exMode, textIn, end, rc := base == "ex", false, false, cl.configHome(cx)
	var cmds []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			if !end && cl.mayBeOption(a) {
				return unclear
			}
			write(a)
			continue
		}
		v := a.val
		next := func() (arg, bool) {
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return arg{}, false
		}
		switch {
		case end || v == "" || v[0] != '-' && v[0] != '+':
			write(a)
		case v == "--":
			end = true
		case v == "-":
			// The text to edit comes on standard input; in ex mode "-" is
			// silent mode instead, and standard input holds commands.
			textIn = textIn || !exMode
		case v[0] == '+':
			cmds = append(cmds, v[1:])
		case strings.HasPrefix(v, "--"):
			switch v {
			case "--clean":
				rc = false
			case "--noplugin", "--version", "--help", "--headless", "--not-a-term", "--literal", "--nofork", "--ttyfail":
			case "--cmd":
				c, ok := next()
				if !ok || !c.known {
					return unclear
				}
				cmds = append(cmds, c.val)
			case "--startuptime", "--log":
				if f, ok := next(); ok {
					write(f)
				}
			default:
				return unclear
			}
		default:
		letters:
			for j := 1; j < len(v); j++ {
				c := v[j]
				switch {
				case c == 's' && exMode:
					// silent
				case c == 'l' && base == "nvim":
					return unclear // a Lua script
				case strings.IndexByte(vimFlags, c) >= 0 || c == 'l':
					if c == 'e' || c == 'E' {
						exMode = true
					}
				case c == 'V':
					// -V[N][file]: a file after the level is written.
					if f := strings.TrimLeft(v[j+1:], "0123456789"); f != "" {
						write(arg{val: f, known: true, word: a.word})
					}
					break letters
				case c == 'q':
					return unclear // -q errorfile: edits the file its first entry names
				case strings.IndexByte("cuUiwWT", c) >= 0:
					val := arg{val: v[j+1:], known: true, word: a.word}
					if val.val == "" {
						var ok bool
						if val, ok = next(); !ok {
							break letters
						}
					}
					switch c {
					case 'c':
						if !val.known {
							return unclear
						}
						cmds = append(cmds, val.val)
					case 'u', 'U':
						if !val.known || val.val != "NONE" && val.val != "NORC" && val.val != "DEFAULTS" {
							return unclear // a vimrc runs as commands
						}
						if c == 'u' && val.val != "NORC" { // NORC still loads plugins
							rc = false
						}
					case 'i':
						if !val.known || val.val != "NONE" {
							write(val)
						}
					case 'w', 'W':
						write(val)
					}
					break letters
				default:
					return unclear
				}
			}
		}
	}
	if rc {
		return unclear
	}
	for _, c := range cmds {
		// vim ends a command at a newline too, and a comment there.
		if strings.ContainsAny(c, "\n\r") {
			return unclear
		}
		if text, ok := edCommand(c, true); !ok || text {
			return unclear
		}
	}
	if text, given, known := cl.stdinText(cx); given && !textIn {
		if !exMode || !known || !edScript(text, true) {
			return unclear // keys outside ex mode, or commands Kyro cannot read
		}
	}
	return r
}

// stdinText is what a program that reads commands on standard input gets
// there: given is false when it reads nothing (no pipe or redirection, or
// < /dev/null), and known when the line shows all of it (a here-string, a
// heredoc, a pipe from echo or printf). Input that reaches it from around
// it (see unseenIn) is given and not known.
func (cl *classifier) stdinText(cx *cmdCtx) (text string, given, known bool) {
	if cx.in != nil && cx.in.known {
		return cx.in.text, true, true
	}
	if cx.st != nil {
		if r := stdinRedir(cx.st.Redirs); r != nil {
			if nullIn(r) {
				return "", false, true
			}
			return "", true, false
		}
	}
	return "", cx.in != nil || cx.piped || cx.xargs || cl.unseenIn > 0, false
}

// edScript reports a script of ed commands (or, with ex set, of vim's ex
// mode) whose every command Kyro can read (see edCommand); the lines after
// a, i or c are text up to a line holding only ".". vim may end a line at
// a carriage return too.
func edScript(text string, ex bool) bool {
	if ex && strings.Contains(text, "\r") {
		return false
	}
	inText := false
	for _, l := range strings.Split(text, "\n") {
		if inText {
			inText = l != "."
			continue
		}
		t, ok := edCommand(l, ex)
		if !ok {
			return false
		}
		inText = t
	}
	return true
}

// edCommand reads one command of ed (or, with ex set, an ex command of
// vim, as -c gives it): ok for one that prints, moves, joins, deletes,
// substitutes, adds text or writes or quits the file being edited, and
// text for a, i or c, after which lines are text. A file named to write
// or read, a shell command, a global command or anything else is not one.
// In ex, | not after a backslash starts another command, each read in
// turn (the commands that take | as their own, :g, :normal and :!, are not
// read anyway), and \= in a substitute runs code: a substitute reads its
// pattern up to its delimiter, | too, so \= is refused anywhere. In ed, a
// backslash at the end of a substitute carries its replacement on to the
// next line, which is then not a command.
func edCommand(line string, ex bool) (text, ok bool) {
	s := strings.TrimLeft(line, " \t")
	if !ex {
		s, ok = skipAddress(s)
		if !ok {
			return false, false
		}
		if s == "" {
			return false, true
		}
		// wq writes and quits, but w q writes to a file named q.
		rest := s[1:]
		switch s[0] {
		case 'a', 'i', 'c':
			return true, strings.Trim(strings.TrimSpace(rest), "pln") == ""
		case 'w', 'W', 'q', 'Q':
			if s[0] != 'q' && s[0] != 'Q' && rest != "" && (rest[0] == 'q' || rest[0] == 'Q') {
				rest = rest[1:]
			}
			return false, strings.TrimSpace(rest) == ""
		case 's':
			n := len(s) - len(strings.TrimRight(s, `\`))
			return false, n%2 == 0
		case 'd', 'j', 'l', 'n', 'p', 'P', 'u', 'h', 'H', '=', 'z', 'm', 't', 'k', 'x', 'y', '#':
			return false, true
		}
		return false, false
	}
	if strings.Contains(s, `\=`) {
		return false, false
	}
	parts := splitBar(s)
	for i, p := range parts {
		t, ok := exCommand(p)
		if !ok || t && i < len(parts)-1 {
			return false, false
		}
		text = t
	}
	return text, true
}

// splitBar splits an ex command line at each | not after a backslash.
func splitBar(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '|' && (i == 0 || s[i-1] != '\\') {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// exSettings are the options :set may change in an edit (with "no" for
// those that are on or off), each with the values it may take: a format,
// an encoding name or a number. None names a file or runs anything.
var exSettings = map[string]string{"ff": "format", "fileformat": "format", "fenc": "name", "fileencoding": "name",
	"bomb": "", "et": "", "expandtab": "", "eol": "", "endofline": "", "fixeol": "", "fixendofline": "",
	"ts": "number", "tabstop": "number", "sw": "number", "shiftwidth": "number", "sts": "number", "softtabstop": "number",
	"tw": "number", "textwidth": "number"}

// exSet reports :set words that each show or change one of exSettings.
func exSet(rest string) bool {
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return false
	}
	for _, f := range strings.Fields(rest) {
		name, val, eq := strings.Cut(f, "=")
		if !eq {
			name, val, eq = strings.Cut(f, ":")
		}
		name = strings.TrimSuffix(name, "?")
		kind, ok := exSettings[name]
		if !ok {
			kind, ok = exSettings[strings.TrimPrefix(name, "no")]
			if !ok || kind != "" || eq {
				return false
			}
			continue
		}
		if !eq {
			continue
		}
		switch kind {
		case "format":
			ok = val == "unix" || val == "dos" || val == "mac"
		case "number":
			ok = isDigits(val)
		case "name":
			ok = val != ""
			for i := 0; i < len(val); i++ {
				ok = ok && (isAlnum(val[i]) || val[i] == '-' || val[i] == '_')
			}
		default:
			ok = false
		}
		if !ok {
			return false
		}
	}
	return true
}

// exCommand reads one ex command, after splitBar (see edCommand).
func exCommand(s string) (text, ok bool) {
	s, ok = skipAddress(strings.TrimLeft(s, ": \t"))
	if !ok {
		return false, false
	}
	n := 0
	for n < len(s) && (s[n] >= 'a' && s[n] <= 'z' || s[n] >= 'A' && s[n] <= 'Z') {
		n++
	}
	name, rest := s[:n], s[n:]
	blank := strings.TrimSpace(strings.TrimPrefix(rest, "!")) == ""
	is := func(full string, least int) bool {
		return len(name) >= least && strings.HasPrefix(full, name)
	}
	switch {
	case name == "":
		t := strings.TrimSpace(rest)
		return false, t == "" || strings.HasPrefix(t, `"`) // a line to go to, or a comment
	case is("write", 1), is("wq", 2), is("wqall", 3), is("wall", 2), is("xit", 1), is("xall", 2), is("exit", 3),
		is("quit", 1), is("qall", 2), is("quitall", 5), is("update", 2):
		return false, blank
	case is("append", 1), is("insert", 1), is("change", 1):
		return true, blank
	case is("substitute", 1):
		return false, !strings.Contains(rest, `\=`) && (rest == "" || !isAlnum(rest[0]))
	case is("delete", 1), is("print", 1), is("number", 2), is("join", 1), is("move", 1), name == "t", is("copy", 2),
		is("nohlsearch", 3):
		return false, true
	case name == "se" || name == "set" || name == "setl" || name == "setlocal":
		return false, exSet(rest)
	case is("retab", 3):
		n := strings.TrimSpace(strings.TrimPrefix(rest, "!"))
		return false, n == "" || isDigits(n)
	}
	return false, false
}

// skipAddress drops the line addresses before an ed or ex command: numbers,
// . $ % , ; + -, marks ('a) and searches (/re/, ?re?). ok is false for a
// search holding [, whose bracket expression ed reads past a / in it.
func skipAddress(s string) (string, bool) {
	for s != "" {
		switch c := s[0]; {
		case c >= '0' && c <= '9' || strings.IndexByte(".$%,;+-^ \t", c) >= 0:
			s = s[1:]
		case c == '\'' && len(s) > 1:
			s = s[2:]
		case c == '\\' && len(s) > 1 && strings.IndexByte("/?&", s[1]) >= 0:
			s = s[2:]
		case c == '/' || c == '?':
			i := 1
			for i < len(s) && s[i] != c {
				if s[i] == '[' {
					return "", false
				}
				if s[i] == '\\' {
					i++
				}
				i++
			}
			s = s[min(i+1, len(s)):]
		default:
			return s, true
		}
	}
	return s, true
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
