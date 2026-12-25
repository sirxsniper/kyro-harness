package permission

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Keys pressed or clicks on the desktop: a command that sends key presses
// or mouse clicks of its own reaches whatever window has the focus, the
// user's own and the prompts that ask the user's consent (UAC's too). Each
// is asked in every mode, Bypass too, and refused where no one can be
// asked. Kyro reads for it the programs that do it (xdotool, ydotool,
// wtype, cliclick, nircmd, AutoHotkey) and the code a line runs: what
// PowerShell, python -c, node -e or osascript -e is given, and the scripts
// in the project or the scratch folder it runs (see scriptOthers). Text
// that only names them (echo, grep, a commit message, a file written) is
// not code that runs. A browser driven inside its page (Playwright,
// Puppeteer, Kyro's browser tool) presses nothing on the desktop.

// desktopOnly is keys pressed or clicks on the desktop as what only the
// user can allow; what names how ("SendKeys {ENTER}", "xdotool key
// Return").
func desktopOnly(what string) []userOnly {
	return []userOnly{{cat: CatDesktopInput,
		ask:     fmt.Sprintf("Press keys or click on the desktop (%s)? It reaches your own windows and prompts.", what),
		refusal: fmt.Sprintf("Not run: it would press keys or click on the desktop (%s), which only the user can allow, and no one can be asked here. Do not press keys or click for the user, nor answer a prompt for them: say what needs it.", what)}}
}

func desktopResult(what string) result { return result{cat: CatDesktopInput, only: desktopOnly(what)} }

// onlyResult is a command that does found, each asked about.
func onlyResult(found []userOnly) result {
	r := result{cat: CatShell}
	r.others(nil, found)
	return r
}

// cmdWords names a command in a question: its words, cut short when long.
func cmdWords(base string, args []arg) string {
	s := normSpace(strings.Join(append([]string{base}, vals(args)...), " "))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:57]) + "..."
	}
	return s
}

// xdotoolInput are xdotool's commands that press keys, click, move the
// mouse or bring a window to the front; xdotoolOwn the rest of its
// commands, which only look or change windows.
var (
	xdotoolInput = set("key", "keydown", "keyup", "type", "click", "mousedown", "mouseup", "mousemove",
		"mousemove_relative", "windowactivate", "windowfocus")
	xdotoolOwn = set("getactivewindow", "getwindowfocus", "getwindowname", "getwindowclassname", "getwindowpid",
		"getwindowgeometry", "getdisplaygeometry", "getmouselocation", "search", "selectwindow", "behave",
		"behave_screen_edge", "windowmap", "windowunmap", "windowminimize", "windowraise", "windowsize", "windowmove",
		"windowreparent", "windowkill", "windowclose", "windowquit", "windowstate", "set_window", "set_desktop",
		"get_desktop", "set_desktop_for_window", "get_desktop_for_window", "get_desktop_viewport", "set_desktop_viewport",
		"set_num_desktops", "get_num_desktops", "sleep", "exec", "version", "help")
	ydotoolInput  = set("key", "type", "click", "mousemove", "mousedown", "mouseup")
	nircmdInput   = set("sendkeypress", "sendkey", "sendmouse", "setcursor", "setcursorwin", "movecursor")
	reCliclickCmd = regexp.MustCompile(`^(?:c|dc|rc|tc|dd|du|dm|m|kd|ku|kp|t):`)
)

// desktopTool judges the programs that press keys or click: xdotool,
// ydotool, wtype, xte, dotool, cliclick, nircmd, AutoHotkey, and the
// Windows Script Host and mshta running code that does. ok is false for
// any other, and for these when they do not: judged as before.
func (cl *classifier) desktopTool(base string, args []arg, cx *cmdCtx) (result, bool) {
	if strings.HasPrefix(base, "autohotkey") {
		return cl.autohotkey(args, cx), true
	}
	low := func(a arg) string { return strings.ToLower(a.val) }
	switch base {
	case "xdotool":
		pos, _ := positionals(args, "")
		for _, a := range pos {
			if a.known && xdotoolInput[low(a)] {
				return desktopResult(cmdWords(base, args)), true
			}
		}
		if len(pos) > 0 && (!pos[0].known || !xdotoolOwn[low(pos[0])]) {
			return desktopResult(cmdWords(base, args)), true // a file of xdotool commands, or standard input
		}
	case "ydotool":
		for _, a := range args {
			if a.known && ydotoolInput[low(a)] {
				return desktopResult(cmdWords(base, args)), true
			}
		}
	case "wtype":
		if len(args) > 0 && !anyArg(args, "-h", "--help") {
			return desktopResult(cmdWords(base, args)), true
		}
	case "xte", "dotool", "dotoolc":
		if !anyArg(args, "-h", "--help", "--list-keys") {
			return desktopResult(cmdWords(base, args)), true // xte and dotool read standard input without words
		}
	case "cliclick":
		for _, a := range args {
			if !a.known || reCliclickCmd.MatchString(a.val) || a.val == "-f" {
				return desktopResult(cmdWords(base, args)), true
			}
		}
	case "nircmd", "nircmdc":
		for _, a := range args {
			if a.known && nircmdInput[low(a)] {
				return desktopResult(cmdWords(base, args)), true
			}
		}
	case "cscript", "wscript":
		// Its options start with //; the first other word is the script.
		for _, a := range args {
			if a.known && strings.HasPrefix(a.val, "//") {
				continue
			}
			if text, ok := cl.scriptText(a, cx); ok {
				if found := cl.codeFound(readCode(text, "vbs"), cx.sc); len(found) > 0 {
					return onlyResult(found), true
				}
			}
			break
		}
	case "mshta":
		for _, a := range args {
			if !a.known {
				continue
			}
			l := strings.ToLower(a.val)
			text, ok := a.val, strings.HasPrefix(l, "vbscript:") || strings.HasPrefix(l, "javascript:")
			if !ok && (strings.HasSuffix(l, ".hta") || strings.HasSuffix(l, ".htm") || strings.HasSuffix(l, ".html")) {
				text, ok = cl.scriptText(a, cx)
			}
			if ok {
				if found := cl.codeFound(readCode(text, "vbs"), cx.sc); len(found) > 0 {
					return onlyResult(found), true
				}
			}
		}
	}
	return result{}, false
}

// autohotkey judges AutoHotkey: the script it runs (the first word that
// is not one of its /switches) presses keys or clicks when it sends keys or
// clicks (Send, Click, ControlClick...); one Kyro cannot read, standard
// input it cannot see and its default script may.
func (cl *classifier) autohotkey(args []arg, cx *cmdCtx) result {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.known && strings.HasPrefix(a.val, "/") {
			switch strings.ToLower(strings.SplitN(a.val, "=", 2)[0]) {
			case "/ilib", "/include":
				i++
			}
			continue
		}
		if a.known && a.val == "*" {
			if code, _, ok := cl.stdinBody(cx); ok {
				return onlyResult(cl.codeFound(readCode(code, "ahk"), cx.sc))
			}
			return desktopResult("AutoHotkey reading standard input")
		}
		return cl.ahkScript(a, cx)
	}
	return desktopResult("AutoHotkey")
}

// ahkScript judges an AutoHotkey script that runs, by AutoHotkey or by
// its name: what it sends, or keys pressed and clicks when Kyro cannot
// read it.
func (cl *classifier) ahkScript(a arg, cx *cmdCtx) result {
	text, ok := cl.scriptText(a, cx)
	if !ok {
		name := "a script"
		if a.known {
			name = path.Base(strings.ReplaceAll(cl.rawWord(a), `\`, "/"))
		}
		return desktopResult("AutoHotkey " + name)
	}
	return onlyResult(cl.codeFound(readCode(text, "ahk"), cx.sc))
}

// Code that presses keys or clicks, in any language Kyro reads: SendKeys
// (.NET's and Windows Script Host's), Windows' keybd_event, mouse_event and
// SendInput, a key or click message posted to a window, macOS's
// CGEventPost and System Events, X's XTest and Linux's uinput.
var (
	reSendKeys    = regexp.MustCompile(`(?i)forms\.sendkeys\b|\bsendkeys\s*\]|\.\s*sendkeys\b`)
	reSendKeysArg = regexp.MustCompile(`(?i)sendkeys\s*\]?\s*(?:::|\.)\s*send(?:wait)?\s*\(\s*\\?['"]([^'"\\\r\n]{1,40})\\?['"]|\.\s*sendkeys\s*\(?\s*\\?['"]([^'"\\\r\n]{1,40})\\?['"]`)
	reInputCall   = regexp.MustCompile(`(?i)\b(keybd_event|mouse_event|sendinput)\b`)
	reMsgCall     = regexp.MustCompile(`(?i)\b(post|send)message[aw]?\b`)
	reMsgConst    = regexp.MustCompile(`(?i)\b(wm_(?:sys)?(?:keydown|keyup|char|deadchar)|wm_[lrmx]button(?:down|up|dblclk)|bm_click)\b`)
	reMsgNum      = regexp.MustCompile(`(?i)\b(post|send)message[aw]?\s*\([^,]*,\s*(?:0x0*(?:10[0-5]|20[1-9]|f5)|25[6-9]|26[01]|51[3-9]|520|521|245)\s*[,)]`)
	reCGEvent     = regexp.MustCompile(`\bCGEvent(?:Post(?:ToPid|ToPSN)?|CreateKeyboardEvent|CreateMouseEvent)\b`)
	reXTest       = regexp.MustCompile(`\bXTestFake(?:Key|Button|Motion|RelativeMotion)Event\b|\bxtest\.fake_input\b`)
	reUInput      = regexp.MustCompile(`\bUInput\s*\(`)
	reSysEvents   = regexp.MustCompile(`(?i)\bsystem events\b`)
	reSysAction   = regexp.MustCompile(`(?i)\b(keystroke|key\s+code|keycode|key\s+down|key\s+up|click)\b`)
	reAhkComment  = regexp.MustCompile(`(?m)(?:^|[ \t]);.*$|(?s)/\*.*?\*/`)
	reAhkInput    = regexp.MustCompile(`(?i)(?:^|[\s,:{(])(send(?:input|play|event|raw|text)?|controlclick|controlsend(?:text)?|mouseclick(?:drag)?|click)\b`)
)

// codeOnly is what code does that only the user can allow (see readCode):
// a program started as an administrator, keys pressed or clicks on the
// desktop, and changes to a user account.
func codeOnly(t codeText) []userOnly {
	var out []userOnly
	if line, ok := elevated(t); ok {
		out = append(out, runAs{what: quotedCmd(line, "a program"), who: "an administrator"}.only()...)
	}
	if what, ok := desktopCode(t); ok {
		out = append(out, desktopOnly(what)...)
	}
	if act, ok := codeAccount(t); ok {
		out = append(out, accountOnly(act)...)
	}
	return out
}

// desktopCode reports code that presses keys or clicks on the desktop, and
// how, in words.
func desktopCode(t codeText) (string, bool) {
	if t.lang == "ahk" {
		if m := reAhkInput.FindStringSubmatch(reAhkComment.ReplaceAllString(t.raw, "")); m != nil {
			return "AutoHotkey " + m[1], true
		}
	}
	if t.strict {
		return programInput(t)
	}
	code := t.code
	if reSendKeys.MatchString(code) {
		return sendKeysWhat(t), true
	}
	if m := reInputCall.FindStringSubmatch(code); m != nil {
		return inputCallName(m[1]), true
	}
	if m := reMsgCall.FindString(code); m != "" {
		if c := reMsgConst.FindString(code); c != "" {
			return m + " " + strings.ToUpper(c), true
		}
		if reMsgNum.MatchString(code) {
			return m, true
		}
	}
	if m := reCGEvent.FindString(code); m != "" {
		return m, true
	}
	if reXTest.MatchString(code) {
		return "XTest", true
	}
	if reUInput.MatchString(code) {
		return "uinput", true
	}
	if reSysEvents.MatchString(t.raw) {
		if m := reSysAction.FindString(code); m != "" {
			return "System Events " + strings.ToLower(strings.Join(strings.Fields(m), " ")), true
		}
	}
	return "", false
}

// sendKeysWhat names a SendKeys call: with the keys it sends when they are
// written out where it is called.
func sendKeysWhat(t codeText) string {
	if m := t.find(reSendKeysArg); m != nil {
		return "SendKeys " + t.sub(m, 1) + t.sub(m, 2)
	}
	return "SendKeys"
}

func inputCallName(m string) string {
	switch strings.ToLower(m) {
	case "keybd_event":
		return "keybd_event"
	case "mouse_event":
		return "mouse_event"
	}
	return "SendInput"
}

// What a program's code (Python, Node and the like) does on the desktop
// takes a sure sign, each a call that runs: SendKeys of a WScript.Shell
// object it makes, Windows' input calls (keybd_event, mouse_event,
// SendInput, a key or click message) called on user32 (ctypes, ffi) or
// pywin32, or by a name taken from them (see winInputCall), macOS's
// CGEventPost, X's XTest, Linux's uinput, and a library that presses keys
// or clicks. A browser driven in its page (Selenium's and WebDriver's
// sendKeys), a function, method or variable of its own that shares a
// name, and the words of its strings (help text, an osascript line it
// holds) are none.
var (
	reCOMShell     = regexp.MustCompile(`(?i)\b(?:dispatch(?:ex)?|activexobject|createobject|object)\s*\(\s*\\?["']wscript\.shell\\?["']`)
	reSendKeysCall = regexp.MustCompile(`(?i)\.\s*sendkeys\s*\(`)
	reUser32       = regexp.MustCompile(`(?i)\buser32\b`)
	reUser32Lib    = regexp.MustCompile(`(?i)[(,=]\s*[rbu]?["']user32(?:\.dll)?["']`)
	rePyWin32      = regexp.MustCompile(`(?m)^[ \t]*(?:import|from)[ \t]+win32(?:api|gui)\b`)
	reWinInput     = regexp.MustCompile(`(?i)\b(keybd_event|mouse_event|sendinput)\s*\(`)
	reMsgCallRun   = regexp.MustCompile(`(?i)\b((?:post|send)message[aw]?)\s*\(`)
	reWinInputLib  = regexp.MustCompile(`(?i)\b(?:user32|win32api|win32gui)\b`)
	reCodeAssign   = regexp.MustCompile(`(?m)([A-Za-z_]\w*)[ \t]*=([^=\n][^\n]*)`)
	rePyWin32As    = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+win32(?:api|gui)[ \t]+as[ \t]+(\w+)`)
	rePyWin32From  = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+win32(?:api|gui)[ \t]+import[ \t]+(\([^)]*\)|[^\n]*)`)
	reCodeName     = regexp.MustCompile(`[A-Za-z_]\w*`)
	reDeclName     = regexp.MustCompile(`(?:^|[\s;{}(])(?:def|function|func|fn|sub)$|\bextern\b`)
	reCGEventCall  = regexp.MustCompile(`\b(CGEvent(?:Post(?:ToPid|ToPSN)?|CreateKeyboardEvent|CreateMouseEvent))\s*\(`)
	reXTestCall    = regexp.MustCompile(`\bXTestFake(?:Key|Button|Motion|RelativeMotion)Event\s*\(|\bxtest\s*\.\s*fake_input\s*\(`)
)

// programInput reports a program's code that presses keys or clicks on the
// desktop, and how, in words.
func programInput(t codeText) (string, bool) {
	code := t.code
	if t.find(reCOMShell) != nil && reSendKeysCall.MatchString(code) {
		return sendKeysWhat(t), true
	}
	if reUser32.MatchString(code) || t.find(reUser32Lib) != nil || t.lang == "py" && rePyWin32.MatchString(code) {
		if name := winInputCall(t, reWinInput); name != "" {
			return inputCallName(name), true
		}
		if name := winInputCall(t, reMsgCallRun); name != "" {
			if c := reMsgConst.FindString(code); c != "" {
				return name + " " + strings.ToUpper(c), true
			}
			if reMsgNum.MatchString(code) {
				return name, true
			}
		}
	}
	if m := reCGEventCall.FindStringSubmatch(code); m != nil {
		return m[1], true
	}
	if reXTestCall.MatchString(code) {
		return "XTest", true
	}
	if reUInput.MatchString(code) {
		return "uinput", true
	}
	if lib := libInput(t); lib != "" {
		return lib, true
	}
	return "", false
}

// winInputCall is the first call of Windows' input functions that re
// finds (its group 1 the name, as written) that the code makes through
// user32 or pywin32; "" for none. One counts when it is called on user32
// (windll.user32, a variable given ffi.Library('user32', ...)) or on
// win32api or win32gui, or by a name the code takes from them: imported
// from win32api or win32gui, given from user32 (SendInput =
// user32.SendInput) or declared extern from its DLL. A function or method
// of the code's own with the name (def mouse_event, self.mouse_event(1),
// function sendInput) is none.
func winInputCall(t codeText, re *regexp.Regexp) string {
	code := t.code
	libs := user32Names(t)
	for _, m := range re.FindAllStringSubmatchIndex(code, -1) {
		name := code[m[2]:m[3]]
		before := strings.TrimRight(code[:m[2]], " \t")
		if strings.HasSuffix(before, ".") && user32Object(t, strings.TrimRight(before[:len(before)-1], " \t"), libs) {
			return name
		}
		if reDeclName.MatchString(before[strings.LastIndexByte(before, '\n')+1:]) {
			continue // where the code declares it, not a call
		}
		if user32Name(t, name, libs) {
			return name
		}
	}
	return ""
}

// user32Names are the names the code gives user32 or pywin32's modules:
// variables given them (user32 = windll.user32, lib =
// koffi.load('user32.dll')) and import win32api as w.
func user32Names(t codeText) map[string]bool {
	names := map[string]bool{}
	for _, a := range reCodeAssign.FindAllStringSubmatchIndex(t.code, -1) {
		if t.namesUser32(a[4], a[5]) {
			names[t.code[a[2]:a[3]]] = true
		}
	}
	for _, m := range rePyWin32As.FindAllStringSubmatch(t.code, -1) {
		names[m[1]] = true
	}
	return names
}

// namesUser32 reports code from i to j that names user32 or pywin32's
// modules where it runs: by name (windll.user32, win32api.keybd_event) or
// as the DLL a call loads (ffi.Library('user32', ...)), not in a comment.
func (t codeText) namesUser32(i, j int) bool {
	if reWinInputLib.MatchString(t.code[i:j]) {
		return true
	}
	for _, m := range reUser32Lib.FindAllStringIndex(t.raw[i:j], -1) {
		if t.atCode(i + m[0]) {
			return true
		}
	}
	return false
}

// user32Object reports that recv, the text before a call's dot, is user32
// or pywin32's module: by name (windll.user32, win32api), by a name the
// code gives it (see user32Names), or made there (ctypes.WinDLL('user32')).
func user32Object(t codeText, recv string, libs map[string]bool) bool {
	end := len(recv)
	if end > 0 && recv[end-1] == ')' {
		i, depth := end-1, 0
		for ; i >= 0; i-- {
			if recv[i] == ')' {
				depth++
			} else if recv[i] == '(' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		for i > 0 && (isWordByte(recv[i-1]) || recv[i-1] == '.') {
			i--
		}
		return t.namesUser32(max(i, 0), end)
	}
	i := end
	for i > 0 && isWordByte(recv[i-1]) {
		i--
	}
	switch last := recv[i:end]; strings.ToLower(last) {
	case "user32", "win32api", "win32gui":
		return true
	default:
		return libs[last]
	}
}

// user32Name reports a name the code takes from user32 or pywin32:
// imported from win32api or win32gui, given from one of them (SendInput
// = user32.SendInput, a function koffi binds from it) or declared extern
// from its DLL ([DllImport("user32.dll")] static extern ... keybd_event).
func user32Name(t codeText, name string, libs map[string]bool) bool {
	for _, m := range rePyWin32From.FindAllStringSubmatch(t.code, -1) {
		if strings.TrimSpace(m[1]) == "*" || regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).MatchString(m[1]) {
			return true
		}
	}
	if regexp.MustCompile(`\bextern\b[^;{}]*\b` + regexp.QuoteMeta(name) + `\s*\(`).MatchString(t.code) {
		return true
	}
	for _, a := range reCodeAssign.FindAllStringSubmatchIndex(t.code, -1) {
		if t.code[a[2]:a[3]] != name {
			continue
		}
		if t.namesUser32(a[4], a[5]) {
			return true
		}
		for _, w := range reCodeName.FindAllString(t.code[a[4]:a[5]], -1) {
			if libs[w] {
				return true
			}
		}
	}
	return false
}

// codeLang is the language an interpreter runs, as codeOnly reads it.
func codeLang(name string) string {
	switch name {
	case "python":
		return "py"
	case "node":
		return "js"
	case "osascript":
		return "applescript"
	case "pwsh":
		return "ps"
	}
	return ""
}

// psData are the PowerShell commands whose words are text, never code:
// what prints, writes or searches it.
var psData = set("echo", "write", "write-host", "write-output", "write-verbose", "write-debug", "write-warning",
	"write-error", "write-information", "out-file", "out-string", "out-host", "out-null", "set-content", "sc",
	"add-content", "ac", "tee-object", "tee", "new-item", "ni", "git", "select-string", "sls", "findstr", "grep", "rg",
	"get-help", "help")

// psFilters are the PowerShell commands that keep what matches their
// words: Where-Object and its aliases.
var psFilters = set("where-object", "where", "?")

var (
	rePipedRun = regexp.MustCompile(`(?i)\|\s*(?:iex|invoke-expression|powershell|pwsh|cmd)\b`)
	// rePSCodeText is a statement whose strings are code it runs:
	// Invoke-Expression's, Add-Type's source and a script block made of one.
	rePSCodeText = regexp.MustCompile(`(?i)\b(?:iex|invoke-expression|add-type)\b|\[scriptblock\]\s*::\s*create\b`)
)

// psView is the PowerShell code of src that runs, as the checks that read
// it as text take it (see codeOnly): its statements and the blocks in them,
// without comments; without the commands that only print, write, search
// or match text (echo, Write-Host, Set-Content, git, Select-String,
// findstr, Where-Object, a string piped to a file), in a pipeline too,
// whose words are data; and without those that start another shell or
// interpreter, whose code is judged where it runs. The words of its
// strings are blanked (a pattern of -match or -like), but for a statement
// that runs its strings as code (Invoke-Expression, a string piped to iex,
// Add-Type's source) and the C# source a string holds ([DllImport]).
func psView(src string) codeText {
	var raw, code strings.Builder
	for _, st := range psStatements(src) {
		t := strings.TrimSpace(st)
		run := rePipedRun.MatchString(t)
		if !run {
			t = psRunning(t)
		}
		if t == "" {
			continue
		}
		raw.WriteString(t)
		raw.WriteByte('\n')
		if run || rePSCodeText.MatchString(t) {
			code.WriteString(t)
		} else {
			code.WriteString(psBlank(t))
		}
		code.WriteByte('\n')
	}
	return codeText{raw: raw.String(), code: code.String(), lang: "ps"}
}

// psRunning is a PowerShell statement without the commands of its
// pipeline whose words are data (see psView); "" when all are.
func psRunning(st string) string {
	var keep []string
	for _, seg := range psPipeline(st) {
		s := strings.TrimSpace(seg)
		if s == "" || s[0] == '\'' || s[0] == '"' || strings.HasPrefix(s, "@'") || strings.HasPrefix(s, `@"`) {
			continue
		}
		if ws := strings.Fields(s); len(ws) > 0 {
			w := strings.TrimSuffix(path.Base(strings.ReplaceAll(strings.Trim(strings.ToLower(ws[0]), `"'`), `\`, "/")), ".exe")
			_, interp := interpreterName(w)
			// Another shell or interpreter's code is judged where it runs
			// (powershell -c, cmd /c, python -c), not as this script's.
			if psData[w] || psFilters[w] || interp || shellNames[w] || w == "cmd" {
				continue
			}
		}
		keep = append(keep, s)
	}
	return strings.Join(keep, " | ")
}

// psPipeline splits a PowerShell statement at the | of its pipeline,
// outside quotes and here-strings.
func psPipeline(st string) []string {
	var out []string
	start := 0
	for i := 0; i < len(st); i++ {
		switch c := st[i]; {
		case c == '@' && i+1 < len(st) && (st[i+1] == '\'' || st[i+1] == '"'),
			c == '\'' || c == '"':
			i = psQuoteEnd(st, i)
		case c == '|':
			out = append(out, st[start:i])
			start = i + 1
		}
	}
	return append(out, st[start:])
}

// psQuoteEnd is the place of the quote that ends the string whose quote
// (or here-string's @ and quote) is at i: a quote written twice stands for
// one, and ` escapes in double quotes.
func psQuoteEnd(s string, i int) int {
	n := len(s)
	if s[i] == '@' && i+1 < n {
		end := strings.Index(s[i+2:], "\n"+s[i+1:i+2]+"@")
		if end < 0 {
			return n
		}
		return i + 2 + end + 1
	}
	q := s[i]
	j := i + 1
	for j < n {
		switch {
		case q == '"' && (s[j] == '`' || s[j] == '\\'):
			j += 2
			continue
		case s[j] == q && j+1 < n && s[j+1] == q:
			j += 2
			continue
		case s[j] == q:
			return j
		}
		j++
	}
	return n
}

// psBlank is a PowerShell statement with the words of its strings and
// here-strings turned to noText, but for C# source (see psView).
func psBlank(st string) string {
	b := []byte(st)
	for i := 0; i < len(st); i++ {
		c := st[i]
		open := 1
		switch {
		case c == '@' && i+1 < len(st) && (st[i+1] == '\'' || st[i+1] == '"'):
			open = 2
		case c == '\'' || c == '"':
		default:
			continue
		}
		end := psQuoteEnd(st, i)
		if inner := st[min(i+open, end):end]; !strings.Contains(strings.ToLower(inner), "dllimport") {
			for k := i + open; k < end; k++ {
				if b[k] != '\n' {
					b[k] = noText
				}
			}
		}
		i = end
	}
	return string(b)
}

// psStatements splits a PowerShell script at the ends of its statements
// and the edges of its blocks, outside quotes and here-strings: ; && ||, a
// line's end, { and }, and a ( that starts an expression (not a call's).
// Comments are left out.
func psStatements(src string) []string {
	var out []string
	var b strings.Builder
	cut := func() {
		out = append(out, b.String())
		b.Reset()
	}
	n := len(src)
	for i := 0; i < n; i++ {
		c := src[i]
		switch {
		case (c == '@') && i+1 < n && (src[i+1] == '\'' || src[i+1] == '"'):
			// A here-string, to its quote and @ at the start of a line.
			end := strings.Index(src[i+2:], "\n"+string(src[i+1])+"@")
			if end < 0 {
				b.WriteString(src[i:])
				i = n
				continue
			}
			stop := i + 2 + end + 3
			b.WriteString(src[i:stop])
			i = stop - 1
		case c == '\'':
			j := i + 1
			for j < n && src[j] != '\'' {
				j++
			}
			b.WriteString(src[i:min(j+1, n)])
			i = j
		case c == '"':
			j := i + 1
			for j < n && src[j] != '"' {
				if src[j] == '\\' || src[j] == '`' {
					j++
				}
				j++
			}
			b.WriteString(src[i:min(j+1, n)])
			i = j
		case c == '`' || c == '\\':
			b.WriteString(src[i:min(i+2, n)])
			i++
		case c == '<' && i+1 < n && src[i+1] == '#':
			end := strings.Index(src[i+2:], "#>")
			if end < 0 {
				i = n
				continue
			}
			i += 2 + end + 1
		case c == '#' && (i == 0 || strings.IndexByte(" \t\n;{(", src[i-1]) >= 0):
			for i < n && src[i] != '\n' {
				i++
			}
			cut()
		case c == ';' || c == '\n' || c == '{' || c == '}':
			cut()
		case (c == '&' || c == '|') && i+1 < n && src[i+1] == c:
			cut()
			i++
		case c == '(':
			if !psCall(b.String()) {
				cut() // an expression's, not a method's call
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	cut()
	return out
}

// psCall reports a ( after prev that calls a method ($w.SendKeys(...),
// [K]::keybd_event (...)) or a function written against it (f(...)).
func psCall(prev string) bool {
	if prev == "" {
		return false
	}
	if c := prev[len(prev)-1]; isWordByte(c) || c == ']' {
		return true
	}
	t := strings.TrimRight(prev, " \t")
	i := len(t)
	for i > 0 && isWordByte(t[i-1]) {
		i--
	}
	return i < len(t) && (strings.HasSuffix(t[:i], ".") || strings.HasSuffix(t[:i], "::"))
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// psText judges a PowerShell script read as text, for what its .NET, COM
// and Windows calls do that its commands do not show: keys pressed or
// clicks on the desktop and changes to a user account (see codeOnly), and
// the processes it starts, judged in sc (see codeFound).
func (cl *classifier) psText(src string, sc *scope) {
	if found := cl.codeFound(psView(src), sc); len(found) > 0 {
		cl.textFinding(src, found)
	}
}

// textFinding adds what code src does that only the user can allow, as a
// finding of its own.
func (cl *classifier) textFinding(src string, found []userOnly) {
	o, _ := pickOnly(found)
	d := strings.TrimSpace(src)
	cl.add(Finding{Category: o.cat, Reason: reasonFor(o.cat), Detail: d, cmdText: d, only: found})
}
