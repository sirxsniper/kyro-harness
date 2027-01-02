package checklist

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Limits of a list.
const (
	MaxMust    = 25 // must items; needed items of rank 4, then 3, move to nice over it
	MaxItems   = 60 // items in all (a flood guard)
	MaxRequest = 8  // request sentences made into items when the draft has none asked
	MaxHeld    = 12 // distinct item commands that run in every verify
)

// FloorIn is what Kyro's own list is made from.
type FloorIn struct {
	Shapes []Shape
	Text   string // the words and the plan's Goal, Scope and Facts: kinds and facts
	Words  string // the user's words alone: research triggers and request items
	WebOn  bool
}

// Floor is Kyro's own list for the work: the catalog items of the shapes,
// kinds and facts found, in step order (before items first), one find-out
// item for each research trigger, and the assumptions as notes (at most 5).
func Floor(in FloorIn) *List {
	found := Detect(in.Text+"\n"+in.Words, in.Shapes)
	l := &List{Shapes: ShapeNames(in.Shapes), Kinds: found.Kinds}
	var before, rest []Item
	var assumed []string
	for _, e := range catalog.Entries {
		if !slices.Contains(found.Groups, e.Group) || !whenHolds(e.When, found.Facts) {
			continue
		}
		if e.Tier == "A" {
			q, d, _ := strings.Cut(e.Text, "=>")
			assumed = append(assumed, strings.TrimSpace(q)+" "+strings.TrimSpace(d))
			continue
		}
		it := Item{ID: e.ID, Text: e.Text, Must: e.Tier == "M", Proof: e.Proof, Flags: slices.Clone(e.Flags), From: "catalog", Rank: e.Rank}
		if it.Has(FlagBefore) {
			before = append(before, it)
		} else {
			rest = append(rest, it)
		}
	}
	finds := FindItems(in.Words, in.Shapes)
	l.Items = append(append(before, finds...), rest...)
	if !in.WebOn {
		l.WebOff()
	}
	if len(assumed) > 5 {
		assumed = assumed[:5]
	}
	for _, a := range assumed {
		l.Notes = append(l.Notes, "Assumed: "+a)
	}
	return l
}

// NotResearched is the why of an item that rests on the web where there
// is none.
const NotResearched = "not researched (no web here)"

// WebOff fits the list to a session with no web: a find-out item becomes
// one for the user to check, and an item that needed a page read keeps its
// own proof, noted as not researched. None of them can loop.
func (l *List) WebOff() {
	for i := range l.Items {
		it := &l.Items[i]
		if !it.Has(FlagSrc) || it.Status == Proven {
			continue
		}
		if it.From == "find" || strings.HasPrefix(it.ID, "FIND.") {
			it.Proof = ProofUser
		}
		it.Flags = slices.DeleteFunc(it.Flags, func(f string) bool { return f == FlagSrc })
		it.Why = NotResearched
	}
}

// MergeIn is what a draft is merged with.
type MergeIn struct {
	Draft *Parsed // the model's section; nil or Bad() != "": Kyro's list stands
	Floor *List
	// Prev is the list the user saw, when they answered "Change it": it
	// stands when the changed section cannot be read. Their own changes are
	// Marks, which Kyro applies itself (ApplyMarks): a model's rewrite never
	// drops an item they did not name.
	Prev *List
	// Fetched reports a page read this session; LooksOnly a command that
	// does nothing or only looks at files (nil: Kyro's own test only).
	Fetched   func(url string) bool
	LooksOnly func(cmd string) bool
	Words     string // the user's words: request items when none is asked
}

var (
	reNoOp  = regexp.MustCompile(`(?i)^\s*(true|:|0|pass|exit(\s+0)?|echo\b.*|printf\b.*|rem\b.*|#.*|write-host\b.*|write-output\b.*|cat\s+\S+|ls\b.*|dir\b.*|type\s+\S+|test -[ef] \S+|\[ -[ef] \S+ \]|[\w.-]+\s+(--?version|version|-v|-V))\s*$`)
	reHedge = regexp.MustCompile(`(?i)\b(i think|probably|should work|not sure|might need|i believe|tbd|assum\w*|maybe|i guess)\b`)
	// reWrapped is a command run through a shell or an interpreter: its
	// body is judged as the command.
	reWrapped = regexp.MustCompile(`(?i)^\s*(?:(?:ba|z|da)?sh|cmd(?:\.exe)?|pwsh|powershell(?:\.exe)?|node|python3?|py|perl|ruby)(?:\s+-noprofile)?\s+(?:-c|/c|/k|-command|-e)\s+(.+?)\s*$`)
)

// NoOp reports a command that proves nothing: it does nothing, only prints
// or looks at a file or a version, also when a shell or an interpreter
// runs it (sh -c 'exit 0', node -e 0, cmd /c exit 0).
func NoOp(cmd string) bool {
	for i := 0; i < 3; i++ {
		if reNoOp.MatchString(cmd) {
			return true
		}
		m := reWrapped.FindStringSubmatch(cmd)
		if m == nil {
			return false
		}
		cmd = strings.Trim(strings.TrimSpace(m[1]), `"'`)
	}
	return false
}

// Merge applies the merge rules to a draft (docs/checklist.md §2.4) and
// returns the list the user sees.
func Merge(in MergeIn) *List {
	floor := in.Floor
	if floor == nil {
		floor = &List{}
	}
	l := floor.Clone()
	l.Items, l.LeftOut, l.Notes = nil, nil, nil
	note := func(s string) { l.Notes = append(l.Notes, s) }
	usable := in.Draft != nil && in.Draft.Bad() == ""
	switch {
	case !usable && in.Prev != nil:
		p := in.Prev.Clone()
		p.Notes = appendNew(p.Notes, "The changed section could not be read, so the list you saw stands.")
		return p
	case !usable:
		l.Items = floor.Clone().Items
		for _, n := range floor.Notes {
			note(n)
		}
		if in.Draft != nil && in.Draft.Heading {
			note("Kyro's own list: the draft could not be used (" + in.Draft.Bad() + ").")
		} else {
			note("Kyro's own list: the plan had no checklist.")
		}
	default:
		l.Items = slices.Clone(in.Draft.Items)
		l.LeftOut = slices.Clone(in.Draft.LeftOut)
		for _, n := range floor.Notes {
			if strings.HasPrefix(n, "Assumed: ") {
				note(n)
			}
		}
	}
	floorByID := map[string]Item{}
	for _, it := range floor.Items {
		floorByID[strings.ToLower(it.ID)] = it
	}
	// Catalog and find-out IDs keep their rank and where they come from.
	for i := range l.Items {
		it := &l.Items[i]
		if f, ok := floorByID[strings.ToLower(it.ID)]; ok {
			it.ID, it.From, it.Rank = f.ID, f.From, f.Rank
			if f.Why != "" && it.Why == "" {
				it.Why = f.Why
			}
		} else if e := CatalogEntry(it.ID); e != nil {
			it.From, it.Rank = "catalog", e.Rank
		} else if it.Rank == 0 {
			it.Rank = 2
		}
		if it.From == "" {
			it.From = "model"
		}
	}
	if usable {
		has := map[string]bool{}
		for _, it := range l.Items {
			has[strings.ToLower(it.ID)] = true
		}
		left := map[string]bool{}
		for _, lo := range l.LeftOut {
			left[strings.ToLower(lo.ID)] = true
		}
		// Rule 3: a draft that leaves out more than a third of the floor's
		// must items has its marks ignored.
		mustFloor, leftMust := 0, 0
		for _, f := range floor.Items {
			if f.Must {
				mustFloor++
				if left[strings.ToLower(f.ID)] {
					leftMust++
				}
			}
		}
		if mustFloor > 0 && leftMust*3 > mustFloor {
			note(fmt.Sprintf("Kyro ignored the draft's %d left-out marks: more than a third of its must items.", leftMust))
			l.LeftOut, left = nil, map[string]bool{}
		}
		// Rule 2: what the draft dropped is put back. Only the user's own
		// marks (ApplyMarks) take a catalog item out.
		var back []string
		for _, f := range floor.Items {
			id := strings.ToLower(f.ID)
			if has[id] || left[id] {
				continue
			}
			l.Items = append(l.Items, f)
			back = append(back, f.ID)
		}
		if len(back) > 0 {
			note("Kyro added: " + strings.Join(back, ", ") + " (the draft left them out)")
		}
		// Rule 4: a catalog item keeps its tier and its own proof kind. A
		// command the draft gives it counts only where the catalog proves
		// it by running (cmd or run); pictures, a file and line or the
		// user stay as they are.
		for i := range l.Items {
			it := &l.Items[i]
			f, ok := floorByID[strings.ToLower(it.ID)]
			if !ok {
				continue
			}
			if f.Must && !it.Must {
				it.Must = true
			}
			runs := f.Proof == ProofCmd || f.Proof == ProofRun
			if !runs || proofRank[f.Proof] > proofRank[it.Proof] {
				it.Proof = f.Proof
			}
			if !runs {
				it.Cmd = ""
			}
			for _, fl := range f.Flags {
				it.addFlag(fl)
			}
		}
	}
	// Rule 5: the request's own sentences when no item is asked, with IDs
	// no other item has.
	if !slices.ContainsFunc(l.Items, func(it Item) bool { return it.Asked }) {
		req := RequestItems(in.Words)
		n := 0
		for i := range req {
			for {
				n++
				if id := "R" + itoa(n); l.Find(id) == nil {
					req[i].ID = id
					break
				}
			}
		}
		l.Items = append(req, l.Items...)
	}
	// Rule 6: commands that prove nothing go; a cmd item with none is run.
	for i := range l.Items {
		it := &l.Items[i]
		if it.Cmd != "" && (NoOp(it.Cmd) || in.LooksOnly != nil && in.LooksOnly(it.Cmd)) {
			note(fmt.Sprintf("%s: `%s` proves nothing, so it is proven another way.", it.ID, cut(it.Cmd, 40)))
			it.Cmd = ""
			if it.Proof == ProofCmd {
				it.Proof = ProofRun
			}
		}
		if it.Proof == ProofCmd && it.Cmd == "" {
			it.Proof = ProofRun
		}
	}
	// Rule 8: a source counts only when its page was read this session.
	for i := range l.Items {
		it := &l.Items[i]
		var kept []string
		for _, u := range it.Sources {
			if PublicURL(u) && in.Fetched != nil && in.Fetched(u) {
				kept = append(kept, u)
			} else {
				note("not read: " + u)
			}
		}
		it.Sources = kept
		// Rule 9: a hedge on a line the model wrote means it rests on a
		// guess (the catalog's own words are no guess).
		if it.From == "model" && reHedge.MatchString(it.Text) {
			it.addFlag(FlagSrc)
		}
	}
	// Rule 10, then rule 7: over the flood guard the draft's own items go
	// first, the last listed first, so the catalog's and the request's stay.
	if over := len(l.Items) - MaxItems; over > 0 {
		var cut []string
		for i := len(l.Items) - 1; i >= 0 && over > 0; i-- {
			if l.Items[i].From == "model" {
				cut = append(cut, l.Items[i].ID)
				l.Items = slices.Delete(l.Items, i, i+1)
				over--
			}
		}
		if over > 0 {
			l.Items = l.Items[:MaxItems]
		}
		slices.Reverse(cut)
		if len(cut) > 0 {
			note(fmt.Sprintf("Only %d items are kept: the draft's last %d are cut (%s).", MaxItems, len(cut), idList(cut, 8)))
		} else {
			note(fmt.Sprintf("Only the first %d items are kept.", MaxItems))
		}
	}
	capMust(l)
	return l
}

// idList is a list of IDs: the first n, then how many more.
func idList(ids []string, n int) string {
	if len(ids) <= n {
		return strings.Join(ids, ", ")
	}
	return strings.Join(ids[:n], ", ") + fmt.Sprintf(" and %d more", len(ids)-n)
}

// capMust moves needed items of rank 4, then 3, to nice, the last listed
// first, until at most MaxMust are must. Asked, rank-1 and find-out items
// never move.
func capMust(l *List) {
	count := func() int {
		n := 0
		for _, it := range l.Items {
			if it.Must {
				n++
			}
		}
		return n
	}
	var moved []string
	for _, rank := range []int{4, 3} {
		for i := len(l.Items) - 1; i >= 0 && count() > MaxMust; i-- {
			it := &l.Items[i]
			if it.Must && !it.Asked && it.Rank == rank && it.From != "find" {
				it.Must = false
				moved = append(moved, it.ID)
			}
		}
	}
	if len(moved) > 0 {
		slices.Reverse(moved)
		l.Notes = append(l.Notes, "Moved to nice to keep the list short: "+strings.Join(moved, ", "))
	}
}

var (
	reSentence = regexp.MustCompile(`[.!?]+\s+|[.!?]+$|\n+`)
	// reTaskVerb is a sentence that asks for something: one with none
	// ("How is everything going", "I will go to sleep") is talk, no item.
	reTaskVerb = rx(`\b(build|make|create|add|set ?up|install|configure|fix|repair|solve|find|write|deploy|update|upgrade|migrate|move|remove|delete|show|list|allow|support|include|needs?|want|must|should|manage|book|pay|log ?in|sign ?up|send|store|save|keep|export|import|run|start|stop|restart|back ?up|restore|secure|protect|monitor|connect|reach|use|do|get|give|put|check|test|track|edit|change|host|serve|handle|display|upload|download|convert|generate|schedule|notify|email)\b`)
	// reAsking is a question about how things are ("How is it going?"),
	// not a request: "Can you fix it?" asks for work and is one.
	reAsking = rx(`^\W*(how|what|why|when|where|who|which|is|are|was|were|does|did|has|have)\b`)
)

// RequestItems are the request's own sentences as asked items: those of
// at least 3 words that ask for something (a task verb, and no question
// about how things are), at most MaxRequest, the rest in one more. words
// is the user's first message: what they write later is talk about the
// work.
func RequestItems(words string) []Item {
	var out []Item
	var rest bool
	idx := reSentence.FindAllStringIndex(words, -1)
	start := 0
	for i := 0; i <= len(idx); i++ {
		end, delim := len(words), ""
		if i < len(idx) {
			end, delim = idx[i][0], words[idx[i][0]:idx[i][1]]
		}
		s := words[start:end]
		if i < len(idx) {
			start = idx[i][1]
		}
		s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), ".!?-*"))
		if len(strings.Fields(s)) < 3 || !reTaskVerb.MatchString(s) || strings.Contains(delim, "?") && reAsking.MatchString(s) {
			continue
		}
		if len(out) == MaxRequest {
			rest = true
			break
		}
		out = append(out, Item{ID: "R" + itoa(len(out)+1), Text: cut(s, 200), Must: true, Asked: true, Proof: ProofRun, From: "request", Rank: 2})
	}
	if rest {
		out = append(out, Item{ID: "R" + itoa(len(out)+1), Text: "Everything else in the request", Must: true, Asked: true, Proof: ProofRun, From: "request", Rank: 2})
	}
	return out
}

// PublicURL reports an http(s) address on the public web: never this
// machine or a private network, which web_fetch reads too.
func PublicURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(h); ip != nil {
		return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified())
	}
	if h == "localhost" || !strings.Contains(h, ".") {
		return false
	}
	for _, suf := range []string{".localhost", ".local", ".lan", ".internal", ".home", ".test"} {
		if strings.HasSuffix(h, suf) {
			return false
		}
	}
	return true
}
