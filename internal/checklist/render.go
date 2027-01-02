package checklist

import (
	"fmt"
	"strings"
)

// Mode is how a list is rendered.
type Mode int

const (
	Box   Mode = iota // the plan box: the list as the user approves it
	Full              // /checklist and workflow action status: every item with its status
	Block             // the lines Kyro ends a reply with
)

// ProofWord says how an item is proven, in a few words.
func ProofWord(it Item) string {
	w := ""
	switch it.Proof {
	case ProofCmd:
		w = "test"
	case ProofRun:
		w = "test or pictures after acting"
	case ProofShot:
		w = "pictures"
	case ProofCode:
		w = "file and line"
	case ProofUser:
		w = "for you to check"
	}
	if it.Has(FlagBoth) {
		w += ", wide and narrow"
	}
	if it.Has(FlagBefore) {
		w += ", before any change"
	}
	if it.Has(FlagSrc) {
		w += ", with the page read"
	}
	return w
}

// Render renders the list.
func (l *List) Render(m Mode) string {
	if l == nil {
		return ""
	}
	switch m {
	case Block:
		return l.block()
	case Full:
		return l.full()
	}
	return l.box()
}

func (l *List) box() string {
	var b strings.Builder
	c := l.Counts()
	head := "## Checklist (locked when you approve the plan)"
	if !l.LockedAt.IsZero() {
		head = "## Checklist (locked)"
	}
	b.WriteString(head + "\n")
	fmt.Fprintf(&b, "%d must · %d nice · %d left out\n", c.Must, c.Nice, c.LeftOut)
	group := func(title string, keep func(Item) bool) {
		first := true
		for _, it := range l.Items {
			if !it.Must || !keep(it) {
				continue
			}
			if first {
				b.WriteString(title + "\n")
				first = false
			}
			line := "- " + it.ID + "  " + it.Text + " · " + ProofWord(it)
			if it.Cmd != "" {
				line += ": `" + it.Cmd + "`"
			}
			if it.Why != "" {
				line += " (" + it.Why + ")"
			}
			b.WriteString(line + "\n")
		}
	}
	group("Asked", func(it Item) bool { return it.Asked })
	group("Needed", func(it Item) bool { return !it.Asked })
	var nice []string
	for _, it := range l.Items {
		if !it.Must {
			nice = append(nice, it.ID)
		}
	}
	if len(nice) > 0 {
		b.WriteString("Nice: " + strings.Join(nice, ", ") + "\n")
	}
	if len(l.LeftOut) > 0 {
		var lo []string
		for _, x := range l.LeftOut {
			lo = append(lo, x.ID+" ("+x.Why+")")
		}
		b.WriteString("Left out: " + strings.Join(lo, "; ") + "\n")
	}
	for _, n := range l.Notes {
		b.WriteString(n + "\n")
	}
	switch {
	case strings.HasPrefix(l.Reviewed, "not checked: "):
		b.WriteString("Not checked for what is missing: " + strings.TrimPrefix(l.Reviewed, "not checked: ") + ".\n")
	case l.Reviewed != "":
		b.WriteString("Checked for what is missing by " + l.Reviewed + ".\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func statusMark(s string) string {
	switch s {
	case Proven:
		return "[x]"
	case Stale:
		return "[~]"
	case Blocked:
		return "[!]"
	case Skipped:
		return "[-]"
	case ForYou:
		return "[?]"
	}
	return "[ ]"
}

func (l *List) full() string {
	var b strings.Builder
	c := l.Counts()
	fmt.Fprintf(&b, "Checklist (locked by %s): %d of %d must proven after the last change", orWord(l.By, "Kyro"), c.Proven, c.Must-c.ForYou)
	if c.ForYou > 0 {
		fmt.Fprintf(&b, ", %d for you to check", c.ForYou)
	}
	if c.Blocked > 0 {
		fmt.Fprintf(&b, ", %d blocked", c.Blocked)
	}
	b.WriteString(".\n")
	for _, it := range l.Items {
		tier := "must"
		if !it.Must {
			tier = "nice"
		}
		line := fmt.Sprintf("%s %s [%s, %s] %s", statusMark(it.Status), it.ID, tier, ProofWord(it), it.Text)
		if it.Cmd != "" {
			line += " `" + it.Cmd + "`"
		}
		switch {
		case it.Status == Proven && it.Evidence != "":
			line += " · proven: " + cut(it.Evidence, 80)
		case it.Status == Stale:
			line += " · changed since its proof"
		}
		if it.Why != "" {
			line += " · " + it.Why
		}
		b.WriteString(line + "\n")
	}
	if len(l.LeftOut) > 0 {
		var lo []string
		for _, x := range l.LeftOut {
			lo = append(lo, x.ID+" ("+x.Why+")")
		}
		b.WriteString("Left out: " + strings.Join(lo, "; ") + "\n")
	}
	if len(l.Unapplied) > 0 {
		b.WriteString("Proposed, not applied: " + strings.Join(l.Unapplied, "; ") + "\n")
	}
	if l.Audit != "" {
		b.WriteString("Audit: " + l.Audit + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func orWord(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// block is what Kyro ends a reply with while a list is active: its own
// count, never the model's.
func (l *List) block() string {
	c := l.Counts()
	// Items skipped with the user's OK are no longer counted.
	checkable := c.Must - c.ForYou - c.Skipped
	agreed := ""
	if l.Audit == "passed" {
		agreed = "; a fresh audit agreed"
	}
	var b strings.Builder
	switch {
	case c.Proven == checkable && c.ForYou == 0:
		fmt.Fprintf(&b, "Checklist (Kyro): all %d must items proven after the last change%s.", checkable, agreed)
	case c.Proven == checkable:
		fmt.Fprintf(&b, "Checklist (Kyro): the %d must items Kyro can check are proven after the last change%s; %d for you to check.", checkable, agreed, c.ForYou)
	default:
		fmt.Fprintf(&b, "Checklist (Kyro): %d of %d must items proven after the last change.", c.Proven, checkable)
		if c.ForYou > 0 {
			fmt.Fprintf(&b, " %d for you to check.", c.ForYou)
		}
	}
	var open, blocked, forYou, skipped, late, unresearched []string
	for _, it := range l.Items {
		if !it.Must {
			continue
		}
		switch it.Status {
		case Proven:
			if it.Late {
				late = append(late, it.ID)
			}
		case Blocked:
			blocked = append(blocked, it.ID+" ("+cut(it.Why, 60)+")")
		case Skipped:
			skipped = append(skipped, it.ID)
		case ForYou:
			forYou = append(forYou, it.ID)
		default:
			w := it.ID
			if it.Why != "" && it.Why != NotResearched {
				w += " (" + cut(it.Why, 60) + ")"
			}
			open = append(open, w)
		}
		if it.Why == NotResearched {
			unresearched = append(unresearched, it.ID)
		}
	}
	var second []string
	if len(open) > 0 {
		second = append(second, "Not proven: "+strings.Join(open, ", ")+".")
	}
	if len(blocked) > 0 {
		second = append(second, "Blocked: "+strings.Join(blocked, ", ")+".")
	}
	if len(forYou) > 0 {
		second = append(second, "For you to check: "+strings.Join(forYou, ", ")+".")
	}
	if len(skipped) > 0 {
		second = append(second, "Skipped with your OK: "+strings.Join(skipped, ", ")+".")
	}
	if len(late) > 0 {
		second = append(second, "Made after the first change: "+strings.Join(late, ", ")+".")
	}
	if len(unresearched) > 0 {
		second = append(second, "Not researched (no web here): "+strings.Join(unresearched, ", ")+".")
	}
	if len(second) > 0 {
		b.WriteString("\n" + strings.Join(second, " "))
	}
	var third []string
	for _, n := range l.Notes {
		if strings.HasPrefix(n, "Assumed: ") {
			third = append(third, n)
		}
	}
	if len(third) > 2 {
		third = append(third[:2], fmt.Sprintf("(%d more assumptions in /checklist)", len(third)-2))
	}
	if len(l.Unapplied) > 0 {
		third = append(third, "Proposed, not applied: "+strings.Join(l.Unapplied, "; ")+".")
	}
	if l.Audit != "" && l.Audit != "passed" {
		third = append(third, "Audit: "+l.Audit+".")
	}
	if len(third) > 0 {
		b.WriteString("\n" + strings.Join(third, " "))
	}
	return b.String()
}
