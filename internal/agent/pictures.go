package agent

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A picture of a changed screen counts once the agent that took it wrote
// what it saw in it (seen, wrong, missing): each reply's words, and its
// reasoning, are read as that review before its calls run (a model often
// writes it while it thinks). A reply that goes on without it is
// told so once, at the end of its calls' results; one that goes on without
// it again has its screenshot, verify, task tick and job stop calls
// refused until a reply writes it (tools.ReviewRefusal). What is left to
// picture is told after all of a reply's calls ran: pictures taken
// together are counted together. The reply that ends the turn ends with
// its "Checked:" or "Not verified:" block, and the turn's end lists the
// pictures as they were taken, so a claim of one can be held against them.

// picturesCount reports whether the agent's pictures count for the work:
// the main agent's, and a builder's, which works on the main agent's
// record.
func (a *Agent) picturesCount() bool { return a.sub == "" || a.sharesState }

// reviewPictures reads a reply's words and its reasoning as the review of
// the pictures the agent took before it, and gives those it goes on from
// without one that it was not told of yet (missed), and those its review
// names something wrong or missing in (faulted), which are no proof.
func (a *Agent) reviewPictures(words, reasoning string) (missed, faulted []tools.Pic) {
	if !a.picturesCount() {
		return nil, nil
	}
	return a.state.ReviewPictures(a.env.Owner, words, reasoning)
}

// reviewFirst is why a call of the agent's waits for its review of the
// pictures it went on from twice ("" when it runs).
func (a *Agent) reviewFirst(name string, args map[string]any) string {
	if !a.picturesCount() {
		return ""
	}
	return tools.ReviewFirst(a.env, name, args)
}

// pictureNotes is what the agent is told once a reply's calls have all
// run: the pictures it went on from without writing what it saw in them
// (missed), those its review names something wrong or missing in
// (faulted), and what is left to picture after those its calls took (at
// or after at). "" when nothing.
func (a *Agent) pictureNotes(missed, faulted []tools.Pic, at time.Time) string {
	if !a.picturesCount() {
		return ""
	}
	var notes []string
	if len(missed) > 0 {
		notes = append(notes, "You went on without writing what you saw in "+picList(missed)+": they are no proof until you write, for each, seen:, wrong: and missing: (none where none). Write it in your next message, beside its calls: until you do, your screenshot, verify, task tick and job stop (jobs tool, action stop) calls are not run.")
	}
	if len(faulted) > 0 {
		notes = append(notes, "Your review names something wrong or missing in "+picNumbers(faulted)+", so they are no proof: fix it and picture it again, or end your reply with \"Not verified:\" and what is wrong.")
	}
	if s := a.state.PictureStanding(a.env.Owner, at); s != "" {
		notes = append(notes, s)
	}
	if len(notes) == 0 {
		return ""
	}
	return noteBlock(notes)
}

// picNumbers names pictures by their numbers: "#3 and #4".
func picNumbers(list []tools.Pic) string {
	var out []string
	for _, p := range list {
		out = append(out, fmt.Sprintf("#%d", p.N))
	}
	if len(out) > 1 {
		return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
	}
	return strings.Join(out, "")
}

// picList names pictures as their lines: "#3 /index.php 1280×800, full
// page, as loaded; #4 …".
func picList(list []tools.Pic) string {
	var out []string
	for _, p := range list {
		out = append(out, p.Line())
	}
	return strings.Join(out, "; ")
}

// pictureLines are the pictures taken since t, as the turn's end lists
// them: each with whether it counts, and why not.
func (a *Agent) pictureLines(t time.Time) []string {
	last := a.state.LastChange()
	var out []string
	for _, p := range a.state.Pictures(t) {
		line := p.Line()
		switch {
		case p.NoProof != "":
			line += " (no proof: " + p.NoProof + ")"
		case !p.Reviewed:
			line += " (not reviewed)"
		}
		if p.At.Before(last) {
			line += " (before the last change)"
		}
		out = append(out, line)
	}
	return out
}

// reChecked is a line that starts the block a reply ends with: "Checked:",
// "Not verified:", or a heading of their own ("**Checked**").
var reChecked = regexp.MustCompile(`(?i)^[\s#>*_-]*(?:checked|not verified)\b[*_]*\s*(?::|$)`)

// reCheckedSaid is what a reply checked, said in its words if not as a
// block of its own: "Checked:" anywhere, or checks, verify or tests that
// passed or failed ("checks passed", "verify: 3 passed").
var reCheckedSaid = regexp.MustCompile(`(?i)\bchecked\b[*_]*\s*:|\b(?:checks?|verify|tests?)\b[^.!?\n]{0,40}?\b(?:pass(?:ed|es)?|fail(?:ed|s)?)\b`)

// reBlockLine is a line that belongs to the block above it: an item of its
// list, or one set in.
var reBlockLine = regexp.MustCompile(`^(?:[ \t]+\S|[ \t]*(?:[-*•+]|\d+[.)])\s)`)

// checkedLast reports whether a reply has a "Checked:" or "Not verified:"
// block, and whether it ends with it: after the last line that starts one
// come only the block's own lines (its list, lines set in, lines that
// carry its first paragraph on, a table, or what it printed in a fenced
// block), never another paragraph of the reply.
func checkedLast(reply string) (has, last bool) {
	lines, at, end := checkedBlock(reply)
	return at >= 0, at >= 0 && end == len(lines)
}

// checkedBlock splits a reply into lines and finds its last "Checked:" or
// "Not verified:" block: the line it starts at (-1 when none) and the line
// of the paragraph after it (len(lines) when it is last), as checkedLast
// reads them.
func checkedBlock(reply string) (lines []string, at, end int) {
	lines = strings.Split(strings.ReplaceAll(strings.TrimSpace(reply), "\r\n", "\n"), "\n")
	at = -1
	for i, l := range lines {
		if reChecked.MatchString(l) {
			at = i
		}
	}
	if at < 0 {
		return lines, -1, len(lines)
	}
	// A line that is the block's start alone ("### Checked", "**Not
	// verified**") heads the paragraph under it.
	gap, fence := false, ""
	heads := strings.Trim(lines[at][len(reChecked.FindString(lines[at])):], " \t*_") == ""
	for i := at + 1; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case fence != "": // what a check printed
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			fence, heads = t[:3], false
		case t == "":
			gap = true
		case heads:
			heads, gap = false, false
		case reBlockLine.MatchString(l), strings.HasPrefix(t, "|"):
		case gap:
			return lines, at, i // a paragraph after the block
		}
	}
	return lines, at, len(lines)
}

// blockLast is a reply with what it says after its "Checked:" or "Not
// verified:" block moved before it, so the block ends it.
func blockLast(reply string) string {
	lines, at, end := checkedBlock(reply)
	if at < 0 || end == len(lines) {
		return reply
	}
	var parts []string
	for _, p := range [][]string{lines[:at], lines[end:], lines[at:end]} {
		if t := strings.TrimSpace(strings.Join(p, "\n")); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// checkedNote is the one ask for a reply that ends the turn and goes on
// after its block, or has none (none), with the pictures the turn took
// since as they were taken, which its claims of pictures go by.
func (a *Agent) checkedNote(since time.Time, none bool) string {
	n := "[Kyro] Your reply goes on after its \"Checked:\" or \"Not verified:\" block: write it again with that block last and nothing after it."
	if none {
		n = "[Kyro] Your reply ends the turn without a \"Checked:\" or \"Not verified:\" block: write it again, ending with that block."
	}
	if pics := a.pictureLines(since); len(pics) > 0 {
		n += " The pictures taken: " + strings.Join(pics, "; ") + "."
	}
	return n
}

// setAnswer keeps what the turn that ends on reply delivers as its answer:
// the reply, with its block last. One with no "Checked:" or "Not
// verified:" block that answers a note of Kyro's asking nothing of the
// work (report is the reply with one before that note, given at reportAt;
// "" for none) goes between the report's words and its block, when
// nothing changed since, the reply does not say the work is not verified
// and the checks do not fail. A reply that must be JSON alone is kept as
// it is.
func (a *Agent) setAnswer(reply, report string, reportAt time.Time) {
	if a.cfg.Answer == nil {
		if has, _ := checkedLast(reply); !has && report != "" && !a.state.LastChange().After(reportAt) && !notVerifiedSaid(reply) && !a.state.ChecksFailed() {
			lines, at, _ := checkedBlock(blockLast(report))
			words := strings.TrimSpace(strings.Join(lines[:at], "\n"))
			reply = strings.TrimSpace(words+"\n\n"+strings.TrimSpace(reply)) + "\n\n" + strings.Join(lines[at:], "\n")
			a.cfg.Log.Event("answer_kept", nil)
		}
		reply = blockLast(reply)
	}
	a.mu.Lock()
	a.delivered = reply
	a.mu.Unlock()
}

// carried is the step a report given for reportStep is delivered for once
// the reply of step draws a note that asks nothing of the work: the next.
func carried(reportStep, step int) int {
	if reportStep == step {
		return step + 1
	}
	return reportStep
}

// Answer is what the last turn delivers as its answer (see setAnswer), ""
// when it did not end on a reply.
func (a *Agent) Answer() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.delivered
}

// unreviewed names the pictures taken whose review is still to write, as
// what a changed screen still needs: "the review of #3 /index.php …".
func unreviewed(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = "the review of " + l
	}
	return out
}
