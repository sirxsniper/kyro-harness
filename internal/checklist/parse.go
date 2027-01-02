package checklist

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reHeading = regexp.MustCompile(`(?i)^#{2,3}\s*(the\s+)?check\s*list\b`)
	reAnyHead = regexp.MustCompile(`^#{1,3}\s`)
	reListRow = regexp.MustCompile(`^\s*([-*+]|\d+[.)])\s+`)
	// reItem reads an item line the way models write one: "- A1 [must,
	// asked, cmd] text", with a task box ("- [ ] A1 [...]"), the ID in bold
	// ("- **A1** [...]"), numbered ("1. A1 [...]") or with a colon after the
	// ID ("- A1: [...]").
	reItem  = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?(?:\*\*|__|` + "`" + `)?([A-Za-z][\w.-]{0,24}?)(?:\*\*|__|` + "`" + `)?\s*:?\s*\[([^\]]*)\]\s*:?\s*(.*)$`)
	reCode  = regexp.MustCompile("`([^`]+)`")
	reURL   = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `)\]]+`)
	reTagSp = regexp.MustCompile(`[,;/\s]+`)
	reLeft  = regexp.MustCompile(`(?i)\bleft[\s-]*out\b`)
)

// Parsed is a draft's Checklist section as Kyro reads it.
type Parsed struct {
	Heading    bool     // the plan has a Checklist heading
	Items      []Item   // From "model"
	LeftOut    []Left   // items marked [left out]
	Unreadable []string // list lines that are no item line
}

// Bad is why the draft cannot be used ("" when it can): no section, no
// items, or more than a third of its lines unreadable.
func (p *Parsed) Bad() string {
	switch {
	case p == nil || !p.Heading:
		return "no ## Checklist section"
	case len(p.Items) == 0 && len(p.LeftOut) == 0:
		if len(p.Unreadable) > 0 {
			return fmt.Sprintf("no line Kyro can read as an item (line 1: %q)", cut(p.Unreadable[0], 60))
		}
		return "no items"
	case len(p.Unreadable)*3 > len(p.Items)+len(p.LeftOut)+len(p.Unreadable):
		return fmt.Sprintf("%d lines unreadable (the first: %q)", len(p.Unreadable), cut(p.Unreadable[0], 60))
	}
	return ""
}

// Section is the plan's Checklist section: the lines after its heading up
// to the next heading of level 1 to 3 ("" and false when it has none).
func Section(plan string) (string, bool) {
	lines := strings.Split(plan, "\n")
	for i, l := range lines {
		if reHeading.MatchString(strings.TrimSpace(l)) {
			var out []string
			for _, m := range lines[i+1:] {
				if reAnyHead.MatchString(strings.TrimSpace(m)) {
					break
				}
				out = append(out, m)
			}
			return strings.Join(out, "\n"), true
		}
	}
	return "", false
}

// StripSection is the plan without its Checklist section: what a plan
// review judges, so adding the section does not start a review again.
func StripSection(plan string) string {
	lines := strings.Split(plan, "\n")
	var out []string
	skip := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case reHeading.MatchString(t):
			skip = true
			continue
		case skip && reAnyHead.MatchString(t):
			skip = false
		}
		if !skip {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// Parse reads a plan's Checklist section.
func Parse(plan string) *Parsed {
	sec, ok := Section(plan)
	p := &Parsed{Heading: ok}
	if !ok {
		return p
	}
	seen := map[string]int{}
	fence := false
	for _, l := range strings.Split(sec, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = !fence
			continue
		}
		if fence || !reListRow.MatchString(l) {
			continue
		}
		it, left, ok := ParseLine(l, "model")
		if !ok {
			p.Unreadable = append(p.Unreadable, t)
			continue
		}
		seen[strings.ToLower(it.ID)]++
		if n := seen[strings.ToLower(it.ID)]; n > 1 {
			it.ID = fmt.Sprintf("%s-%d", it.ID, n)
		}
		if left {
			p.LeftOut = append(p.LeftOut, Left{ID: it.ID, Why: it.Text})
			continue
		}
		p.Items = append(p.Items, it)
	}
	return p
}

// ParseLine reads one item line. left is set for a "[left out] why" line,
// whose Text is the why.
func ParseLine(line, from string) (it Item, left bool, ok bool) {
	m := reItem.FindStringSubmatch(line)
	if m == nil {
		return Item{}, false, false
	}
	it = Item{ID: m[1], From: from, Must: true}
	text := strings.TrimSpace(m[3])
	tags := strings.ToLower(m[2])
	if reLeft.MatchString(tags) {
		return Item{ID: m[1], Text: strings.Trim(text, " -–—:"), From: from}, true, true
	}
	proof := ""
	for _, tg := range reTagSp.Split(tags, -1) {
		switch tg {
		case "must":
			it.Must = true
		case "nice", "should", "optional":
			it.Must = false
		case "asked", "requested":
			it.Asked = true
		case "needed", "implied":
			it.Asked = false
		case ProofCmd, "test", "command":
			proof = ProofCmd
		case ProofRun, ProofShot, ProofCode, ProofUser:
			proof = tg
		case "pictures", "screenshot", "screenshots":
			proof = ProofShot
		case FlagBefore, FlagBoth, FlagSrc:
			it.addFlag(tg)
		case "source":
			it.addFlag(FlagSrc)
		}
	}
	out := text
	// Only an item proven by running takes a command: in a code, pictures
	// or user item the backticks name a file or a page ("hashed in
	// `src/auth.ts`"), which stays in its text.
	if c := reCode.FindStringSubmatch(text); c != nil && (proof == "" || proof == ProofCmd || proof == ProofRun) {
		it.Cmd = strings.TrimSpace(c[1])
		out = strings.Replace(out, c[0], "", 1)
	}
	for _, u := range reURL.FindAllString(out, -1) {
		it.Sources = appendNew(it.Sources, strings.TrimRight(u, ".,;:"))
	}
	// The outcome is the text without its command and addresses.
	out = reURL.ReplaceAllString(out, "")
	it.Text = strings.TrimSpace(strings.Trim(strings.TrimSpace(out), ":;,-–— "))
	if it.Text == "" {
		it.Text = text
	}
	switch {
	case proof != "":
		it.Proof = proof
	case it.Cmd != "":
		it.Proof = ProofCmd
	default:
		it.Proof = ProofRun
	}
	return it, false, true
}

func appendNew(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
