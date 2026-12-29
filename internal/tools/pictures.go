package tools

import (
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// A picture proves a changed screen only once the model has looked at it:
// Kyro keeps each picture of the work with what it shows (the page, its
// size, all of it or its top, after what), and counts it once the model
// wrote what it saw in it, seen, wrong and missing. A changed page needs a
// wide and a narrow picture of the whole page after its last change; a page
// of its own (an index page, one another changed page links or sends a
// form to, one pictured already) needs them of itself, at its own address;
// a style sheet or a script those of the pages, or of any page where no
// page changed. A page in a state a click or Enter brought it to (a form's
// error, its thanks) is a screen of its own: pictured at one width, it
// needs a picture at the other. A picture with something over the page (an
// open menu, a dialog) shows that state, not the page under it. An agent
// that goes on twice without writing what it saw has its next picture,
// verify, task tick and job stop refused until it writes it.

// Pic is one picture of the work: what it shows, and whether it counts.
type Pic struct {
	N       int    // its number in the session, as the model is told it (#3)
	Address string // the page's address ("" for a window, or a picture the model took itself)
	Place   string // what it is of, short: /index.php, index.html, window "Snake", shots/home.png
	W, H    int    // the view it was taken in
	Window  bool   // of a program's own window
	Own     bool   // the model took it itself: of no page or window Kyro knows
	Full    bool   // it shows the whole page: a full-page picture, or a page that fits the view
	PageH   int    // the page's height, when known
	Top     int    // how far down the page the view was scrolled (0: its top), in the picture's pixels
	State   string // what was done on the page before it ("" nothing: as it loaded)
	Act     string // the last of that, when it made a screen of its own (screenAct)
	Covered string // what covers the page in it ("" nothing)
	// Layout is what Kyro measured of a page pictured at a phone's width
	// that may not fit it (tight, in the page script).
	Layout  []string
	NoProof string // why it is no proof of the page ("" when it is)
	At      time.Time
	Owner   string // the agent that took it (Env.Owner)
	// Reviewed: the model wrote what it saw in it, or no changed screen
	// needed a picture when it was taken.
	Reviewed bool
	told     bool // the agent was told it went on without that
	due      bool // and went on without it again: some of its calls wait for it (ReviewRefusal)

	// review is what the model wrote of it (Review).
	review PicReview
}

// PicReview is what the model wrote of a picture in its review: its
// seen:, wrong: and missing:, each one line as it wrote it ("" where it
// wrote none).
type PicReview struct{ Seen, Wrong, Missing string }

// Review is what the model wrote of the picture when it reviewed it (empty
// until it did, and for a picture no changed screen needed).
func (p Pic) Review() PicReview { return p.review }

// Short is the picture in fewer words, as a refusal names it: "#3
// /index.php 1280×800".
func (p Pic) Short() string { return fmt.Sprintf("#%d %s %d×%d", p.N, p.Place, p.W, p.H) }

// screenAct is act, the last thing done on a page before a picture of it,
// when it brought the page to a screen of its own: a click on anything but
// a link (which leads to a page, or a place on this one), a field or a
// list, or Enter pressed (which sends a form). "" for the rest: typing,
// other keys, scrolling.
func screenAct(act string) string {
	if thing, ok := strings.CutPrefix(act, "click on "); ok {
		kind, _, _ := strings.Cut(thing, `"`)
		if kind == "link " || kind == "list " || strings.HasSuffix(kind, "field ") {
			return ""
		}
		return act
	}
	switch {
	case act == "click", strings.HasPrefix(act, "press Enter"), strings.HasPrefix(act, "type ") && strings.HasSuffix(act, " and press Enter"):
		return act
	}
	return ""
}

// part reports whether the picture is known to show only a part of a page
// taller than its view (its top, or where it was scrolled to).
func (p *Pic) part() bool { return !p.Full && p.PageH > p.H }

// partWords is the part of the page a picture of what was in view shows:
// "the top 800 px", or where it was scrolled to, "px 9915–10715" (kd-014:
// every picture said "top 800" wherever the page was).
func (p *Pic) partWords() string {
	if p.Top <= 0 {
		return fmt.Sprintf("the top %d px", p.H)
	}
	return fmt.Sprintf("px %d–%d", p.Top, min(p.Top+p.H, p.PageH))
}

// Line is the picture in a few words, as a list shows it: "#3 /index.php
// 1280×800, full page, after click on button "Send"".
func (p Pic) Line() string {
	s := fmt.Sprintf("#%d %s %d×%d", p.N, p.Place, p.W, p.H)
	switch {
	case p.Window || p.Own:
	case p.Full && p.PageH > fullMost:
		s += fmt.Sprintf(", full page (its top %d of %d px)", fullMost, p.PageH)
	case p.Full:
		s += ", full page"
	case p.PageH > p.H && p.Top > 0:
		s += fmt.Sprintf(", px %d–%d of %d", p.Top, min(p.Top+p.H, p.PageH), p.PageH)
	case p.PageH > p.H:
		s += fmt.Sprintf(", top %d of %d px", p.H, p.PageH)
	default:
		s += ", top of the page"
	}
	switch {
	case p.State != "":
		s += ", " + p.State
	case !p.Window && !p.Own:
		s += ", as loaded"
	}
	if p.Covered != "" {
		s += ", covered by " + p.Covered
	}
	return s
}

// sizeWords is a picture's size as its result gives it: the view, and the
// height of the whole page when it is higher, with what the picture holds
// of a page longer than a picture holds.
func (p Pic) sizeWords() string {
	s := fmt.Sprintf("%d×%d", p.W, p.H)
	switch {
	case !p.Full || p.PageH <= p.H:
	case p.PageH > fullMost:
		s += fmt.Sprintf(", the whole page %d px high, of which the picture holds the top %d", p.PageH, fullMost)
	default:
		s += fmt.Sprintf(", the whole page %d px high", p.PageH)
	}
	return s
}

// pictureKeep is how many pictures the record keeps: the latest.
const pictureKeep = 32

// AddPicture records a picture of the work and gives it its number. One
// that is no proof (NoProof says why) is only listed. One taken while no
// changed screen needs a picture is never asked about; any other counts
// once its agent has written what it saw in it (ReviewPictures).
func (s *State) AddPicture(p Pic) Pic {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.picN++
	p.N, p.At = s.picN, s.now()
	if s.pics = append(s.pics, &p); len(s.pics) > pictureKeep {
		s.pics = s.pics[len(s.pics)-pictureKeep:]
	}
	if p.NoProof == "" { // with it: a page's state it shows needs it
		p.Reviewed = !slices.ContainsFunc(s.needs(false), func(n shotNeed) bool { return fits(&p, n) && !s.met(n) })
	}
	if p.Reviewed && p.NoProof == "" {
		s.counted(&p)
	}
	return p
}

// counted notes that a picture counts now: it is proof of the work, and
// the work is proven when the checks passed after the last change and no
// other picture is owed. The caller holds s.mu.
func (s *State) counted(p *Pic) {
	if p.At.After(s.shotAt) {
		s.shotAt = p.At
	}
	if !p.At.Before(s.lastChange) { // of the files as they are
		s.addProof(p.Line(), true)
	}
	if take, review := s.open(false); len(take)+len(review) == 0 {
		s.sinceShot = nil // every changed screen has its pictures
	}
	if s.unverified && s.testsOK.After(s.lastChange) && !s.owed() {
		s.proven()
	}
}

// reReview is a word that heads a part of a picture's review.
var reReview = regexp.MustCompile(`(?i)\b(seen|wrong|missing)\b\**\s*:`)

// reSeenDash is a review's seen with a dash after it in place of the
// colon ("seen — the form, the slots"), as models also write it.
var reSeenDash = regexp.MustCompile(`(?i)\b(seen)\b(\**)\s*(?:[—–]|-\s)`)

// reLinked is what joins review words a text only mentions: a comma, and,
// or.
var reLinked = regexp.MustCompile(`(?i)^[\s,*_]*(?:and|or)?[\s,*_]*$`)

// reviewSay is one part of a review: its word (seen, wrong, missing) and
// what it says, on its line or in the first line of the list under it,
// lower case and trimmed; line is that as written, and at and end where
// the part stands in the text (as reviewText gives it).
type reviewSay struct {
	word, say, line string
	at, end         int
}

// reviewText is a text as its reviews are read: a seen with a dash after
// it is a seen:.
func reviewText(text string) string { return reSeenDash.ReplaceAllString(text, "$1$2:") }

// reviewSays are the parts of the reviews a text writes, in order. Words
// with only a comma, and or or between them are a mention of the words,
// as in "write seen:, wrong: and missing: for each", and are left out; so
// is a seen: that says nothing ("seen: ...").
func reviewSays(text string) []reviewSay {
	var out []reviewSay
	text = reviewText(text)
	ms := reReview.FindAllStringSubmatchIndex(text, -1)
	linked := func(k int) bool { return k >= 0 && k+1 < len(ms) && reLinked.MatchString(text[ms[k][1]:ms[k+1][0]]) }
	for k, m := range ms {
		if linked(k) || linked(k-1) {
			continue
		}
		end := len(text)
		if k+1 < len(ms) {
			end = ms[k+1][0]
		}
		say := strings.TrimLeft(text[m[1]:end], "*_ \t")
		if line, _, _ := strings.Cut(say, "\n"); strings.TrimSpace(line) != "" {
			say = line
		} else {
			say = strings.TrimLeft(strings.TrimSpace(say), "-*•+ ")
			say, _, _ = strings.Cut(say, "\n")
		}
		line := strings.TrimRight(strings.Trim(say, " \t*_`"), ";,")
		say = strings.ToLower(strings.Trim(say, " \t*_`;,.:!()[]-—–"))
		word := strings.ToLower(text[m[2]:m[3]])
		if word == "seen" && !strings.ContainsFunc(say, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue
		}
		lineEnd := end
		if i := strings.IndexByte(text[m[1]:end], '\n'); i >= 0 && strings.TrimSpace(text[m[1]:m[1]+i]) != "" {
			lineEnd = m[1] + i
		}
		out = append(out, reviewSay{word: word, say: say, line: line, at: m[0], end: lineEnd})
	}
	return out
}

// reviews counts the pictures a text reviews: how many times it writes each
// of seen:, wrong: and missing:, the fewest of the three.
func reviews(text string) int {
	n := map[string]int{}
	for _, p := range reviewSays(text) {
		n[p.word]++
	}
	return min(n["seen"], n["wrong"], n["missing"])
}

// noFault are whole answers of a review's wrong: or missing: that name
// nothing.
var noFault = map[string]bool{"no": true, "na": true, "nil": true, "ok": true, "okay": true, "fine": true, "good": true,
	"clean": true, "correct": true, "all good": true, "looks good": true}

// faultNamed reports whether a review names something wrong or missing: a
// wrong: or missing: that says more than that there is none (none,
// nothing, n/a, a dash, no …, not a fault …), on its line or in the first
// line of the list under it.
func faultNamed(text string) bool {
	for _, p := range reviewSays(text) {
		say := p.say
		switch {
		case p.word == "seen", say == "", noFault[say]:
		case strings.HasPrefix(say, "none"), strings.HasPrefix(say, "nothing"), strings.HasPrefix(say, "n/a"),
			strings.HasPrefix(say, "no "), strings.HasPrefix(say, "not applicable"), strings.HasPrefix(say, "not a fault"):
		default:
			return true
		}
	}
	return false
}

// reNumber is a picture named by its number: #3.
var reNumber = regexp.MustCompile(`#(\d+)\b`)

// reviewOf is what a review text writes of the picture numbered n among
// the screens it reviews (in order): the seen:, wrong: and missing: that
// follow the last mention of its number (#3, or #3 and #4 together) before
// them; in a text that names no picture there, the k-th of each for the
// k-th screen, or the only ones for every picture.
func reviewOf(text string, n int, screen string, screens []string) PicReview {
	says := reviewSays(text)
	text = reviewText(text)
	type mention struct {
		at   int
		nums []int
	}
	var mentions []mention
	for _, m := range reNumber.FindAllStringSubmatchIndex(text, -1) {
		if slices.ContainsFunc(says, func(s reviewSay) bool { return m[0] > s.at && m[0] < s.end }) {
			continue // a number a part of the review names is not whose part it is
		}
		var num int
		fmt.Sscan(text[m[2]:m[3]], &num)
		if k := len(mentions) - 1; k >= 0 && !slices.ContainsFunc(says, func(s reviewSay) bool { return s.at > mentions[k].at && s.at < m[0] }) {
			mentions[k].nums = append(mentions[k].nums, num) // named together: "#3 and #4"
			continue
		}
		mentions = append(mentions, mention{at: m[0], nums: []int{num}})
	}
	var r PicReview
	put := func(s reviewSay) {
		switch {
		case s.word == "seen" && r.Seen == "":
			r.Seen = s.line
		case s.word == "wrong" && r.Wrong == "":
			r.Wrong = s.line
		case s.word == "missing" && r.Missing == "":
			r.Missing = s.line
		}
	}
	if len(mentions) > 0 {
		for _, s := range says {
			owner := -1
			for k, m := range mentions {
				if m.at < s.at {
					owner = k
				}
			}
			if owner >= 0 && slices.Contains(mentions[owner].nums, n) {
				put(s)
			}
		}
		if r != (PicReview{}) {
			return r
		}
	}
	// No number names it: the parts in turn, a seen: beginning each.
	var groups [][]reviewSay
	for _, s := range says {
		if len(groups) == 0 || s.word == "seen" || slices.ContainsFunc(groups[len(groups)-1], func(o reviewSay) bool { return o.word == s.word }) {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], s)
	}
	k := 0
	if len(groups) > 1 {
		if k = slices.Index(screens, screen); k < 0 || k >= len(groups) {
			return r
		}
	}
	if len(groups) > 0 {
		for _, s := range groups[k] {
			put(s)
		}
	}
	return r
}

// screen is what a picture shows as one review covers it: the page, the
// width and the state.
func (p *Pic) screen() string { return fmt.Sprintf("%s@%d@%s", p.Place, p.W, p.State) }

// ReviewPictures reads what the agent owner wrote (the texts of a reply:
// its words, beside its calls or not, and its reasoning; the one that
// reviews most) as its review of the pictures it took that a changed
// screen needs: seen:, wrong: and missing: written once for each screen
// among them (page, width and state) review them all, or, written for
// those it names by number (#3), those; they count from then on, unless
// that review names something wrong or missing (what another text thinks
// aloud is no review): then they are no proof, and are given as faulted. It gives the ones it does not review that the agent
// was not told of yet as missed, and marks them told; those it was told of
// already are due, which some calls wait for.
func (s *State) ReviewPictures(owner string, texts ...string) (missed, faulted []Pic) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, review := s.open(false)
	review = slices.DeleteFunc(review, func(p *Pic) bool { return p.Owner != owner })
	if len(review) == 0 {
		return nil, nil
	}
	groups := map[string]bool{}
	for _, p := range review {
		groups[p.screen()] = true
	}
	text, n, of := "", 0, func(*Pic) bool { return true }
	for _, t := range texts {
		if k := reviews(t); k > n {
			text, n = t, k
		}
	}
	if n > 0 && n < len(groups) {
		named := map[string]bool{}
		for _, m := range reNumber.FindAllStringSubmatch(text, -1) {
			for _, p := range review {
				if fmt.Sprint(p.N) == m[1] {
					named[p.screen()] = true
				}
			}
		}
		if len(named) > 0 && len(named) <= n {
			groups, of = named, func(p *Pic) bool { return named[p.screen()] }
		}
	}
	left := review
	if n >= len(groups) {
		left = slices.DeleteFunc(slices.Clone(review), of)
		fault := faultNamed(text)
		var screens []string // the screens reviewed, in order
		for _, p := range review {
			if of(p) && !slices.Contains(screens, p.screen()) {
				screens = append(screens, p.screen())
			}
		}
		for _, p := range s.pics {
			switch {
			case p.Owner != owner || p.NoProof != "" || p.Reviewed || !of(p):
			case fault:
				p.NoProof, p.told = "its review names something wrong or missing", true
				p.review = reviewOf(text, p.N, p.screen(), screens)
				faulted = append(faulted, *p)
			default:
				p.Reviewed = true
				p.review = reviewOf(text, p.N, p.screen(), screens)
				s.counted(p)
			}
		}
	}
	for _, p := range left {
		switch {
		case p.told:
			p.due = true
		default:
			p.told = true
			missed = append(missed, *p)
		}
	}
	return missed, faulted
}

// ReviewOwed names the pictures a changed screen needs that the agent
// owner took and went on from twice without writing what it saw in them,
// "" when none: it is to write that first, which its next text may do, and
// its next picture, verify, task tick and job stop wait for it.
func (s *State) ReviewOwed(owner string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trivial() {
		return ""
	}
	_, review := s.open(false)
	review = slices.DeleteFunc(review, func(p *Pic) bool { return p.Owner != owner })
	if !slices.ContainsFunc(review, func(p *Pic) bool { return p.due }) {
		return ""
	}
	names := make([]string, len(review))
	for i, p := range review {
		names[i] = p.Short()
	}
	return joinAnd(names)
}

// ReviewRefusal is why a call that would take a picture, run verify or
// stop a job is not run, with what to do after the review ("take it",
// "call verify"), "" when it runs (ReviewOwed).
func (s *State) ReviewRefusal(owner, what string) string {
	owed := s.ReviewOwed(owner)
	if owed == "" {
		return ""
	}
	return "Not run: you went on twice without writing what you saw in " + owed + ". Write seen:, wrong: and missing: (none where none) for each in your next message, then " + what + " again."
}

// ReviewFirst is why a call of the agent env runs for waits for that
// agent's review of its pictures ("" when it runs): a picture (screenshot,
// or browser screenshot), verify, or the stop of a job that runs, or of
// all while one of its own runs, whose server may be needed to picture a
// fix (ReviewRefusal). A task tick waits in todo_write, which saves the
// rest of the list (ReviewOwed).
func ReviewFirst(env *Env, name string, args map[string]any) string {
	what := ""
	all := str(args, "action") == "stop_all" || str(args, "action") == "stop" && strings.EqualFold(strings.TrimSpace(fmt.Sprint(args["id"])), "all")
	switch {
	case name == (Screenshot{}).Name(), name == (BrowserTool{}).Name() && browserAction(args) == "screenshot":
		what = "take it"
	case name == (Verify{}).Name():
		what = "call verify"
	case name == (JobsTool{}).Name() && all:
		if !slices.ContainsFunc(env.bg().List(), func(it BackgroundItem) bool { return it.Kind == KindShell && it.Running && ownJob(env, it) }) {
			return ""
		}
		what = "stop them"
	case name == (JobsTool{}).Name() && str(args, "action") == "stop":
		id, ok := itemID(args)
		if !ok {
			return ""
		}
		if it, found := env.bg().Get(id); !found || !it.Running || it.Kind == KindAgent {
			return ""
		}
		what = "stop it"
	default:
		return ""
	}
	if env.State == nil {
		return ""
	}
	return env.State.ReviewRefusal(env.Owner, what)
}

// Pictures lists the pictures taken at or after since, in order.
func (s *State) Pictures(since time.Time) []Pic {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Pic
	for _, p := range s.pics {
		if !p.At.Before(since) {
			out = append(out, *p)
		}
	}
	return out
}

// PictureStanding is what is left to picture after the pictures the agent
// owner took at or after since ("" when it took none, or none is needed):
// it is told once after a reply's calls have all run, so pictures taken
// together are counted together. A changed page with a form that no
// picture shows sent is asked once to be sent bad and good.
func (s *State) PictureStanding(owner string, since time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.pics, func(p *Pic) bool { return p.Owner == owner && !p.At.Before(since) }) || s.trivial() {
		return ""
	}
	take, review := s.open(true)
	var out []string
	switch {
	case len(take) > 0:
		out = append(out, "Still to take after your last change: "+strings.Join(s.needNames(take), " and ")+".")
		if slices.ContainsFunc(take, func(n shotNeed) bool { return n.of > 0 }) {
			out = append(out, "browser viewport keeps the page as it is at the other width.")
		}
	case len(review) > 0:
		out = append(out, "That is every picture needed after your last change: they count once you have written seen:, wrong: and missing: for each ("+pictureNumbers(review)+").")
	}
	if form := s.unsentForm(); form != "" {
		out = append(out, form+" has a form: send it in the browser once with blank or wrong input and once with good input, and picture what each shows; each is a screen of its own.")
	}
	return strings.Join(out, " ")
}

// unsentForm is a changed page of its own with a form, that no picture
// shows sent and that was not asked of yet ("" none): it is asked of once.
// The caller holds s.mu.
func (s *State) unsentForm() string {
	own := s.ownPages()
	var pages []string
	for p := range own {
		pages = append(pages, p)
	}
	sort.Strings(pages)
	for _, p := range pages {
		if s.formAsked[p] || !reForm.Match(fileHead(p)) || slices.ContainsFunc(s.pics, func(q *Pic) bool { return q.Act != "" && showsFile(q.Address, p) }) {
			continue
		}
		if s.formAsked == nil {
			s.formAsked = map[string]bool{}
		}
		s.formAsked[p] = true
		return s.pageName(p)
	}
	return ""
}

// reForm is a form on a page.
var reForm = regexp.MustCompile(`(?i)<form[\s>]`)

// ShotsUnreviewed lists the pictures a changed screen needs that are taken
// but not reviewed yet, each as Line gives it.
func (s *State) ShotsUnreviewed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trivial() {
		return nil
	}
	_, review := s.open(true)
	var out []string
	for _, p := range review {
		out = append(out, p.Line())
	}
	return out
}

// ShotsOwed reports whether a changed screen still needs pictures after the
// last change: to take, or to review.
func (s *State) ShotsOwed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owed()
}

// owed is ShotsOwed for a caller that holds s.mu.
func (s *State) owed() bool {
	if s.trivial() {
		return false
	}
	take, review := s.open(true)
	return len(take)+len(review) > 0
}

// pictureNumbers names pictures by their numbers: "#3 and #4".
func pictureNumbers(list []*Pic) string {
	var out []string
	for _, p := range list {
		out = append(out, fmt.Sprintf("#%d", p.N))
	}
	if len(out) > 1 {
		return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
	}
	return strings.Join(out, "")
}

// shotNeed is one picture a changed screen needs after a change: of a page
// (one page's own, or any page), wide or narrow, or of a program's window.
type shotNeed struct {
	page   string // the page's file, "" for any page
	alone  bool   // it is the only page that needs pictures of its own
	wide   bool
	window bool
	after  time.Time
	// A page in a state of its own: pic is the one picture that shows it at
	// this width, or -1 for one still to take of the state that picture of
	// shows at the other width, after act.
	pic, of int
	act     string
}

// needNames names the pictures still to take as ShotsMissing does, each
// once. The caller holds s.mu.
func (s *State) needNames(list []shotNeed) []string {
	var out []string
	for _, n := range list {
		name := ShotNarrowName
		switch {
		case n.window:
			name = ShotWindowName
		case n.wide:
			name = ShotWideName
		}
		if n.page != "" {
			name += " of " + s.pageName(n.page)
		}
		if n.of > 0 {
			name += fmt.Sprintf(" as it is in #%d (after %s)", n.of, n.act)
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// stateNeeds are the pictures a page's states need after a time: each
// state a picture of the page shows it in at one width (a screenAct
// brought it there; the same state at the same width once) is a screen of
// its own, which needs that picture reviewed and a picture of a state at
// the other width: the same (what was done before it), or else one the
// same act brought, or else any. The caller holds s.mu.
func (s *State) stateNeeds(page string, alone bool, after time.Time) []shotNeed {
	var wide, narrow []*Pic
	seen := map[string]bool{}
	for _, p := range s.pics {
		if p.Act == "" || p.NoProof != "" || p.At.Before(after) || p.Window || p.Own || p.Covered != "" || p.part() || !showsFile(p.Address, page) || seen[p.screen()] {
			continue
		}
		seen[p.screen()] = true
		switch {
		case p.W >= ShotWide:
			wide = append(wide, p)
		case p.W <= ShotNarrow:
			narrow = append(narrow, p)
		}
	}
	paired := map[*Pic]bool{}
	for _, same := range []func(a, b *Pic) bool{
		func(a, b *Pic) bool { return a.State == b.State },
		func(a, b *Pic) bool { return a.Act == b.Act },
		func(a, b *Pic) bool { return true },
	} {
		for _, p := range wide {
			for _, q := range narrow {
				if !paired[p] && !paired[q] && same(p, q) {
					paired[p], paired[q] = true, true
				}
			}
		}
	}
	var out []shotNeed
	for _, p := range slices.Concat(wide, narrow) {
		isWide := p.W >= ShotWide
		out = append(out, shotNeed{page: page, alone: alone, wide: isWide, after: after, pic: p.N})
		if !paired[p] {
			out = append(out, shotNeed{page: page, alone: alone, wide: !isWide, after: after, pic: -1, of: p.N, act: p.Act})
		}
	}
	return out
}

// shownStates are the changed pages, not of their own any more (they had
// their pictures), that a picture shows in a state after their change,
// with when that was. The caller holds s.mu.
func (s *State) shownStates(own map[string]bool, other time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for p, d := range s.sinceProof {
		if own[p] || d == nil || d.Screen != ScreenPage || !webPage(p) {
			continue
		}
		after := s.changedAt[p]
		if other.After(after) {
			after = other
		}
		if slices.ContainsFunc(s.pics, func(q *Pic) bool { return q.Act != "" && !q.At.Before(after) && showsFile(q.Address, p) }) {
			out[p] = after
		}
	}
	return out
}

// pageName is a page's file as a picture of it is asked for: its path in
// the project, or its name where the project is not known.
func (s *State) pageName(p string) string {
	if s.root != "" {
		return filepath.ToSlash(Rel(s.root, p))
	}
	return filepath.Base(p)
}

// inRoot notes the project the work is in.
func (s *State) inRoot(root string) {
	if root == "" {
		return
	}
	s.mu.Lock()
	s.root = root
	s.mu.Unlock()
}

// needs are the pictures the screens changed since the last full set need,
// only of the kinds that can be taken here when here is set. A page of its
// own needs its own wide and narrow picture after its last change and
// after that of every file that is not a page of its own (styles, scripts,
// the server's code), and those of its states (stateNeeds); any other file
// that draws a page needs a wide and a narrow one of any page after that,
// where no page of its own does, and a window a picture of the window
// after the last change. The caller holds s.mu.
func (s *State) needs(here bool) []shotNeed {
	own := s.ownPages()
	anyPage, window := false, false
	for p, k := range s.sinceShot {
		anyPage = anyPage || k == ScreenPage && !own[p]
		window = window || k == ScreenWindow
	}
	var other time.Time
	for p := range s.sinceProof {
		if at := s.changedAt[p]; !own[p] && at.After(other) {
			other = at
		}
	}
	var out []shotNeed
	if (len(own) > 0 || anyPage) && (!here || browserReady()) {
		var pages []string
		for p := range own {
			pages = append(pages, p)
		}
		sort.Strings(pages)
		for _, p := range pages {
			after := s.changedAt[p]
			if other.After(after) {
				after = other
			}
			alone := len(pages) == 1
			out = append(out, shotNeed{page: p, alone: alone, wide: true, after: after}, shotNeed{page: p, alone: alone, after: after})
			out = append(out, s.stateNeeds(p, alone, after)...)
		}
		if anyPage && len(pages) == 0 {
			out = append(out, shotNeed{wide: true, after: other}, shotNeed{after: other})
		}
	}
	if !here || browserReady() {
		// A changed page that had its pictures, then shown in a state.
		shown := s.shownStates(own, other)
		var pages []string
		for p := range shown {
			pages = append(pages, p)
		}
		sort.Strings(pages)
		for _, p := range pages {
			out = append(out, s.stateNeeds(p, false, shown[p])...)
		}
	}
	if window && (!here || WindowShotsWork()) {
		out = append(out, shotNeed{window: true, after: s.lastChange})
	}
	return out
}

// open is what the changed screens still need: the pictures still to take,
// and those taken that would do but are not reviewed yet. The caller holds
// s.mu.
func (s *State) open(here bool) (take []shotNeed, review []*Pic) {
	for _, n := range s.needs(here) {
		if s.met(n) {
			continue
		}
		by := slices.DeleteFunc(slices.Clone(s.pics), func(p *Pic) bool { return p.NoProof != "" || !fits(p, n) })
		if len(by) == 0 {
			take = append(take, n)
		}
		for _, p := range by {
			if !slices.Contains(review, p) {
				review = append(review, p)
			}
		}
	}
	sort.Slice(review, func(i, j int) bool { return review[i].N < review[j].N })
	return take, review
}

// met reports whether a picture that counts meets a need. The caller holds
// s.mu.
func (s *State) met(n shotNeed) bool {
	return slices.ContainsFunc(s.pics, func(p *Pic) bool { return p.NoProof == "" && p.Reviewed && fits(p, n) })
}

// fits reports whether a picture is one a need asks for: taken after it, of
// the window, or of the page at the width with all of the page in it and
// nothing over it; for a page's state, the picture that shows it. A picture the model took itself is of a page Kyro does
// not know: it does where any page does, and for a page of its own only
// when that is the one page that needs pictures, so two of them never
// prove every page.
func fits(p *Pic, n shotNeed) bool {
	switch {
	case n.pic != 0: // a page's state: the one picture of it, or none yet
		return p.N == n.pic
	case p.At.Before(n.after):
		return false
	case n.window:
		return p.Window || p.Own
	case p.Window || p.Covered != "" || p.part():
		return false
	case n.wide && p.W < ShotWide, !n.wide && p.W > ShotNarrow:
		return false
	}
	switch {
	case n.page == "":
		return true
	case p.Own:
		return n.alone
	}
	return showsFile(p.Address, n.page)
}

// ownPages are the changed files that draw a page of their own, which a
// browser opens at its own address: an index page, one that another changed
// page links or sends a form to, and one a picture showed. A part of a
// page (a template, a component, a file whose name starts with _) is none.
// The answer is kept until a file changes or a picture is taken. The
// caller holds s.mu.
func (s *State) ownPages() map[string]bool {
	key := fmt.Sprintf("%d/%d/%d", s.lastChange.UnixNano(), s.picN, len(s.sinceShot))
	if s.pageMemo != nil && s.memoKey == key {
		return s.pageMemo
	}
	var cands []string
	for p, k := range s.sinceShot {
		if k == ScreenPage && webPage(p) {
			cands = append(cands, p)
		}
	}
	own := map[string]bool{}
	var heads []string // what the changed pages hold, read once
	for _, p := range cands {
		heads = append(heads, string(fileHead(p)))
	}
	for _, p := range cands {
		base := filepath.Base(p)
		switch {
		case strings.HasPrefix(strings.ToLower(base), "index."):
			own[p] = true
		case slices.ContainsFunc(s.pics, func(q *Pic) bool { return showsFile(q.Address, p) }):
			own[p] = true
		default:
			re := regexp.MustCompile(`(?i)(?:(?:href|action)\s*=\s*["']?|location\s*:\s*)(?:[^"'\s>]*/)?` + regexp.QuoteMeta(base) + `(?:[?#"'\s>);]|$)`)
			for i, q := range cands {
				if q != p && re.MatchString(heads[i]) {
					own[p] = true
					break
				}
			}
		}
	}
	s.pageMemo, s.memoKey = own, key
	return own
}

// webPage reports whether a file is a page a browser may open at its own
// address: a page's file that is not a part of a page (a template, a
// component, a file whose name starts with _) nor a test's.
func webPage(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".html", ".htm", ".php", ".shtml", ".xhtml":
	default:
		return false
	}
	return !strings.HasPrefix(strings.ToLower(filepath.Base(p)), "_") && !viewPath(filepath.ToSlash(p)) && !testOrReport(filepath.ToSlash(p))
}

// showsFile reports whether a page's address is that of the file p: a file
// address of it, or a web address whose path ends as p does, an address
// of a folder being its index page and one without an extension the file
// of any. Where the server's folder is, is not known.
func showsFile(address, p string) bool {
	u, err := url.Parse(address)
	if err != nil || address == "" {
		return false
	}
	file := strings.Split(strings.ToLower(filepath.ToSlash(filepath.Clean(p))), "/")
	switch strings.ToLower(u.Scheme) {
	case "file":
		return strings.EqualFold(filepath.Clean(filePath(u)), filepath.Clean(p))
	case "http", "https":
	default:
		return false
	}
	segs := strings.Split(strings.Trim(strings.ToLower(u.Path), "/"), "/")
	if segs[0] == "" {
		segs = nil
	}
	ends := func(want []string, bare bool) bool {
		if len(want) > len(file) {
			return false
		}
		got := slices.Clone(file[len(file)-len(want):])
		if bare {
			last := got[len(got)-1]
			got[len(got)-1] = strings.TrimSuffix(last, path.Ext(last))
		}
		return slices.Equal(got, want)
	}
	if strings.HasSuffix(u.Path, "/") || len(segs) == 0 {
		return ends(append(segs, "index"), true)
	}
	if path.Ext(segs[len(segs)-1]) != "" {
		return ends(segs, false)
	}
	return ends(segs, true) || ends(append(segs, "index"), true)
}

// pagePlace is where a page's address is, short: the path of a web page of
// this machine, the host and path of another, a project file's path.
func pagePlace(root, address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return shortLine(address, 80)
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		return filepath.ToSlash(Rel(root, filePath(u)))
	case "http", "https":
		where := u.RequestURI()
		if h := strings.ToLower(u.Hostname()); h != "localhost" && h != "127.0.0.1" && h != "::1" {
			where = u.Host + where
		}
		return shortLine(where, 80)
	}
	return shortLine(address, 80)
}

// PicturesOwed says what a changed screen still needs after the last
// change: the pictures still to take, and the review still to write of
// those taken ("" when nothing).
func (s *State) PicturesOwed() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trivial() {
		return ""
	}
	take, review := s.open(true)
	var parts []string
	if len(take) > 0 {
		parts = append(parts, "Still to take after your last change: "+strings.Join(s.needNames(take), " and ")+" (all of each page)")
	}
	if len(review) > 0 {
		parts = append(parts, "Still to write in your next message: seen:, wrong: and missing: for each of "+pictureNumbers(review))
	}
	return strings.Join(parts, ". ")
}

// LeavePictures marks the pictures the agent owner took and did not review
// as no proof: it has ended, and no one else looked at them.
func (s *State) LeavePictures(owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.pics {
		if p.Owner == owner && p.NoProof == "" && !p.Reviewed {
			p.NoProof = "the agent that took it ended without writing what it saw"
		}
	}
}
