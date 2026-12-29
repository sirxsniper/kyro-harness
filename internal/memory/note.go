package memory

import (
	"strconv"
	"strings"
	"time"
)

// A note's file: front matter, then its text.
//
//	---
//	kind: host
//	subject: ct132 charades
//	hosts: 10.11.11.4, ct132, charades
//	tags: deploy, nginx
//	source: model
//	session: 2026-12-28T12-00-05
//	updated: 20261228-121530
//	previous: "the text an update replaced"
//	---
//	The charades page runs in LXC CT 132 (10.11.11.50) on Proxmox 10.11.11.4.
//
// A file with no front matter (a note an older Kyro saved) is the text of
// a note of kind note whose source is not known.

// noteKeys are the front matter's keys.
var noteKeys = map[string]bool{"kind": true, "subject": true, "hosts": true, "tags": true, "source": true, "session": true, "updated": true, "previous": true}

// formatNote is a note's file.
func formatNote(n Note) []byte {
	var b strings.Builder
	b.WriteString("---\n")
	field := func(k, v string) {
		if v = oneLine(v); v != "" {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	field("kind", n.Kind)
	field("subject", n.Subject)
	field("hosts", strings.Join(n.Hosts, ", "))
	field("tags", strings.Join(n.Tags, ", "))
	field("source", n.Source)
	field("session", n.Session)
	if !n.Updated.IsZero() {
		field("updated", n.Updated.Format(idLayout))
	}
	if n.Previous != "" {
		b.WriteString("previous: " + strconv.Quote(n.Previous) + "\n")
	}
	b.WriteString("---\n")
	b.WriteString(n.Text)
	b.WriteString("\n")
	return []byte(b.String())
}

// parseNote reads a note's file.
func parseNote(b []byte, id string, scope Scope, project string) Note {
	n := Note{ID: id, Scope: scope, Project: project, Kind: "note"}
	if t, err := time.ParseInLocation(idLayout, id[:min(len(id), 15)], time.Local); err == nil {
		n.Saved = t
	}
	text := strings.TrimPrefix(string(b), string(rune(0xFEFF)))
	head, body, ok := frontMatter(text)
	if !ok {
		n.Text = strings.TrimSpace(text)
		return n
	}
	n.Text = strings.TrimSpace(body)
	for _, line := range head {
		k, v, _ := strings.Cut(line, ":")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "kind":
			if validKind(strings.ToLower(v)) {
				n.Kind = strings.ToLower(v)
			}
		case "subject":
			n.Subject = v
		case "hosts":
			n.Hosts = splitList(v)
		case "tags":
			n.Tags = splitList(v)
		case "source":
			n.Source = v
		case "session":
			n.Session = v
		case "updated":
			if t, err := time.ParseInLocation(idLayout, v, time.Local); err == nil {
				n.Updated = t
			}
		case "previous":
			if u, err := strconv.Unquote(v); err == nil {
				n.Previous = u
			} else {
				n.Previous = v
			}
		}
	}
	return n
}

// frontMatter splits a file into its front matter's lines and the text
// after it; ok is false when it has none (each line of it must be one of
// noteKeys, so a plain note that starts with a rule stays whole). The text
// after it is left as it is, line ends and all.
func frontMatter(text string) (head []string, body string, ok bool) {
	line, rest, found := strings.Cut(text, "\n")
	if !found || strings.TrimRight(line, "\r") != "---" {
		return nil, "", false
	}
	for {
		line, after, more := strings.Cut(rest, "\n")
		l := strings.TrimRight(line, "\r")
		if l == "---" {
			return head, after, true
		}
		k, _, isField := strings.Cut(l, ":")
		if !isField || !noteKeys[strings.ToLower(strings.TrimSpace(k))] || !more {
			return nil, "", false
		}
		head = append(head, l)
		rest = after
	}
}

// splitList reads "a, b, c".
func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// noteMeta is what recall and search look at in a note, worked out once
// when it is read.
type noteMeta struct {
	subject  string          // its subject as subjects are compared
	machines []string        // its hosts as machines are compared (SameMachine)
	strong   map[string]bool // the addresses and containers its text names (ctN)
	// What recall's index (recall.go) needs of it.
	subjStrong bool          // strongSubject(subject): saying it brings the note up
	subjWord   int           // where the subject's first word ends (0: it starts with no word character)
	machineOf  []machineMeta // of each of machines
}

// machineMeta is one of a note's machines as recall's index files it.
type machineMeta struct {
	name   string // machineName of it: what the ssh config is asked
	fold   string // name with case folded (foldKey), to see whether a Host line has it
	strong bool   // an address or a container (isStrong)
}

// noteWords are a note's words, for a search: made the first time one
// looks (a recall never needs them), so a store of 2,000 notes holds no
// word counts it never reads.
type noteWords struct {
	subjW   map[string]int // the words of its subject
	tagW    map[string]int // the words of its tags
	textW   map[string]int // the words of its text, and how often
	textLen int
}

func metaOf(n Note) noteMeta {
	m := noteMeta{subject: normSubject(n.Subject)}
	for _, h := range n.Hosts {
		if k := machineName(h); k != "" {
			m.machines = append(m.machines, k)
			name := machineName(k)
			m.machineOf = append(m.machineOf, machineMeta{name: name, fold: foldKey(name), strong: isStrong(k)})
		}
	}
	m.subjStrong = strongSubject(m.subject)
	for m.subjWord < len(m.subject) && wordChar(m.subject[m.subjWord]) {
		m.subjWord++
	}
	for _, w := range tokens(n.Text) {
		if isStrong(w) {
			if m.strong == nil {
				m.strong = map[string]bool{}
			}
			m.strong[w] = true
		}
	}
	return m
}

func wordsOf(n Note) *noteWords {
	w := &noteWords{subjW: counts(n.Subject), tagW: counts(strings.Join(n.Tags, " ")), textW: map[string]int{}}
	for _, t := range tokens(n.Text) {
		w.textW[t]++
		w.textLen++
	}
	return w
}

// words are the entry's note's words, made once. Call with s.mu held.
func (e *entry) words() *noteWords {
	if e.wordsMade == nil {
		e.wordsMade = wordsOf(*e.note)
	}
	return e.wordsMade
}

// counts are a text's words and how often each comes.
func counts(text string) map[string]int {
	out := map[string]int{}
	for _, w := range tokens(text) {
		out[w]++
	}
	return out
}

// kindWords are the note kinds in words, as both apps show them (Kyro
// Desktop's Settings › Memory has the same).
var kindWords = map[string]string{"user": "About you", "host": "Machine", "project": "Project", "decision": "Decision",
	"command": "Command", "reference": "Reference", "note": "Note"}

// KindWord is a note's kind as a person reads it ("host" is "Machine").
func KindWord(kind string) string {
	if w, ok := kindWords[kind]; ok {
		return w
	}
	if kind == "" {
		return "Note"
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}
