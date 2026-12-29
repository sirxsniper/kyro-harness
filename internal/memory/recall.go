package memory

import (
	"net"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Recall: what the user's message names strongly, found without the
// model asking. Only strong keys count: an address, a container, user@host
// of a machine memory knows, a name memory knows a machine by, a saved
// subject. "deploy the page" or "write fizzbuzz.py" names none of them, so
// memory is not read for them.

var (
	reIPv4     = regexp.MustCompile(`(^|[^0-9.])((\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3}))($|[^0-9.]|\.($|[^0-9]))`)
	reIPv6     = regexp.MustCompile(`\[([0-9A-Fa-f:.]+)\]`)
	reUserHost = regexp.MustCompile(`(?i)\b[a-z0-9._-]+@([a-z0-9][a-z0-9._-]*[a-z0-9]|[a-z0-9])`)
	reWord     = regexp.MustCompile(`(?i)[a-z0-9][a-z0-9._-]*`)
)

// isStrong reports a word that names one machine whatever else is said: an
// IP address or a container (ctN).
func isStrong(w string) bool {
	if strings.HasPrefix(w, "ct") && reVMID.MatchString(w[2:]) {
		return true
	}
	ip := net.ParseIP(w)
	return ip != nil && strings.Count(w, ".") == 3 || ip != nil && strings.Contains(w, ":")
}

// near are the words a common name needs within three words of it to be
// taken for a machine: "ssh to web", "the web server".
var near = map[string]bool{"ssh": true, "host": true, "hosts": true, "server": true, "servers": true, "machine": true, "box": true,
	"connect": true, "login": true, "lxc": true, "ct": true, "vm": true, "container": true, "scp": true, "rsync": true}

// key is one strong thing a message names.
type key struct {
	said     string // as the message says it, for the note's first line
	name     string // as machines are compared (machineName)
	resolved string // name through the ssh config (an alias's HostName)
	kind     int
}

const (
	keyIP = iota
	keyCT
	keyName
	keySubject
)

// msgKeys are the strong keys of a message: its addresses and containers,
// and the names memory knows (known: a machine's names, a note's hosts,
// ssh aliases of machines recorded) said as user@name, or, for a name that
// is a common word, next to ssh, host, server and the like.
func msgKeys(text string, known map[string]bool) []key {
	var out []key
	seen := map[string]bool{}
	add := func(said, name string, kind int) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, key{said: said, name: name, kind: kind})
	}
	for _, m := range reIPv4.FindAllStringSubmatch(text, -1) {
		if ip := net.ParseIP(m[2]); ip != nil && ip.To4() != nil {
			add(m[2], m[2], keyIP)
		}
	}
	for _, m := range reIPv6.FindAllStringSubmatch(text, -1) {
		if ip := net.ParseIP(m[1]); ip != nil && strings.Count(m[1], ":") >= 2 {
			add(m[0], strings.ToLower(m[1]), keyIP)
		}
	}
	for _, m := range reCT.FindAllStringSubmatch(text, -1) {
		add(m[0], "ct"+m[2], keyCT)
	}
	for _, m := range reUserHost.FindAllStringSubmatch(text, -1) {
		if h := strings.ToLower(strings.TrimRight(m[1], ".")); known[h] {
			add(m[0], h, keyName)
		}
	}
	// Words, with where each is, for "within three words of".
	low := strings.ToLower(text)
	words := reWord.FindAllStringIndex(low, -1)
	list := make([]string, len(words))
	for i, w := range words {
		list[i] = strings.TrimRight(low[w[0]:w[1]], ".-_")
		if list[i] == "log" && i+1 < len(words) && strings.HasPrefix(low[words[i+1][0]:], "in") {
			list[i] = "login"
		}
	}
	for i, w := range list {
		if !known[w] || w == "" {
			continue
		}
		if w[0] == '@' || words[i][0] > 0 && low[words[i][0]-1] == '@' {
			continue // user@host was read above; a bare email's host too
		}
		if !strings.Contains(w, ".") && Common(w) && !nearWord(list, i) {
			continue
		}
		add(text[words[i][0]:words[i][0]+len(w)], w, keyName)
	}
	if len(out) > maxKeys {
		out = out[:maxKeys] // a pasted log naming thousands of addresses
	}
	return out
}

// maxKeys is the most keys a message is looked up by.
const maxKeys = 32

// The most of a message a recall reads: its start and its end, so a pasted
// log or file costs what a typed message does (the spec's "the user's
// typed message").
const (
	recallHead = 16 << 10
	recallTail = 4 << 10
)

// recallText is what of a message a recall reads.
func recallText(text string) string {
	if len(text) <= recallHead+recallTail {
		return text
	}
	head, tail := recallHead, len(text)-recallTail
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	for tail < len(text) && !utf8.RuneStart(text[tail]) {
		tail++
	}
	return text[:head] + "\n" + text[tail:]
}

// phraseWords are a lower-cased text's words as phrase reads them (letters,
// digits, _ and any non-ASCII byte), so a subject whose first word is not
// in it cannot be in the text: one map look instead of a search of the
// whole message per note.
func phraseWords(low string) map[string]bool {
	out := map[string]bool{}
	start := -1
	for i := 0; i <= len(low); i++ {
		if i < len(low) && wordChar(low[i]) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out[low[start:i]] = true
			start = -1
		}
	}
	return out
}

// mayHold reports whether a message whose words are in words may hold the
// subject sub as whole words: its first word is one of them.
func mayHold(words map[string]bool, sub string) bool {
	end := 0
	for end < len(sub) && wordChar(sub[end]) {
		end++
	}
	return end == 0 || words[sub[:end]]
}

// nearWord reports one of the near words within three words of list[i].
func nearWord(list []string, i int) bool {
	for j := max(0, i-3); j <= min(len(list)-1, i+3); j++ {
		if j != i && near[list[j]] {
			return true
		}
	}
	return false
}

// phrase is where text holds the subject s as whole words, -1 when it
// does not.
func phrase(lowText, s string) int {
	for from := 0; ; {
		i := strings.Index(lowText[from:], s)
		if i < 0 {
			return -1
		}
		i += from
		before := i == 0 || !wordChar(lowText[i-1])
		after := i+len(s) >= len(lowText) || !wordChar(lowText[i+len(s)])
		if before && after {
			return i
		}
		from = i + 1
	}
}

func wordChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c >= 0x80
}

// strongSubject reports a subject that brings its note up when a message
// says it: one word of 4 characters or more that is not a common word
// ("deploy", "server", "nginx" are not), or two words or more of which one
// is neither a common word nor a stop word ("the page" and "dev server"
// are not, "charades page" and "ct 132" are).
func strongSubject(s string) bool {
	if s == "" {
		return false
	}
	if !strings.Contains(s, " ") {
		return utf8.RuneCountInString(s) >= 4 && !Common(s)
	}
	for _, w := range tokens(s) {
		if !Common(w) && !stop[w] && (utf8.RuneCountInString(w) >= 3 || strings.ContainsAny(w, "0123456789")) {
			return true
		}
	}
	return false
}

// The most a recall brings: notes, machines, bytes of lines.
const (
	recallNotes = 4
	recallHosts = 2
	recallBytes = 1800
)

// candidate is a note or a machine a recall may bring, with what named it.
type candidate struct {
	hit  Hit
	keys []string
}

// Recall finds what the user's message names strongly (an address, a
// container, user@host or a name of a machine memory knows, a saved
// subject) in the user's notes, the project's and the machines: newest
// first, at most 4 notes and 2 machines in 1,800 bytes of lines, leaving
// out what seen holds (what this conversation was shown). It adds what it
// returns to seen (its keys: HitKey). A hit's Why is what named it.
func (s *Store) Recall(text, project string, seen map[string]bool) []Hit {
	if s == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	text = recallText(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	notes := s.notesIn(userDir)
	if validSlug(project) {
		notes = append(notes, s.notesIn(project)...)
	}
	hosts := s.hostsLocked()
	if len(notes) == 0 && len(hosts) == 0 {
		return nil // an empty memory never reads the ssh config
	}
	cfg := s.SSH()
	// The names memory knows a machine by.
	known := map[string]bool{}
	for _, h := range hosts {
		if !isStrong(h.Address) {
			known[machineName(h.Address)] = true
		}
		for _, a := range h.Aliases {
			if reCTName.FindString(a) == "" {
				known[machineName(a)] = true
			}
		}
	}
	for _, e := range notes {
		for _, m := range e.meta.machines {
			if !isStrong(m) {
				known[m] = true
			}
		}
	}
	if aliases := cfg.Aliases(); len(aliases) > 0 { // an ssh alias of a machine memory knows
		// Each machine's names and each note's machines once, then one map
		// look per alias (not every alias against every machine and note).
		names, addrs := map[string]bool{}, map[string]bool{}
		for _, h := range hosts {
			addrs[h.Address] = true
			for _, n := range h.names() {
				names[n] = true
			}
			if h.Key != "" {
				names[strings.ToLower(strings.TrimSpace(h.Key))] = true
			}
		}
		for _, e := range notes {
			for _, m := range e.meta.machines {
				addrs[m] = true
			}
		}
		for _, a := range aliases {
			a = strings.ToLower(a)
			if addrs[machineName(cfg.Resolve(a))] || names[machineName(a)] || names[a] {
				known[a] = true
			}
		}
	}
	keys := msgKeys(text, known)
	low := strings.ToLower(text)
	words := phraseWords(low)
	if len(keys) == 0 && !anySubject(notes, low, words) {
		return nil
	}
	res := resolver(cfg)
	for i := range keys {
		keys[i].resolved = res(keys[i].name)
	}
	var cands []candidate
	for _, e := range notes {
		n := e.note
		var why []string
		for _, k := range keys {
			if noteNamed(e, k, res) {
				why = append(why, k.said)
			}
		}
		if sub := e.meta.subject; sub != "" && mayHold(words, sub) {
			if i := phrase(low, sub); i >= 0 && strongSubject(sub) {
				said := n.Subject
				if len(low) == len(text) {
					said = text[i : i+len(sub)] // as the message says it
				}
				why = append(why, said)
			}
		}
		if len(why) > 0 {
			c := cloneNote(*n)
			cands = append(cands, candidate{hit: Hit{Note: &c, Why: strings.Join(why, ", "), Ref: Ref(c, project)}, keys: why})
		}
	}
	var hostCands []candidate
	for _, h := range hosts {
		var why []string
		for _, k := range keys {
			if hostNamed(h, k) {
				why = append(why, k.said)
			}
		}
		if len(why) > 0 {
			c := cloneHost(*h)
			hostCands = append(hostCands, candidate{hit: Hit{Host: &c, Why: strings.Join(why, ", ")}, keys: why})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return newer(*cands[i].hit.Note, *cands[j].hit.Note) })
	sort.SliceStable(hostCands, func(i, j int) bool {
		a, b := hostCands[i].hit.Host, hostCands[j].hit.Host
		if (a.CT == "") != (b.CT == "") && sameKeys(hostCands[i].keys, hostCands[j].keys) {
			return a.CT != "" // the container named, before the machine it is on
		}
		return a.Last.After(b.Last)
	})
	var out []Hit
	size, nn, nh := 0, 0, 0
	take := func(c candidate) {
		k := HitKey(c.hit)
		if seen[k] {
			return
		}
		line := hitLine(c.hit, false)
		if size+len(line)+1 > recallBytes {
			return
		}
		size += len(line) + 1
		out = append(out, c.hit)
		if seen != nil {
			seen[k] = true
		}
	}
	for _, c := range cands {
		if nn < recallNotes {
			before := len(out)
			take(c)
			if len(out) > before {
				nn++
			}
		}
	}
	for _, c := range hostCands {
		if nh < recallHosts {
			before := len(out)
			take(c)
			if len(out) > before {
				nh++
			}
		}
	}
	return out
}

func sameKeys(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

// resolver is the ssh config's Resolve as machines are compared, each name
// worked out once.
func resolver(cfg *SSHConfig) func(string) string {
	if cfg == nil {
		return func(s string) string { return s }
	}
	memo := map[string]string{}
	return func(s string) string {
		r, ok := memo[s]
		if !ok {
			r = machineName(cfg.Resolve(s))
			memo[s] = r
		}
		return r
	}
}

// anySubject reports a note whose subject may be in the text: a cheap
// look before a recall with no other key goes through every note.
func anySubject(notes []*entry, low string, words map[string]bool) bool {
	for _, e := range notes {
		if sub := e.meta.subject; sub != "" && mayHold(words, sub) && strings.Contains(low, sub) {
			return true
		}
	}
	return false
}

// noteNamed reports a note named by a key: its hosts name that machine
// (an ssh alias as its HostName), or its text holds that address or
// container.
func noteNamed(e *entry, k key, res func(string) string) bool {
	if k.kind == keySubject {
		return false
	}
	for _, m := range e.meta.machines {
		if m == k.name || m == k.resolved {
			return true
		}
		if r := res(m); r != m && (r == k.name || r == k.resolved) {
			return true
		}
	}
	return (k.kind == keyIP || k.kind == keyCT) && e.meta.strong[k.name]
}

// hostNamed reports a machine named by a key: its address (a container on
// it too), its container, one of its names.
func hostNamed(h *Host, k key) bool {
	switch k.kind {
	case keyIP:
		return h.Address == k.name || h.Address == k.resolved
	case keyCT:
		return "ct"+h.CT == k.name
	}
	if h.Is(k.name) {
		return true
	}
	r := k.resolved
	return r != k.name && (h.Address == r || h.Is(r))
}

// RecallMachine is what memory knows of the machine a command reached (or
// host mode works on): its record and the notes whose hosts name it, as
// Recall gives them (newest first, the same caps, what seen holds left
// out and what it returns added to it).
func (s *Store) RecallMachine(u HostUse, project string, seen map[string]bool) []Hit {
	if s == nil || normAddress(u.Address) == "" {
		return nil
	}
	cfg := s.SSH()
	s.mu.Lock()
	defer s.mu.Unlock()
	key := HostKey(u)
	var out []Hit
	size := 0
	take := func(h Hit) bool {
		k := HitKey(h)
		if seen[k] {
			return false
		}
		line := hitLine(h, false)
		if size+len(line)+1 > recallBytes {
			return false
		}
		size += len(line) + 1
		out = append(out, h)
		if seen != nil {
			seen[k] = true
		}
		return true
	}
	notes := s.notesIn(userDir)
	if validSlug(project) {
		notes = append(notes, s.notesIn(project)...)
	}
	sort.SliceStable(notes, func(i, j int) bool { return newer(*notes[i].note, *notes[j].note) })
	nn := 0
	for _, e := range notes {
		if nn < recallNotes && notesMachine(e, u, cfg) {
			c := cloneNote(*e.note)
			if take(Hit{Note: &c, Why: Label(u), Ref: Ref(c, project)}) {
				nn++
			}
		}
	}
	if h := s.hostsLocked()[key]; h != nil {
		c := cloneHost(*h)
		take(Hit{Host: &c, Why: Label(u)})
	}
	return out
}

// HasNote reports a note whose hosts name the machine a command reached:
// its address (not for a container), its container, its ssh alias, a name
// its record goes by.
func (s *Store) HasNote(u HostUse, project string) bool {
	if s == nil {
		return false
	}
	cfg := s.SSH()
	s.mu.Lock()
	defer s.mu.Unlock()
	notes := s.notesIn(userDir)
	if validSlug(project) {
		notes = append(notes, s.notesIn(project)...)
	}
	for _, e := range notes {
		if notesMachine(e, u, cfg) {
			return true
		}
	}
	return false
}

// notesMachine reports a note whose hosts name the machine u reached. Call
// with s.mu held.
func notesMachine(e *entry, u HostUse, cfg *SSHConfig) bool {
	names := []string{}
	if u.CT != "" {
		names = append(names, "ct"+u.CT)
	} else {
		names = append(names, normAddress(u.Address))
		if u.Alias != "" {
			names = append(names, machineName(u.Alias))
		}
	}
	for _, m := range e.meta.machines {
		for _, n := range names {
			if m == n || u.CT == "" && cfg.Same(m, n) {
				return true
			}
		}
	}
	return false
}

// Label is how a machine a command reached is named: "10.11.11.4 CT 132",
// "pve (10.11.11.4)".
func Label(u HostUse) string {
	l := u.Address
	if u.Alias != "" && u.CT == "" {
		l = u.Alias + " (" + u.Address + ")"
	}
	if u.CT != "" {
		l += " CT " + u.CT
	}
	return l
}

// HitKey is what names a hit in a recall's seen: "n:" and the note's
// folder and id, or "h:" and the machine's key.
func HitKey(h Hit) string {
	switch {
	case h.Note != nil:
		return "n:" + string(h.Note.Scope) + "/" + h.Note.Project + "/" + h.Note.ID
	case h.Host != nil:
		return "h:" + h.Host.Key
	}
	return ""
}

// FormatHits writes hits as note lines, at most maxBytes (0: no limit):
//
//   - [u-20261228-121530] host · ct132 charades: The charades page runs in LXC CT 132 …
//   - machine 10.11.11.4 CT 132 (root) · last used 28 Dec 12:05 in charades: pct exec 132 -- systemctl reload nginx
func FormatHits(hits []Hit, maxBytes int) string {
	var b strings.Builder
	for _, h := range hits {
		line := hitLine(h, false)
		if maxBytes > 0 && b.Len()+len(line)+1 > maxBytes {
			break
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return b.String()
}

// hitLine is one hit's line; full has a note's whole text and a machine's
// recent activity (search), else a note is cut and a machine has its last
// use (recall).
func hitLine(h Hit, full bool) string {
	switch {
	case h.Note != nil:
		n := h.Note
		ref := h.Ref
		if ref == "" {
			ref = Ref(*n, n.Project)
		}
		head := "- [" + ref + "] " + n.Kind
		if n.Subject != "" {
			head += " · " + n.Subject
		}
		if full {
			head += " · " + n.When().Format("2 Jan 2006")
		}
		text := oneLine(n.Text)
		if !full {
			text = cut(text, 300)
		}
		return head + ": " + text
	case h.Host != nil:
		m := h.Host
		line := "- machine " + m.Label()
		if full {
			line += " · first " + m.First.Format("2 Jan") + ", last " + m.Last.Format("2 Jan 15:04")
			if len(m.Projects) > 0 {
				var ps []string
				for _, p := range m.Projects {
					ps = append(ps, projectName(p))
				}
				line += " · used in " + strings.Join(ps, ", ")
			}
			for i := len(m.Activity) - 1; i >= 0 && i >= len(m.Activity)-3; i-- {
				line += "\n    " + activityLine(m.Activity[i])
			}
			return line
		}
		line += " · last used " + m.Last.Format("2 Jan 15:04")
		if n := len(m.Activity); n > 0 {
			a := m.Activity[n-1]
			if a.Project != "" {
				line += " in " + projectName(a.Project)
			}
			if len(a.Commands) > 0 {
				line += ": " + cut(strings.Join(a.Commands, "; "), 400)
			}
		}
		return line
	}
	return ""
}

// activityLine is one turn's work on a machine: "28 Dec 12:05 charades:
// deploy/deploy.sh; pct exec 132 -- systemctl reload nginx".
func activityLine(a Activity) string {
	l := a.At.Format("2 Jan 15:04")
	if a.Project != "" {
		l += " " + projectName(a.Project)
	}
	switch {
	case len(a.Commands) > 0:
		l += ": " + strings.Join(a.Commands, "; ")
	default:
		l += ": connected (host mode)"
	}
	if !a.OK && len(a.Commands) > 0 {
		l += " (not every command ended well)"
	}
	return l
}

// projectName is a project's folder as a line names it: its last part.
func projectName(folder string) string {
	f := strings.TrimRight(strings.ReplaceAll(folder, `\`, "/"), "/")
	if i := strings.LastIndex(f, "/"); i >= 0 {
		return f[i+1:]
	}
	return filepath.Base(f)
}
