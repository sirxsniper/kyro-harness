package memory

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Query is a search.
type Query struct {
	Text, Project, Kind string
	// Scope: "" for the user's notes and this project's, User or Project
	// for one of them, All for the user's and every project's.
	Scope Scope
	Limit int // 10 when 0
}

// Hit is a note or a machine a search or a recall found.
type Hit struct {
	Note  *Note
	Host  *Host
	Score float64
	Why   string
	// Ref is how the note is named (Ref: u-…, p-…, p:<slug>/<id>).
	Ref string
}

// Search finds notes and machines for the query, the best first and the
// newest first within a score: a word in a note's subject counts three
// times, a host it names three times, a tag twice, its text once (BM25
// over the notes searched), and an address or a container named exactly
// five more. Machines are found by their names, users, the projects they
// were used from and the commands run there. An empty query lists the
// newest. Another project's note (scope all) has a Ref of p:<slug>/<id>.
func (s *Store) Search(q Query) []Hit {
	if s == nil {
		return nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 10
	}
	cfg := s.SSH()
	s.mu.Lock()
	defer s.mu.Unlock()
	var dirs []string
	switch q.Scope {
	case User:
		dirs = []string{userDir}
	case Project:
		if validSlug(q.Project) {
			dirs = []string{q.Project}
		}
	case All:
		dirs = append([]string{userDir}, s.projectDirs()...)
	default:
		dirs = []string{userDir}
		if validSlug(q.Project) {
			dirs = append(dirs, q.Project)
		}
	}
	var notes []*entry
	for _, d := range dirs {
		for _, e := range s.notesIn(d) {
			if q.Kind == "" || e.note.Kind == q.Kind {
				notes = append(notes, e)
			}
		}
	}
	withHosts := q.Kind == "" || q.Kind == "host"
	var hosts []*Host
	if withHosts {
		for _, h := range s.hostsLocked() {
			hosts = append(hosts, h)
		}
	}
	terms := queryTerms(q.Text)
	var out []Hit
	if len(terms) == 0 {
		for _, e := range notes {
			c := cloneNote(*e.note)
			out = append(out, Hit{Note: &c, Ref: Ref(c, q.Project)})
		}
		for _, h := range hosts {
			c := cloneHost(*h)
			out = append(out, Hit{Host: &c})
		}
	} else {
		out = append(scoreNotes(notes, terms, q.Project, cfg), scoreHosts(hosts, terms, cfg)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if math.Abs(a.Score-b.Score) > 1e-9 {
			return a.Score > b.Score
		}
		return hitTime(a).After(hitTime(b))
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func hitTime(h Hit) time.Time {
	if h.Note != nil {
		return h.Note.When()
	}
	return h.Host.Last
}

// queryTerms are a query's words as notes are searched: lower case,
// containers as ctN, stop words out.
func queryTerms(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range tokens(text) {
		if len(w) < 2 || stop[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// scoreNotes are the notes the terms find, with their scores.
func scoreNotes(notes []*entry, terms []string, project string, cfg *SSHConfig) []Hit {
	if len(notes) == 0 {
		return nil
	}
	total := 0
	df := map[string]int{}
	for _, e := range notes {
		total += e.words().textLen
		for _, t := range terms {
			if hasTerm(e.words().textW, t) > 0 || hasTerm(e.words().subjW, t) > 0 {
				df[t]++
			}
		}
	}
	avg := float64(total) / float64(len(notes))
	if avg == 0 {
		avg = 1
	}
	const k1, b = 1.2, 0.75
	var out []Hit
	for _, e := range notes {
		score := 0.0
		matched := 0
		for _, t := range terms {
			idf := math.Log(1 + (float64(len(notes))-float64(df[t])+0.5)/(float64(df[t])+0.5))
			s := 0.0
			if hasTerm(e.words().subjW, t) > 0 {
				s += 3
			}
			for _, m := range e.meta.machines {
				if m == t || cfg.Same(m, t) {
					s += 3
					if isStrong(t) {
						s += 5
					}
					break
				}
			}
			if hasTerm(e.words().tagW, t) > 0 {
				s += 2
			}
			if tf := hasTerm(e.words().textW, t); tf > 0 {
				s += tf * (k1 + 1) / (tf + k1*(1-b+b*float64(e.words().textLen)/avg))
				if isStrong(t) && e.meta.strong[t] && s < 5 {
					s += 5
				}
			}
			if s > 0 {
				matched++
				score += s * max(idf, 0.1)
			}
		}
		if matched == 0 {
			continue
		}
		score *= float64(matched) / float64(len(terms)) // all the words before some of them
		c := cloneNote(*e.note)
		out = append(out, Hit{Note: &c, Score: score, Ref: Ref(c, project)})
	}
	return out
}

// hasTerm is how often a word set holds a term: the word itself, or (for a
// term of 4 characters or more) a word it starts at half.
func hasTerm(words map[string]int, t string) float64 {
	if n := words[t]; n > 0 {
		return float64(n)
	}
	if len(t) < 4 {
		return 0
	}
	n := 0.0
	for w, c := range words {
		if len(w) > len(t) && strings.HasPrefix(w, t) {
			n += float64(c) / 2
		}
	}
	return n
}

// scoreHosts are the machines the terms find, with their scores.
func scoreHosts(hosts []*Host, terms []string, cfg *SSHConfig) []Hit {
	var out []Hit
	for _, h := range hosts {
		names := map[string]int{}
		for _, n := range h.names() {
			names[n]++
			for _, w := range tokens(n) {
				names[w]++
			}
		}
		names[h.Address]++
		other := map[string]int{}
		for _, u := range h.Users {
			other[strings.ToLower(u)]++
		}
		for _, p := range h.Projects {
			for _, w := range tokens(projectName(p)) {
				other[w]++
			}
		}
		for _, a := range h.Activity {
			for _, c := range a.Commands {
				for _, w := range tokens(c) {
					other[w]++
				}
			}
		}
		score, matched := 0.0, 0
		for _, t := range terms {
			s := 0.0
			if names[t] > 0 || h.Is(t) || cfg.Resolve(t) != t && (h.Address == machineName(cfg.Resolve(t)) || h.Is(cfg.Resolve(t))) {
				s += 3
				if isStrong(t) {
					s += 5
				}
			}
			if tf := hasTerm(other, t); tf > 0 {
				s += min(tf, 3)
			}
			if s > 0 {
				matched++
				score += s
			}
		}
		if matched == 0 {
			continue
		}
		score *= float64(matched) / float64(len(terms))
		c := cloneHost(*h)
		out = append(out, Hit{Host: &c, Score: score})
	}
	return out
}

// SearchLine is one search hit's line: a note's whole text with its date,
// a machine with when it was used, from which projects and its last turns
// there.
func SearchLine(h Hit) string { return hitLine(h, true) }
