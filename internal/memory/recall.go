package memory

import (
	"net"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Recall: what the user's message names strongly, found without the
// model asking. Only strong keys count: an address, a container, user@host
// of a machine memory knows, a name memory knows a machine by, a saved
// subject. "deploy the page" or "write fizzbuzz.py" names none of them, so
// memory is not read for them.
//
// It runs on every message, so it does no work per note or per machine:
// what it looks names up in (recallIndex) is made once from the notes, the
// machines and the ssh config, and again only when one of them changed,
// and a message is read once (scan), each name looked up in a map.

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
	ix := s.recallIndex(project)
	if ix == nil {
		return nil // an empty memory never reads the ssh config
	}
	keys, subjects := ix.scan(text)
	if len(keys) == 0 && len(subjects) == 0 {
		return nil
	}
	// What each key names, in the keys' order: a note by its machines (an
	// alias as its HostName too), or by an address or a container its text
	// holds; a machine by its address, its container or a name it goes by.
	var noteHits, hostHits []named
	for i := range keys {
		k := &keys[i]
		k.resolved = ix.resolve(k.name)
		st := ix.nextStamp()
		noteHits = ix.markNotes(noteHits, st, ix.noteBy[k.name], k.said)
		noteHits = ix.markNotes(noteHits, st, ix.noteBy[k.resolved], k.said)
		switch k.kind {
		case keyIP:
			noteHits = ix.markNotes(noteHits, st, ix.noteText[k.name], k.said)
			hostHits = ix.markHosts(hostHits, st, ix.hostAddr[k.name], k.said)
			hostHits = ix.markHosts(hostHits, st, ix.hostAddr[k.resolved], k.said)
		case keyCT:
			noteHits = ix.markNotes(noteHits, st, ix.noteText[k.name], k.said)
			hostHits = ix.markHosts(hostHits, st, ix.hostCT[k.name], k.said)
		default:
			hostHits = ix.hostIs(hostHits, st, k.name, k.said)
			if k.resolved != k.name {
				hostHits = ix.markHosts(hostHits, st, ix.hostAddr[k.resolved], k.said)
				hostHits = ix.hostIs(hostHits, st, k.resolved, k.said)
			}
		}
	}
	// The strong subjects whose first word the message holds, said whole.
	if len(subjects) > 0 {
		low := strings.ToLower(text)
		st := ix.nextStamp()
		for _, j := range subjects {
			if ix.noteMark[j] == st {
				continue
			}
			ix.noteMark[j] = st
			e := ix.notes[j]
			sub := e.meta.subject
			if i := phrase(low, sub); i >= 0 {
				said := e.note.Subject
				if len(low) == len(text) {
					said = text[i : i+len(sub)] // as the message says it
				}
				noteHits = append(noteHits, named{j, said})
			}
		}
	}
	// A note's or a machine's hits together, the keys' first: the index's
	// order is newest first.
	sort.SliceStable(noteHits, func(a, b int) bool { return noteHits[a].i < noteHits[b].i })
	sort.SliceStable(hostHits, func(a, b int) bool { return hostHits[a].i < hostHits[b].i })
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
	for a, nn := 0, 0; a < len(noteHits) && nn < recallNotes; {
		b, why := group(noteHits, a)
		n := ix.notes[noteHits[a].i].note
		if take(Hit{Note: n, Why: strings.Join(why, ", "), Ref: Ref(*n, project)}) {
			c := cloneNote(*n)
			out[len(out)-1].Note = &c
			nn++
		}
		a = b
	}
	var hostCands []candidate
	for a := 0; a < len(hostHits); {
		b, why := group(hostHits, a)
		hostCands = append(hostCands, candidate{hit: Hit{Host: ix.hosts[hostHits[a].i], Why: strings.Join(why, ", ")}, keys: why})
		a = b
	}
	sort.SliceStable(hostCands, func(i, j int) bool {
		a, b := hostCands[i].hit.Host, hostCands[j].hit.Host
		if (a.CT == "") != (b.CT == "") && sameKeys(hostCands[i].keys, hostCands[j].keys) {
			return a.CT != "" // the container named, before the machine it is on
		}
		return a.Last.After(b.Last)
	})
	for i, nh := 0, 0; i < len(hostCands) && nh < recallHosts; i++ {
		if take(hostCands[i].hit) {
			c := cloneHost(*hostCands[i].hit.Host)
			out[len(out)-1].Host = &c
			nh++
		}
	}
	return out
}

func sameKeys(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

// named is a note or a machine of the index (its place in its list) and
// what in the message named it.
type named struct {
	i    int32
	said string
}

// group is where the hits of list[a]'s note or machine end, and what
// named it, in order.
func group(list []named, a int) (int, []string) {
	b := a
	var why []string
	for ; b < len(list) && list[b].i == list[a].i; b++ {
		why = append(why, list[b].said)
	}
	return b, why
}

// recallIndex is what a recall looks a message's names up in: the notes'
// part (yours and the project's, by what names them), made again only
// when their folders or the ssh config changed, and the machines' part
// and the names memory knows, made again when anything in memory changed
// (a turn that reached a machine), from each machine's facts worked out
// once for its record (hostFacts).
type recallIndex struct {
	*notesIndex
	gen   uint64 // Store.gen it was made at
	empty bool   // no notes and no machines (the ssh config is not read)
	c     *recallCache

	hosts []*Host         // the latest used first, then by key
	known map[string]bool // the names memory knows a machine by

	hostAddr map[string][]int32 // a machine's address -> the machines
	hostCT   map[string][]int32 // ctN of a container
	hostName map[string][]int32 // a name it goes by (Host.names)
	hostKey  map[string][]int32 // its key, case folded (Host.Is)
	hostMark []uint32           // the mark of the key that last named it
}

// notesIndex is the notes' part of a recall's index.
type notesIndex struct {
	user, proj uint64 // the folders' Store.gens it was made at
	ssh        *sshIndex

	notes []*entry // yours and the project's, newest first

	noteBy   map[string][]int32 // a note's machine, and its HostName through the ssh config -> the notes
	noteText map[string][]int32 // an address or a container a note's text names -> the notes
	subjects map[string][]int32 // a strong subject's first word -> the notes
	subjAny  []int32            // strong subjects that start with no word character
	// firstWords has, for a first word's first byte, a bit for its length
	// (63: longer), so most of a message's words need no map look.
	firstWords [256]uint64

	weak     map[string]bool // the notes' machines that are no address or container: names memory knows
	machines map[string]bool // every note's machines (an ssh alias of one is a name memory knows)
	noteMark []uint32        // the mark of the key that last named it
}

// sshIndex is what recall knows of an ssh config: the names its Host
// lines have (no wildcards), and what it said of the ones asked.
type sshIndex struct {
	cfg     *SSHConfig
	names   map[string]bool // case folded (foldKey)
	lookups map[string]sshLookup
}

// sshLookup is what the ssh config says of a name: its HostName, and
// whether a Host line has the name itself.
type sshLookup struct {
	hostName string
	found    bool
}

// recallCache is a store's recall indexes, a few projects' at most, and
// what they share.
type recallCache struct {
	byProject map[string]*recallIndex
	ssh       *sshIndex            // the ssh config's, while it is the same
	hosts     map[*Host]*hostFacts // each machine's, while its record is the same
	stamp     uint32               // the last mark of markNotes and markHosts
}

// hostFacts are what a recall's index needs of a machine's record.
type hostFacts struct {
	address, ct, key string
	aliases          []string // what they were worked out from

	weak    []string // the names memory knows it by: its address when that is a name, its aliases that are no container
	names   []string // Host.names
	keyFold string   // its key with case folded
}

// recallIndex is the index a recall of project looks names up in, made
// again when memory or the ssh config changed; nil when memory holds no
// note and no machine (and then the ssh config is not read). Call with
// s.mu held.
func (s *Store) recallIndex(project string) *recallIndex {
	user := s.refresh(userDir)
	var proj map[string]*entry
	projGen := uint64(0)
	if validSlug(project) {
		proj = s.refresh(project)
		projGen = s.gens[project]
	}
	hostFiles := s.refresh(hostsDir)
	c := &s.recall
	old := c.byProject[project]
	if old != nil && old.gen == s.gen {
		if old.empty {
			return nil
		}
		if s.SSH() == old.ssh.cfg {
			return old
		}
	}
	if c.byProject == nil || len(c.byProject) >= 8 && old == nil {
		c.byProject = map[string]*recallIndex{}
	}
	if !holdsAny(user, proj, hostFiles) {
		c.byProject[project] = &recallIndex{gen: s.gen, empty: true}
		return nil
	}
	cfg := s.SSH()
	if c.ssh == nil || c.ssh.cfg != cfg {
		c.ssh = newSSHIndex(cfg)
	}
	ni := (*notesIndex)(nil)
	if old != nil && old.notesIndex != nil && old.user == s.gens[userDir] && old.proj == projGen && old.ssh == c.ssh {
		ni = old.notesIndex // only the machines changed
	} else {
		ni = newNotesIndex(c.ssh, notesOf(user), notesOf(proj))
		ni.user, ni.proj = s.gens[userDir], projGen
	}
	ix := c.newRecallIndex(ni, hostsOf(hostFiles))
	ix.gen = s.gen
	c.byProject[project] = ix
	return ix
}

// holdsAny reports a note among yours or the project's, or a machine.
func holdsAny(user, proj, hosts map[string]*entry) bool {
	for _, dir := range []map[string]*entry{user, proj} {
		for _, e := range dir {
			if e.note != nil {
				return true
			}
		}
	}
	for _, e := range hosts {
		if e.host != nil {
			return true
		}
	}
	return false
}

// hostsOf are a hosts folder's machines, one per key, the latest used
// first, then by key.
func hostsOf(files map[string]*entry) []*Host {
	names := make([]string, 0, len(files))
	for name, e := range files {
		if e.host != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	seen := map[string]bool{}
	out := make([]*Host, 0, len(names))
	for _, name := range names {
		if h := files[name].host; !seen[h.Key] {
			seen[h.Key] = true
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Last.Equal(out[j].Last) {
			return out[i].Last.After(out[j].Last)
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func newSSHIndex(cfg *SSHConfig) *sshIndex {
	x := &sshIndex{cfg: cfg, names: map[string]bool{}, lookups: map[string]sshLookup{}}
	if cfg != nil {
		for _, h := range cfg.Hosts {
			for _, p := range h.Patterns {
				if !strings.ContainsAny(p, "*?!") {
					x.names[foldKey(p)] = true // what Lookup's found needs (literal)
				}
			}
		}
	}
	return x
}

// resolve is a name as machines are compared through the ssh config, an
// alias as its HostName: machineName of SSHConfig.Resolve (the name as it
// is with no config).
func (x *sshIndex) resolve(name string) string {
	if x.cfg == nil {
		return name
	}
	mn := machineName(name)
	return x.resolveName(mn, foldKey(mn))
}

// resolveName is resolve of a name whose machineName is mn, folded fold:
// the config is asked only when one of its Host lines has the name, once.
func (x *sshIndex) resolveName(mn, fold string) string {
	if !x.names[fold] {
		return mn // Resolve gives the name back
	}
	l, ok := x.lookups[mn]
	if !ok {
		hn, _, _, found := x.cfg.Lookup(mn)
		l = sshLookup{hostName: hn, found: found}
		x.lookups[mn] = l
	}
	if l.found && l.hostName != "" {
		return machineName(l.hostName)
	}
	return mn
}

// newNotesIndex files yours and the project's notes (each newest first)
// by what names them, newest first, yours first when two are as new.
func newNotesIndex(ssh *sshIndex, user, proj []*entry) *notesIndex {
	notes := make([]*entry, 0, len(user)+len(proj))
	for len(user) > 0 || len(proj) > 0 {
		if len(proj) == 0 || len(user) > 0 && !newer(*proj[0].note, *user[0].note) {
			notes, user = append(notes, user[0]), user[1:]
		} else {
			notes, proj = append(notes, proj[0]), proj[1:]
		}
	}
	ni := &notesIndex{ssh: ssh, notes: notes, noteBy: map[string][]int32{}, noteText: map[string][]int32{}, subjects: map[string][]int32{},
		weak: map[string]bool{}, machines: map[string]bool{}, noteMark: make([]uint32, len(notes))}
	for j, e := range notes {
		for k, m := range e.meta.machines {
			ni.noteBy[m] = addIndex(ni.noteBy[m], j)
			mm := e.meta.machineOf[k]
			if ssh.cfg != nil {
				if r := ssh.resolveName(mm.name, mm.fold); r != m {
					ni.noteBy[r] = addIndex(ni.noteBy[r], j)
				}
			}
			ni.machines[m] = true
			if !mm.strong {
				ni.weak[m] = true
			}
		}
		for w := range e.meta.strong {
			ni.noteText[w] = append(ni.noteText[w], int32(j))
		}
		if sub := e.meta.subject; e.meta.subjStrong {
			if end := e.meta.subjWord; end == 0 {
				ni.subjAny = append(ni.subjAny, int32(j)) // looked for in every message
			} else {
				ni.addSubject(sub[:end], j)
			}
		}
	}
	return ni
}

// addSubject files note j under its strong subject's first word w.
func (ni *notesIndex) addSubject(w string, j int) {
	ni.subjects[w] = append(ni.subjects[w], int32(j))
	ni.firstWords[w[0]] |= 1 << min(len(w), 63)
}

// newRecallIndex is the index of the notes' part ni and the machines.
func (c *recallCache) newRecallIndex(ni *notesIndex, hosts []*Host) *recallIndex {
	ix := &recallIndex{notesIndex: ni, c: c, hosts: hosts, known: make(map[string]bool, len(ni.weak)),
		hostAddr: map[string][]int32{}, hostCT: map[string][]int32{}, hostName: map[string][]int32{}, hostKey: map[string][]int32{},
		hostMark: make([]uint32, len(hosts))}
	facts := make(map[*Host]*hostFacts, len(hosts))
	for k, h := range hosts {
		f := c.hosts[h]
		if f == nil || !f.of(h) {
			f = factsOf(h)
		}
		facts[h] = f
		ix.hostAddr[h.Address] = addIndex(ix.hostAddr[h.Address], k)
		if h.CT != "" {
			ix.hostCT["ct"+h.CT] = addIndex(ix.hostCT["ct"+h.CT], k)
		}
		for _, n := range f.names {
			ix.hostName[n] = addIndex(ix.hostName[n], k)
		}
		ix.hostKey[f.keyFold] = addIndex(ix.hostKey[f.keyFold], k)
		for _, w := range f.weak {
			ix.known[w] = true
		}
	}
	c.hosts = facts // the machines of now only
	for w := range ni.weak {
		ix.known[w] = true
	}
	// An ssh alias of a machine memory knows: its HostName is a machine's
	// address or a note's machine, or it is a name a machine goes by.
	if aliases := ni.ssh.cfg.Aliases(); len(aliases) > 0 {
		names := map[string]bool{}
		for _, h := range hosts {
			for _, n := range facts[h].names {
				names[n] = true
			}
			if h.Key != "" {
				names[strings.ToLower(strings.TrimSpace(h.Key))] = true
			}
		}
		for _, a := range aliases {
			a = strings.ToLower(a)
			if r := ni.ssh.resolve(a); len(ix.hostAddr[r]) > 0 || ni.machines[r] || names[machineName(a)] || names[a] {
				ix.known[a] = true
			}
		}
	}
	return ix
}

// factsOf works out a machine's facts.
func factsOf(h *Host) *hostFacts {
	f := &hostFacts{address: h.Address, ct: h.CT, key: h.Key, aliases: append([]string(nil), h.Aliases...), names: h.names(), keyFold: foldKey(h.Key)}
	if !isStrong(h.Address) {
		f.weak = append(f.weak, machineName(h.Address))
	}
	for _, a := range h.Aliases {
		if reCTName.FindString(a) == "" {
			f.weak = append(f.weak, machineName(a))
		}
	}
	return f
}

// of reports facts worked out from h as it is now (Record adds aliases
// to a record before it writes it).
func (f *hostFacts) of(h *Host) bool {
	if f.address != h.Address || f.ct != h.CT || f.key != h.Key || len(f.aliases) != len(h.Aliases) {
		return false
	}
	for i, a := range h.Aliases {
		if f.aliases[i] != a {
			return false
		}
	}
	return true
}

// addIndex adds i to a list of places made in order, once.
func addIndex(list []int32, i int) []int32 {
	if n := len(list); n > 0 && list[n-1] == int32(i) {
		return list
	}
	return append(list, int32(i))
}

// resolve is a name as machines are compared through the ssh config.
func (ix *recallIndex) resolve(name string) string { return ix.ssh.resolve(name) }

// nextStamp is a new mark for markNotes and markHosts.
func (ix *recallIndex) nextStamp() uint32 {
	c := ix.c
	c.stamp++
	if c.stamp == 0 { // after 4 billion keys: no mark left from before
		for _, x := range c.byProject {
			clear(x.hostMark)
			if x.notesIndex != nil {
				clear(x.noteMark)
			}
		}
		c.stamp = 1
	}
	return c.stamp
}

// markNotes adds the notes of list that st has not marked yet, said
// named them.
func (ix *recallIndex) markNotes(out []named, st uint32, list []int32, said string) []named {
	for _, j := range list {
		if ix.noteMark[j] != st {
			ix.noteMark[j] = st
			out = append(out, named{j, said})
		}
	}
	return out
}

func (ix *recallIndex) markHosts(out []named, st uint32, list []int32, said string) []named {
	for _, j := range list {
		if ix.hostMark[j] != st {
			ix.hostMark[j] = st
			out = append(out, named{j, said})
		}
	}
	return out
}

// hostIs adds the machines name names (Host.Is: its key, or one of the
// names it goes by).
func (ix *recallIndex) hostIs(out []named, st uint32, name, said string) []named {
	mn := machineName(name)
	if mn == "" {
		return out
	}
	out = ix.markHosts(out, st, ix.hostKey[foldKey(strings.TrimSpace(name))], said)
	return ix.markHosts(out, st, ix.hostName[mn], said)
}

// foldKey is s with each character the smallest one it equals with case
// folded, so two strings are strings.EqualFold when their keys are the
// same.
func foldKey(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToUpper(s) // A is below a, and the Kelvin sign and ſ above both
	}
	var b strings.Builder
	for _, r := range s {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		b.WriteRune(least)
	}
	return b.String()
}

// The message's scan. It reads the message once, as msgKeys read it with
// five regular expressions, and gives the same keys in the same order:
// the addresses (msgKeys' reIPv4), the IPv6 addresses in brackets
// (reIPv6), the containers (reCT), user@name of a name memory knows
// (reUserHost) and the names memory knows said as words (reWord, of the
// message in lower case), each once, at most maxKeys; and the notes whose
// subject's first word it holds (as phraseWords read the words).

// The classes of a message's bytes.
const (
	cDigit  = 1 << iota // 0-9
	cAlnum              // 0-9 A-Z a-z
	cWord               // 0-9 A-Z a-z _, a word's character to \b
	cName               // 0-9 A-Z a-z . _ -, user@host's and a word's
	cPhrase             // 0-9 A-Z a-z _ and every byte past ASCII, a word's to phrase
	cIPv6               // 0-9 A-F a-f : .
)

var byteClass = func() (t [256]uint8) {
	for i := range t {
		c := byte(i)
		digit := '0' <= c && c <= '9'
		if digit {
			t[i] |= cDigit
		}
		if digit || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' {
			t[i] |= cAlnum | cWord | cName | cPhrase
		}
		switch {
		case c == '_':
			t[i] |= cWord | cName | cPhrase
		case c == '.' || c == '-':
			t[i] |= cName
		case c >= utf8.RuneSelf:
			t[i] |= cPhrase
		}
		if digit || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F' || c == ':' || c == '.' {
			t[i] |= cIPv6
		}
	}
	return t
}()

// foldsToASCII reports the characters past ASCII that a case-insensitive
// [a-z] takes: ſ (U+017F) and the Kelvin sign (U+212A).
func foldsToASCII(r rune) bool { return r == 0x17F || r == 0x212A }

// hostAlnum and hostChar are (?i)[a-z0-9] and (?i)[a-z0-9._-].
func hostAlnum(r rune) bool {
	return r < utf8.RuneSelf && byteClass[r]&cAlnum != 0 || foldsToASCII(r)
}

func hostChar(r rune) bool { return r < utf8.RuneSelf && byteClass[r]&cName != 0 || foldsToASCII(r) }

func runeAt(t string, i int) (rune, int) {
	if t[i] < utf8.RuneSelf {
		return rune(t[i]), 1
	}
	return utf8.DecodeRuneInString(t[i:])
}

// scanner is one read of a message.
type scanner struct {
	t     string
	ix    *recallIndex
	seen  map[string]bool
	keys  []key // the addresses, then the others when the read is done
	ip6   []key // the others, as found
	cts   []key
	users []key

	// Words (reWord's): each is taken when the next is read, for "log in".
	words   int         // how many were taken
	nearAt  []int       // which of them are near words
	knownAt []knownWord // the names memory knows among them
	tok     [2]wordTok
	cur     int  // tok[cur] is the word being read
	pending bool // tok[cur^1] waits for the next word

	subjects  []int32
	subjWords map[string]bool
	buf       []byte
}

// wordTok is a word of the message: where it is in the message and in the
// message in lower case, and itself in lower case without the dots,
// hyphens and underscores it ends with (trail of them).
type wordTok struct {
	start, end, lowStart, lowEnd int
	w                            []byte
	trail                        int
}

// knownWord is a word that is a name memory knows.
type knownWord struct {
	i       int
	w, said string
	afterAt bool // an email's host, or user@host's (read as that)
}

var login = []byte("login")

// scan reads a message: its keys, and the notes whose strong subject's
// first word it holds (some maybe twice).
func (ix *recallIndex) scan(t string) ([]key, []int32) {
	sc := &scanner{t: t, ix: ix, seen: map[string]bool{}}
	keysOn := true                              // till maxKeys addresses are found
	namesOn := len(ix.known) > 0                // user@name and words
	subjOn := len(ix.subjects) > 0              // subjects' first words
	ipPos, ip6Pos, ctPos, userPos := 0, 0, 0, 0 // where each expression's next match may start
	pStart, pASCII := -1, true                  // the phrase word being read
	wStart, wLow, wASCII := -1, 0, true         // the word being read
	low := 0                                    // where t[i] is in strings.ToLower(t)
	i := 0
	for i < len(t) && keysOn {
		c := t[i]
		cl := byteClass[c]
		r, size, lr := rune(c), 1, rune(c)
		if c >= utf8.RuneSelf {
			r, size = utf8.DecodeRuneInString(t[i:])
			lr = unicode.ToLower(r) // an invalid byte is U+FFFD, as strings.ToLower has it
		} else if 'A' <= c && c <= 'Z' {
			lr += 'a' - 'A'
		}
		if subjOn {
			if cl&cPhrase != 0 {
				if pStart < 0 {
					pStart, pASCII = i, true
				}
				pASCII = pASCII && c < utf8.RuneSelf
			} else if pStart >= 0 {
				sc.phraseWord(t[pStart:i], pASCII)
				pStart = -1
			}
		}
		switch {
		case cl&cDigit != 0:
			// reIPv4's (^|[^0-9.]): the start, or a character neither a
			// digit nor a dot that its last match did not take.
			if i == 0 || i > ipPos && byteClass[t[i-1]]&cDigit == 0 && t[i-1] != '.' {
				if ipEnd, end, ok := ipv4At(t, i); ok {
					ipPos = end
					if ip := net.ParseIP(t[i:ipEnd]); ip != nil && ip.To4() != nil {
						sc.keys = sc.add(sc.keys, key{said: t[i:ipEnd], name: t[i:ipEnd], kind: keyIP})
						keysOn = len(sc.keys) < maxKeys // the keys are these addresses
					}
				}
			}
		case c == '[':
			if i >= ip6Pos {
				if end, ok := ipv6At(t, i); ok {
					ip6Pos = end
					if in := t[i+1 : end-1]; net.ParseIP(in) != nil && strings.Count(in, ":") >= 2 {
						sc.ip6 = append(sc.ip6, key{said: t[i:end], name: strings.ToLower(in), kind: keyIP})
					}
				}
			}
		case c == '@':
			if namesOn && i > userPos {
				if start, host, end, ok := userHostAt(t, i, userPos); ok {
					userPos = end
					if h := strings.ToLower(strings.TrimRight(t[host:end], ".")); ix.known[h] {
						sc.users = append(sc.users, key{said: t[start:end], name: h, kind: keyName})
					}
				}
			}
		case c|0x20 == 'c' || c|0x20 == 'l' || c|0x20 == 'v' || c|0x20 == 'g':
			if i >= ctPos && (i == 0 || byteClass[t[i-1]]&cWord == 0) {
				if id, end, ok := ctAt(t, i); ok {
					ctPos = end
					sc.cts = append(sc.cts, key{said: t[i:end], name: "ct" + t[id:end], kind: keyCT})
				}
			}
		}
		if namesOn {
			// reWord, of the message in lower case.
			start := lr < utf8.RuneSelf && byteClass[lr]&cAlnum != 0 || lr == 0x17F
			switch {
			case wStart < 0:
				if start {
					wStart, wLow, wASCII = i, low, c < utf8.RuneSelf
				}
			case start || lr == '.' || lr == '_' || lr == '-':
				wASCII = wASCII && c < utf8.RuneSelf
			default:
				sc.word(wStart, i, wLow, low, wASCII)
				wStart = -1
			}
		}
		if c < utf8.RuneSelf {
			low++
		} else {
			low += utf8.RuneLen(lr)
		}
		i += size
	}
	if subjOn { // the rest of the message once maxKeys addresses are found: its words only
		for ; i < len(t); i++ {
			if c := t[i]; byteClass[c]&cPhrase != 0 {
				if pStart < 0 {
					pStart, pASCII = i, true
				}
				pASCII = pASCII && c < utf8.RuneSelf
			} else if pStart >= 0 {
				sc.phraseWord(t[pStart:i], pASCII)
				pStart = -1
			}
		}
		if pStart >= 0 {
			sc.phraseWord(t[pStart:], pASCII)
		}
	}
	if !keysOn {
		return sc.keys, sc.subjectsFound()
	}
	if wStart >= 0 {
		sc.word(wStart, len(t), wLow, low, wASCII)
	}
	sc.take(false)
	for _, list := range [][]key{sc.ip6, sc.cts, sc.users} {
		for _, k := range list {
			sc.keys = sc.add(sc.keys, k)
		}
	}
	for _, kw := range sc.knownAt {
		if kw.afterAt {
			continue // user@host was read above; a bare email's host too
		}
		if !strings.Contains(kw.w, ".") && Common(kw.w) && !nearAround(sc.nearAt, kw.i) {
			continue
		}
		sc.keys = sc.add(sc.keys, key{said: kw.said, name: kw.w, kind: keyName})
	}
	return sc.keys, sc.subjectsFound()
}

// add adds k to keys unless its name is there already or keys are full.
func (sc *scanner) add(keys []key, k key) []key {
	if k.name == "" || sc.seen[k.name] || len(keys) >= maxKeys {
		return keys
	}
	sc.seen[k.name] = true
	return append(keys, k)
}

func (sc *scanner) subjectsFound() []int32 {
	if len(sc.ix.subjAny) == 0 {
		return sc.subjects
	}
	return append(sc.subjects, sc.ix.subjAny...)
}

// phraseWord looks a word of the message (as phrase reads words) up among
// the strong subjects' first words.
func (sc *scanner) phraseWord(w string, ascii bool) {
	var list []int32
	if ascii {
		c := w[0]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if sc.ix.firstWords[c]&(1<<min(len(w), 63)) == 0 {
			return // no first word starts so and is so long
		}
		sc.buf = appendLower(sc.buf[:0], w)
		if list = sc.ix.subjects[string(sc.buf)]; len(list) == 0 || sc.subjWords[string(sc.buf)] {
			return
		}
		w = string(sc.buf)
	} else {
		w = strings.ToLower(w)
		if list = sc.ix.subjects[w]; len(list) == 0 || sc.subjWords[w] {
			return
		}
	}
	if sc.subjWords == nil {
		sc.subjWords = map[string]bool{}
	}
	sc.subjWords[w] = true
	sc.subjects = append(sc.subjects, list...)
}

// word reads a word (reWord's) of the message, t[start:end], at
// lowStart:lowEnd of the message in lower case; the word before it is
// taken now that the one after it is known.
func (sc *scanner) word(start, end, lowStart, lowEnd int, ascii bool) {
	w := &sc.tok[sc.cur]
	w.start, w.end, w.lowStart, w.lowEnd = start, end, lowStart, lowEnd
	if ascii {
		w.w = appendLower(w.w[:0], sc.t[start:end])
	} else {
		w.w = append(w.w[:0], strings.ToLower(sc.t[start:end])...)
	}
	in := len(w.w) >= 2 && w.w[0] == 'i' && w.w[1] == 'n'
	n := len(w.w)
	for n > 0 && (w.w[n-1] == '.' || w.w[n-1] == '-' || w.w[n-1] == '_') {
		n--
	}
	w.trail = len(w.w) - n
	w.w = w.w[:n]
	sc.take(in)
	sc.pending = true
	sc.cur ^= 1
}

// take takes the word waiting for the one after it: "log" before a word
// that starts with "in" is "login".
func (sc *scanner) take(nextIn bool) {
	if !sc.pending {
		return
	}
	sc.pending = false
	p := &sc.tok[sc.cur^1]
	i := sc.words
	sc.words++
	w := p.w
	if nextIn && string(w) == "log" {
		w = login
	}
	if near[string(w)] {
		sc.nearAt = append(sc.nearAt, i)
	}
	if !sc.ix.known[string(w)] {
		return
	}
	said := sc.t[p.start : p.end-p.trail]
	if p.lowStart == p.start && p.lowEnd-p.lowStart == p.end-p.start {
		said = sc.t[p.start : p.start+len(w)] // as msgKeys cut it ("log i" for "login")
	}
	sc.knownAt = append(sc.knownAt, knownWord{i: i, w: string(w), said: said, afterAt: p.start > 0 && sc.t[p.start-1] == '@'})
}

// nearAround reports a near word within three words of word i (at is in
// order).
func nearAround(at []int, i int) bool {
	k := sort.SearchInts(at, i-3)
	for ; k < len(at) && at[k] <= i+3; k++ {
		if at[k] != i {
			return true
		}
	}
	return false
}

// appendLower appends s (ASCII) in lower case.
func appendLower(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		b = append(b, c)
	}
	return b
}

// ipv4At reads the address reIPv4 finds at i, a run of digits after the
// start or after a character that is neither a digit nor a dot: four runs
// of one to three digits joined by dots, then the end, a character that
// is neither a digit nor a dot, or a dot and then the end or a character
// that is not a digit. ipEnd is the address's end, end the match's (what
// after it the expression takes).
func ipv4At(t string, i int) (ipEnd, end int, ok bool) {
	j := i
	for part := 0; part < 4; part++ {
		k := j
		for k < len(t) && k-j <= 3 && byteClass[t[k]]&cDigit != 0 {
			k++
		}
		if k == j || k-j > 3 {
			return 0, 0, false
		}
		j = k
		if part < 3 {
			if j >= len(t) || t[j] != '.' {
				return 0, 0, false
			}
			j++
		}
	}
	if j == len(t) {
		return j, j, true
	}
	if t[j] != '.' { // nor a digit: the run ended
		_, w := runeAt(t, j)
		return j, j + w, true
	}
	if j+1 == len(t) {
		return j, j + 1, true
	}
	if byteClass[t[j+1]]&cDigit != 0 {
		return 0, 0, false // 1.2.3.4.5
	}
	_, w := runeAt(t, j+1)
	return j, j + 1 + w, true
}

// ipv6At reads reIPv6's [address] at i (a "["): one hex digit, colon or
// dot or more, then "]".
func ipv6At(t string, i int) (end int, ok bool) {
	k := i + 1
	for k < len(t) && byteClass[t[k]]&cIPv6 != 0 {
		k++
	}
	if k == i+1 || k >= len(t) || t[k] != ']' {
		return 0, false
	}
	return k + 1, true
}

var ctWords = []string{"ct", "lxc", "vm", "container", "guest"}

// ctAt reads the container reCT finds at i (at a word's start): ct, lxc,
// vm, container or guest in any case, spaces, maybe a # and spaces, then
// 2 to 6 digits that no letter, digit or _ follows. id is where the
// digits start, end where they end.
func ctAt(t string, i int) (id, end int, ok bool) {
	j := -1
	for _, w := range ctWords {
		if j = foldPrefix(t, i, w); j >= 0 {
			break
		}
	}
	if j < 0 {
		return 0, 0, false
	}
	j = skipSpace(t, j)
	if j < len(t) && t[j] == '#' {
		j = skipSpace(t, j+1)
	}
	k := j
	for k < len(t) && byteClass[t[k]]&cDigit != 0 {
		k++
	}
	if n := k - j; n < 2 || n > 6 || k < len(t) && byteClass[t[k]]&cWord != 0 {
		return 0, 0, false
	}
	return j, k, true
}

// foldPrefix is where the word w (lower-case letters) ends in t at i, its
// letters in either case and an s also as ſ (as (?i) folds it); -1 when
// it is not there.
func foldPrefix(t string, i int, w string) int {
	for k := 0; k < len(w); k++ {
		switch {
		case i < len(t) && t[i]|0x20 == w[k]:
			i++
		case w[k] == 's' && strings.HasPrefix(t[i:], "ſ"):
			i += len("ſ")
		default:
			return -1
		}
	}
	return i
}

// skipSpace is where \s* (tab, newline, form feed, carriage return,
// space) ends from i.
func skipSpace(t string, i int) int {
	for i < len(t) && (t[i] == ' ' || t[i] == '\t' || t[i] == '\n' || t[i] == '\f' || t[i] == '\r') {
		i++
	}
	return i
}

// userHostAt reads the user@host reUserHost finds with its @ at a and its
// start at from or after: name characters from a word's edge on (\b) up
// to the @, then a host that starts with a letter or a digit and ends
// with the last one of its name characters. host is where the host
// starts.
func userHostAt(t string, a, from int) (start, host, end int, ok bool) {
	lo := a
	for lo > from {
		r, w := rune(t[lo-1]), 1
		if r >= utf8.RuneSelf {
			r, w = utf8.DecodeLastRuneInString(t[:lo])
		}
		if !hostChar(r) || lo-w < from {
			break
		}
		lo -= w
	}
	start = -1
	for p := lo; p < a; {
		before := p > 0 && byteClass[t[p-1]]&cWord != 0
		if before != (byteClass[t[p]]&cWord != 0) {
			start = p
			break
		}
		_, w := runeAt(t, p)
		p += w
	}
	if start < 0 || a+1 >= len(t) {
		return 0, 0, 0, false
	}
	host = a + 1
	r, w := runeAt(t, host)
	if !hostAlnum(r) {
		return 0, 0, 0, false
	}
	end = host + w
	for k := end; k < len(t); {
		r, w := runeAt(t, k)
		if !hostChar(r) {
			break
		}
		k += w
		if hostAlnum(r) {
			end = k
		}
	}
	return start, host, end, true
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
