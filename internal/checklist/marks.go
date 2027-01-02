package checklist

import (
	"regexp"
	"slices"
	"strings"
)

// Marks are the user's own changes to a list they saw, read from their
// answer to the plan box ("Change it"). Kyro applies them itself to the
// list it merges from the model's rewrite, so only an item the user named
// leaves the list, and "(you asked)" is said only of those.
type Marks struct {
	Remove []string `json:"remove,omitempty"` // IDs they took out
	Must   []string `json:"must,omitempty"`   // IDs they made must
	Nice   []string `json:"nice,omitempty"`   // IDs they made nice
	Add    []Item   `json:"add,omitempty"`    // their own items
}

// Empty reports marks that change nothing.
func (m Marks) Empty() bool {
	return len(m.Remove) == 0 && len(m.Must) == 0 && len(m.Nice) == 0 && len(m.Add) == 0
}

// Join adds later marks to earlier ones: a later mark of an ID wins.
func (m Marks) Join(n Marks) Marks {
	drop := func(list []string, ids ...[]string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(x string) bool {
			for _, l := range ids {
				if slices.ContainsFunc(l, func(y string) bool { return strings.EqualFold(x, y) }) {
					return true
				}
			}
			return false
		})
	}
	out := Marks{
		Remove: append(drop(m.Remove, n.Must, n.Nice), n.Remove...),
		Must:   append(drop(m.Must, n.Remove, n.Nice), n.Must...),
		Nice:   append(drop(m.Nice, n.Remove, n.Must), n.Nice...),
		Add:    append(slices.Clone(m.Add), n.Add...),
	}
	return out
}

var (
	// The terminal's editor writes its marks as these lines
	// (internal/tui/checklist.go, clEditor.answer).
	reMarkAdd = regexp.MustCompile(`(?im)^\s*[-*]\s*add\s*\(\s*(must|nice)[^)]*\)\s*:\s*(.+?)\s*$`)
	reMarkTok = regexp.MustCompile(`[A-Za-z][\w.-]*[A-Za-z0-9]|[A-Za-z]`)
	reMarkEnd = regexp.MustCompile(`[.!?]+(\s|$)|[;\n]+`) // never the dot in AUTH.hash
	// Verbs in the user's own words, after the phrases below are made one.
	markRemove = map[string]bool{"remove": true, "drop": true, "delete": true, "skip": true, "without": true, "cut": true, "exclude": true}
	markKeep   = map[string]bool{"keep": true, "retain": true}
	markTier   = map[string]bool{"make": true, "move": true, "mark": true, "set": true, "change": true}
	markWord   = strings.NewReplacer("leave out", "remove", "leave-out", "remove", "take out", "remove", "don't need", "remove", "do not need", "remove", "no need for", "remove", "get rid of", "remove", "not needed:", "remove")
)

// ParseMarks reads the user's marks from their answer: the terminal
// editor's lines ("- Remove: A1, B2", "- Make must: …", "- Make nice: …",
// "- Add (must, I ask for it): …") and the same in their own words (remove,
// drop or leave out, make … nice or must), naming IDs of the list they
// saw. An answer that names no ID of it ("Make the header blue") marks
// nothing.
func ParseMarks(answer string, shown *List) Marks {
	var m Marks
	if shown == nil {
		return m
	}
	known := func(tok string) string {
		if it := shown.Find(tok); it != nil {
			return it.ID
		}
		for _, lo := range shown.LeftOut {
			if strings.EqualFold(lo.ID, tok) {
				return lo.ID
			}
		}
		return ""
	}
	for _, a := range reMarkAdd.FindAllStringSubmatch(answer, -1) {
		text := strings.TrimSpace(a[2])
		if text != "" {
			m.Add = append(m.Add, Item{Text: cut(text, 200), Must: strings.EqualFold(a[1], "must"), Asked: true, Proof: ProofRun, From: "user", Rank: 2})
		}
	}
	rest := reMarkAdd.ReplaceAllString(answer, "")
	for _, sent := range reMarkEnd.Split(markWord.Replace(strings.ToLower(rest)), -1) {
		verb, tierAt := "", -1
		var tierIDs []string
		toks := reMarkTok.FindAllString(sent, -1)
		for i, tok := range toks {
			switch {
			case markRemove[tok]:
				verb = "remove"
			case markKeep[tok]:
				verb = "keep"
			case markTier[tok]:
				verb, tierAt, tierIDs = "tier", i, nil
			case verb == "tier" && (tok == "must" || tok == "required" || tok == "nice" || tok == "optional"):
				must := tok == "must" || tok == "required"
				if len(tierIDs) == 0 && i == tierAt+1 {
					verb = map[bool]string{true: "must", false: "nice"}[must] // "Make must: A, B"
					continue
				}
				for _, id := range tierIDs {
					if must {
						m.Must = append(m.Must, id)
					} else {
						m.Nice = append(m.Nice, id)
					}
				}
				verb, tierIDs = "", nil
			default:
				id := known(tok)
				if id == "" {
					continue
				}
				switch verb {
				case "remove":
					m.Remove = append(m.Remove, id)
				case "must":
					m.Must = append(m.Must, id)
				case "nice":
					m.Nice = append(m.Nice, id)
				case "tier":
					tierIDs = append(tierIDs, id)
				}
			}
		}
	}
	return m
}

// ApplyMarks applies the user's marks to l: an item they removed is left
// out "you asked", a tier they set stands, and each item of their own is
// added, asked (IDs U1, U2 …). It returns whether anything changed.
func ApplyMarks(l *List, m Marks) bool {
	if l == nil || m.Empty() {
		return false
	}
	changed := false
	for _, id := range m.Remove {
		i := slices.IndexFunc(l.Items, func(it Item) bool { return strings.EqualFold(it.ID, id) })
		if i < 0 {
			continue
		}
		id = l.Items[i].ID
		l.Items = slices.Delete(l.Items, i, i+1)
		l.LeftOut = slices.DeleteFunc(l.LeftOut, func(x Left) bool { return strings.EqualFold(x.ID, id) })
		l.LeftOut = append(l.LeftOut, Left{ID: id, Why: "you asked"})
		changed = true
	}
	for _, set := range []struct {
		ids  []string
		must bool
	}{{m.Must, true}, {m.Nice, false}} {
		for _, id := range set.ids {
			if it := l.Find(id); it != nil && it.Must != set.must {
				it.Must, changed = set.must, true
			}
		}
	}
	n := 0
	for _, a := range m.Add {
		if slices.ContainsFunc(l.Items, func(it Item) bool { return it.From == "user" && strings.EqualFold(it.Text, a.Text) }) {
			continue
		}
		for {
			n++
			if l.Find("U"+itoa(n)) == nil {
				break
			}
		}
		a.ID = "U" + itoa(n)
		l.Items = append(l.Items, a)
		changed = true
	}
	return changed
}
