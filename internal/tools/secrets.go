package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// Secrets keeps the passwords, keys and tokens the user typed into the
// chat out of it. Each one is taken out of the message before the model or
// any file sees it and stands there as $KYRO_SECRET_1, $KYRO_SECRET_2…; a
// command that names one gets its value in its environment, and every tool
// result has the values written back as their names. Kyro holds them in
// memory only: they are gone when the session closes.
type Secrets struct {
	mu    sync.Mutex
	items []*secret
}

type secret struct {
	name, kind, value string
	told              bool // the model was told what it is and how to use it
}

// Kept is one secret taken out of a message.
type Kept struct{ Name, Kind string }

// SecretPrefix starts the name of every kept secret.
const SecretPrefix = "KYRO_SECRET_"

func NewSecrets() *Secrets { return &Secrets{} }

var (
	reSecretName = regexp.MustCompile(`\b` + SecretPrefix + `[0-9]+\b`)
	rePrivateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reToken      = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,}|glpat-[A-Za-z0-9_-]{20,}|sk-(?:ant-|proj-)?[A-Za-z0-9_-]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|hf_[A-Za-z0-9]{30,}|npm_[A-Za-z0-9]{36}|pypi-[A-Za-z0-9_-]{50,})`)
	// More tokens that are one whatever is around them: a JWT, Stripe's
	// secret keys, a Slack webhook, a Telegram or Discord bot's token, a
	// Tailscale auth key.
	reTokenShape = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}|\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}|https://hooks\.slack\.com/services/[A-Za-z0-9_/-]{20,}|\b[0-9]{8,10}:AA[A-Za-z0-9_-]{30,}|\b[MNO][A-Za-z0-9_-]{23,27}\.[A-Za-z0-9_-]{6}\.[A-Za-z0-9_-]{27,40}\b|\btskey-[a-z]+-[A-Za-z0-9-]{10,}`)
	// Authorization: Bearer X / Basic X / Token X.
	reAuthValue = regexp.MustCompile(`(?i)\b(?:authorization\s*:\s*)?(?:bearer|basic)\s+([A-Za-z0-9._~+/=-]{16,})`)
	reURLLogin  = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]+:([^\s@/]+)@`)
	reFlag      = regexp.MustCompile(`\bsshpass\s+-p\s*(\S+)|\bcurl\b[^\n]*?\s(?:-u|--user)\s+[^\s:]+:(\S+)|\b(?:mysql|mysqldump|mysqladmin|mariadb|mariadb-dump)\b[^\n|;&]*?\s-p([^\s"'$-][^\s"']*)`)
	// aws_secret_access_key = X, db_password: X: a key's name in lower case.
	reLowerKey = regexp.MustCompile(`(?i)\b[a-z][a-z0-9]*(?:_[a-z0-9]+)*_(?:secret_access_key|secret_key|access_key|api_key|apikey|client_secret|auth_token|access_token|token|secret|password|passwd)\s*[:=]\s*("[^"\n]+"|'[^'\n]+'|\S+)`)
	reEnvLike  = regexp.MustCompile(`\b[A-Za-z0-9_]*(?:PASSWORD|PASSWD|PASS|SECRET|TOKEN|API_KEY|APIKEY)\s*[:=]\s*("[^"\n]+"|'[^'\n]+'|\S+)`)
	rePassword = regexp.MustCompile(`(?i)\b(?:password|passwd|passphrase|passcode|pass|pwd|parola|parolă)(\s*[:=]\s*|\s+(?:is|was|=|:|-)\s+|[ \t]+)("[^"\n]+"|'[^'\n]+'|\S+)`)
	reKeyWord  = regexp.MustCompile(`(?i)\b(?:api[ _-]?key|access[ _-]?key|secret[ _-]?key|token|secret)(\s*[:=]\s*|\s+is\s+)("[^"\n]+"|'[^'\n]+'|\S+)`)
	// "my root password there is X", "the password of CT 132 is X", "my
	// root password on the Proxmox host 192.0.2.4 is X": a few words (up to
	// eight) between the password word and "is". The value must look like
	// a password (passwordLike), so "the password reset page is broken" is
	// talk, not a secret.
	rePasswordFar = regexp.MustCompile(`(?i)\b(?:password|passwd|passphrase|passcode|pwd|parola|parolă)((?:[ \t]+[^\s:=,;!?]*[^\s:=,;.!?]){1,8}?(?:[ \t]*[:=][ \t]*|[ \t]+(?:is|was|are|-)[ \t]+))("[^"\n]+"|'[^'\n]+'|\S+)`)
	// A dotted name in code (process.env.BRAVE_API_KEY, config.api_key,
	// self.token): where a value is read from, not the value.
	reCodeRef = regexp.MustCompile(`^[A-Za-z_$][\w$]{0,31}(?:\.[A-Za-z_$][\w$]{0,31})+$`)
	// reSlashLogin is a login written "user / password" after the word:
	// "pve login root / Hunter2-xyz9", "credentials: admin/S3cret-pw".
	reSlashLogin = regexp.MustCompile(`(?i)\b(?:login|logon|log in|sign[ -]?in|credentials|creds)\b[ \t]*:?[ \t]*[^\s/:@]+[ \t]*/[ \t]*(\S+)`)
)

// keyKind are the names of kinds of key that "login root / ed25519" names
// (how to get in, not a password).
var keyKind = map[string]bool{"ed25519": true, "ed448": true, "x25519": true, "rsa2048": true, "rsa3072": true, "rsa4096": true, "ecdsa256": true, "ecdsa384": true, "nistp256": true, "nistp384": true, "sha256": true, "sha512": true}

// Words that follow "password is" or "password:" without being one.
var notSecret = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the is it its this that these those there here and or but not no none nil null undefined
		true false yes ok okay fine same empty blank missing required optional invalid wrong incorrect correct right
		expired changed reset set unset stored saved hashed encrypted protected visible hidden shown below above
		in on at for of to from with by as into via too very still also now again later soon please field fields
		box prompt prompts manager policy rule rules length strength string str text varchar char bool boolean int
		number any type value values hash salt same different weak strong short long ready done needed wanted
		was will would should must can could may might has have had be been being do does did`) {
		notSecret[w] = true
	}
}

type secretSpan struct {
	start, end int
	kind       string
	quoted     bool // in single quotes, which are part of the span: the name goes in double ones, so a shell still reads it
}

// findSecrets returns where the secrets in text are, in order, apart.
func findSecrets(text string) []secretSpan {
	var spans []secretSpan
	add := func(s, e int, kind string) {
		v := text[s:e]
		for strings.HasSuffix(v, ".") || strings.HasSuffix(v, ",") || strings.HasSuffix(v, ";") || strings.HasSuffix(v, ")") {
			v = v[:len(v)-1]
		}
		quoted := false
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			quoted = true
		} else if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			s, v = s+1, v[1:len(v)-1]
		}
		if quoted {
			if inner := v[1 : len(v)-1]; inner == "" || strings.HasPrefix(inner, "$") {
				return
			}
			spans = append(spans, secretSpan{s, s + len(v), kind, true})
			return
		}
		if v == "" || strings.HasPrefix(v, "$") || strings.Trim(v, "*•x.") == "" ||
			strings.HasPrefix(v, "<") || strings.HasPrefix(v, "{") || strings.HasPrefix(v, "[") {
			return
		}
		spans = append(spans, secretSpan{s, s + len(v), kind, false})
	}
	for _, m := range rePrivateKey.FindAllStringIndex(text, -1) {
		spans = append(spans, secretSpan{m[0], m[1], "private key", false})
	}
	for _, m := range reToken.FindAllStringIndex(text, -1) {
		add(m[0], m[1], "token")
	}
	for _, m := range reTokenShape.FindAllStringIndex(text, -1) {
		add(m[0], m[1], "token")
	}
	for _, m := range reAuthValue.FindAllStringSubmatchIndex(text, -1) {
		if v := text[m[2]:m[3]]; plausibleSecret(v, true) && strings.IndexFunc(v, unicode.IsDigit) >= 0 {
			add(m[2], m[3], "token")
		}
	}
	for _, m := range reLowerKey.FindAllStringSubmatchIndex(text, -1) {
		if v := text[m[2]:m[3]]; plausibleSecret(v, true) && !codeRef(strings.Trim(v, `"'`)) && (passwordLike(strings.Trim(v, `"'`)) || len(v) >= 16) {
			add(m[2], m[3], kindOf(text[m[0]:m[2]]))
		}
	}
	for _, m := range reURLLogin.FindAllStringSubmatchIndex(text, -1) {
		add(m[2], m[3], "password")
	}
	for _, m := range reFlag.FindAllStringSubmatchIndex(text, -1) {
		for g := 2; g+1 < len(m); g += 2 {
			if m[g] >= 0 {
				add(m[g], m[g+1], "password")
			}
		}
	}
	for _, m := range reEnvLike.FindAllStringSubmatchIndex(text, -1) {
		if v := text[m[2]:m[3]]; plausibleSecret(v, true) {
			add(m[2], m[3], kindOf(text[m[0]:m[2]]))
		}
	}
	for _, re := range []*regexp.Regexp{rePassword, reKeyWord, rePasswordFar} {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if m[0] > 0 && !strings.ContainsRune(" \t\n\"'(,;[{", rune(text[m[0]-1])) {
				continue // "pass" inside a word, or inside a password
			}
			sep, v := text[m[2]:m[3]], text[m[4]:m[5]]
			strong := strings.ContainsAny(sep, ":=")
			bare := strings.TrimSpace(sep) == ""
			if re == reKeyWord && !strong && len(v) < 16 {
				continue
			}
			// After a bare "pass", a flag or code is what is passed
			// ("pass --author", "pass `keep_vba=True`"), not a password.
			if bare && (strings.HasPrefix(v, "-") || strings.HasPrefix(v, "`")) {
				continue
			}
			if (bare || re == rePasswordFar) && !passwordLike(v) || !plausibleSecret(v, strong && re != rePasswordFar) {
				continue
			}
			add(m[4], m[5], kindOf(text[m[0]:m[2]]))
		}
	}
	for _, m := range reSlashLogin.FindAllStringSubmatchIndex(text, -1) {
		if v := strings.Trim(text[m[2]:m[3]], `"'.,;)`); passwordLike(v) && plausibleSecret(text[m[2]:m[3]], false) && !strings.Contains(v, "/") && !keyKind[strings.ToLower(v)] {
			add(m[2], m[3], "password")
		}
	}
	// In order, without overlaps: the first (widest) found wins.
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var out []secretSpan
	for _, s := range spans {
		if len(out) > 0 && s.start < out[len(out)-1].end {
			continue
		}
		out = append(out, s)
	}
	return out
}

func kindOf(label string) string {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "pass") || strings.Contains(l, "pwd") || strings.Contains(l, "parol"):
		return "password"
	case strings.Contains(l, "token"):
		return "token"
	default:
		return "key"
	}
}

// plausibleSecret reports whether v, written after "password" (or a key
// word), can be one: not an ordinary word, not code reading it from
// somewhere.
func plausibleSecret(v string, strong bool) bool {
	t := strings.Trim(v, `"'.,;)`)
	low := strings.ToLower(t)
	if t == "" || notSecret[low] || strings.ContainsAny(t, "(){}[]") {
		return false
	}
	if strings.Contains(low, "password") || strings.Contains(low, "secret") || strings.Contains(low, "token") || strings.Contains(v, SecretPrefix) {
		return false
	}
	if placeholder(low) {
		return false // "your-api-key-here", "YOUR_API_KEY": where the user's key goes
	}
	if quoted := len(v) > 1 && (v[0] == '"' || v[0] == '\''); quoted {
		return true
	}
	if codeRef(t) {
		return false
	}
	letters := strings.IndexFunc(t, func(r rune) bool { return !unicode.IsLower(r) }) < 0
	if !strong && letters && (strings.HasSuffix(t, "ed") || strings.HasSuffix(t, "ing") || len(t) < 3) {
		return false
	}
	// "user.password" or "os.environ": a field, not a value.
	if letters || strings.Count(t, ".") == 1 && strings.IndexFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && r != '.' && r != '_' }) < 0 {
		return !strings.Contains(t, ".")
	}
	return true
}

// codeRoots start a dotted name that code reads a value from.
var codeRoots = map[string]bool{"process": true, "os": true, "env": true, "environ": true, "config": true, "cfg": true,
	"conf": true, "settings": true, "self": true, "this": true, "import": true, "window": true, "opts": true,
	"options": true, "args": true, "params": true, "req": true, "request": true, "ctx": true, "context": true,
	"app": true, "secrets": true, "vars": true, "inputs": true, "system": true, "deno": true, "bun": true}

// reEnvName is an environment variable's name (BRAVE_API_KEY).
var reEnvName = regexp.MustCompile(`^[A-Z][A-Z0-9]*_[A-Z0-9_]+$`)

// codeRef reports whether t is a dotted name code reads a value from
// (process.env.BRAVE_API_KEY, config.api_key, self.token), not a value.
func codeRef(t string) bool {
	if !reCodeRef.MatchString(t) {
		return false
	}
	parts := strings.Split(t, ".")
	return codeRoots[strings.ToLower(parts[0])] || reEnvName.MatchString(parts[len(parts)-1])
}

// placeholder reports whether low (lower case) is where an example asks
// for the user's own key: your-api-key-here, YOUR_TOKEN, <placeholder>.
func placeholder(low string) bool {
	low = strings.Trim(low, `"'`)
	return strings.HasPrefix(low, "your-") || strings.HasPrefix(low, "your_") || strings.HasSuffix(low, "-here") ||
		strings.HasSuffix(low, "_here") || strings.Contains(low, "placeholder")
}

// passwordLike: a word written straight after "password", with no colon
// or "is", is taken as one only when it looks like one: a digit or a
// symbol in it, or a capital letter after its first. Words joined by
// dashes or underscores ("already-escaped", "return_code") and a word with
// a capital first letter ("Protection") are words.
func passwordLike(v string) bool {
	v = strings.TrimRight(v, ".,;:)")
	var lower, innerUpper, other bool
	for i, r := range v {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			innerUpper = innerUpper || i > 0
		case r == '-' || r == '_':
		default:
			other = true
		}
	}
	return len(v) >= 6 && (other || lower && innerUpper)
}

// Keep takes the secrets out of text: each stands there as its name, the
// same name for the same value. It returns the text the model may see and
// what was taken out of it.
func (s *Secrets) Keep(text string) (string, []Kept) {
	if s == nil {
		return text, nil
	}
	spans := findSecrets(text)
	if len(spans) == 0 {
		return text, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	var kept []Kept
	last := 0
	for _, sp := range spans {
		v := text[sp.start:sp.end]
		if sp.quoted {
			v = v[1 : len(v)-1]
		}
		it := s.find(v)
		if it == nil {
			it = &secret{name: fmt.Sprintf("%s%d", SecretPrefix, len(s.items)+1), kind: sp.kind, value: v}
			s.items = append(s.items, it)
		}
		b.WriteString(text[last:sp.start])
		if sp.quoted {
			b.WriteString(`"$` + it.name + `"`)
		} else {
			b.WriteString("$" + it.name)
		}
		last = sp.end
		kept = append(kept, Kept{it.name, it.kind})
	}
	b.WriteString(text[last:])
	return b.String(), kept
}

func (s *Secrets) find(v string) *secret {
	for _, it := range s.items {
		if it.value == v {
			return it
		}
	}
	return nil
}

// Scrub writes every kept secret in text back as its name: what a command
// prints never shows the model a value.
func (s *Secrets) Scrub(text string) string {
	if s == nil {
		return text
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return text
	}
	items := append([]*secret(nil), s.items...)
	sort.Slice(items, func(i, j int) bool { return len(items[i].value) > len(items[j].value) })
	for _, it := range items {
		if len(it.value) >= 4 {
			text = strings.ReplaceAll(text, it.value, "$"+it.name)
		}
	}
	return text
}

var reSecretRef = regexp.MustCompile(`\$\{?(` + SecretPrefix + `[0-9]+)\}?`)

// Expand writes each kept secret's value where text names it ($NAME or
// ${NAME}): a file the model writes or edits gets the password itself,
// which the model saw only as its name.
func (s *Secrets) Expand(text string) string {
	if s == nil || !strings.Contains(text, SecretPrefix) {
		return text
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return reSecretRef.ReplaceAllStringFunc(text, func(m string) string {
		name := reSecretRef.FindStringSubmatch(m)[1]
		for _, it := range s.items {
			if it.name == name && (m == "$"+name || m == "${"+name+"}") {
				return it.value
			}
		}
		return m
	})
}

// ExpandArgs does Expand on every text in a tool call's arguments.
func (s *Secrets) ExpandArgs(v any) any {
	switch x := v.(type) {
	case string:
		return s.Expand(x)
	case map[string]any:
		for k, e := range x {
			x[k] = s.ExpandArgs(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = s.ExpandArgs(e)
		}
		return x
	}
	return v
}

// EnvFor is the environment a command gets for the kept secrets it names.
func (s *Secrets) EnvFor(command string) []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var env []string
	for _, name := range reSecretName.FindAllString(command, -1) {
		for _, it := range s.items {
			if it.name == name {
				env = append(env, name+"="+it.value)
			}
		}
	}
	return env
}

// Missing lists the secrets a command names that Kyro does not hold (a
// session reopened after Kyro forgot them).
func (s *Secrets) Missing(command string) []string {
	var out []string
	seen := map[string]bool{}
	for _, name := range reSecretName.FindAllString(command, -1) {
		if seen[name] {
			continue
		}
		seen[name] = true
		held := false
		if s != nil {
			s.mu.Lock()
			for _, it := range s.items {
				held = held || it.name == name
			}
			s.mu.Unlock()
		}
		if !held {
			out = append(out, name)
		}
	}
	return out
}

// Untold returns the secrets text names that the model has not been told
// about yet, and marks them told.
func (s *Secrets) Untold(text string) []Kept {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Kept
	for _, name := range reSecretName.FindAllString(text, -1) {
		for _, it := range s.items {
			if it.name == name && !it.told {
				it.told = true
				out = append(out, Kept{it.name, it.kind})
			}
		}
	}
	return out
}

// Hidden stands where Hide took a secret out.
const Hidden = "[hidden]"

// Hide writes every password, key or token text shows as Hidden, without
// keeping it: for what Kyro saves to a file of its own, such as a bug
// report, where no value may go.
func Hide(text string) string {
	spans := findSecrets(text)
	if len(spans) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, sp := range spans {
		b.WriteString(text[last:sp.start])
		b.WriteString(Hidden)
		last = sp.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// SecretSpans is where Hide takes secrets out of text: the first and the
// end byte of each, in order and apart.
func SecretSpans(text string) [][2]int {
	spans := findSecrets(text)
	out := make([][2]int, len(spans))
	for i, sp := range spans {
		out[i] = [2]int{sp.start, sp.end}
	}
	return out
}

// NamesSecret reports whether a command uses a kept secret.
func NamesSecret(command string) bool { return reSecretName.MatchString(command) }

// The askpass program ssh, sudo -A and git run instead of asking the
// keyboard: it answers a password or passphrase question with the kept
// secret the command names in KYRO_ASKPASS, and any other question (a new
// host's fingerprint, a user name) with nothing, so it fails at once.
const askpassBody = `#!/bin/sh
case "$1" in
*assword*|*assphrase*|*PIN*) ;;
*) exit 1 ;;
esac
case "$KYRO_ASKPASS" in
` + SecretPrefix + `[0-9]|` + SecretPrefix + `[0-9][0-9]) ;;
*) exit 1 ;;
esac
v=$(printenv "$KYRO_ASKPASS") || exit 1
[ -n "$v" ] || exit 1
printf '%s\n' "$v"
`

var askpassMu sync.Mutex

// AskpassExe, when set, is the program ssh, sudo and git run instead of
// the script: Kyro itself, which answers as the script does when it is
// started with AskpassEnv set (see Askpass). Windows needs it: its own ssh
// runs programs, not shell scripts.
var AskpassExe string

// AskpassEnv marks a Kyro started to answer a password question.
const AskpassEnv = "KYRO_ASKPASS_ANSWER"

// Askpass is the answer to an askpass question (the prompt is the program's
// one argument): the kept secret KYRO_ASKPASS names, for a password or
// passphrase question only; false gives no answer.
func Askpass(prompt string, getenv func(string) string) (string, bool) {
	if !strings.Contains(prompt, "assword") && !strings.Contains(prompt, "assphrase") && !strings.Contains(prompt, "PIN") {
		return "", false
	}
	name := getenv("KYRO_ASKPASS")
	if !regexp.MustCompile(`^` + SecretPrefix + `[0-9]{1,2}$`).MatchString(name) {
		return "", false
	}
	v := getenv(name)
	return v, v != ""
}

// askpassName is the askpass program's name in the scratch folder.
const askpassName = "kyro-askpass"

// askpassScript writes the askpass program into the scratch folder once and
// returns its path ("" when it cannot be written), or AskpassExe.
func askpassScript(scratch string) string {
	if AskpassExe != "" {
		return AskpassExe
	}
	if scratch == "" {
		return ""
	}
	p := filepath.Join(scratch, askpassName)
	askpassMu.Lock()
	defer askpassMu.Unlock()
	if b, err := os.ReadFile(p); err == nil && string(b) == askpassBody {
		return p
	}
	os.MkdirAll(scratch, 0o700)
	if err := os.WriteFile(p, []byte(askpassBody), 0o700); err != nil {
		return ""
	}
	os.Chmod(p, 0o700)
	return p
}

// commandEnv is what every command Kyro runs gets on top of the user's own
// environment: no pager, no colours, no keyboard (a question for a password
// or a yes fails at once, and only Kyro's askpass answers it, with a kept
// secret the command names), and the kept secrets the command names. On
// Windows, Python writes UTF-8 to a pipe, where it would write the console's
// code page and fail on a character such as ✓; open() in the code under
// test is left as it is.
func commandEnv(scratch string, s *Secrets, command string, extra ...string) []string {
	e := append(os.Environ(), "KYRO=1", "NO_COLOR=1", "TERM=dumb", "GIT_PAGER=cat", "PAGER=cat", "GIT_TERMINAL_PROMPT=0", "KYRO_TMP="+scratch)
	if p := askpassScript(scratch); p != "" {
		e = append(e, "SSH_ASKPASS="+p, "SSH_ASKPASS_REQUIRE=force", "SUDO_ASKPASS="+p)
		if p == AskpassExe {
			e = append(e, AskpassEnv+"=1")
		}
	}
	e = append(e, extra...)
	if hostOS == "windows" && !hasEnvName(e, "PYTHONIOENCODING") {
		e = append(e, "PYTHONIOENCODING=utf-8")
	}
	return append(e, s.EnvFor(command)...)
}

// hasEnvName reports whether env sets name, in any case, as Windows reads
// names.
func hasEnvName(env []string, name string) bool {
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}
