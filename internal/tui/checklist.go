package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// The locked checklist on the screen (docs/checklist.md): its part of the
// plan box, where the user marks changes item by item before approving;
// the sidebar section, the status bar chip and the pinned row while the
// work runs; /checklist; the proposal box; the card Kyro's own count ends
// a reply with. The screen never changes a list: it reads the copy the
// session gives and draws it. A change the user marks goes back as their
// answer to the plan box, and the plan comes back with the list as they
// want it.

// clNow is the session's list with each status as Kyro's gate counts it
// (nil: none).
func (m *model) clNow() *checklist.List {
	if m.fr.checklist != nil {
		return m.fr.checklist()
	}
	if m.a == nil {
		return nil
	}
	return m.a.State().Checklist()
}

// clShown is the list the sidebar, the status bar and the pinned row show:
// one whose build runs, or one done since the user last wrote.
func (m *model) clShown() *checklist.List {
	l := m.clNow()
	if l == nil || !l.Active {
		return nil
	}
	if !l.Done {
		m.fr.clDoneAt = time.Time{}
		return l
	}
	if m.fr.clDoneAt.IsZero() {
		m.fr.clDoneAt = time.Now()
	}
	if m.fr.clDoneAt.Before(m.sentAt) {
		return nil
	}
	return l
}

// clFigures are the must items proven and those Kyro can check: an item
// for the user is theirs to count.
func clFigures(c checklist.Counts) (done, total int) { return c.Proven, c.Must - c.ForYou }

// clAllProven reports a list whose every must item Kyro can check is
// proven.
func clAllProven(l *checklist.List) bool {
	done, total := clFigures(l.Counts())
	return total > 0 && done == total
}

// ---- while the work runs ------------------------------------------------------------

// sideChecklist is the sidebar's CHECKLIST section: the count, a bar, the
// item on now and the next two, and what is blocked or the user's.
func (m *model) sideChecklist(l *checklist.List, inner int) []string {
	c := l.Counts()
	done, total := clFigures(c)
	right := sDim.Render(fmt.Sprintf("%d/%d must", done, total))
	switch {
	case l.Done && clAllProven(l):
		right = sOK.Render("done")
	case c.Blocked > 0:
		right = sWarn.Render(fmt.Sprintf("%d/%d must", done, total))
	}
	lines := []string{spread(sAccent.Bold(true).Render("CHECKLIST"), right, inner)}
	lines = append(lines, progress(done, max(total, 1), inner))
	next := l.Next(3)
	for i, it := range next {
		mark, id := sFaint.Render("○"), sLight.Render(it.ID)
		if i == 0 {
			mark, id = sAccent.Bold(true).Render("›"), sWhite.Bold(true).Render(it.ID)
		}
		if it.Status == checklist.Stale {
			mark = sWarn.Render("~")
		}
		row := mark + " " + id
		if room := inner - 3 - cellWidth(it.ID); room >= 8 {
			row += " " + sDim.Render(truncate(plainText(it.Text), room))
		}
		lines = append(lines, row)
	}
	var rest []string
	if len(next) == 0 && done == total {
		word := "all proven"
		if l.Audit == "passed" {
			word += " · audit agreed"
		}
		rest = append(rest, sOK.Render(glyphOK+" "+word))
	}
	if n := c.Open + c.Stale - len(next); n > 0 {
		rest = append(rest, sFaint.Render(fmt.Sprintf("%d more", n)))
	}
	if c.Blocked > 0 {
		rest = append(rest, sWarn.Render(fmt.Sprintf("%d blocked", c.Blocked)))
	}
	if c.ForYou > 0 {
		rest = append(rest, sLight.Render(fmt.Sprintf("%d for you", c.ForYou)))
	}
	if len(rest) > 0 {
		lines = append(lines, strings.Join(rest, sFaint.Render(" · ")))
	}
	return lines
}

// checklistChip is the list on the status bar where no sidebar shows it
// ("" for none).
func (m *model) checklistChip() string {
	if m.sideW() > 0 {
		return ""
	}
	l := m.clShown()
	if l == nil {
		return ""
	}
	c := l.Counts()
	done, total := clFigures(c)
	switch {
	case l.Done && clAllProven(l):
		return chip("checklist done", cOK, cInfoBG)
	case c.Blocked > 0:
		return chip(fmt.Sprintf("checklist %d/%d · %d blocked", done, total, c.Blocked), cWarn, cWarnBG)
	}
	return chip(fmt.Sprintf("checklist %d/%d", done, total), cLight, cInfoBG)
}

// checklistRow is the list in the pinned panel where no sidebar shows it:
// its count and the item on now, in one row of inner cells ("" for none).
func (m *model) checklistRow(inner int) string {
	if m.sideW() > 0 {
		return ""
	}
	l := m.clShown()
	if l == nil || l.Done {
		return ""
	}
	c := l.Counts()
	done, total := clFigures(c)
	row := sAccent.Bold(true).Render("CHECKLIST") + "  " + progress(done, max(total, 1), 12) + "  " + sWhite.Render(fmt.Sprint(done)) + sDim.Render(fmt.Sprintf(" of %d must", total))
	if c.Blocked > 0 {
		row += sWarn.Render(fmt.Sprintf(" · %d blocked", c.Blocked))
	}
	if next := l.Next(1); len(next) > 0 {
		row += sDim.Render(" · next ") + sWhite.Bold(true).Render(next[0].ID)
		if room := inner - cellWidth(row) - 1; room >= 8 {
			row += " " + sDim.Render(truncate(plainText(next[0].Text), room))
		}
	}
	return truncate(row, inner)
}

// ---- /checklist ---------------------------------------------------------------------

// cmdChecklist is /checklist: the whole list, or off to drop it.
func (m *model) cmdChecklist(args string) tea.Cmd {
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "", "status", "show":
		l := m.clNow()
		if l == nil {
			return m.say("No checklist here. For a big build, setup or fix Kyro makes one by itself and shows it with the plan.", "info")
		}
		var gap tea.Cmd
		if !m.lastBlank {
			gap = m.emit(static("")) // a block of its own
		}
		return tea.Sequence(gap, m.emit(checklistBlock(l)))
	case "off", "drop":
		if !m.a.State().DropChecklist("you dropped it with /checklist off") {
			return m.say("No checklist to drop.", "info")
		}
		m.sideAt, m.statusAt = time.Time{}, time.Time{}
		return m.say("Checklist dropped: Kyro no longer holds this work to it. Settings › Locked checklist for big tasks stops new ones.", "ok")
	}
	return m.say("/checklist shows the locked list; /checklist off drops it.", "warn")
}

// clMark is an item's status mark.
func clMark(status string) string {
	switch status {
	case checklist.Proven:
		return sOK.Render(glyphOK)
	case checklist.Stale:
		return sWarn.Render("~")
	case checklist.Blocked:
		return sWarn.Render("!")
	case checklist.Skipped:
		return sFaint.Render("–")
	case checklist.ForYou:
		return sLight.Render("?")
	}
	return sFaint.Render("○")
}

// clDetail is what an item's second row says: how it is proven, its
// command, and where it stands.
func clDetail(it checklist.Item) string {
	parts := []string{sDim.Render(checklist.ProofWord(it))}
	if it.Cmd != "" {
		parts = append(parts, sCode.Render(firstRow(it.Cmd)))
	}
	switch it.Status {
	case checklist.Proven:
		if it.Evidence != "" {
			parts = append(parts, sOK.Render("proven: ")+sDim.Render(truncate(plainText(it.Evidence), 80)))
		} else {
			parts = append(parts, sOK.Render("proven"))
		}
	case checklist.Stale:
		parts = append(parts, sWarn.Render("changed since its proof"))
	case checklist.Blocked:
		parts = append(parts, sWarn.Render("blocked"))
	case checklist.Skipped:
		parts = append(parts, sFaint.Render("skipped with your OK"))
	case checklist.ForYou:
		if it.Proof != checklist.ProofUser { // else its proof says so
			parts = append(parts, sLight.Render("for you to check"))
		}
	}
	if it.Why != "" {
		parts = append(parts, sWarn.Render(plainText(it.Why)))
	}
	if n := len(it.Sources); n > 0 {
		parts = append(parts, sDim.Render(plural1(n, "page read", "pages read")))
	}
	return strings.Join(parts, sFaint.Render(" · "))
}

// firstRow is a command's first line, with a mark when there is more.
func firstRow(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i]) + " …"
	}
	return s
}

// clIDWidth is the ID column: the longest ID, at most 18 cells.
func clIDWidth(ids []string) int {
	w := 0
	for _, id := range ids {
		w = max(w, cellWidth(id))
	}
	return min(w, 18)
}

// clRows writes an item: lead (its mark and ID, lw cells), its text at the
// column after it, and detail under the text. Below 64 columns the text
// goes under the ID, so it keeps the room.
func clRows(b *strings.Builder, lead string, lw int, text, detail string, w int) {
	col := lw + 2
	if w < 64 {
		b.WriteString(strings.TrimRight(lead, " ") + "\n")
		col = 6
		lead = strings.Repeat(" ", col)
	} else {
		lead += "  "
	}
	hangRows(b, lead, col, plainText(text), w, func(s string) string { return sWhite.Render(s) })
	if detail != "" {
		for _, l := range wrapHang(detail, max(w-col-1, 10), 0) {
			b.WriteString(strings.Repeat(" ", col) + l + "\n")
		}
	}
}

// clPad pads s to n cells.
func clPad(s string, n int) string { return s + strings.Repeat(" ", max(n-cellWidth(s), 0)) }

// clLabelRows writes a labelled row: the label in its column, the words
// going on under themselves.
func clLabelRows(b *strings.Builder, label string, paint func(string) string, words string, w int) {
	const col = 14
	hangRows(b, "  "+paint(clPad(label, col-2)), col, words, w, func(s string) string { return sLight.Render(s) })
}

// checklistBlock is /checklist: the count, a bar, every must item with its
// status, how it is proven and what proved it, then the nice items, what
// was left out, the proposals that did not apply and the audit. The list
// is as it was when asked: a redraw shows the same.
func checklistBlock(l *checklist.List) block {
	l = l.Clone()
	return func(w int) string {
		var b strings.Builder
		c := l.Counts()
		done, total := clFigures(c)
		by := "locked by " + orWord(l.By, "Kyro")
		if l.LockedAt.IsZero() {
			by = "not locked yet"
		}
		for _, r := range wrapHang(sAccent.Bold(true).Render("CHECKLIST")+sDim.Render(" · "+by), max(w-3, 10), 0) {
			b.WriteString("  " + r + "\n")
		}
		sum := styleWords(fmt.Sprintf("%d of %d must proven after the last change", done, total), sWhite)
		if c.Blocked > 0 {
			sum += styleWords(fmt.Sprintf(" · %d blocked", c.Blocked), sWarn)
		}
		if c.ForYou > 0 {
			sum += styleWords(fmt.Sprintf(" · %d for you to check", c.ForYou), sLight)
		}
		if c.Stale > 0 {
			sum += styleWords(fmt.Sprintf(" · %d changed since proven", c.Stale), sWarn)
		}
		for _, r := range wrapHang(sum, max(w-3, 10), 0) {
			b.WriteString("  " + r + "\n")
		}
		b.WriteString("  " + progress(done, max(total, 1), max(min(w-6, 48), 10)) + "\n")
		var ids, nice []string
		for _, it := range l.Items {
			if it.Must {
				ids = append(ids, it.ID)
			} else {
				nice = append(nice, clMark(it.Status)+" "+it.ID)
			}
		}
		idW := clIDWidth(ids)
		for _, it := range l.Items {
			if !it.Must {
				continue
			}
			clRows(&b, "  "+clMark(it.Status)+" "+sBold.Render(clPad(it.ID, idW)), 4+max(idW, cellWidth(it.ID)), it.Text, clDetail(it), w)
		}
		if len(nice) > 0 {
			clLabelRows(&b, "Nice", func(s string) string { return sDim.Render(s) }, strings.Join(nice, ", "), w)
		}
		if len(l.LeftOut) > 0 {
			var lo []string
			for _, x := range l.LeftOut {
				lo = append(lo, x.ID+" ("+x.Why+")")
			}
			clLabelRows(&b, "Left out", func(s string) string { return sDim.Render(s) }, strings.Join(lo, "; "), w)
		}
		if len(l.Unapplied) > 0 {
			clLabelRows(&b, "Not applied", func(s string) string { return sWarn.Render(s) }, strings.Join(l.Unapplied, "; "), w)
		}
		if l.Audit != "" {
			paint := func(s string) string { return sWarn.Render(s) }
			if l.Audit == "passed" {
				paint = func(s string) string { return sOK.Render(s) }
			}
			clLabelRows(&b, "Audit", paint, l.Audit, w)
		}
		for _, n := range l.Notes {
			clLabelRows(&b, "Note", func(s string) string { return sDim.Render(s) }, n, w)
		}
		for _, r := range wrapHang(styleWords("Only a change you approve alters the list · /checklist off drops it", sFaint), max(w-3, 10), 0) {
			b.WriteString("  " + r + "\n")
		}
		return strings.TrimRight(b.String(), "\n")
	}
}

func orWord(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---- the plan box -------------------------------------------------------------------

// clBoxHead starts the checklist part of a plan shown for approval
// (checklist.Box, put after the plan by the approval).
const clBoxHead = "## Checklist (locked"

// clBox is the checklist part of a plan shown for approval, read back from
// checklist.Render(checklist.Box).
type clBox struct {
	Locked   bool // locked already: only a proposal changes it
	Counts   string
	Items    []clBoxItem // the must items, in order
	Nice     []string    // the nice items' IDs
	LeftOut  []string    // "ID (why)"
	Notes    []string
	Reviewed string
}

type clBoxItem struct {
	ID, Text, Proof, Cmd, Why string
	Asked                     bool
}

var reClCounts = regexp.MustCompile(`^\d+ must · \d+ nice · \d+ left out$`)

// clProofWords begin each of checklist.ProofWord's words, the longest first.
var clProofWords = []string{"test or pictures after acting", "for you to check", "file and line", "pictures", "test"}

// splitClBox parts a plan shown for approval from its checklist. A box
// this screen cannot read (no items) is left in the plan, drawn as
// written.
func splitClBox(doc string) (string, *clBox) {
	start := strings.LastIndex(doc, "\n"+clBoxHead) + 1
	if start == 0 && !strings.HasPrefix(doc, clBoxHead) {
		return doc, nil
	}
	lines := strings.Split(strings.TrimRight(doc[start:], "\n"), "\n")
	b := &clBox{Locked: strings.TrimSpace(lines[0]) == "## Checklist (locked)"}
	group := ""
	for _, ln := range lines[1:] {
		ln = strings.TrimRight(ln, " \r")
		switch {
		case ln == "":
		case b.Counts == "" && reClCounts.MatchString(ln):
			b.Counts = ln
		case ln == "Asked" || ln == "Needed":
			group = ln
		case strings.HasPrefix(ln, "- "):
			it := parseClBoxItem(ln)
			it.Asked = group == "Asked"
			b.Items = append(b.Items, it)
		case strings.HasPrefix(ln, "Nice: "):
			for _, id := range strings.Split(strings.TrimPrefix(ln, "Nice: "), ", ") {
				if id = strings.TrimSpace(id); id != "" {
					b.Nice = append(b.Nice, id)
				}
			}
		case strings.HasPrefix(ln, "Left out: "):
			b.LeftOut = strings.Split(strings.TrimPrefix(ln, "Left out: "), "; ")
		case strings.HasPrefix(ln, "Checked for what is missing by "):
			b.Reviewed = strings.TrimSuffix(strings.TrimPrefix(ln, "Checked for what is missing by "), ".")
		default:
			b.Notes = append(b.Notes, ln)
		}
	}
	if len(b.Items) == 0 && len(b.Nice) == 0 {
		return doc, nil
	}
	return strings.TrimRight(doc[:start], "\n"), b
}

// parseClBoxItem reads "- ID  Text · proof word: `cmd` (why)".
func parseClBoxItem(line string) clBoxItem {
	s := strings.TrimPrefix(line, "- ")
	id, rest, ok := strings.Cut(s, "  ")
	if !ok {
		id, rest, _ = strings.Cut(s, " ")
	}
	it := clBoxItem{ID: strings.TrimSpace(id)}
	at := -1 // the " · " before the proof: the last one a proof word follows
	for i := strings.LastIndex(rest, " · "); i >= 0 && at < 0; i = strings.LastIndex(rest[:i], " · ") {
		for _, w := range clProofWords {
			if strings.HasPrefix(rest[i+len(" · "):], w) {
				at = i
				break
			}
		}
	}
	if at < 0 {
		it.Text = strings.TrimSpace(rest)
		return it
	}
	it.Text = strings.TrimSpace(rest[:at])
	tail, why := rest[at+len(" · "):], ""
	if i := strings.Index(tail, ": `"); i >= 0 {
		it.Proof = tail[:i]
		after := tail[i+len(": `"):]
		if j := strings.LastIndex(after, "`"); j >= 0 {
			it.Cmd, why = after[:j], after[j+1:]
		} else {
			it.Cmd = after
		}
	} else if i := strings.Index(tail, " ("); i >= 0 {
		it.Proof, why = tail[:i], tail[i:]
	} else {
		it.Proof = tail
	}
	if why = strings.TrimSpace(why); strings.HasPrefix(why, "(") && strings.HasSuffix(why, ")") {
		it.Why = why[1 : len(why)-1]
	}
	return it
}

// renderClBox draws the checklist part of a plan box: grouped into what
// was asked, what the work needs, the nice ones in a row, what was left
// out, and Kyro's notes.
func renderClBox(bx *clBox, w int) string {
	var b strings.Builder
	head := "locked when you approve the plan"
	if bx.Locked {
		head = "locked: only a change you approve alters it"
	}
	for _, l := range wrapHang(sAccent.Bold(true).Render("CHECKLIST")+" "+styleWords("· "+head, sDim), max(w-1, 10), 0) {
		b.WriteString(l + "\n")
	}
	if bx.Counts != "" {
		b.WriteString(sWhite.Render(bx.Counts) + "\n")
	}
	var ids []string
	for _, it := range bx.Items {
		ids = append(ids, it.ID)
	}
	idW := clIDWidth(ids)
	for _, asked := range []bool{true, false} {
		title := map[bool]string{true: "ASKED", false: "NEEDED"}[asked]
		first := true
		for _, it := range bx.Items {
			if it.Asked != asked {
				continue
			}
			if first {
				b.WriteString(sDim.Bold(true).Render(title) + "\n")
				first = false
			}
			detail := sDim.Render(it.Proof)
			if it.Cmd != "" {
				detail += sFaint.Render(" · ") + sCode.Render(firstRow(it.Cmd))
			}
			if it.Why != "" {
				detail += sFaint.Render(" · ") + sWarn.Render(it.Why)
			}
			clRows(&b, "  "+sBold.Render(clPad(it.ID, idW)), 2+max(idW, cellWidth(it.ID)), it.Text, detail, w)
		}
	}
	// The rows below start at the text's column of the rows above: two
	// spaces, the label and a space.
	row := func(label string, paint func(string) string, words string) {
		hangRows(&b, paint(clPad(label, 10)), 10, words, w, func(s string) string { return sLight.Render(s) })
	}
	if len(bx.Nice) > 0 {
		row("NICE", func(s string) string { return sDim.Bold(true).Render(s) }, strings.Join(bx.Nice, ", "))
	}
	if len(bx.LeftOut) > 0 {
		row("LEFT OUT", func(s string) string { return sDim.Bold(true).Render(s) }, strings.Join(bx.LeftOut, "; "))
	}
	for _, n := range bx.Notes {
		for _, l := range wrapLine(plainText(n), max(w-1, 10)) {
			b.WriteString(sDim.Render(l) + "\n")
		}
	}
	if bx.Reviewed != "" {
		for _, l := range wrapLine("Checked for what is missing by "+bx.Reviewed+".", max(w-1, 10)) {
			b.WriteString(sFaint.Render(l) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderShownChecklist draws a document shown before a question when it
// is the checklist's: a plan with its checklist, or a proposal to change a
// locked one. ok false: the document is none of these.
func renderShownChecklist(title, text string, w int) (string, bool) {
	switch title {
	case "Plan":
		plan, bx := splitClBox(text)
		if bx == nil {
			return "", false
		}
		body := renderClBox(bx, w)
		if strings.TrimSpace(plan) != "" {
			body = strings.TrimRight(renderDoc(plan, w), "\n") + "\n\n" + body
		}
		return body, true
	case "Checklist":
		var b strings.Builder
		said := false
		for _, ln := range strings.Split(text, "\n") {
			label, rest, ok := strings.Cut(ln, ": ")
			switch {
			case ok && label == "Now":
				hangRows(&b, sDim.Render(clPad("Now", 10)), 10, rest, w, func(s string) string { return sDim.Render(s) })
				said = true
			case ok && label == "Proposed":
				hangRows(&b, sOK.Bold(true).Render(clPad("Proposed", 10)), 10, rest, w, func(s string) string { return sWhite.Bold(true).Render(s) })
				said = true
			default:
				hangRows(&b, "", 0, ln, w, nil)
			}
		}
		return strings.TrimRight(b.String(), "\n"), said
	}
	return "", false
}

// ---- marking changes in the plan box ----------------------------------------------------

// clEditor is the plan box's checklist, open for the user to mark changes
// before they approve: an item removed or kept, moved between must and
// nice, or one of their own added. Their marks go back as their answer
// (Change it), and the plan comes back with the list as they want it.
type clEditor struct {
	box    *clBox
	open   bool
	cur    int // the row the cursor is on, in rows()
	top    int // the first row shown
	gone   map[string]bool
	flip   map[string]bool // moved between must and nice
	added  []clAdded
	adding bool
	field  textinput.Model
}

type clAdded struct {
	text string
	nice bool
}

// clRow is one row of the editor: an item of the box (must or nice), or
// one the user added.
type clRow struct {
	id    string // "" for one the user added
	text  string
	must  bool // as drawn now
	asked bool
	added int // its index in added, for one the user added
}

// newClEditor reads the plan box's checklist; nil when there is none the
// user can change here (none, or one locked already).
func newClEditor(show string) *clEditor {
	_, bx := splitClBox(show)
	if bx == nil || bx.Locked {
		return nil
	}
	f := textinput.New()
	f.Placeholder = "what must be true when the work is done"
	f.Prompt = ""
	f.CharLimit = 300
	return &clEditor{box: bx, gone: map[string]bool{}, flip: map[string]bool{}, field: f}
}

func (e *clEditor) rows() []clRow {
	var out []clRow
	for _, asked := range []bool{true, false} {
		for _, it := range e.box.Items {
			if it.Asked == asked {
				out = append(out, clRow{id: it.ID, text: it.Text, must: !e.flip[it.ID], asked: it.Asked})
			}
		}
	}
	for _, id := range e.box.Nice {
		out = append(out, clRow{id: id, must: e.flip[id]})
	}
	for i, a := range e.added {
		out = append(out, clRow{text: a.text, must: !a.nice, asked: true, added: i})
	}
	return out
}

// changes is how many marks the user made.
func (e *clEditor) changes() int {
	n := len(e.added)
	for _, v := range e.gone {
		if v {
			n++
		}
	}
	for _, v := range e.flip {
		if v {
			n++
		}
	}
	return n
}

// answer is the user's marks in words, as their answer to the plan box.
func (e *clEditor) answer() string {
	var gone, toMust, toNice []string
	for _, r := range e.rows() {
		switch {
		case r.id == "":
		case e.gone[r.id]:
			gone = append(gone, r.id)
		case e.flip[r.id] && r.must:
			toMust = append(toMust, r.id)
		case e.flip[r.id]:
			toNice = append(toNice, r.id)
		}
	}
	lines := []string{"Change the checklist as I marked it, then show me the plan again with it:"}
	if len(gone) > 0 {
		lines = append(lines, "- Remove: "+strings.Join(gone, ", "))
	}
	if len(toMust) > 0 {
		lines = append(lines, "- Make must: "+strings.Join(toMust, ", "))
	}
	if len(toNice) > 0 {
		lines = append(lines, "- Make nice: "+strings.Join(toNice, ", "))
	}
	for _, a := range e.added {
		tier := "must"
		if a.nice {
			tier = "nice"
		}
		lines = append(lines, "- Add ("+tier+", I ask for it): "+a.text)
	}
	return strings.Join(lines, "\n")
}

// summary says the marks in a few words ("" for none).
func (e *clEditor) summary() string {
	var gone, flip int
	for _, v := range e.gone {
		if v {
			gone++
		}
	}
	for _, v := range e.flip {
		if v {
			flip++
		}
	}
	var parts []string
	if gone > 0 {
		parts = append(parts, fmt.Sprintf("%d removed", gone))
	}
	if flip > 0 {
		parts = append(parts, fmt.Sprintf("%d moved", flip))
	}
	if n := len(e.added); n > 0 {
		parts = append(parts, fmt.Sprintf("%d added", n))
	}
	return strings.Join(parts, " · ")
}

// keyChecklist is a key in the plan box while its checklist is open: it
// moves, marks, adds, sends the marks as the answer, or goes back to the
// choices with the marks kept.
func (m *model) keyChecklist(msg tea.KeyMsg) tea.Cmd {
	e := m.ask.cl
	if !e.open { // c, from the choices
		e.open = true
		return nil
	}
	if e.adding {
		switch msg.Type {
		case tea.KeyEnter:
			if t := strings.Join(strings.Fields(e.field.Value()), " "); t != "" {
				e.added = append(e.added, clAdded{text: t})
				e.cur = len(e.rows()) - 1
			}
			e.adding = false
			e.field.SetValue("")
			e.field.Blur()
			return nil
		case tea.KeyEsc:
			e.adding = false
			e.field.SetValue("")
			e.field.Blur()
			return nil
		}
		var cmd tea.Cmd
		e.field, cmd = e.field.Update(msg)
		return cmd
	}
	rows := e.rows()
	switch msg.String() {
	case "up", "k":
		e.cur = stopAt(e.cur-1, len(rows))
	case "down", "j":
		e.cur = stopAt(e.cur+1, len(rows))
	case " ", "x", "delete", "backspace":
		if e.cur < len(rows) {
			r := rows[e.cur]
			if r.id == "" {
				e.added = append(e.added[:r.added], e.added[r.added+1:]...)
				e.cur = min(e.cur, max(len(e.rows())-1, 0))
			} else {
				e.gone[r.id] = !e.gone[r.id]
				delete(e.flip, r.id) // removed: its tier is moot
			}
		}
	case "t", "m":
		if e.cur < len(rows) {
			r := rows[e.cur]
			if r.id == "" {
				e.added[r.added].nice = !e.added[r.added].nice
			} else if !e.gone[r.id] {
				e.flip[r.id] = !e.flip[r.id]
			}
		}
	case "a", "+":
		e.adding = true
		return e.field.Focus()
	case "enter":
		if e.changes() > 0 {
			return m.answerAsk(e.answer())
		}
		e.open = false
	case "esc":
		e.open = false
	}
	return nil
}

// clEditBox is the plan box while its checklist is open: each item on a
// row of its own with its tier, the user's marks, the field to add one,
// and the keys.
func (m *model) clEditBox() string {
	e := m.ask.cl
	w := max(m.width-4, 36)
	room := w - 4
	top := []string{sAccent.Bold(true).Render("KYRO ASKS · PLAN · CHECKLIST"), ""}
	for _, l := range wrapLine("Mark what to change before you approve. Your marks go back to the model, and the plan comes back with the list as you want it.", room) {
		top = append(top, sBold.Render(l))
	}
	top = append(top, "")
	rows := e.rows()
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.id)
	}
	idW := clIDWidth(ids)
	var body []string
	at := 0 // the body row of the cursor
	section := ""
	for i, r := range rows {
		sec := "NEEDED"
		switch {
		case r.id == "":
			sec = "YOURS"
		case r.asked:
			sec = "ASKED"
		case !r.asked && i >= len(e.box.Items):
			sec = "NICE"
		}
		if sec != section {
			body = append(body, sDim.Bold(true).Render(sec))
			section = sec
		}
		tier := map[bool]string{true: "must", false: "nice"}[r.must]
		tierSt := sDim
		if r.id != "" && e.flip[r.id] || r.id == "" && !r.must {
			tierSt = sWarn
		}
		id := r.id
		if id == "" {
			id = "+ yours"
		}
		text := plainText(r.text)
		line := tierSt.Render(tier) + "  " + sBold.Render(clPad(id, idW))
		if r.id != "" && e.gone[r.id] {
			line = sBad.Render("gone") + "  " + sFaint.Strikethrough(true).Render(clPad(id, idW))
			text = ""
		}
		if text != "" {
			if left := room - 4 - cellWidth(line); left >= 8 {
				line += "  " + sDim.Render(truncate(text, left))
			}
		}
		if i == e.cur {
			at = len(body)
			body = append(body, withBG(sAccent.Render(glyphSel)+" "+line, cSelBG, room))
		} else {
			body = append(body, "  "+line)
		}
	}
	said := sDim.Render("Nothing marked yet.")
	if s := e.summary(); s != "" {
		said = sWarn.Render("Marked: " + s)
	}
	foot := []string{"", said}
	var keys []string
	if e.adding {
		e.field.Width = max(room-4, 10)
		foot = append(foot, "", sAccent.Render("› ")+e.field.View())
		keys = []string{"enter add it as must", "esc back to the list"}
	} else {
		send := "enter back"
		if e.changes() > 0 {
			send = "enter send marks"
		}
		keys = []string{"↑↓ choose", "space remove/keep", "t must/nice", "a add", send, "esc back"}
	}
	hints := sDim.Render(keepLast(dropHints(keys, room), room))
	foot = append(foot, "", hints)
	// The rows that fit: the box and its border fill the room for it at
	// most, the words about the list going first in a short window; the
	// cursor's row stays in sight.
	fit := len(body)
	if space := m.boxRoom(); space > 0 {
		if space-4-len(top)-len(foot) < 6 {
			top, foot = top[:1], slicesDelete(foot, "")
		}
		fit = max(space-4-len(top)-len(foot), 3)
	}
	if fit < len(body) {
		if at < e.top {
			e.top = at
		}
		if at >= e.top+fit-1 {
			e.top = at - fit + 2
		}
		e.top = max(min(e.top, len(body)-fit+1), 0)
		shown := append([]string(nil), body[e.top:min(e.top+fit-1, len(body))]...)
		shown = append(shown, sFaint.Render(fmt.Sprintf("rows %d-%d of %d", e.top+1, e.top+len(shown), len(body))))
		body = shown
	} else {
		e.top = 0
	}
	all := append(append(top, body...), foot...)
	return boxLook{border: cAccent, width: w, padX: 2, padY: 1, margin: 1, from: 1}.draw(strings.Join(all, "\n"))
}

// slicesDelete is rows without those equal to s.
func slicesDelete(rows []string, s string) []string {
	var out []string
	for _, r := range rows {
		if r != s {
			out = append(out, r)
		}
	}
	return out
}

// clChoicesRows are the rows the plan box's choices get for its checklist:
// how to open it, and the marks waiting to be sent.
func (a *askState) clChoicesRows(w int) string {
	if a.cl == nil {
		return ""
	}
	if s := a.cl.summary(); s != "" {
		return sWarn.Render(truncate("Checklist marked ("+s+"), not sent: c opens it, enter there sends the marks", w)) + "\n"
	}
	return sDim.Render(truncate("c  change the checklist item by item: remove, must or nice, add", w)) + "\n"
}

// ---- the end of a reply -----------------------------------------------------------------

// clBlockLabels begin the sentences of Kyro's own block after its first
// line (checklist.Render(checklist.Block)).
var reClBlockLabel = regexp.MustCompile(`(Not proven|Blocked|For you to check|Skipped with your OK|Made after the first change|Not researched \(no web here\)|Proposed, not applied|Audit|Assumed): `)

// renderChecklistBlock is the card of Kyro's own count at the end of a
// reply: its first line marked done or not, then each kind of item left on
// a row of its own under its label.
func renderChecklistBlock(text string, w int) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(drawable(text)), "\n")
	words := strings.TrimSpace(strings.TrimPrefix(first, "Checklist (Kyro):"))
	// Every item Kyro can check proven: "all 24 …", or "the 23 … Kyro can
	// check" with the rest for the user.
	done := strings.HasPrefix(words, "all ") || strings.HasPrefix(words, "the ")
	mark, title := sWarn.Render("■"), sWarn.Bold(true).Render("Checklist")
	if done {
		mark, title = sOK.Render(glyphOK), sOK.Bold(true).Render("Checklist")
	}
	var b strings.Builder
	lead := "  " + mark + " " + title + " "
	hangRows(&b, lead, cellWidth(lead), words, w, func(s string) string { return sWhite.Render(s) })
	rest = strings.Join(strings.Fields(rest), " ")
	locs := reClBlockLabel.FindAllStringSubmatchIndex(rest, -1)
	if len(locs) == 0 && rest != "" {
		hangRows(&b, "    ", 4, rest, w, func(s string) string { return sDim.Render(s) })
	}
	for i, loc := range locs {
		end := len(rest)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		label := rest[loc[2]:loc[3]]
		what := strings.TrimSuffix(strings.TrimSpace(rest[loc[1]:end]), ".")
		paint := func(s string) string { return sDim.Render(s) }
		switch label {
		case "Not proven", "Not researched (no web here)", "Audit":
			paint = func(s string) string { return sWarn.Render(s) }
		case "Blocked":
			paint = func(s string) string { return sBad.Render(s) }
		case "For you to check":
			paint = func(s string) string { return sLight.Render(s) }
		}
		short := map[string]string{"For you to check": "For you", "Skipped with your OK": "Skipped", "Made after the first change": "Made late",
			"Not researched (no web here)": "Not researched", "Proposed, not applied": "Not applied"}[label]
		if short == "" {
			short = label
		}
		const col = 20
		hangRows(&b, "    "+paint(clPad(short, col-4)), col, what, w, func(s string) string { return sLight.Render(s) })
	}
	if !done {
		b.WriteString("    " + sFaint.Render("/checklist shows every item"))
	}
	return strings.TrimRight(b.String(), "\n")
}

// isChecklistBlock reports Kyro's own count at the end of a reply.
func isChecklistBlock(text string) bool { return strings.HasPrefix(text, "Checklist (Kyro):") }
