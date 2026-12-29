package memory

import (
	"net"
	"regexp"
	"sort"
	"strings"
)

// The recall Kyro Code v0.1.81 shipped, kept as the reference the indexed
// recall (recall.go) must give the same hits as, in the same order
// (TestRecallSameAsReference). It is the old code as it was, with one
// change: it took the machines from a map, so machines last used in the
// same second came in a random order; here they come in sortHosts' order,
// as the indexed recall takes them.

var (
	refIPv4     = regexp.MustCompile(`(^|[^0-9.])((\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3}))($|[^0-9.]|\.($|[^0-9]))`)
	refIPv6     = regexp.MustCompile(`\[([0-9A-Fa-f:.]+)\]`)
	refUserHost = regexp.MustCompile(`(?i)\b[a-z0-9._-]+@([a-z0-9][a-z0-9._-]*[a-z0-9]|[a-z0-9])`)
	refWord     = regexp.MustCompile(`(?i)[a-z0-9][a-z0-9._-]*`)
)

// refMsgKeys is the old msgKeys.
func refMsgKeys(text string, known map[string]bool) []key {
	var out []key
	seen := map[string]bool{}
	add := func(said, name string, kind int) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, key{said: said, name: name, kind: kind})
	}
	for _, m := range refIPv4.FindAllStringSubmatch(text, -1) {
		if ip := net.ParseIP(m[2]); ip != nil && ip.To4() != nil {
			add(m[2], m[2], keyIP)
		}
	}
	for _, m := range refIPv6.FindAllStringSubmatch(text, -1) {
		if ip := net.ParseIP(m[1]); ip != nil && strings.Count(m[1], ":") >= 2 {
			add(m[0], strings.ToLower(m[1]), keyIP)
		}
	}
	for _, m := range reCT.FindAllStringSubmatch(text, -1) {
		add(m[0], "ct"+m[2], keyCT)
	}
	for _, m := range refUserHost.FindAllStringSubmatch(text, -1) {
		if h := strings.ToLower(strings.TrimRight(m[1], ".")); known[h] {
			add(m[0], h, keyName)
		}
	}
	low := strings.ToLower(text)
	words := refWord.FindAllStringIndex(low, -1)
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
			continue
		}
		if !strings.Contains(w, ".") && Common(w) && !refNearWord(list, i) {
			continue
		}
		add(text[words[i][0]:words[i][0]+len(w)], w, keyName)
	}
	if len(out) > maxKeys {
		out = out[:maxKeys]
	}
	return out
}

func refPhraseWords(low string) map[string]bool {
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

func refMayHold(words map[string]bool, sub string) bool {
	end := 0
	for end < len(sub) && wordChar(sub[end]) {
		end++
	}
	return end == 0 || words[sub[:end]]
}

func refNearWord(list []string, i int) bool {
	for j := max(0, i-3); j <= min(len(list)-1, i+3); j++ {
		if j != i && near[list[j]] {
			return true
		}
	}
	return false
}

func refResolver(cfg *SSHConfig) func(string) string {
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

func refAnySubject(notes []*entry, low string, words map[string]bool) bool {
	for _, e := range notes {
		if sub := e.meta.subject; sub != "" && refMayHold(words, sub) && strings.Contains(low, sub) {
			return true
		}
	}
	return false
}

func refNoteNamed(e *entry, k key, res func(string) string) bool {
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

func refHostNamed(h *Host, k key) bool {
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

// refRecall is the old Store.Recall.
func (s *Store) refRecall(text, project string, seen map[string]bool) []Hit {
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
	hostMap := s.hostsLocked()
	// The one change: the machines in sortHosts' order, not a map's.
	hosts := make([]*Host, 0, len(hostMap))
	for _, h := range hostMap {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		if !hosts[i].Last.Equal(hosts[j].Last) {
			return hosts[i].Last.After(hosts[j].Last)
		}
		return hosts[i].Key < hosts[j].Key
	})
	if len(notes) == 0 && len(hosts) == 0 {
		return nil
	}
	cfg := s.SSH()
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
	if aliases := cfg.Aliases(); len(aliases) > 0 {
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
	keys := refMsgKeys(text, known)
	low := strings.ToLower(text)
	words := refPhraseWords(low)
	if len(keys) == 0 && !refAnySubject(notes, low, words) {
		return nil
	}
	res := refResolver(cfg)
	for i := range keys {
		keys[i].resolved = res(keys[i].name)
	}
	var cands []candidate
	for _, e := range notes {
		n := e.note
		var why []string
		for _, k := range keys {
			if refNoteNamed(e, k, res) {
				why = append(why, k.said)
			}
		}
		if sub := e.meta.subject; sub != "" && refMayHold(words, sub) {
			if i := phrase(low, sub); i >= 0 && strongSubject(sub) {
				said := n.Subject
				if len(low) == len(text) {
					said = text[i : i+len(sub)]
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
			if refHostNamed(h, k) {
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
			return a.CT != ""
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
