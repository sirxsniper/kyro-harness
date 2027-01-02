package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Kyro Desktop's own: the "desktop" state part (what the terminal's
// sidebar, title and status bar show that the console's parts do not) and
// the desktop.* commands (what /diff, /copy, /settings and /context show,
// structured for the window). Only a session of Kyro Desktop's has them
// (m.desk); every value comes from the same code the terminal draws from.

// deskPic is a picture the session took (a screenshot), for the window's
// Pictures tab.
type deskPic struct {
	Path string `json:"path,omitempty"` // its file ("" for one kept only in the conversation)
	Blob string `json:"sha"`            // its SHA-256: /kd/blob/<sha>
	Turn int    `json:"turn"`
	Tool string `json:"tool"`
	Note string `json:"note,omitempty"` // what it shows, as the tool said
	At   int64  `json:"at"`             // Unix ms
	// N is its number in the session as the model is told it (#3), when
	// it is a picture Kyro keeps for the proof of the work (0: none).
	N int `json:"n,omitempty"`
}

// deskPicsMax is how many pictures the part lists (the newest).
const deskPicsMax = 60

// deskPicture keeps the pictures a tool's result carries (rcToolEnd).
func (m *model) deskPicture(e agent.Event, blobs []*remote.Blob) {
	if m.desk == nil {
		return
	}
	turn := len(m.a.Turns())
	// The pictures Kyro keeps for the proof of the work (the screenshot
	// tool's) were added as the call ran: the newest ones not known yet
	// are this call's, in order.
	var kept []tools.Pic
	if st := m.a.State(); st != nil {
		known := map[int]bool{}
		for _, p := range m.desk.pics {
			known[p.N] = true
		}
		for _, p := range st.Pictures(time.Now().Add(-30 * time.Minute)) {
			if !known[p.N] {
				kept = append(kept, p)
			}
		}
		if len(kept) > len(blobs) {
			kept = kept[len(kept)-len(blobs):]
		}
	}
	for i, b := range blobs {
		dp := deskPic{Path: e.Link, Blob: b.SHA(), Turn: turn, Tool: e.Tool, Note: b.Alt, At: time.Now().UnixMilli()}
		if i < len(kept) {
			dp.N = kept[i].N
		}
		m.desk.pics = append(m.desk.pics, dp)
	}
	if over := len(m.desk.pics) - deskPicsMax; over > 0 {
		m.desk.pics = append([]deskPic(nil), m.desk.pics[over:]...)
	}
}

// deskPics are the pictures, the newest first, as the state carries them
// (plain values: the mirror compares and sends maps).
func (m *model) deskPics() []any {
	out := make([]any, 0, len(m.desk.pics))
	// How the work's pictures stand now: reviewed by the model (its
	// seen:, wrong:, missing:), and whether one is no proof.
	byN := map[int]tools.Pic{}
	if st := m.a.State(); st != nil {
		for _, p := range st.Pictures(time.Time{}) {
			byN[p.N] = p
		}
	}
	for i := len(m.desk.pics) - 1; i >= 0; i-- {
		p := m.desk.pics[i]
		row := map[string]any{"sha": p.Blob, "turn": p.Turn, "tool": p.Tool, "at": p.At} // "blob" is a file reference's own name
		if p.Path != "" {
			row["path"] = p.Path
		}
		if p.Note != "" {
			row["note"] = p.Note
		}
		if k, ok := byN[p.N]; ok && p.N > 0 {
			row["number"], row["place"], row["size"] = k.N, k.Place, fmt.Sprintf("%d×%d", k.W, k.H)
			row["reviewed"] = k.Reviewed
			if k.Full {
				row["full"] = true // the whole page: its caption says "full page"
			}
			if k.NoProof != "" {
				row["no_proof"] = k.NoProof
			}
			if r := k.Review(); r != (tools.PicReview{}) {
				// What the model wrote of it: the Pictures tab's Seen,
				// Wrong and Missing.
				row["review"] = map[string]any{"seen": r.Seen, "wrong": r.Wrong, "missing": r.Missing}
			}
		}
		deskMadeRow(row) // a Kyro Cloud picture (desktop_cloud.go)
		out = append(out, row)
	}
	return out
}

// deskBack hands a message back to the window's message box, where the
// terminal puts it back in its input box: the input part carries it.
func (m *model) deskBack(text string) {
	if m.desk == nil {
		return
	}
	m.desk.back = text
	m.desk.backN++
}

// deskToldRead mirrors the messages told to Kyro while it works that it has
// read since: the window shows such a message in its queue strip until
// Kyro reads it, and in the conversation from then on. Kyro takes its
// inbox whole, so the messages still in it are the last ones told.
func (m *model) deskToldRead() {
	if m.desk == nil || len(m.told) == 0 {
		return
	}
	read := len(m.told) - m.a.InboxLen()
	if read <= 0 {
		return
	}
	for _, t := range m.told[:read] {
		if t.item != nil {
			m.rcUserAdd(t.item)
		}
	}
	m.told = append([]toldMsg(nil), m.told[read:]...)
}

// deskToldHeld are the messages told that Kyro has not read (call
// deskToldRead first), as their items would show them.
func (m *model) deskToldHeld() []map[string]any {
	if m.desk == nil {
		return nil
	}
	var held []map[string]any
	for _, t := range m.told {
		if t.item != nil {
			held = append(held, t.item)
		}
	}
	return held
}

// deskToldTurn mirrors the messages told that Kyro never read, which start
// the next turn as one message (text): one item, the turn's own message,
// with their attachments and pastes.
func (m *model) deskToldTurn(text string, held []map[string]any) {
	f := remote.Fields{"text": text, "from": "terminal"}
	var atts, pastes []any
	for _, h := range held {
		if h["from"] == "remote" && f["from"] != "remote" {
			f["from"], f["command_id"] = "remote", h["command_id"]
		}
		if a, ok := h["attachments"].([]any); ok {
			atts = append(atts, a...)
		}
		if p, ok := h["pastes"].([]any); ok {
			pastes = append(pastes, p...)
		}
	}
	if len(atts) > 0 {
		f["attachments"] = atts
	}
	if len(pastes) > 0 {
		f["pastes"] = pastes
	}
	m.rcUserAdd(f)
}

// deskTurnEnded notes a turn's end: "done" in the window's title until the
// user looks.
func (m *model) deskTurnEnded() {
	if m.desk == nil {
		return
	}
	if m.away() {
		m.desk.unseen = true
	}
}

// deskTips are the terminal's tips (sideTips) as the window says them: its
// keys, buttons and places where the terminal names its own.
var deskTips = []string{
	"/plan writes a plan you approve before anything changes",
	"Add #20-45 after a file to attach just those lines",
	"!! runs a command for you alone: Kyro does not see it",
	"Send as a side question to ask without touching the work",
	"Ctrl R searches every message you sent here",
	"Fork tries another direction from this point",
	"Esc Esc goes back to before an earlier message",
	"Name this session (F2) so you find it later",
	"Shift Tab moves between Ask, Auto and Bypass",
	"Compact makes room in the context, keeping a summary",
	"Your instructions are lines Kyro follows in every project",
	"Ctrl E opens the work: every agent and job, step by step",
}

// deskTip is the Session tab's tip: one picked when a conversation opens
// (the session's start, /new, /resume, /fork), another than the last, and
// never changed on a timer or by a turn.
func (m *model) deskTip() string {
	if log := m.a.LogPath(); m.desk.tip == "" || log != m.desk.tipLog {
		m.desk.tipLog = log
		i := int(time.Now().UnixMilli() % int64(len(deskTips)))
		if deskTips[i] == m.desk.tip {
			i = (i + 1) % len(deskTips)
		}
		m.desk.tip = deskTips[i]
	}
	return m.desk.tip
}

// deskPart is the desktop state part.
func (m *model) deskPart() map[string]any {
	p := map[string]any{"conversation": m.a.LogPath()}
	if m.rcLinked() {
		s := m.rc.status
		r := map[string]any{"state": s.State, "viewers": s.Viewers}
		if s.URL != "" {
			r["url"] = s.URL
		}
		if s.Why != "" {
			r["why"] = s.Why
		}
		p["remote"] = r
	} else if s := m.rc.status; s.State == remote.Ended && s.Why != "" {
		// Ended by the console, the page or a sign-out, not by the user's
		// own switch: Settings says why it is off, until it is turned on
		// again.
		p["remote"] = map[string]any{"state": s.State, "why": s.Why}
	}
	if m.git.branch != "" {
		p["git"] = map[string]any{"branch": m.git.branch, "dirty": m.git.dirty}
	}
	changed := []any{}
	for i := len(m.sessOrder) - 1; i >= 0; i-- {
		if c := m.sessChanges[m.sessOrder[i]]; c != nil {
			changed = append(changed, map[string]any{"path": c.Path, "added": c.Added, "removed": c.Removed, "binary": c.Binary})
		}
	}
	p["changed"] = changed
	p["pictures"] = m.deskPics()
	p["cloud"] = m.deskCloud() // Kyro Cloud (desktop_cloud.go)
	if g := m.goalShown(); g != nil {
		p["goal"] = deskGoal(g)
	}
	if st := m.a.State(); st != nil {
		if l := deskChecklist(st.Checklist()); l != nil {
			p["checklist"] = l // the locked checklist (desktop_checklist.go)
		}
	}
	t := map[string]any{"state": "idle"}
	switch {
	case m.perm != nil || m.ask != nil:
		t["state"] = "needs_you"
	case m.running:
		t["state"] = "working"
		if ph := m.deskPhase(); ph != "" {
			t["phase"] = ph
		}
	case m.desk.unseen:
		t["state"] = "done"
	}
	p["title"] = t
	p["tip"] = m.deskTip()
	if b := m.deskBench(); b != nil {
		p["bench"] = b
	}
	return p
}

// deskBenchSteps is how many of the bench's latest steps the work view lists.
const deskBenchSteps = 30

// deskBench is the bench running now, or the last one, for the work view
// (nil when none ran): its test, its folder, what it does now, and how it
// ended with its score.
func (m *model) deskBench() map[string]any {
	s, ok := m.benchNow()
	if !ok {
		return nil
	}
	b := map[string]any{"name": s.Test.Name, "category": s.Test.Category, "prompt": s.Test.Prompt, "folder": s.Dir, "started_at": s.Started.UnixMilli(), "tool_calls": s.ToolCalls}
	// What it has done: its latest steps, as the terminal's bench view lists them.
	steps := []any{}
	for _, st := range m.bn.live.Last(deskBenchSteps) {
		row := map[string]any{"tool": label(st.Tool), "summary": st.Summary}
		if st.IsError {
			row["error"] = true
		}
		if st.Auto {
			row["auto"] = true
		}
		steps = append(steps, row)
	}
	b["steps"] = steps
	if s.Running() {
		b["doing"] = benchDoing(s)
		return b
	}
	b["ended_at"] = s.Ended.UnixMilli()
	b["outcome"] = outcomeWords(s.Result)
	if r := s.Result; r != nil {
		if r.Score != nil {
			b["score"] = r.Score.Total
		}
		if r.Outcome == bench.Stopped {
			b["stopped"] = true
		}
		// What it came to, in the result card's words.
		came := map[string]any{"files": filesWords(r), "checks": checksWords(r), "last_run": lastRunWords(r)}
		if r.Judge != nil {
			switch {
			case r.Score != nil:
				came["score"] = bench.ScoreWords(r)
			case r.Judge.Error != "":
				came["score"] = "not judged: " + r.Judge.Error
			}
		}
		b["came_to"] = came
	}
	return b
}

// deskPhase is what the work is at, for the window's title: a workflow's
// phase, a compaction.
func (m *model) deskPhase() string {
	if m.compacting {
		return "Compacting"
	}
	if _, wf := m.a.State().Snapshot(); wf != nil && wf.Phase != "" {
		return strings.ToUpper(wf.Phase[:1]) + wf.Phase[1:]
	}
	return ""
}

// deskGoal is a goal as the window shows it.
func deskGoal(g *tools.Goal) map[string]any {
	crit := []any{}
	for _, c := range g.Criteria {
		row := map[string]any{"text": c.Check}
		if c.Proves != "" {
			row["proves"] = c.Proves
		}
		if c.Last != "" {
			row["last"] = c.Last
			row["met"] = strings.HasPrefix(strings.ToLower(c.Last), "pass") || strings.HasPrefix(strings.ToLower(c.Last), "met")
		}
		if !c.At.IsZero() {
			row["when"] = c.At.UTC().Format(time.RFC3339)
		}
		crit = append(crit, row)
	}
	out := map[string]any{"text": g.Text, "status": g.Status, "turns": g.Turns, "auto": g.AutoTurns, "criteria": crit}
	if g.Why != "" {
		out["why"] = g.Why
	}
	return out
}

// deskSettingHidden are the /settings rows Kyro Desktop does not show:
// terminal things (the screen's layout, theme, colours, pictures in the
// terminal) and Kyro Code's own updates. The status line's command is
// shown: its first line is the window's status bar's right (status.hint).
// deskSettingOwn are those the window has its own of (its prefs).
var (
	deskSettingHidden = map[string]bool{"screen": true, "theme": true, "colours": true, "pictures": true, "updates": true}
	deskSettingOwn    = map[string]bool{"motion": true, "thinking": true}
)

// deskCommand runs one of the desktop's own commands.
func (m *model) deskCommand(c rcCmdMsg, res *rcResult) tea.Cmd {
	switch c.Type { // the result's what: done (rcAck), or refused
	case "desktop.state":
		res.result = m.deskPart()
		return nil
	case "desktop.pictures":
		res.result = map[string]any{"pictures": m.deskPics()}
		return nil
	case "desktop.copy":
		text, err := m.deskCopy(c.Args)
		if err != nil {
			return res.refuse(err.Error())
		}
		res.result = map[string]any{"text": text}
		return nil
	case "desktop.settings":
		res.result = map[string]any{"groups": m.deskSettings()}
		return nil
	case "desktop.setting":
		key := strings.TrimSpace(c.Name)
		if key == "" || deskSettingHidden[key] {
			return res.refuse("Kyro Desktop has no setting " + key + " to open.")
		}
		known := false
		for _, sec := range m.settingsSections() {
			for _, it := range sec.items {
				if it.Value == key {
					known = true
				}
			}
		}
		if !known {
			return res.refuse("Kyro has no setting " + key + ".")
		}
		m.bx.settingsKey = key
		return m.configItem(key)
	case "desktop.context":
		res.result = m.deskContext()
		return nil
	case "desktop.job_log":
		return m.deskJobLog(c, res)
	case "desktop.extensions":
		res.result = m.deskExtensions()
		return nil
	case "desktop.memory":
		return m.deskMemory(c, res)
	case "desktop.rule":
		return m.deskRule(c, res)
	case "desktop.config":
		return m.deskConfig(c, res)
	case "desktop.changes":
		return m.deskChanges(c, res)
	case "desktop.cloud_folder":
		return m.deskCloudFolder(res) // Kyro Cloud (desktop_cloud.go)
	}
	return res.refuse("Kyro does not know that command.")
}

// deskCopy is what /copy would copy: "" the last reply, "2" the one
// before, "code" (and "code 2") its code blocks.
func (m *model) deskCopy(args string) (string, error) {
	f := strings.Fields(strings.ToLower(args))
	code := len(f) > 0 && f[0] == "code"
	if code {
		f = f[1:]
	}
	n := 0
	if len(f) > 1 {
		return "", errors.New(copyUsage)
	}
	if len(f) == 1 {
		if _, err := fmt.Sscan(f[0], &n); err != nil || n < 1 {
			return "", errors.New(copyUsage)
		}
	}
	if code {
		r := m.lastReply()
		if r == "" {
			return "", errors.New("No reply to copy yet.")
		}
		blocks := codeBlocks(r)
		switch {
		case len(blocks) == 0:
			return "", errors.New("The last reply has no code block.")
		case n > len(blocks):
			return "", fmt.Errorf("The last reply has %s.", plural1(len(blocks), "code block", "code blocks"))
		case n > 0:
			return blocks[n-1], nil
		}
		return strings.Join(blocks, "\n\n"), nil
	}
	back := max(n, 1)
	rs := m.replies(back)
	if len(rs) < back {
		if len(rs) == 0 {
			return "", errors.New("No reply to copy yet.")
		}
		return "", fmt.Errorf("There %s only %s to copy.", map[bool]string{true: "is", false: "are"}[len(rs) == 1], plural1(len(rs), "reply", "replies"))
	}
	return rs[back-1], nil
}

// deskSettings are the rows of /settings by group, with the key its
// picker opens them by.
func (m *model) deskSettings() []any {
	var groups []any
	for _, sec := range m.settingsSections() {
		rows := []any{}
		for _, it := range sec.items {
			key, _ := it.Value.(string)
			row := map[string]any{"key": key, "label": it.Label, "value": it.Detail}
			switch {
			case deskSettingHidden[key]:
				row["desktop"] = "hidden"
			case deskSettingOwn[key]:
				row["desktop"] = "own"
			}
			rows = append(rows, row)
		}
		groups = append(groups, map[string]any{"name": sec.name, "rows": rows})
	}
	return groups
}

// deskContext is what /context shows, as rows.
func (m *model) deskContext() map[string]any {
	r := m.a.Context()
	rows := []any{
		map[string]any{"label": "System prompt, tools and notes", "tokens": r.System, "key": "system"},
		map[string]any{"label": "Summary of earlier turns", "tokens": r.Summary, "key": "summary"},
		map[string]any{"label": "Conversation", "tokens": r.Conversation, "key": "conversation"},
		map[string]any{"label": "Tool output", "tokens": r.ToolOutput, "key": "tools"},
		map[string]any{"label": "Free", "tokens": r.Free, "key": "free"},
	}
	out := map[string]any{"rows": rows, "used": r.Used, "max": r.Window, "compact_at": r.CompactAt, "largest": deskLargest(r.Items),
		"window_from_server": m.o.Settings == nil || m.o.Settings.ContextLimit == 0}
	if r.CachePct > 0 {
		out["cache_percent"] = r.CachePct
	}
	if name := m.notesInUse(); name != "" {
		out["instructions"] = agent.NotesShown(name)
	}
	if m.a.HasModel() {
		mm := m.a.Model()
		out["model"] = mm.Info.Shown()
		out["subagents"] = m.subagentsLine(false)
	}
	if line := m.a.PlanLine(); line != "" {
		out["server"] = line
	}
	if line := m.a.SandboxLine(); line != "" {
		out["sandbox"] = line
	}
	var waits []any
	for _, wt := range m.a.RecentWaits(contextWaits) {
		waits = append(waits, map[string]any{"at": wt.At.UnixMilli(), "agent": wt.Agent, "took_ms": wt.Took.Milliseconds(), "why": wt.Why})
	}
	if len(waits) > 0 {
		out["waits"] = waits
	}
	return out
}

// Kyro Desktop's work view shows a job's log: its last deskLogLines lines,
// read from the log's last deskLogBytes.
const (
	deskLogLines = 5000
	deskLogBytes = 2 << 20
)

// deskJobLog reads a background job's log (name: its item, "job4") in the
// background: its last lines and whether the file has more before them.
func (m *model) deskJobLog(c rcCmdMsg, res *rcResult) tea.Cmd {
	id, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(c.Name), "job"))
	if err != nil {
		return res.refuse("Name the job: job1, job2 …")
	}
	log := ""
	for _, it := range m.a.Background() {
		if it.ID == id && it.Kind == tools.KindShell {
			log = it.Log
		}
	}
	if log == "" {
		return res.refuse(fmt.Sprintf("Job %d has no log in this session.", id))
	}
	res.deferred = true
	return func() tea.Msg {
		lines, earlier := tools.LogLines(log, deskLogLines, deskLogBytes)
		return funcMsg(func(m *model) tea.Cmd {
			if lines == nil {
				lines = []string{}
			}
			res.result = map[string]any{"lines": lines, "earlier": earlier}
			m.rcAck(res, "")
			return nil
		})
	}
}

// deskFileDetail is what Kyro Desktop's @ list and Attach search show at a
// file's right (design spec 6d): "image" for a picture, else its size as
// the window writes sizes (640 B, 1.2 KB, 24 KB, 3.4 MB).
func deskFileDetail(rel string, size int64) string {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
		return "image"
	}
	one := func(v float64, unit string) string {
		if v < 10 {
			return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + " " + unit
		}
		return fmt.Sprintf("%.0f %s", v, unit)
	}
	switch {
	case size < 1024:
		return fmt.Sprintf("%d B", size)
	case size < 1<<20:
		return one(float64(size)/1024, "KB")
	case size < 1<<30:
		return one(float64(size)/(1<<20), "MB")
	}
	return one(float64(size)/(1<<30), "GB")
}

// deskOrdinal is a message's place in words ("first" … "tenth"), its
// number after that.
var deskOrdinal = []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth"}

// deskLargest names the largest items in the context as the window's
// Context popover lists them (design spec 6i): "Tool output · Shell npm
// test · 4.2k", "web/settings.css (read) · 3.1k", "Your first message ·
// 0.6k".
func deskLargest(items []agent.ContextItem) []string {
	out := []string{}
	for _, it := range items {
		var name string
		switch {
		case it.User > 0 && it.User <= len(deskOrdinal):
			name = "Your " + deskOrdinal[it.User-1] + " message"
		case it.User > 0:
			name = fmt.Sprintf("Your message %d", it.User)
		case it.Tool == "read_file" && it.Summary != "":
			name = truncate(it.Summary, 48) + " (read)"
		default:
			what, sum := label(it.Tool), truncate(it.Summary, 40)
			// a summary that already names the tool stands alone: "Task
			// list", not "Tasks task list"
			if w := strings.TrimSuffix(strings.ToLower(what), "s"); sum != "" && w != "" && strings.HasPrefix(strings.ToLower(sum), w) {
				what, sum = strings.ToUpper(sum[:1])+sum[1:], ""
			}
			name = strings.TrimSpace("Tool output · " + what + " " + sum)
		}
		out = append(out, name+" · "+deskK(it.Tokens))
	}
	return out
}

// deskK is a token count in thousands as the Context popover writes the
// largest items: 0.6k, 4.2k, 42k, 1.2M (never less than 0.1k).
func deskK(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 10_000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%.1fk", float64(max(n, 100))/1000)
}

// deskChanges reads what changed (/diff's scopes) in the background and
// answers with the files and their changes: turn (the last), earlier
// (value.turn: an index of turns), session, uncommitted.
func (m *model) deskChanges(c rcCmdMsg, res *rcResult) tea.Cmd {
	h := m.a.Files()
	what, turn := review.OneTurn, len(h.Turns)-1
	switch strings.ToLower(strings.TrimSpace(c.Args)) {
	case "", "turn", "latest":
	case "earlier":
		var v struct {
			Turn *int `json:"turn"`
		}
		if json.Unmarshal(c.Value, &v) != nil || v.Turn == nil || *v.Turn < 0 || *v.Turn >= len(h.Turns) {
			return res.refuse(fmt.Sprintf("Name the turn: value {turn: 0 to %d}.", len(h.Turns)-1))
		}
		turn = *v.Turn
	case review.WholeSession:
		what = review.WholeSession
	case review.Uncommitted:
		what = review.Uncommitted
	default:
		return res.refuse("desktop.changes takes turn, earlier, session or uncommitted.")
	}
	turns := []any{}
	for i, t := range h.Turns {
		turns = append(turns, map[string]any{"index": i, "text": t.Text, "when": t.When.UnixMilli(), "files": t.Files, "undone": t.Undone, "open": t.Open})
	}
	if what == review.OneTurn && len(h.Turns) == 0 {
		res.result = map[string]any{"scope": "turn", "files": []any{}, "turns": turns, "note": "No turn of this session has a snapshot yet."}
		return nil
	}
	p, host := m.diffProject(h), m.hostNote()
	res.deferred = true
	scope := map[string]string{review.OneTurn: "turn", review.WholeSession: "session", review.Uncommitted: "uncommitted"}[what]
	if what == review.OneTurn && turn < len(h.Turns)-1 {
		scope = "earlier"
	}
	name := diffName(what, turn, h)
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(context.Background(), diffTime)
		defer stop()
		r := readDiff(ctx, what, turn, p, nil)
		return funcMsg(func(m *model) tea.Cmd {
			if r.err != "" {
				res.refused, res.message = true, r.err
				res.said(r.err, "warn")
				m.rcAck(res, "")
				return nil
			}
			files := []any{}
			for _, f := range r.Files {
				row := map[string]any{"path": f.Path, "added": f.Added, "removed": f.Removed, "binary": f.Binary, "status": string(f.Status),
					"new": f.Status == 'A', "deleted": f.Status == 'D', "diff": remote.Text(strings.Join(f.Lines, "\n"), "diff.txt"), "diff_format": "numbered"}
				if f.Old != "" {
					row["old"] = f.Old
				}
				if f.Cut > 0 {
					row["cut"] = f.Cut
				}
				if len(f.Notes) > 0 {
					row["notes"] = f.Notes
				}
				if f.Outside {
					row["outside"] = true
				}
				files = append(files, row)
			}
			notes := r.notes
			if host != "" {
				notes = append(notes, host)
			}
			out := map[string]any{"scope": scope, "name": name, "files": files, "more": r.More, "added": r.Added, "removed": r.Removed, "turns": turns}
			if what == review.OneTurn {
				out["turn"] = turn
			}
			if len(files) == 0 {
				notes = append(notes, noDiff(what, turn, h))
			}
			if len(notes) > 0 {
				out["notes"] = notes
			}
			res.result = out
			m.rcAck(res, "")
			return nil
		})
	}
}
