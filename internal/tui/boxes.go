package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

type permState struct {
	req    agent.PermissionRequest
	reply  chan agent.PermissionAnswer
	sel    int
	typing bool
	// reason is what Kyro should do instead, typed after No.
	reason inputState
	shown  time.Time // keys sooner than boxSettle after this were typed before it showed
	taken  bool      // a key has reached the box: typing no longer holds it
	full   bool      // ctrl+o: the preview is a window over every row of it
	top    int       // the first preview row the full view shows
	win    int       // preview rows the full view had room for when last drawn
	cut    bool      // the preview did not fit when last drawn
	look   *permLook // what the box shows, worked out for one width
	cutAt  [2]int    // the width and room the cut preview below was made for
	cutOut []string
}

// boxSettle is how long a question or permission box ignores keys after it
// appears: they were typed before anyone could read it (a message being
// written), so they go on into that message instead of answering the box.
var boxSettle = 600 * time.Millisecond

// typingHold is how soon after the last key typed into the message a box
// that has not had a key yet still keeps keys out: someone in the middle
// of a sentence has not read it, and a "2" or an Enter of theirs is no
// answer.
var typingHold = 1500 * time.Millisecond

type askState struct {
	q      tools.Question
	shown  time.Time
	reply  chan string
	sel    int
	typing bool
	taken  bool   // a key has reached the box: typing no longer holds it
	text   string // kept for tests; the field holds the typed answer
	field  textinput.Model
	cl     *clEditor // a plan's checklist the user can mark changes in (checklist.go)
}

// newAsk opens a question: on the recommended option, or straight in the
// text field when there are no options.
func newAsk(q tools.Question, reply chan string) *askState {
	a := &askState{q: q, reply: reply, field: textinput.New(), shown: time.Now()}
	a.field.Placeholder = "Type your answer"
	a.field.Prompt = ""
	a.field.CharLimit = 4000
	if q.Recommended >= 0 && q.Recommended < len(q.Options) {
		a.sel = q.Recommended
	}
	if len(q.Options) == 0 {
		a.typing = true
		a.field.Focus()
	}
	if q.Header == "Plan" {
		a.cl = newClEditor(q.Show)
	}
	return a
}

// routeKey sends a key to what has it: the work view, an open box, the
// input line, a picker, the full window's scrolling or the input box.
func (m *model) routeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.lastActive = time.Now()
	m.statusAt = time.Time{} // key hints follow what is typed at once
	if (m.full || m.work != nil) && m.keys.resolve(msg.String()) == "ctrl+l" {
		m.repaintNow() // whatever is open: a box, a menu, the work view
		return m, nil
	}
	if m.work != nil && m.perm == nil && m.ask == nil {
		return m, m.keyWork(msg)
	}
	k := msg.String()
	if m.full && m.scrollsBehind(k) && m.fullKey(k) {
		return m, nil // the conversation behind an open box scrolls; the box stays
	}
	if (m.perm != nil || m.ask != nil) && m.holding() {
		return m, m.holdKey(msg)
	}
	if m.perm != nil {
		return m, m.keyPermission(msg)
	}
	if m.ask != nil {
		return m, m.keyAsk(msg)
	}
	if m.input != nil {
		return m, m.keyInput(msg)
	}
	if m.pick != nil {
		return m, m.keyPicker(msg)
	}
	if m.full && m.fullKey(k) {
		return m, nil
	}
	if typedKey(msg) {
		m.bx.lastTyped = m.boxNow()
	}
	return m.keyMain(msg)
}

// boxExtra is more state for the boxes: the question and permission boxes
// and the settings screen.
type boxExtra struct {
	lastTyped   time.Time        // the last key typed into the message while no box was open
	now         func() time.Time // the clock the boxes read (time.Now when nil)
	settingsKey string           // the settings row last changed: Settings opens on it again
	// agentsFlagSaid: the screen said kyro --agents does not apply on the
	// Kyro console.
	agentsFlagSaid bool
	// startPickDue: no model is chosen and the picker that chooses one
	// waits for the box open now to be answered (chooseToStart).
	startPickDue bool
	// box is the message box as last drawn, and what it was drawn from
	// (drawMessage); place is the empty message's view, with the
	// placeholder, and what that was drawn from (taView).
	box      string
	msgKey   msgKey
	place    string
	placeKey placeKey
}

func (m *model) boxNow() time.Time {
	if m.bx.now != nil {
		return m.bx.now()
	}
	return time.Now()
}

// typedKey reports whether a key writes into a message: a letter, a space
// or a backspace.
func typedKey(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace || msg.Type == tea.KeyBackspace
}

// holding reports whether the open box still keeps keys out: it has only
// just appeared, or it is held by typing (typingHeld).
func (m *model) holding() bool {
	now := m.boxNow()
	switch {
	case m.perm != nil:
		return now.Sub(m.perm.shown) < boxSettle || m.typingHeld()
	case m.ask != nil:
		return now.Sub(m.ask.shown) < boxSettle || m.typingHeld()
	}
	return false
}

// typingHeld reports whether the open box keeps keys out because someone is
// typing their message: it has had no key yet and a key went into the
// message less than typingHold ago. Only then does the box show where the
// typing goes; a draft left in the input from before is not being typed.
func (m *model) typingHeld() bool {
	typing := m.boxNow().Sub(m.bx.lastTyped) < typingHold
	switch {
	case m.perm != nil:
		return !m.perm.taken && typing
	case m.ask != nil:
		return !m.ask.taken && typing
	}
	return false
}

// holdKey takes a key while a box holds: letters, spaces, backspaces and
// pastes go on into the message being written, as they do with no box (a
// long paste becomes a token, a backspace takes a token whole), Enter
// neither sends it nor answers, ctrl+c still reaches the box, and every
// other key waits for the box.
func (m *model) holdKey(msg tea.KeyMsg) tea.Cmd {
	switch {
	case msg.String() == "ctrl+c":
		if m.perm != nil {
			return m.keyPermission(msg)
		}
		return m.keyAsk(msg)
	case typedKey(msg):
		_, cmd := m.keyMain(msg) // into the message being written, kept for after
		m.bx.lastTyped = m.boxNow()
		return tea.Batch(cmd, redrawAfter(typingHold+50*time.Millisecond)) // the held row goes once the typing stops
	}
	return nil
}

// redrawAfter draws the screen again after d, for a state that ends with
// time and no event.
func redrawAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return funcMsg(func(*model) tea.Cmd { return nil }) })
}

// heldRow is the row under a holding box's choices: the end of the message
// being written (its last 40 cells, fewer in a narrow box), which the typing
// went into, and what happens to it.
func (m *model) heldRow(width int) string {
	tail := "  · kept in your message · the box answers when you stop typing"
	if width-3-cells(tail) < 16 {
		tail = "  · kept in your message"
	}
	room := min(40, max(width-3-cells(tail), 8))
	v := strings.ReplaceAll(m.ta.Value(), "\n", " ")
	if n := cells(v); n > room {
		v = "…" + lastCells(v, room)
	}
	return sDim.Render(truncate("› "+v+tail, width))
}

// scrollsBehind reports whether a key scrolls the conversation behind an
// open box rather than going to it. A permission box in its full view
// scrolls its own lines, and a picker pages its list with PgUp and PgDn.
func (m *model) scrollsBehind(k string) bool {
	switch k {
	case "pgup", "pgdown", "shift+up", "shift+down", "ctrl+home", "ctrl+end":
	default:
		return false
	}
	switch {
	case m.perm != nil:
		return !m.perm.full
	case m.ask != nil, m.input != nil:
		return true
	case m.pick != nil:
		return k != "pgup" && k != "pgdown"
	}
	return false
}

// boxRoom is how many rows a box at the bottom may take: the window less
// the status bar, one row of the conversation and the pinned panel above
// the box (0 while the height is not known). No rows are kept for the full
// window's header: it is not drawn over fewer than six rows, so a box that
// takes this many leaves none for it, and rows kept for it would only go to
// the conversation.
func (m *model) boxRoom() int {
	if m.height <= 0 {
		return 0
	}
	used := lipgloss.Height(m.cachedStatus()) + 1
	if m.sideW() == 0 {
		if pn := m.cachedPanel(); pn != "" {
			used += lipgloss.Height(pn)
		}
	}
	return m.height - used
}

// behindScrolls reports whether the conversation behind a box has more
// than shows, so the box's hint says PgUp scrolls it.
func (m *model) behindScrolls() bool { return m.full && m.fv.total > m.fv.shown }

// ---- permission box -----------------------------------------------------------

// permOptions are the answers to a permission prompt; the second says what
// "don't ask again" will cover.
func permOptions(r agent.PermissionRequest) []string {
	what := r.Remember
	if what == "" {
		what = "this"
	}
	yes := "Yes, run it"
	switch r.Tool {
	case "write_file", "edit":
		yes = "Yes, change it"
	case "run_shell_command":
	default:
		yes = "Yes"
	}
	switch r.Verdict.Category {
	case permission.CatKyro, permission.CatSecretUse, permission.CatKyroSecret, permission.CatUnboxed, permission.CatOtherStop, permission.CatRunAs,
		permission.CatAccount, permission.CatDesktopInput: // asked every time: no "don't ask again"
		return []string{yes, "No, and tell Kyro what to do instead"}
	}
	return []string{yes, "Yes, and don't ask again for " + what + " in this project", "No, and tell Kyro what to do instead"}
}

func (m *model) keyPermission(msg tea.KeyMsg) tea.Cmd {
	p := m.perm
	p.taken = true
	switch k := msg.String(); k {
	case "shift+tab":
		return m.permShiftTab()
	case "ctrl+o":
		if p.full || p.cut {
			p.full, p.top = !p.full, 0
		}
		return nil
	case "pgup", "pgdown", "shift+up", "shift+down", "home", "end", "ctrl+home", "ctrl+end":
		if p.typing && (k == "home" || k == "end") {
			break // they move the cursor in the reason being typed
		}
		if p.full {
			p.scroll(k)
		}
		return nil
	}
	if p.typing {
		switch msg.Type {
		case tea.KeyEnter:
			return m.answerPerm(agent.PermissionAnswer{Allow: false, Reason: p.reason.text})
		case tea.KeyEsc:
			p.typing = false
		default:
			p.reason.key(msg)
		}
		return nil
	}
	n := len(permOptions(p.req)) // 2 for Kyro's own files: no "don't ask again"
	switch msg.String() {
	case "up", "k":
		p.sel = stopAt(p.sel-1, n)
	case "down", "j":
		p.sel = stopAt(p.sel+1, n)
	case "1":
		return m.answerPerm(agent.PermissionAnswer{Allow: true})
	case "2":
		if n == 2 {
			p.sel, p.typing = 1, true
			return nil
		}
		return m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
	case "3":
		if n == 3 {
			p.sel, p.typing = 2, true
		}
	case "esc":
		return m.answerPerm(agent.PermissionAnswer{Allow: false})
	case "ctrl+c": // a stop, as Esc on the turn: questions behind it go too
		wake := m.answerPerm(agent.PermissionAnswer{Allow: false})
		m.rcStoppedBox()
		if m.running && !m.stopping {
			return m.stop()
		}
		return wake
	case "enter":
		switch {
		case p.sel == 0:
			return m.answerPerm(agent.PermissionAnswer{Allow: true})
		case p.sel == 1 && n == 3:
			return m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
		default:
			p.typing = true
		}
	}
	return nil
}

// nextMode is the mode Shift+Tab moves to: Ask, Auto, Bypass and round.
func nextMode(md permission.Mode) permission.Mode {
	return map[permission.Mode]permission.Mode{permission.Ask: permission.Auto, permission.Auto: permission.Full, permission.Full: permission.Ask}[md]
}

// permShiftTab is Shift+Tab with a permission box open: the mode moves on
// as it does without a box. Moving into Bypass answers the call waiting as
// if the user said yes, when Bypass would not have asked about it (Kyro's
// own files and saved ask rules still ask), and a faint line says so.
// Leaving Bypass approves nothing.
func (m *model) permShiftTab() tea.Cmd {
	next := nextMode(m.a.Mode())
	mode := m.setMode(next)
	if next != permission.Full || m.perm == nil || !m.a.SkippedInBypass(m.perm.req) {
		return mode
	}
	r := m.perm.req
	what := strings.TrimSpace(label(r.Tool) + " " + truncate(drawableLine(r.Summary), 60))
	return tea.Sequence(mode, m.emit(faintLine("Bypass approved the call waiting: "+what)), m.answerPerm(agent.PermissionAnswer{Allow: true}))
}

// scroll moves the full view: a page, a row, or to either end.
func (p *permState) scroll(k string) {
	total := 0
	if p.look != nil {
		total = len(p.look.rows)
	}
	page := max(p.win-1, 1)
	end := max(total-p.win, 0)
	switch k {
	case "pgup":
		p.top -= page
	case "pgdown":
		p.top += page
	case "shift+up":
		p.top--
	case "shift+down":
		p.top++
	case "home", "ctrl+home":
		p.top = 0
	case "end", "ctrl+end":
		p.top = end
	}
	p.top = max(0, min(p.top, end))
}

// answerPerm answers the permission box. Work that ended while it was open
// did not wake Kyro (wake waits for the box), so answering checks again.
func (m *model) answerPerm(a agent.PermissionAnswer) tea.Cmd {
	if m.perm == nil {
		return nil
	}
	m.rcAnsweredPerm(a)
	m.perm.reply <- a
	m.perm = nil
	m.nextQuestion()
	return m.wakeSoon()
}

// permLook is what a permission box shows, worked out once for a width: the
// title, the rows that are never cut, and the preview, whose rows may be.
type permLook struct {
	width   int
	title   []string // wrapped, never cut
	pinned  []string // rows under the title: a workflow's goal
	boxHead []string // rows at the top of the inner box: the folder a command runs in
	rows    []string // the preview, each row with its two-column gutter
	boxed   bool     // the preview is a command, drawn in an inner box
	boxW    int      // the widest row in the inner box
	mark    int      // the row that holds what makes it ask (-1: none)
	detail  string   // the part of the call that makes it ask, when it is not all of it
	reason  string   // why it asks, made safe to draw
}

// permLook works out what the open permission box shows at width, the
// width inside its padding.
func (m *model) permLook(width int) *permLook {
	p := m.perm
	if p.look != nil && p.look.width == width {
		return p.look
	}
	r := p.req
	l := &permLook{width: width, mark: -1, reason: drawableLine(r.Verdict.Reason)}
	if r.Verdict.Ask != "" {
		l.reason = drawableLine(r.Verdict.Ask) // the check's own question: what it would stop, or run as whom
	}
	// What the box shows of the call comes from the model as it wrote it
	// (the folder, the file, where checks run, the agent's name) or names
	// what the model wrote (the reason it asks): each is made safe to draw,
	// while the call itself stays as it came, for the preview to read the
	// file it names.
	head := sWarn.Bold(true).Render("Kyro wants to use " + drawableLine(label(r.Tool)))
	var plain []string // the preview rows, before the gutter
	whole := ""        // the whole call, which the detail is compared with
	starts := []int{}  // the first row of each check
	checks := permission.CheckList(r.Tool, r.Args)
	switch {
	case r.Tool == "write_file" || r.Tool == "edit":
		head, plain = m.changeLook(r, width)
		whole, _ = r.Args["file_path"].(string)
	case len(checks) > 0:
		head = sWarn.Bold(true).Render("Kyro wants to run these checks" + checksWhere(r.Args))
		if action, _ := r.Args["action"].(string); r.Tool == "workflow" && strings.TrimSpace(action) == "start" {
			if goal, _ := r.Args["goal"].(string); strings.TrimSpace(goal) != "" {
				l.pinned = []string{"  " + sDim.Render("goal") + "  " + truncate(plainText(firstLineOf(goal)), width-8)}
			}
		}
		for i, c := range checks {
			num := fmt.Sprint(i + 1)
			hang := strings.Repeat(" ", len(num)+2) // wrapped rows start under the command
			starts = append(starts, len(plain))
			for j, line := range strings.Split(strings.TrimRight(untab(c), "\n"), "\n") {
				for k, row := range strings.Split(wrap(line, width-2-len(hang)), "\n") {
					if j == 0 && k == 0 {
						plain = append(plain, sDim.Render(num)+"  "+row)
					} else {
						plain = append(plain, hang+row)
					}
				}
			}
		}
		if len(checks) == 1 {
			whole = checks[0]
		}
	case r.Tool == "run_shell_command":
		head = sWarn.Bold(true).Render("Kyro wants to run this command")
		cmd, _ := r.Args["command"].(string)
		if cmd == "" {
			cmd = r.Summary
		}
		whole = cmd
		dir, _ := r.Args["directory"].(string)
		if dir = strings.TrimSpace(drawableLine(dir)); dir != "" { // where it runs matters as much as what
			l.boxHead = []string{"  " + truncate("in "+dir+":", width-6)}
		}
		plain = strings.Split(wrap(untab(cmd), width-6), "\n")
		l.boxed = true
	default:
		if r.Tool == "web_search" || r.Tool == "web_fetch" || r.Tool == "screenshot" {
			head = sWarn.Bold(true).Render("Kyro wants to go on the web")
		}
		if r.Tool == "browser" {
			head = sWarn.Bold(true).Render("Kyro wants to open this page in its browser")
			if action, _ := r.Args["action"].(string); !strings.EqualFold(strings.TrimSpace(action), "open") {
				head = sWarn.Bold(true).Render("Kyro wants to use this page in its browser")
			}
		}
		whole = r.Summary
		if strings.TrimSpace(r.Summary) != "" {
			plain = strings.Split(wrap(untab(r.Summary), width-6), "\n")
			l.boxed = true
		}
	}
	if r.Sub != "" {
		head += sWarn.Bold(true).Render(" (for the " + drawableLine(r.Sub) + ")")
	}
	l.title = wrapHang(head, width, 0)
	if d := whyDetail(m.o.Root, r); d != "" && d != normSpace(drawableLine(whole)) {
		l.detail = d
		if l.mark = markRow(plain, d); l.mark < 0 {
			for i, c := range checks {
				if holdsWord(normSpace(c), d, true) {
					l.mark = starts[i]
					break
				}
			}
		}
	}
	for i, row := range plain {
		gutter := "  "
		if i == l.mark {
			gutter = sWarn.Render("▸ ")
		}
		l.rows = append(l.rows, gutter+row)
	}
	for _, row := range append(l.rows, l.boxHead...) {
		l.boxW = max(l.boxW, cellWidth(row))
	}
	p.look = l
	return l
}

// changeLook is the title and the preview rows of a write_file or edit
// box: the change as it would be made, with line numbers, or what the call
// gives when it cannot be worked out.
func (m *model) changeLook(r agent.PermissionRequest, width int) (string, []string) {
	path, _ := r.Args["file_path"].(string)
	rel := r.Summary
	if strings.TrimSpace(path) != "" {
		rel = tools.ShowPath(m.o.Root, path)
	}
	rel = drawableLine(rel)
	bold := sWarn.Bold(true)
	diff, added, removed, isNew, err := tools.PreviewChange(m.o.Root, r.Tool, r.Args)
	if pv := r.Preview; pv != nil {
		// A file on a host, worked out before asking.
		diff, added, removed, isNew, err = pv.Diff, pv.Added, pv.Removed, pv.IsNew, pv.Err
		rel = drawableLine(pv.Path)
	}
	if err != nil {
		var rows []string
		if ch := changePreview(r.Tool, r.Args, width-2); ch != "" {
			rows = strings.Split(ch, "\n")
		}
		return bold.Render("Kyro wants to change " + rel), rows
	}
	counts := sDim.Render(" · ") + sOK.Render(fmt.Sprintf("+%d", added)) + " " + sBad.Render(fmt.Sprintf("−%d", removed))
	title := bold.Render("Kyro wants to change "+rel) + counts
	switch {
	case isNew:
		title = bold.Render("Kyro wants to create "+rel) + sDim.Render(" · "+plural1(added, "line", "lines"))
	case r.Tool == "write_file":
		title = bold.Render("Kyro wants to replace "+rel) + counts
	}
	if diff == "" {
		return title, []string{sDim.Render("no line changes")}
	}
	// The same colours and lit words as the change's line once it is made,
	// one row a line, every line on its band.
	lines := strings.Split(untab(diff), "\n")
	look := diffLookFor(rel, lines)
	look.newFile, look.prose = false, false
	var rows []string
	for i := range lines {
		rows = append(rows, look.row(i, width))
	}
	return title, rows
}

// checksWhere says where try_checks runs its checks, for the box's title.
func checksWhere(args map[string]any) string {
	where, _ := args["where"].(string)
	where = strings.TrimSpace(where)
	// Read as the tool reads them: "null" or "[ ]" are no variants, and the
	// checks run in the project. Variants it cannot read run nothing.
	vs, err := tools.TryVariantsList(args)
	variants := err == nil && len(vs) > 0
	switch {
	case where == "head":
		return " in the clean copy of the last commit"
	case where == "copy" || variants:
		return " in a fresh copy of the project"
	case where == "" || where == "project" || where == ".":
		return ""
	}
	return " in " + drawableLine(where)
}

// fileArg names the argument holding the path a file tool works on.
var fileArg = map[string]string{"write_file": "file_path", "edit": "file_path", "read_file": "file_path", "lsp": "file_path", "grep_search": "path", "glob": "path"}

// whyDetail is what the "Why it asks" row adds to the reason: the part of
// the call that makes it ask, made safe to draw. When that is a file
// tool's own path, the box shows it once, in the screen's form (see
// tools.ShowPath): it is left out where the box names the path already,
// and a glob, whose box shows only the pattern, gives it in that form.
func whyDetail(root string, r agent.PermissionRequest) string {
	d := normSpace(drawableLine(r.Verdict.Detail))
	own, _ := r.Args[fileArg[r.Tool]].(string)
	if d == "" || !samePath(root, r.Verdict.Detail, own) {
		return d
	}
	if r.Tool == "glob" {
		return drawableLine(tools.ShowPath(root, own))
	}
	return ""
}

// samePath reports whether two paths, in any of the forms a call or the
// screen gives them, name the same file.
func samePath(root, a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return tools.Resolve(root, a) == tools.Resolve(root, b)
}

// normSpace puts single spaces between the words of s.
func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// markRow is the first row holding the start of detail (its first 24
// characters) as words, or the row where it starts when it runs on to the
// next row; -1 when no row holds it.
func markRow(rows []string, detail string) int {
	key := []rune(normSpace(detail))
	whole := len(key) <= 24
	if !whole {
		key = key[:24]
	}
	k := string(key)
	if k == "" {
		return -1
	}
	norm := make([]string, len(rows))
	for i, r := range rows {
		norm[i] = normSpace(ansi.Strip(r))
		if holdsWord(norm[i], k, whole) {
			return i
		}
	}
	for i := 0; i+1 < len(rows); i++ {
		if holdsWord(norm[i]+" "+norm[i+1], k, whole) {
			return i
		}
	}
	return -1
}

// holdsWord reports whether s holds key where a word starts, and, when end
// is set, where a word ends too: "sh" is in "curl x | sh" and "/bin/sh",
// not in "refresh", "bash", "run.sh" or "shutil".
func holdsWord(s, key string, end bool) bool {
	if key == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(key)
	last, _ := utf8.DecodeLastRuneInString(key)
	for from := 0; from+len(key) <= len(s); {
		i := strings.Index(s[from:], key)
		if i < 0 {
			return false
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+len(key):])
		if (i == 0 || !wordRune(first) || !wordRune(before)) &&
			(!end || i+len(key) == len(s) || !wordRune(last) || !wordRune(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		from = i + size
	}
	return false
}

// wordRune reports whether r is part of a word in a command: a letter, a
// digit, '_', '-' or '.'.
func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.'
}

// cutRows fits rows into room rows: the first ones, the marked row with a
// row either side, and the last ones. Each gap becomes one row that says
// how many it leaves out, except a gap of one row, which shows that row
// instead in the same space.
func cutRows(rows []string, room, mark, width int) []string {
	n := len(rows)
	if n <= room {
		return rows
	}
	keep := make([]bool, n)
	cost := func() int { // rows drawn: the kept ones and one per gap
		c := 0
		for i := range n {
			if keep[i] || i == 0 || keep[i-1] {
				c++
			}
		}
		return c
	}
	try := func(i int) bool {
		if i < 0 || i >= n || keep[i] {
			return true
		}
		keep[i] = true
		if cost() > room {
			keep[i] = false
			return false
		}
		return true
	}
	head := (6*(room-1) + 9) / 10 // 60% of the room, rounded up
	inCut := mark >= head && mark < n
	if inCut {
		try(mark) // what makes it ask stays in sight whatever else goes
	}
	for i := 0; i < head; i++ {
		if !try(i) {
			break
		}
	}
	if inCut {
		try(mark - 1)
		try(mark + 1)
	}
	for i := n - 1; i >= 0; i-- {
		if !try(i) {
			break
		}
	}
	var out []string
	for i := 0; i < n; {
		if keep[i] {
			out = append(out, rows[i])
			i++
			continue
		}
		j := i
		for j < n && !keep[j] {
			j++
		}
		if j-i == 1 { // a gap of one row takes the row it would hide: show it
			out = append(out, rows[i])
			i = j
			continue
		}
		out = append(out, "  "+sFaint.Render(truncate(fmt.Sprintf("… %s · ctrl+o shows all", plural1(j-i, "more line", "more lines")), width-2)))
		i = j
	}
	return out
}

func (m *model) viewPermission() string {
	p := m.perm
	r := p.req
	w := max(m.width-4, 36)
	inner := w - 4 // inside the padding
	short := m.height > 0 && m.height < 30
	padY := 1
	if short {
		padY = 0
	}
	l := m.permLook(inner)
	options := permOptions(r)
	var choices []string
	for i, o := range options {
		// The rule in "don't ask again for `git push`" is code: drawn as
		// code, without its backticks, as everywhere else.
		text := fmt.Sprintf("%d  %s", i+1, o)
		if i == p.sel {
			line := truncate(codeSpansIn(text, sBold, sCode.Bold(true)), inner-2)
			choices = append(choices, withBG(sWarn.Render(glyphSel)+" "+line, cSelBG, inner))
		} else {
			choices = append(choices, "  "+truncate(codeSpans(text), inner-2))
		}
	}
	if m.typingHeld() && m.ta.Value() != "" {
		choices = append(choices, m.heldRow(inner))
	}
	hintRows := 2
	if p.typing {
		hintRows = 3
	}
	box := boxLook{border: cWarn, width: w, padX: 2, margin: 1, from: 1}

	top := append([]string(nil), l.title...)
	if !short {
		top = append(top, "")
	}
	top = append(top, l.pinned...)
	why := sDim.Render("Why it asks   ") + l.reason
	if l.detail != "" {
		why += sDim.Render(" · ") + l.detail
	}
	mid := []string{"", truncate(why, inner-4)}
	if r.Verdict.Ask != "" {
		// The question names what it would do: all of it is shown.
		mid = mid[:1]
		for i, row := range wrapLine(l.reason, inner-14) {
			lead := sDim.Render("Why it asks   ")
			if i > 0 {
				lead = strings.Repeat(" ", 14)
			}
			mid = append(mid, lead+row)
		}
	}
	undo := ""
	switch r.Verdict.Category {
	case permission.CatDelete, permission.CatDiscard:
		undo = "project files can be restored with /undo; files git ignores cannot"
	case permission.CatLeave:
		undo = "what is sent off this machine cannot be undone from here"
	}
	if undo != "" {
		// Wrapped to the room after its lead, however narrow the box: a
		// row any longer would be wrapped again by the box.
		rows := wrapLine(undo, inner-14)
		for i, row := range rows {
			lead := sDim.Render("Undo          ")
			if i > 0 {
				lead = strings.Repeat(" ", 14)
			}
			mid = append(mid, lead+row)
		}
	}
	mid = append(mid, "")
	inBox := 0
	if l.boxed {
		inBox = 2 + len(l.boxHead)
	}
	fixed := len(top) + inBox + len(mid) + len(choices) + hintRows + 2*padY + 2
	room := fixed + 16 // a window of unknown height: sixteen rows of the preview
	if m.height > 0 {
		room = m.boxRoom()
	}
	if m.height > 0 && room-fixed < 3 && len(l.rows) > 0 {
		// Not even three rows of the preview fit: the title, where it
		// runs, and the choices, with the key that shows the rest. The
		// full view keeps this shape and pages through the preview in the
		// rows that are left, so the title stays on screen.
		p.cut = true
		rows := append(append(append([]string(nil), l.title...), l.pinned...), l.boxHead...)
		hint := m.permHint(inner, "", "")
		// base is the box without the blank row above the keys and without
		// a row of the preview or the one that stands for it.
		base := len(rows) + len(choices) + len(hint) - 1 + 2 // the border
		if p.full {
			// Every row left pages through the preview, and which lines
			// show goes first on the keys row, with no blank row above it:
			// each row more of the window is a row more of the preview, and
			// a window too short for the box cuts the full view no more than
			// the cut one.
			p.win = max(room-base, 1)
			n := len(l.rows)
			p.top = max(0, min(p.top, max(n-p.win, 0)))
			shown := l.rows[p.top:min(p.top+p.win, n)]
			rows = append(rows, shown...)
			hint = m.permHint(inner, linesShown(p.top+1, len(shown), n), widestLines(n))[1:]
		} else {
			rows = append(rows, "  "+sFaint.Render(truncate("… ctrl+o shows the change", inner-2)))
			if base+2 > room { // the blank row above the keys goes before the top of the box does
				hint = hint[1:]
			}
		}
		rows = append(append(rows, choices...), hint...)
		return box.draw(strings.Join(rows, "\n"))
	}

	var shown []string
	n := len(l.rows)
	width := inner
	if l.boxed {
		width = inner - 4
	}
	var hint []string // the keys, worked out once the view knows whether it cuts
	posW := 0         // the widest the full view's row that says which lines show can be
	if p.full {
		wide := widestLines(n)
		// The full view keeps no blank rows round the reason and the keys,
		// and which lines show goes first on the keys row when that row has
		// room for it and the keys that page: each row saved is a row more
		// of the preview, in a window of any height. A taller window shows
		// fewer lines than a shorter one only where the box first takes
		// its padding and the blank row under the title, as the cut view
		// does.
		mid = mid[1 : len(mid)-1]
		fixed -= 3
		posRows := 1 // which lines show has a row of its own
		if leadFits(inner, wide) {
			posRows = 0
		}
		p.win = max(room-fixed-posRows, 2)
		end := max(n-p.win, 0)
		p.top = max(0, min(p.top, end))
		shown = append(shown, l.rows[p.top:min(p.top+p.win, n)]...)
		pos := linesShown(p.top+1, len(shown), n)
		if posRows == 0 {
			hint = m.permHint(inner, pos, wide)
		} else {
			// The keys that page and the way back to fewer lines go after
			// which lines show; those its row has no room for go on the keys
			// row, which has its own.
			kept := dropHints([]string{wide, "pgup/pgdn", "ctrl+o fewer"}, width-2, "ctrl+o fewer", "pgup/pgdn")
			var moved []string
			for _, k := range []string{"pgup/pgdn", "ctrl+o fewer"} {
				if !slices.Contains(kept, k) {
					moved = append(moved, k)
				}
			}
			posRow := func(pos string) string {
				return "  " + fitLead([]string{pos, "pgup/pgdn", "ctrl+o fewer"}, width-2, wide, "ctrl+o fewer", "pgup/pgdn")
			}
			posW = cellWidth(posRow(wide))
			shown = append(shown, sFaint.Render(posRow(pos)))
			hint = m.permHint(inner, "", "", moved...)
		}
		hint = hint[1:]
	} else {
		space := max(room-fixed, 3)
		p.cut = n > space
		if p.cutAt != [2]int{inner, space} || p.cutOut == nil {
			p.cutAt, p.cutOut = [2]int{inner, space}, cutRows(l.rows, space, l.mark, width)
		}
		shown = p.cutOut
		hint = m.permHint(inner, "", "")
	}

	b := top
	switch {
	case l.boxed:
		// As wide as the widest row of the whole preview and the widest the
		// row that says which lines show can be, so paging through it in
		// the full view does not change the box.
		inside := append(append([]string(nil), l.boxHead...), shown...)
		boxW := max(l.boxW, posW)
		for _, row := range shown {
			boxW = max(boxW, cellWidth(row))
		}
		boxW = min(boxW, width)
		// It starts after the permission box's margin, border and padding.
		b = append(b, boxLook{border: cLine, width: boxW + 2, padX: 1, from: 5}.draw(strings.Join(inside, "\n")))
	default:
		b = append(b, shown...)
	}
	b = append(append(append(b, mid...), choices...), hint...)
	box.padY = padY
	return box.draw(strings.Join(b, "\n"))
}

// leadFits reports whether a keys row of width has room for which lines
// show, at its widest, then the keys that page and the way back to fewer
// lines, and what Esc does at the end, once the keys that go first have
// gone. It is judged with what Esc does while choosing, the longer of the
// two, so typing a reason does not move which lines show.
func leadFits(width int, widest string) bool {
	return cellWidth(strings.Join([]string{widest, "pgup/pgdn", "ctrl+o fewer", "esc decline"}, " · ")) <= width
}

// linesShown says which of n lines a view shows, from first: "line 7 of
// 30" for one of them, "lines 7-12 of 30" for more.
func linesShown(first, count, n int) string {
	if count == 1 {
		return fmt.Sprintf("line %d of %d", first, n)
	}
	return fmt.Sprintf("lines %d-%d of %d", first, first+count-1, n)
}

// widestLines is the widest linesShown can be for n lines.
func widestLines(n int) string { return fmt.Sprintf("lines %d-%d of %d", n, n, n) }

// permHint is the permission box's last rows: the keys, or the reason
// being typed. The number keys answer as well: their key goes when the row
// is short of room, after the arrows', and then Enter's, before anything
// else is cut. pos is which lines the full view shows when it has no row
// of its own for that: it goes first on the keys row, with the keys that
// page. When that row is short of room, the number key and Enter's go,
// then "pgup/pgdn", then pos says it shorter ("1-5 of 100") and then not
// at all, so the row still ends with the way back to fewer lines and what
// Esc does. Which keys go is judged with widest in place of pos, so they
// stay the same on every page. moved are the full view's keys that its own
// row of which lines show has no room for: they go just before what Esc
// does, and when the row is short of room the number key and Enter's go
// before them, then "pgup/pgdn", so the way back to fewer lines stays in
// both shapes. Whatever is left is cut before what Esc does, which stays
// whole.
func (m *model) permHint(width int, pos, widest string, moved ...string) []string {
	p := m.perm
	pick := fmt.Sprintf("1-%d pick", len(permOptions(p.req)))
	var lead []string
	if pos != "" {
		lead = []string{pos, "pgup/pgdn", "ctrl+o fewer"}
	}
	row := func(keys []string, enter string) string {
		switch {
		case pos != "":
			return posKeys(keys, width, widest, pick, enter, "pgup/pgdn")
		case len(moved) > 0:
			return keepLast(dropHints(keys, width, pick, enter, "pgup/pgdn"), width)
		}
		return keepLast(dropHints(keys, width, pick, enter), width)
	}
	if p.typing {
		keys := append(append(lead, "enter send"), moved...)
		return []string{"", sAccent.Render("› ") + p.reason.line(width-3), sDim.Render(row(append(keys, "esc back"), "enter send"))}
	}
	keys := append(lead, "↑↓ choose", pick, "enter confirm")
	if p.cut && !p.full {
		keys = append(keys, "ctrl+o all lines")
	}
	if !p.full && m.behindScrolls() {
		keys = append(keys, "pgup scrolls")
	}
	keys = append(keys, moved...)
	return []string{"", sDim.Render(row(append(keys, "esc decline"), "enter confirm"))}
}

// fitLead joins a box's keys into one row of width, for a row whose first
// key is not a key but says where a view is: "pgup scrolls", "↑↓ choose"
// and each of also go while the row does not fit (dropHints), and then
// that first part is cut to the room the others leave, so what Esc does
// stays whole at the end. Which keys go is judged with widest, the widest
// that first part can be, in its place: paging through the view changes
// where it is, never the keys after it.
func fitLead(keys []string, width int, widest string, also ...string) string {
	if cellWidth(widest) < cellWidth(keys[0]) {
		widest = keys[0]
	}
	kept := dropHints(append([]string{widest}, keys[1:]...), width, also...)
	if len(kept) == 1 {
		return truncate(keys[0], width)
	}
	rest := " · " + strings.Join(kept[1:], " · ")
	if left := width - cellWidth(rest); cellWidth(keys[0]+rest) > width && left >= 8 {
		return truncate(keys[0], left) + rest
	}
	return truncate(keys[0]+rest, width)
}

// posKeys is the full view's keys row when it starts with which lines
// show (keys[0], at most as wide as widest): each of also goes while the
// row, judged with widest, does not fit. Which lines show then takes the
// room the keys leave, in full or short ("1-5 of 100"), or is left out,
// so the keys after it stay whole.
func posKeys(keys []string, width int, widest string, also ...string) string {
	if cellWidth(widest) < cellWidth(keys[0]) {
		widest = keys[0]
	}
	kept := dropHints(append([]string{widest}, keys[1:]...), width, also...)[1:]
	rest := strings.Join(kept, " · ")
	room := width - cellWidth(" · "+rest)
	if room < 0 { // too narrow for the keys alone: cut as any row is
		return fitLead(keys, width, widest, append(also, "ctrl+o fewer")...)
	}
	for _, pos := range []string{keys[0], strings.TrimPrefix(strings.TrimPrefix(keys[0], "lines "), "line ")} {
		if cellWidth(pos) <= room {
			return pos + " · " + rest
		}
	}
	return rest
}

// keepLast joins keys into a row of width that ends with the last of them
// whole (what Esc does): the keys before it are cut to the room it leaves.
func keepLast(keys []string, width int) string {
	last := keys[len(keys)-1]
	room := width - cellWidth(" · "+last)
	head := strings.Join(keys[:len(keys)-1], " · ")
	switch {
	case head == "" || room < 8: // too little to read: what Esc does alone
		return truncate(last, width)
	case cellWidth(head) > room:
		head = truncate(head, room)
	}
	return head + " · " + last
}

// dropHints is keys less those that go first when the row is wider than
// width: "pgup scrolls", "↑↓ choose", then each of also, in that order.
func dropHints(keys []string, width int, also ...string) []string {
	for _, drop := range append([]string{"pgup scrolls", "↑↓ choose"}, also...) {
		if cellWidth(strings.Join(keys, " · ")) <= width {
			break
		}
		for i, k := range keys {
			if k == drop {
				keys = append(keys[:i:i], keys[i+1:]...)
				break
			}
		}
	}
	return keys
}

// ---- ask box ------------------------------------------------------------------

func (m *model) keyAsk(msg tea.KeyMsg) tea.Cmd {
	a := m.ask
	if msg.String() == "shift+tab" {
		// The mode stays as it is while a question, a plan, a goal's
		// criteria, a change of checks or a workflow's stop waits: they
		// are asked in every mode, and a key meant for the box changes
		// nothing else.
		return nil
	}
	if msg.String() == "ctrl+c" { // a stop, as on the permission box: the question goes unanswered
		wake := m.answerAsk(tools.NoAnswer)
		if m.running && !m.stopping {
			return m.stop()
		}
		return wake
	}
	a.taken = true
	if a.cl != nil && (a.cl.open || !a.typing && msg.String() == "c") {
		return m.keyChecklist(msg)
	}
	n := len(a.q.Options) + 1 // the last choice is "Something else"
	if a.typing {
		switch msg.Type {
		case tea.KeyEnter:
			if t := strings.TrimSpace(a.field.Value()); t != "" {
				return m.answerAsk(t)
			}
			return nil
		case tea.KeyEsc:
			if len(a.q.Options) == 0 {
				return m.answerAsk(tools.NoAnswer)
			}
			a.typing = false
			a.field.Blur()
			return nil
		}
		var cmd tea.Cmd
		a.field, cmd = a.field.Update(msg)
		a.text = a.field.Value()
		return cmd
	}
	switch s := msg.String(); s {
	case "up", "k":
		a.sel = stopAt(a.sel-1, n)
	case "down", "j":
		a.sel = stopAt(a.sel+1, n)
	case "esc":
		return m.answerAsk(tools.NoAnswer)
	case "enter":
		if a.sel < len(a.q.Options) {
			return m.answerAsk(a.q.Options[a.sel])
		} else {
			a.typing = true
			return a.field.Focus()
		}
	default:
		if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			i := int(s[0] - '1')
			if i < len(a.q.Options) {
				return m.answerAsk(a.q.Options[i])
			} else if i == len(a.q.Options) {
				a.sel, a.typing = i, true
				return a.field.Focus()
			}
		}
	}
	return nil
}

// answerAsk answers the open question. Work that ended while the box was
// open did not wake Kyro (wake waits for the box), so answering it checks
// again.
func (m *model) answerAsk(s string) tea.Cmd {
	if m.ask == nil {
		return nil
	}
	m.rcAnsweredAsk(s)
	m.ask.reply <- s
	m.ask = nil
	m.nextQuestion()
	return m.wakeSoon()
}

// viewAsk is the question box: a label, the question, the choices with
// what each means (the recommended one marked and selected first), and
// "Something else" to type an answer of your own. A box taller than the
// window gives each choice's meaning one row.
func (m *model) viewAsk() string {
	box := m.askBox(false)
	if m.height > 0 && lipgloss.Height(box) > m.height-3 {
		box = m.askBox(true)
	}
	return box
}

func (m *model) askBox(oneRow bool) string {
	a := m.ask
	if a.cl != nil && a.cl.open {
		return m.clEditBox()
	}
	w := max(m.width-4, 36)
	inner := w - 8
	var b strings.Builder
	head := "KYRO ASKS"
	if a.q.Header != "" {
		head += " · " + strings.ToUpper(a.q.Header)
	}
	b.WriteString(sAccent.Bold(true).Render(head) + "\n\n")
	b.WriteString(styledWrap(a.q.Text, sBold, inner, 0) + "\n\n")
	other, otherDetail := "Something else", "type your own answer"
	if a.q.Other != "" {
		other, otherDetail = a.q.Other, a.q.OtherDetail
	}
	details := append([]string(nil), a.q.Details...)
	for len(details) < len(a.q.Options) {
		details = append(details, "")
	}
	labels := append(append([]string(nil), a.q.Options...), other)
	details = append(details[:len(a.q.Options)], otherDetail)
	if len(a.q.Options) == 0 {
		labels = nil // a question to answer in words: only the field
	}
	for i, o := range labels {
		mark := ""
		if i == a.q.Recommended {
			mark = "  " + sOK.Render("recommended")
		}
		line := fmt.Sprintf("%d  %s", i+1, plainCode(o))
		under := "" // the mark, on a row of its own when the label leaves no room
		if mark != "" && cellWidth("  "+line+mark) > w-4 {
			under, mark = "     "+sOK.Render("recommended")+"\n", ""
		}
		if i == a.sel && !(a.typing && i < len(a.q.Options)) {
			b.WriteString(withBG(sAccent.Render(glyphSel)+" "+sBold.Render(line)+mark, cSelBG, w-4) + "\n")
		} else {
			b.WriteString("  " + line + mark + "\n")
		}
		b.WriteString(under)
		if d := details[i]; d != "" {
			if oneRow {
				b.WriteString(sDim.Render(truncate("     "+plainText(strings.ReplaceAll(d, "\n", " ")), inner)) + "\n")
			} else {
				b.WriteString(styledWrap("     "+d, sDim, inner, 0) + "\n")
			}
		}
	}
	if m.typingHeld() && m.ta.Value() != "" {
		b.WriteString(m.heldRow(w-4) + "\n")
	}
	if !a.typing {
		b.WriteString(a.clChoicesRows(w - 4))
	}
	esc := "esc skip"
	switch a.q.Header {
	case "Plan":
		esc = "esc sends it back unanswered"
	case "Checklist":
		esc = "esc keeps the list as it is"
	case "Checks":
		esc = "esc keeps them"
	case "Goal":
		esc = "esc leaves them unagreed"
	}
	if a.typing {
		a.field.Width = max(inner-4, 10)
		b.WriteString("\n" + sAccent.Render("› ") + a.field.View() + "\n")
		keys := []string{"enter send", "esc back to the choices"}
		if len(a.q.Options) == 0 {
			keys = []string{"enter send", esc}
			if m.behindScrolls() {
				keys = []string{"enter send", "pgup scrolls", esc}
			}
		}
		b.WriteString(sDim.Render(keepLast(dropHints(keys, w-4), w-4)))
	} else {
		pick := fmt.Sprintf("1-%d pick", len(labels))
		keys := []string{"↑↓ choose", pick, "enter confirm"}
		drop := []string{pick, "enter confirm"}
		if m.behindScrolls() {
			keys = append(keys, "pgup scrolls")
		}
		// The numbers are plain to see on the choices too: in a narrow
		// window their key goes after the arrows', then Enter's, before
		// what Esc does is cut.
		b.WriteString("\n" + sDim.Render(keepLast(dropHints(append(keys, esc), w-4, drop...), w-4)))
	}
	return boxLook{border: cAccent, width: w, padX: 2, padY: 1, margin: 1, from: 1}.draw(b.String())
}

// changePreview shows what an edit or write would change, for the
// permission box when the change cannot be worked out from the file:
// removed lines on red, added lines on green.
func changePreview(tool string, args map[string]any, width int) string {
	str := func(k string) string { s, _ := args[k].(string); return untab(s) }
	var old, nw []string
	switch tool {
	case "edit":
		for _, e := range tools.EditList(args) {
			if o := untab(e.Old); o != "" {
				old = append(old, strings.Split(strings.TrimRight(o, "\n"), "\n")...)
			}
			if w := untab(e.New); w != "" {
				nw = append(nw, strings.Split(strings.TrimRight(w, "\n"), "\n")...)
			}
		}
	case "write_file":
		nw = strings.Split(strings.TrimRight(str("content"), "\n"), "\n")
	default:
		return ""
	}
	const most = 10
	var out []string
	add := func(lines []string, mark string, st lipgloss.Style, bg lipgloss.TerminalColor) {
		for i, l := range lines {
			if i == most {
				out = append(out, sFaint.Render(fmt.Sprintf("  … %d more lines", len(lines)-most)))
				return
			}
			out = append(out, withBG(st.Render(" "+mark+" "+truncate(l, width-4)), bg, width))
		}
	}
	add(old, "−", sBad, cDelBG)
	add(nw, "+", sOK, cAddBG)
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n")
}
