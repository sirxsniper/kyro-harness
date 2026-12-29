package memory

import (
	"regexp"
	"sort"
	"strings"
)

// A machine's record keeps the commands run there, and a later
// conversation in any project is shown them: a password a command line
// gives is never kept. Kyro hides the passwords and tokens it knows of
// before it records a command (tools.Hide); hideCommand also takes out the
// values programs take as a password by a flag of their own (mysql -pX,
// --password=X, redis-cli -a X, docker login -p X, a token in a header, a
// password piped to sudo -S), and Record leaves out a command the secret
// check still refuses.

// hiddenValue stands where a password was.
const hiddenValue = "[hidden]"

var (
	// --password=X, --db-pass X, --auth-token=X, --client-secret X, --api-key=X.
	reLongSecret = regexp.MustCompile(`(?i)(--(?:[a-z0-9]+-)*(?:password|passwd|pass|pwd|passphrase|passcode|token|secret|api-?key|apikey|access-key|secret-key|auth|auth-?key|private-?key|preshared-?key))(=|\s+)("[^"]*"|'[^']*'|[^\s"';|&]+)`)
	// DB_PASSWORD=X, MYSQL_PWD=X, GITHUB_TOKEN=X, password=X (mount -o), token=X.
	reAssignSecret = regexp.MustCompile(`(?i)\b(?:[a-z0-9]+_)*(?:password|passwd|pass|pwd|passphrase|secret|token|api_?key|access_?key|secret_?key|auth_?token)\s*=\s*("[^"]*"|'[^']*'|[^\s"',;|&]+)`)
	// A login in an address: scheme://user:X@ and scheme://:X@.
	reURLSecret = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s:/@'"]*:([^\s@/'"]+)@`)
	// Authorization: Bearer X, X-Api-Key: X, PRIVATE-TOKEN: X, Cookie: X.
	reAuthHeader = regexp.MustCompile(`(?i)\b(?:proxy-)?authorization\s*:\s*(?:(?:bearer|basic|token|digest|bot|apikey|key|sso-key)\s+)?([^\s"']+)`)
	// wg set wg0 private-key <(echo X): a key given through a file the
	// shell makes of an echo.
	reProcSubSecret = regexp.MustCompile(`(?i)\b(?:private-?key|preshared-?key|password-?file|pass-?file|key-?file)\s+<\(\s*(?:echo|printf)\s+(?:-[a-z]+\s+)*("[^"]*"|'[^']*'|[^\s)]+)`)
	reTokenHeader   = regexp.MustCompile(`(?i)\b(?:x-[a-z0-9-]*(?:token|key|secret|auth|password)[a-z0-9-]*|private-token|api-key|apikey|cookie)\s*:\s*([^\s"']+)`)
	// A word that names a key's value after it (rclone's key value pairs).
	reSecretWord = regexp.MustCompile(`(?i)(?:secret|password|passwd|pass|token|api_?key|access_?key|private_?key|client_?secret)`)
	// A kept secret's placeholder means nothing in a later conversation.
	reSecretRef = regexp.MustCompile(`\$\{?KYRO_SECRET_[0-9]+\}?|\bKYRO_SECRET_[0-9]+\b`)
)

// hideCommand is a command as a machine's record keeps it: every password
// it gives on its command line as [hidden].
func hideCommand(cmd string) string {
	spans := commandSpans(cmd, 0)
	if len(spans) == 0 {
		return cmd
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	var b strings.Builder
	last := 0
	for _, sp := range spans {
		if sp[0] < last { // inside one already hidden
			if sp[1] > last {
				last = sp[1]
			}
			continue
		}
		b.WriteString(cmd[last:sp[0]])
		b.WriteString(hiddenValue)
		last = sp[1]
	}
	b.WriteString(cmd[last:])
	return b.String()
}

// HideCommand is a command line with every password it gives written as
// [hidden], as a machine's record keeps it: for what shows the commands a
// session ran (session_search).
func HideCommand(cmd string) string { return hideCommand(cmd) }

// commandSpans are where a command line gives a password; depth counts the
// shells inside shells (sh -c '…') read so far.
func commandSpans(cmd string, depth int) [][2]int {
	var spans [][2]int
	add := func(s, e int) {
		if s >= 0 && e > s {
			spans = append(spans, [2]int{s, e})
		}
	}
	for _, m := range reLongSecret.FindAllStringSubmatchIndex(cmd, -1) {
		flag, sep, v := strings.ToLower(cmd[m[2]:m[3]]), cmd[m[4]:m[5]], cmd[m[6]:m[7]]
		if strings.HasPrefix(flag, "--ask-") || strings.HasPrefix(flag, "--no-") || strings.HasPrefix(flag, "--prompt-") || strings.HasPrefix(flag, "--with-") {
			continue // a switch, not a value: --ask-pass, --with-token < file
		}
		if !secretValue(v, strings.TrimSpace(sep) == "") {
			continue
		}
		if strings.HasSuffix(flag, "key") && strings.ContainsAny(strings.Trim(v, `"'`), `/\~`) {
			continue // --private-key ~/.ssh/id_ed25519: where the key is, not the key
		}
		add(m[6], m[7])
	}
	for _, re := range []*regexp.Regexp{reAssignSecret, reURLSecret, reAuthHeader, reTokenHeader} {
		for _, m := range re.FindAllStringSubmatchIndex(cmd, -1) {
			if secretValue(cmd[m[2]:m[3]], false) {
				add(m[2], m[3])
			}
		}
	}
	for _, m := range reSecretRef.FindAllStringIndex(cmd, -1) {
		add(m[0], m[1])
	}
	for _, m := range reProcSubSecret.FindAllStringSubmatchIndex(cmd, -1) {
		add(m[2], m[3])
	}
	spans = append(spans, flagSecrets(cmd)...)
	// A command inside a command: a shell's -c command (bash -c 'echo
	// admin:X | chpasswd', as pct exec runs one) or a quoted one ssh, docker
	// exec and the like run is read as a command line of its own.
	if depth < 3 {
		segs, _ := cmdSegments(cmd)
		for _, seg := range segs {
			for i, w := range seg {
				nested := i > 0 && seg[i-1].text == "-c" || w.raw != "" && (w.raw[0] == '\'' || w.raw[0] == '"')
				if i == 0 || !nested || !strings.ContainsAny(w.text, " \t|<") {
					continue
				}
				inner := commandSpans(w.text, depth+1)
				if len(inner) == 0 {
					continue
				}
				off := -1
				switch {
				case w.raw == w.text:
					off = w.start
				case len(w.raw) == len(w.text)+2 && w.raw[1:len(w.raw)-1] == w.text:
					off = w.start + 1
				}
				if off < 0 {
					add(w.start, w.end) // quoted in a way the offsets do not follow: all of it
					continue
				}
				for _, sp := range inner {
					add(off+sp[0], off+sp[1])
				}
			}
		}
	}
	return spans
}

// secretValue reports a value that can be a password: not empty, not a
// variable ($PASS: its value is not in the command), not the next option
// or a redirection when the value is the next word.
func secretValue(v string, nextWord bool) bool {
	t := strings.Trim(v, `"'`)
	if t == "" || t == hiddenValue || strings.HasPrefix(t, "$") {
		return false
	}
	return !nextWord || !strings.ContainsAny(t[:1], "-<>|&;(")
}

// cmdWord is one word of a command line: its text with the quotes taken
// off, and where it is in the line, quotes included.
type cmdWord struct {
	text, raw  string // raw: as the line has it
	start, end int
}

// cmdSegments splits a command line into its simple commands, each as its
// words, and whether each one's output goes into the next (|). It reads
// quotes and backslashes as a shell does, and nothing else.
func cmdSegments(cmd string) (segs [][]cmdWord, piped []bool) {
	var words []cmdWord
	var cur strings.Builder
	start := -1
	flushWord := func(end int) {
		if start >= 0 {
			words = append(words, cmdWord{cur.String(), cmd[start:end], start, end})
		}
		cur.Reset()
		start = -1
	}
	flushSeg := func(end int, pipe bool) {
		flushWord(end)
		if len(words) > 0 {
			segs = append(segs, words)
			piped = append(piped, pipe)
		}
		words = nil
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case c == '\'' || c == '"':
			if start < 0 {
				start = i
			}
			j := i + 1
			for j < len(cmd) && cmd[j] != c {
				if c == '"' && cmd[j] == '\\' && j+1 < len(cmd) {
					j++
				}
				cur.WriteByte(cmd[j])
				j++
			}
			i = j
		case c == '\\' && i+1 < len(cmd):
			if start < 0 {
				start = i
			}
			i++
			cur.WriteByte(cmd[i])
		case c == '|':
			pipe := i+1 >= len(cmd) || cmd[i+1] != '|'
			flushSeg(i, pipe)
			if !pipe {
				i++
			}
		case strings.IndexByte(";&\n()", c) >= 0:
			flushSeg(i, false)
		case c == ' ' || c == '\t' || c == '\r':
			flushWord(i)
		default:
			if start < 0 {
				start = i
			}
			cur.WriteByte(c)
		}
	}
	flushSeg(len(cmd), false)
	return segs, piped
}

// The programs that take a password by a flag of their own.
var (
	mysqlProgs = progSet("mysql mysqldump mysqladmin mysqlimport mysqlcheck mysqlshow mysqlpump mysqlsh mysqlbinlog mariadb mariadb-dump mariadb-admin mariadb-import mariadb-check mariadb-show")
	loginProgs = progSet("docker podman nerdctl buildah skopeo helm oras crane regctl")
	mongoProgs = progSet("mongo mongosh mongodump mongorestore mongoexport mongoimport mongostat mongotop mongofiles")
	ldapProgs  = progSet("ldapsearch ldapmodify ldapadd ldapdelete ldapwhoami ldappasswd ldapcompare ldapmodrdn ldapexop")
	smbProgs   = progSet("smbclient rpcclient smbcacls smbget smbmap net mount.cifs")
)

func progSet(list string) map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Fields(list) {
		out[p] = true
	}
	return out
}

// flagSecrets are where a command line's programs were given a password by
// a flag of their own: mysql -pX, redis-cli -a X, docker login -p X,
// mongosh -p X, ldapsearch -w X, smbclient -U user%X, curl -u user:X,
// sshpass -p X, useradd -p X, openssl -passin pass:X, htpasswd -b file
// user X, and what is piped or given as a here-string to sudo -S, chpasswd,
// passwd --stdin or --password-stdin.
func flagSecrets(cmd string) [][2]int {
	segs, piped := cmdSegments(cmd)
	var out [][2]int
	all := func(w cmdWord) { out = append(out, [2]int{w.start, w.end}) }
	from := func(w cmdWord, n int) { // the word after its first n bytes (-p, <<<)
		hideAfter(w, w.text[:n], &out)
	}
	// next hides the word after words[i] when it is a value.
	next := func(words []cmdWord, i int) {
		if i+1 < len(words) && secretValue(words[i+1].text, true) {
			all(words[i+1])
		}
	}
	for si, seg := range segs {
		words, stdin := progWords(seg)
		if len(words) == 0 {
			continue
		}
		prog := progName(words[0].text)
		args := words[1:]
		for i, w := range args {
			a := w.text
			switch {
			case mysqlProgs[prog]:
				if strings.HasPrefix(a, "-p") && len(a) > 2 && secretValue(a[2:], false) {
					from(w, 2)
				}
			case prog == "redis-cli" || prog == "keydb-cli" || prog == "valkey-cli":
				if a == "-a" {
					next(args, i)
				}
			case loginProgs[prog] && hasWord(args, "login"):
				if a == "-p" {
					next(args, i)
				} else if strings.HasPrefix(a, "-p") && len(a) > 2 && !strings.HasPrefix(a, "--") && secretValue(a[2:], false) {
					from(w, 2)
				}
			case mongoProgs[prog] || prog == "useradd" || prog == "usermod" || prog == "sshpass":
				if a == "-p" {
					next(args, i)
				} else if prog == "sshpass" && strings.HasPrefix(a, "-p") && len(a) > 2 {
					from(w, 2)
				}
			case ldapProgs[prog]:
				if a == "-w" {
					next(args, i)
				} else if strings.HasPrefix(a, "-w") && len(a) > 2 {
					from(w, 2)
				}
			case prog == "net" && i == 0 && strings.EqualFold(a, "user"):
				// net user bob X /add: the password after the user's name.
				if len(args) > 2 && !strings.HasPrefix(args[2].text, "/") && args[2].text != "*" && secretValue(args[2].text, true) {
					all(args[2])
				}
			case smbProgs[prog]:
				if (a == "-U" || a == "--user") && i+1 < len(args) {
					hideAfter(args[i+1], "%", &out)
				} else if strings.HasPrefix(a, "--user=") || strings.HasPrefix(a, "-U") {
					hideAfter(w, "%", &out)
				}
			case prog == "curl" || prog == "wget" || prog == "http" || prog == "https":
				if (a == "-u" || a == "--user" || a == "--proxy-user" || a == "-U" || a == "-a" || a == "--auth") && i+1 < len(args) {
					hideAfter(args[i+1], ":", &out)
				} else if strings.HasPrefix(a, "--user=") || strings.HasPrefix(a, "--auth=") {
					hideAfter(w, ":", &out)
				}
			case prog == "openssl":
				if (a == "-passin" || a == "-passout" || a == "-pass" || a == "-password") && i+1 < len(args) {
					if v := args[i+1]; strings.HasPrefix(v.text, "pass:") {
						hideAfter(v, ":", &out)
					}
				} else if a == "-k" {
					next(args, i)
				}
			case prog == "htpasswd":
				if i == 0 {
					hidePositional(args, &out)
				}
			case prog == "zip" || prog == "zipcloak" || prog == "zipsplit":
				if a == "-P" || a == "--password" {
					next(args, i)
				}
			case prog == "7z" || prog == "7za" || prog == "7zr" || prog == "7zz" || prog == "rar" || prog == "unrar":
				if strings.HasPrefix(a, "-p") && len(a) > 2 && secretValue(a[2:], false) {
					from(w, 2)
				}
			case prog == "rclone":
				// rclone config create r s3 secret_access_key X: a key's value.
				if i > 0 && !strings.HasPrefix(a, "-") && reSecretWord.MatchString(args[i-1].text) && !strings.HasPrefix(args[i-1].text, "-") && secretValue(a, true) {
					all(w)
				}
			}
		}
		if prog == "openssl" && len(args) > 0 && args[0].text == "passwd" {
			// openssl passwd -6 X: the password it hashes.
			for i := 1; i < len(args); i++ {
				a := args[i].text
				if a == "-salt" || a == "-in" {
					i++
					continue
				}
				if !strings.HasPrefix(a, "-") && secretValue(a, true) {
					all(args[i])
				}
			}
		}
		// A password given on standard input: a here-string, or an echo
		// or a printf piped in.
		if !stdin && !readsPassword(prog, args) {
			continue
		}
		for i, w := range words {
			if w.text == "<<<" && i+1 < len(words) {
				all(words[i+1])
			} else if strings.HasPrefix(w.text, "<<<") && len(w.text) > 3 {
				from(w, 3)
			}
		}
		if si > 0 && piped[si-1] {
			// The echo or printf piped in, also inside another command
			// (pct exec 132 -- bash -c echo admin:X | chpasswd).
			prev := segs[si-1]
			for k, pw := range prev {
				if p := progName(pw.text); p != "echo" && p != "printf" {
					continue
				}
				for _, w := range prev[k+1:] {
					if !strings.HasPrefix(w.text, "-") {
						all(w)
					}
				}
				break
			}
		}
	}
	return out
}

// progWords are a simple command's words from the program it runs: the
// assignments (A=1) and the programs that run another (sudo, env, time,
// nice, timeout…) taken off; stdin reports a sudo -S, which reads its
// password from standard input.
func progWords(seg []cmdWord) (words []cmdWord, stdin bool) {
	words = seg
	for len(words) > 0 {
		w := words[0].text
		if i := strings.IndexByte(w, '='); i > 0 && !strings.HasPrefix(w, "-") && reAssignName.MatchString(w[:i]) {
			words = words[1:]
			continue
		}
		switch progName(w) {
		case "sudo", "doas":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
				a := words[0].text
				words = words[1:]
				if a == "--" {
					break
				}
				if a == "--stdin" || !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'S') {
					stdin = true
				}
				if c := a[len(a)-1]; len(a) == 2 && strings.IndexByte("ughpCDrtUT", c) >= 0 && len(words) > 0 {
					words = words[1:]
				}
			}
		case "env", "time", "nohup", "exec", "command", "builtin", "stdbuf", "ionice", "nice":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
				a := words[0].text
				words = words[1:]
				if a == "-n" || a == "-u" || a == "-C" {
					if len(words) > 0 {
						words = words[1:]
					}
				}
			}
		case "timeout":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
				words = words[1:]
			}
			if len(words) > 0 {
				words = words[1:] // the duration
			}
		default:
			return words, stdin
		}
	}
	return words, stdin
}

var reAssignName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// readsPassword reports a program that reads a password from standard
// input: chpasswd, passwd --stdin, smbpasswd -s, htpasswd -i, and any with
// --password-stdin.
func readsPassword(prog string, args []cmdWord) bool {
	switch prog {
	case "chpasswd", "chgpasswd", "passwd", "smbpasswd", "pdbedit", "vncpasswd":
		// passwd and smbpasswd read the new password from what is piped
		// or given as a here-string, with or without --stdin or -s.
		return true
	case "htpasswd":
		for _, a := range args {
			if strings.HasPrefix(a.text, "-") && !strings.HasPrefix(a.text, "--") && strings.ContainsRune(a.text, 'i') {
				return true
			}
		}
	}
	return hasWord(args, "--password-stdin") || hasWord(args, "--passphrase-stdin")
}

func hasWord(words []cmdWord, w string) bool {
	for _, x := range words {
		if x.text == w {
			return true
		}
	}
	return false
}

// hideAfter hides what a word holds after its first sep (user:X, user%X,
// -pX), the quotes around the word kept.
func hideAfter(w cmdWord, sep string, out *[][2]int) {
	i := strings.Index(w.text, sep)
	if i < 0 || !secretValue(w.text[i+len(sep):], false) {
		return
	}
	if j := strings.Index(w.raw, sep); j >= 0 {
		end := w.end
		if q := w.raw[len(w.raw)-1]; (q == '"' || q == '\'') && w.raw[0] == q && end-1 > w.start+j+len(sep) {
			end-- // the closing quote stays
		}
		*out = append(*out, [2]int{w.start + j + len(sep), end})
		return
	}
	*out = append(*out, [2]int{w.start, w.end})
}

// hidePositional hides htpasswd -b's password: the last of file, user and
// password (-n: user and password).
func hidePositional(args []cmdWord, out *[][2]int) {
	batch, noFile := false, false
	var pos []cmdWord
	for _, a := range args {
		if strings.HasPrefix(a.text, "-") && len(a.text) > 1 {
			batch = batch || strings.ContainsRune(a.text, 'b')
			noFile = noFile || strings.ContainsRune(a.text, 'n')
			continue
		}
		pos = append(pos, a)
	}
	if want := 3; batch {
		if noFile {
			want = 2
		}
		if len(pos) >= want {
			*out = append(*out, [2]int{pos[want-1].start, pos[want-1].end})
		}
	}
}
