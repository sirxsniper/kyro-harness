package ext

import (
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// What of an MCP server's settings may be shown. Keys and tokens sit in its
// environment, its headers, its address and its arguments; they are masked
// wherever Kyro shows a server, and hidden in what a failed one said.

var reSecretName = regexp.MustCompile(`(?i)key|token|secret|pass|pwd|auth|credential|cookie`)

// SecretName reports whether a variable's or header's name says it holds a
// key, a token or a password.
func SecretName(name string) bool { return reSecretName.MatchString(name) }

// LooksSecret reports whether a value looks like a key: twelve or more
// characters with no spaces, letters and digits both.
func LooksSecret(v string) bool {
	if len(v) < 12 || strings.IndexFunc(v, unicode.IsSpace) >= 0 {
		return false
	}
	return strings.IndexFunc(v, unicode.IsLetter) >= 0 && strings.IndexFunc(v, unicode.IsDigit) >= 0
}

// secretWord reports whether one word of the value called name is a secret.
// ${NAME} is not one, nor is the word before a token ("Bearer").
func secretWord(name, w string) bool {
	w = reVar.ReplaceAllString(w, "")
	switch strings.ToLower(w) {
	case "", "bearer", "basic", "token", "digest":
		return false
	}
	if SecretName(name) || tools.Hide(w) != w {
		return true
	}
	return LooksSecret(w) && !looksPath(w)
}

// looksPath reports whether v is a file's path or a plain address, which
// often have letters and digits too.
func looksPath(v string) bool {
	if strings.Contains(v, "://") {
		return len(urlSecrets(v)) == 0
	}
	return strings.HasPrefix(v, "/") || strings.HasPrefix(v, ".") || strings.HasPrefix(v, "~") || strings.HasPrefix(v, "@") ||
		len(v) > 2 && v[1] == ':' && (v[2] == '\\' || v[2] == '/')
}

// IsSecret reports whether the value of a variable or header called name
// holds a secret written out, not a ${NAME} in its place.
func IsSecret(name, v string) bool {
	return slices.ContainsFunc(strings.Fields(v), func(w string) bool { return secretWord(name, w) })
}

// ReplaceSecret puts by in the place of the secret in a value, and keeps a
// word such as "Bearer" before it.
func ReplaceSecret(name, v, by string) string {
	words := strings.Fields(v)
	var out []string
	done := false
	for _, w := range words {
		switch {
		case !secretWord(name, w):
			out = append(out, w)
		case !done:
			out, done = append(out, by), true
		}
	}
	return strings.Join(out, " ")
}

// MaskValue is the value of a variable or header with the secrets in it
// masked.
func MaskValue(name, v string) string {
	words := strings.Split(v, " ")
	for i, w := range words {
		if secretWord(name, w) {
			words[i] = mask(w)
		}
	}
	return strings.Join(words, " ")
}

// mask shows the last four characters of a long secret, and nothing of a
// short one.
func mask(v string) string {
	if len(v) < 12 {
		return config.Mask("")
	}
	return config.Mask(v)
}

// urlSecrets are the parts of an address that carry a secret, as they are
// written: a password, the value of a query field that names or looks like
// a key, and a long part of the path that looks like one.
func urlSecrets(s string) []string {
	var out []string
	_, rest, ok := strings.Cut(s, "://")
	if !ok {
		return nil
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, query, _ := strings.Cut(rest, "?")
	host, path, _ := strings.Cut(rest, "/")
	add := func(v string) {
		if reVar.ReplaceAllString(v, "") != "" {
			out = append(out, v)
		}
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		if _, pass, ok := strings.Cut(host[:i], ":"); ok {
			add(pass)
		} else {
			add(host[:i])
		}
	}
	for _, f := range strings.Split(query, "&") {
		k, v, _ := strings.Cut(f, "=")
		if plain, err := url.QueryUnescape(k); err == nil {
			k = plain
		}
		if SecretName(k) || LooksSecret(v) {
			add(v)
		}
	}
	for _, p := range strings.Split(path, "/") {
		if len(p) >= 20 && LooksSecret(p) {
			add(p)
		}
	}
	return out
}

func maskURL(s string) string {
	for _, v := range urlSecrets(s) {
		s = strings.ReplaceAll(s, v, mask(v))
	}
	return tools.Hide(s)
}

// reNamed is an argument that names its value: --token=x, GITHUB_TOKEN=x,
// "Authorization: Bearer x".
var reNamed = regexp.MustCompile(`(?s)^(-{0,2}[A-Za-z0-9_.-]+)([=:]\s*)(.+)$`)

// argSecret splits argument i into its name and a value to keep out of
// sight; ok is false for one that carries none.
func argSecret(args []string, i int) (name, before, value string, ok bool) {
	a := args[i]
	if m := reNamed.FindStringSubmatch(a); m != nil && SecretName(m[1]) {
		return m[1], m[1] + m[2], m[3], IsSecret(m[1], m[3])
	}
	if i > 0 && !strings.HasPrefix(a, "-") { // the value of a flag before it
		if f := args[i-1]; strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--no-") && !strings.Contains(f, "=") && SecretName(f) {
			return f, "", a, IsSecret(f, a)
		}
	}
	if bareKey(a) {
		return "", "", a, true
	}
	return "", "", "", false
}

var reKeyRun = regexp.MustCompile(`[A-Za-z0-9]{16,}`)

// bareKey reports whether an argument on its own is a key: a long word with
// a long run of letters and digits in it, which names of packages and
// options do not have.
func bareKey(a string) bool {
	return len(a) >= 20 && !strings.ContainsFunc(a, func(r rune) bool {
		return r != '-' && r != '_' && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r))
	}) && LooksSecret(reKeyRun.FindString(a))
}

// MaskServer is a server's settings with every secret in them masked, to
// show them.
func MaskServer(c config.MCPServer) config.MCPServer {
	masked := func(m map[string]string) map[string]string {
		if m == nil {
			return nil
		}
		out := map[string]string{}
		for k, v := range m {
			out[k] = PlainLine(MaskValue(k, v))
		}
		return out
	}
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		name, before, v, ok := argSecret(c.Args, i)
		switch {
		case ok:
			a = before + MaskValue(name, v)
		case strings.Contains(a, "://"):
			a = maskURL(a)
		default:
			a = tools.Hide(a)
		}
		args[i] = PlainLine(a)
	}
	c.Command, c.Args = PlainLine(c.Command), args
	c.URL, c.ClientID = PlainLine(maskURL(c.URL)), PlainLine(c.ClientID)
	c.Env, c.Headers = masked(c.Env), masked(c.Headers)
	return c
}

// SecretInTarget reports whether a server's address or arguments carry a
// secret written out.
func SecretInTarget(c config.MCPServer) bool {
	m := MaskServer(c)
	return m.URL != c.URL || !slices.Equal(m.Args, c.Args)
}

// Target is the command line or the address of a server, safe to show.
func Target(c config.MCPServer) string {
	c = MaskServer(c)
	if strings.TrimSpace(c.Command) != "" {
		return strings.TrimSpace(c.Command + " " + strings.Join(c.Args, " "))
	}
	return c.URL
}

// serverHider hides the values of a server's secrets in what it said, with
// anything else that looks like a key, and makes the text safe to draw.
func serverHider(c config.MCPServer) func(string) string {
	var known []string
	add := func(name, v string) {
		for _, w := range strings.Fields(v) {
			if len(w) >= 6 && secretWord(name, w) {
				known = append(known, w)
			}
		}
	}
	all := append([]string{c.Command, c.URL}, c.Args...)
	for _, m := range []map[string]string{c.Env, c.Headers} {
		for k, v := range m {
			add(k, expand(v))
			all = append(all, v)
		}
	}
	for _, v := range all {
		for _, n := range VarsIn(v) {
			add(n, os.Getenv(n))
		}
	}
	for i := range c.Args {
		if name, _, v, ok := argSecret(c.Args, i); ok {
			add(name, expand(v))
		}
	}
	known = append(known, urlSecrets(expand(c.URL))...)
	sort.Slice(known, func(i, j int) bool { return len(known[i]) > len(known[j]) })
	return func(s string) string {
		for _, v := range known {
			s = strings.ReplaceAll(s, v, tools.Hidden)
		}
		return plainText(tools.Hide(s))
	}
}

// VarsIn lists the environment variables a value takes, as ${NAME}.
func VarsIn(v string) []string {
	var out []string
	for _, m := range reVar.FindAllStringSubmatch(v, -1) {
		out = append(out, m[1])
	}
	return out
}

// UnsetVars lists the environment variables a server's settings name that
// are not set, sorted.
func UnsetVars(c config.MCPServer) []string {
	all := append([]string{c.Command, c.URL, c.ClientID}, c.Args...)
	for _, m := range []map[string]string{c.Env, c.Headers} {
		for _, v := range m {
			all = append(all, v)
		}
	}
	var out []string
	for _, v := range all {
		for _, n := range VarsIn(v) {
			if os.Getenv(n) == "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out
}

// plainText drops colours and control characters from text that came from
// a server or a settings file; its lines stay.
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, ansi.Strip(strings.ReplaceAll(s, "\r\n", "\n")))
}

// PlainLine is text from a server or a settings file on one line, safe to
// print.
func PlainLine(s string) string {
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(plainText(s))
}
