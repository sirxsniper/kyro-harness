package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// /debug saves what a screen bug needs, in a new folder under Kyro's home
// (never the project): the last frame the screen drew, escape codes and
// all, the window's size, the theme, the colours, Kyro's version, the
// system and the terminal's variables, the conversation as Kyro holds it
// and the settings. No key, token or password goes in: secrets kept out of
// the chat stay their names, every value of an MCP server's environment and
// headers, a login or a query in an address, the path of an MCP server's
// address, and anything else that looks like a key are written as [hidden].

// debugTermVars are the variables that say which terminal this is and how
// it draws. Only these are saved, never the whole environment.
var debugTermVars = []string{
	"TERM", "COLORTERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "LC_TERMINAL", "LC_TERMINAL_VERSION",
	"TERMINAL_EMULATOR", "WT_SESSION", "WT_PROFILE_ID", "VTE_VERSION", "KONSOLE_VERSION", "KITTY_WINDOW_ID",
	"WEZTERM_PANE", "ALACRITTY_WINDOW_ID", "TMUX", "TMUX_PANE", "STY", "ZELLIJ", "ConEmuANSI", "ANSICON",
	"SSH_TTY", "NO_COLOR", "CLICOLOR", "CLICOLOR_FORCE", "FORCE_COLOR", "COLORFGBG", "KYRO_COLOURS",
	"KYRO_BACKGROUND", "LANG", "LC_ALL", "LC_CTYPE",
}

// debugInfo is info.json: the window, the look and the terminal.
type debugInfo struct {
	Saved      string            `json:"saved"`
	Version    string            `json:"version"`
	OS         string            `json:"os"`
	Arch       string            `json:"arch"`
	Width      int               `json:"width"`
	Height     int               `json:"height"`
	Screen     string            `json:"screen"`
	Theme      string            `json:"theme"`
	Colours    string            `json:"colours"`
	Profile    string            `json:"colour_profile"`
	Background string            `json:"background"`
	Terminal   map[string]string `json:"terminal"`
}

// cmdDebug is /debug: it saves the report and says where.
func (m *model) cmdDebug() tea.Cmd {
	dir, err := m.saveDebug(time.Now(), os.Getenv)
	if err != nil {
		return m.say("Cannot save the debug report: "+err.Error(), "error")
	}
	return m.say("Saved for a bug report in "+dir+": the last frame (frame.ans, and frame.txt without colours), the window, theme and terminal (info.json), the conversation and your settings, with no keys.", "ok")
}

// saveDebug writes the report into a new folder under Kyro's home and
// returns the folder.
func (m *model) saveDebug(now time.Time, getenv func(string) string) (string, error) {
	dir, err := newDebugDir(config.Path("debug"), now)
	if err != nil {
		return "", err
	}
	known := m.debugKnown(getenv)
	hide := m.debugHider(known)
	frame := m.lastFrame
	if frame == "" {
		frame = m.view()
	}
	frame = hideFrame(frame, hide, known, append(textSecretsIn(m.a.Messages()), known...))
	files := map[string][]byte{"frame.ans": []byte(frame), "frame.txt": []byte(ansi.Strip(frame))}

	info := debugInfo{
		Saved: now.Format(time.RFC3339), Version: m.o.Version, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Width: m.width, Height: m.height, Screen: "classic", Theme: activeTheme,
		Profile: profileName(lipgloss.ColorProfile()), Background: "light", Terminal: map[string]string{},
	}
	if m.full {
		info.Screen = "full"
	}
	if m.workShown() {
		info.Screen += ", work view open"
	}
	if lipgloss.HasDarkBackground() {
		info.Background = "dark"
	}
	termMu.Lock()
	info.Colours = coloursAre
	termMu.Unlock()
	for _, v := range debugTermVars {
		if s := getenv(v); s != "" {
			info.Terminal[v] = hide(s)
		}
	}
	if files["info.json"], err = debugJSON(info, nil); err != nil {
		return "", err
	}
	if files["conversation.json"], err = debugJSON(m.a.Messages(), hide); err != nil {
		return "", err
	}
	if files["settings.json"], err = debugJSON(debugSettings(m.o.Settings), func(s string) string { return hideFlags(hide(s)) }); err != nil {
		return "", err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// newDebugDir makes a new folder under base named for the time, with -2,
// -3... after it when one of that second is there already.
func newDebugDir(base string, now time.Time) (string, error) {
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	name := now.Format("2006-01-02-150405")
	for i := 1; i < 100; i++ {
		dir := filepath.Join(base, name)
		if i > 1 {
			dir += fmt.Sprintf("-%d", i)
		}
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many reports saved in the same second")
}

// debugKnown is the values /debug knows to be secret, the longest first:
// the providers' keys, the values of MCP servers' environment and headers
// that name or look like a key, and MCP addresses with a path or a query,
// with the parts of them that look like a key. Ordinary values such as
// LOG_LEVEL=debug are not among them, so they are not hidden wherever
// they appear; settings.json hides every value of those all the same.
func (m *model) debugKnown(getenv func(string) string) []string {
	var known []string
	s := m.o.Settings
	if s == nil {
		return nil
	}
	for _, p := range s.Providers {
		if p.KeyEnv != "" {
			known = append(known, getenv(p.KeyEnv))
		}
	}
	for _, srv := range s.MCPServers {
		for name, v := range srv.Env {
			if reSecretWord.MatchString(name) || looksSecret(v) {
				known = append(known, v)
			}
		}
		for name, v := range srv.Headers {
			secret := reSecretWord.MatchString(name)
			if secret || looksSecret(v) {
				known = append(known, v)
			}
			if _, tok, ok := strings.Cut(v, " "); ok { // "Bearer <token>"
				if tok = strings.TrimSpace(tok); secret || looksSecret(tok) {
					known = append(known, tok)
				}
			}
		}
		if srv.URL != "" && strings.HasSuffix(mcpURL(srv.URL), tools.Hidden) {
			known = append(known, srv.URL)
			if u, err := url.Parse(srv.URL); err == nil {
				for _, part := range strings.Split(u.Path, "/") {
					if looksSecret(part) {
						known = append(known, part)
					}
				}
				for _, vals := range u.Query() {
					for _, v := range vals {
						if looksSecret(v) {
							known = append(known, v)
						}
					}
				}
			}
		}
	}
	return longValues(known)
}

// reSecretWord is a variable's or header's name that says it holds a key,
// a token or a password.
var reSecretWord = regexp.MustCompile(`(?i)key|token|secret|pass|pwd|auth|credential|cookie`)

// looksSecret reports whether a value looks like a key: twelve or more
// characters with no spaces, letters and digits both.
func looksSecret(v string) bool {
	if len(v) < 12 || strings.IndexFunc(v, unicode.IsSpace) >= 0 {
		return false
	}
	return strings.IndexFunc(v, unicode.IsLetter) >= 0 && strings.IndexFunc(v, unicode.IsDigit) >= 0
}

// debugHider is what every text in the report goes through: the secrets
// kept out of the chat as their names, the known values as [hidden], and
// anything that looks like a key as [hidden].
func (m *model) debugHider(known []string) func(string) string {
	return func(s string) string {
		s = m.a.ScrubSecrets(s)
		for _, v := range known {
			s = strings.ReplaceAll(s, v, tools.Hidden)
		}
		return tools.Hide(s)
	}
}

// longValues keeps the values long enough to hide safely, the
// longest first, so that one inside another is still hidden whole.
func longValues(vs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range vs {
		if len(v) >= 4 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

// textSecretsIn is every secret found in the texts of v, for hiding the
// pieces of them a frame shows.
func textSecretsIn(v any) []string {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var raw any
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			for _, sp := range tools.SecretSpans(x) {
				out = append(out, x[sp[0]:sp[1]])
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(raw)
	return out
}

// hideFrame hides the secrets in a frame, keeping its escape codes. A
// secret too long for its row goes on in the rows below, so the rows are
// also read joined, from each row on, without the breaks between them or
// the spaces and borders at their edges, and every piece of a secret found
// there is hidden on its own row, except a short word with no digit that
// starts a row below; so is any piece of eight or more characters of a
// secret in pieces, wherever a row shows one. Then each row
// goes through hide; a row whose secret its colours split is written
// without them, so the secret is still found and hidden.
func hideFrame(frame string, hide func(string) string, known, pieces []string) string {
	rows := strings.Split(frame, "\n")
	cuts := frameCuts(rows, known, pieces)
	for i, r := range rows {
		if len(cuts[i]) > 0 {
			r = cutRow(r, cuts[i])
		}
		h := hide(r)
		if plain := ansi.Strip(h); hide(plain) != plain {
			h = hide(ansi.Strip(r))
		}
		rows[i] = h
	}
	return strings.Join(rows, "\n")
}

// frameJoinMax is how much of the rows below a row is read with it.
const frameJoinMax = 4096

// frameCuts is, for each row, where its plain text holds a secret, as
// ranges of bytes in order and apart.
func frameCuts(rows []string, known, pieces []string) [][][2]int {
	plain := make([]string, len(rows))
	lo, hi := make([]int, len(rows)), make([]int, len(rows))
	for i, r := range rows {
		p := ansi.Strip(r)
		t := strings.TrimLeftFunc(p, rowEdge)
		plain[i], lo[i] = p, len(p)-len(t)
		hi[i] = lo[i] + len(strings.TrimRightFunc(t, rowEdge))
	}
	cuts := make([][][2]int, len(rows))
	for i := range rows {
		if lo[i] == hi[i] {
			continue
		}
		var b strings.Builder
		var at []int // where each row starts in the joined text
		for j := i; j < len(rows) && lo[j] < hi[j] && b.Len() < frameJoinMax; j++ {
			if j > i && !wraps(plain[j-1], hi[j-1], plain[j][lo[j]:hi[j]]) {
				break
			}
			at = append(at, b.Len())
			b.WriteString(plain[j][lo[j]:hi[j]])
		}
		joined := b.String()
		for _, sp := range textSecrets(joined, known) {
			if sp[0] >= hi[i]-lo[i] {
				continue // it starts on a row below, which is read from its own start
			}
			for k, start := range at {
				end := len(joined)
				if k+1 < len(at) {
					end = at[k+1]
				}
				s, e := max(sp[0], start), min(sp[1], end)
				if s >= e {
					continue
				}
				if k > 0 && e-s < pieceMin && strings.IndexFunc(joined[s:e], unicode.IsDigit) < 0 {
					break // a short word on the row below, more likely a word of its own than the end of a key
				}
				j := i + k
				cuts[j] = append(cuts[j], [2]int{lo[j] + s - start, lo[j] + e - start})
			}
		}
	}
	grams := map[string]bool{}
	for _, v := range pieces {
		for _, f := range strings.Fields(v) {
			if strings.Contains(f, "://") {
				continue // an address: its parts are common to many
			}
			for k := 0; k+pieceMin <= len(f); k++ {
				grams[f[k:k+pieceMin]] = true
			}
		}
	}
	for i := range rows {
		if len(grams) > 0 {
			cuts[i] = append(cuts[i], pieceCuts(plain[i], grams)...)
		}
		cuts[i] = mergeCuts(cuts[i])
	}
	return cuts
}

// pieceMin is the shortest piece of a known secret a row is searched for.
const pieceMin = 8

// rowEdge is what pads a row at its edges: spaces and borders.
func rowEdge(r rune) bool { return unicode.IsSpace(r) || r >= 0x2500 && r <= 0x259f }

// wraps reports whether text that ends at end in row may go on in the row
// below, whose text is next: it may unless next's first word would have
// fitted in the room left after it, as no word is moved down when it fits.
func wraps(row string, end int, next string) bool {
	room := len(row[end:]) - len(strings.TrimLeft(row[end:], " "))
	word, _, _ := strings.Cut(next, " ")
	return ansi.StringWidth(word)+1 > room
}

// textSecrets is where text holds a secret: what looks like one, and each
// known value.
func textSecrets(text string, known []string) [][2]int {
	spans := tools.SecretSpans(text)
	for _, v := range known {
		for at := 0; ; {
			k := strings.Index(text[at:], v)
			if k < 0 {
				break
			}
			spans = append(spans, [2]int{at + k, at + k + len(v)})
			at += k + len(v)
		}
	}
	return spans
}

// pieceCuts is where row shows a piece of pieceMin or more characters of a
// known secret, whose pieces of pieceMin are grams.
func pieceCuts(row string, grams map[string]bool) [][2]int {
	var cuts [][2]int
	for k := 0; k+pieceMin <= len(row); k++ {
		if !grams[row[k:k+pieceMin]] {
			continue
		}
		s, e := k, k+pieceMin
		for s > 0 && !utf8.RuneStart(row[s]) {
			s--
		}
		for e < len(row) && !utf8.RuneStart(row[e]) {
			e++
		}
		cuts = append(cuts, [2]int{s, e})
	}
	return cuts
}

// mergeCuts puts cuts in order and joins those that overlap or touch.
func mergeCuts(cuts [][2]int) [][2]int {
	if len(cuts) < 2 {
		return cuts
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i][0] < cuts[j][0] })
	out := cuts[:1]
	for _, c := range cuts[1:] {
		if last := &out[len(out)-1]; c[0] <= last[1] {
			last[1] = max(last[1], c[1])
			continue
		}
		out = append(out, c)
	}
	return out
}

// cutRow writes each range of row's plain text in cuts as [hidden],
// keeping the row's escape codes. A row whose codes cannot be told apart
// from its text is written without them.
func cutRow(row string, cuts [][2]int) string {
	var b strings.Builder
	var state byte
	plain, c := 0, 0
	for s := row; len(s) > 0; {
		seq, _, n, next := ansi.DecodeSequence(s, state, nil)
		if n <= 0 {
			n = 1
			seq = s[:1]
		}
		state, s = next, s[n:]
		if p := ansi.Strip(seq); p != seq {
			if p != "" {
				return cutRow(ansi.Strip(row), cuts)
			}
			b.WriteString(seq) // an escape code
			continue
		}
		for i := 0; i < len(seq); i++ {
			at := plain + i
			for c < len(cuts) && cuts[c][1] <= at {
				c++
			}
			switch {
			case c < len(cuts) && at == cuts[c][0]:
				b.WriteString(tools.Hidden)
			case c < len(cuts) && at > cuts[c][0]:
			default:
				b.WriteByte(seq[i])
			}
		}
		plain += len(seq)
	}
	return b.String()
}

// debugSettings is the settings with every value that could be a key
// taken out: MCP servers' environment and header values, and the logins
// and queries of addresses. The names of the variables and key store
// entries keys are read from stay, as they hold no key.
func debugSettings(s *config.Settings) any {
	if s == nil {
		return map[string]any{}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return map[string]any{}
	}
	var v map[string]any
	if json.Unmarshal(b, &v) != nil {
		return map[string]any{}
	}
	if ps, ok := v["providers"].([]any); ok {
		for _, p := range ps {
			if p, ok := p.(map[string]any); ok {
				if u, ok := p["base_url"].(string); ok {
					p["base_url"] = cleanURL(u)
				}
			}
		}
	}
	if srvs, ok := v["mcp_servers"].(map[string]any); ok {
		for _, srv := range srvs {
			srv, ok := srv.(map[string]any)
			if !ok {
				continue
			}
			for _, field := range []string{"env", "headers"} {
				if vals, ok := srv[field].(map[string]any); ok {
					for k := range vals {
						vals[k] = tools.Hidden
					}
				}
			}
			if u, ok := srv["url"].(string); ok {
				srv["url"] = mcpURL(u)
			}
			if args, ok := srv["args"].([]any); ok {
				for i := 1; i < len(args); i++ {
					if a, ok := args[i-1].(string); ok && reSecretFlag.MatchString(a) && !strings.Contains(a, "=") {
						args[i] = tools.Hidden // "--token", "<value>"
					}
				}
			}
		}
	}
	return v
}

// reSecretFlag is a command's flag that names a key, a token or a
// password, with its value when one follows.
var reSecretFlag = regexp.MustCompile(`(?i)(?:^|\s)--?[a-z0-9_-]*(?:token|key|secret|password|passwd|pass|auth)[a-z0-9_-]*(?:(?:=|\s+)("[^"]*"|'[^']*'|\S+))?`)

// hideFlags hides the values of the flags in a command that name a key, a
// token or a password: what settings run (the status command, hooks,
// formatters, servers) can carry one as --token=<value>.
func hideFlags(s string) string {
	return reSecretFlag.ReplaceAllStringFunc(s, func(f string) string {
		loc := reSecretFlag.FindStringSubmatchIndex(f)
		if loc[2] < 0 {
			return f
		}
		return f[:loc[2]] + tools.Hidden
	})
}

// cleanURL is an address without its login or the values of its query.
func cleanURL(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return tools.Hidden
	}
	if u.User != nil {
		u.User = url.User("hidden")
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			q.Set(k, "hidden")
		}
		u.RawQuery = q.Encode()
	}
	u.Fragment = ""
	return u.String()
}

// mcpURL is an MCP server's address as its scheme and host only, with
// [hidden] for the rest when there is more: some servers carry their key
// in the path.
func mcpURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return tools.Hidden
	}
	out := u.Scheme + "://" + u.Host
	if (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil {
		out += "/" + tools.Hidden
	}
	return out
}

// debugJSON writes v as indented JSON, each of its texts through hide when
// hide is set.
func debugJSON(v any, hide func(string) string) ([]byte, error) {
	if hide != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		var raw any
		if err := json.Unmarshal(b, &raw); err != nil {
			return nil, err
		}
		v = hideAll(raw, hide)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// hideAll puts every text in v, keys of objects too, through hide.
func hideAll(v any, hide func(string) string) any {
	switch x := v.(type) {
	case string:
		return hide(x)
	case []any:
		for i, e := range x {
			x[i] = hideAll(e, hide)
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[hide(k)] = hideAll(e, hide)
		}
		return out
	}
	return v
}

// profileName names a colour profile as /settings does.
func profileName(p termenv.Profile) string {
	switch p {
	case termenv.TrueColor:
		return "truecolor"
	case termenv.ANSI256:
		return "256"
	case termenv.ANSI:
		return "16"
	}
	return "none"
}
