package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The transcript remote control shows, as items (the console's
// kyro-harness-remote.md, 4.2 and 14): the agent's events as they reach the
// screen, the user's messages, the lines the screen says, and what the
// screen prints of its own (a command's output) as text. The mirror keeps
// it only while remote control is on (rcKeep): turned on later, it starts
// with the conversation so far in brief.

// rcItems is what the items being written are.
type rcItems struct {
	text, reason string    // the main agent's reply and reasoning being streamed (item ids)
	replies      [2]string // the turn's last two replies done (item ids, the newest last), for EvDraft
	reasonAt     time.Time // when that reasoning began
	calls        map[string]string
	progress     map[string][]string
	turnUser     map[int]string // a turn's user message, for a rewind
	lastUser     string
	// The user messages Kyro has not read yet, as items: told for its next
	// step (told, oldest first; the inbox's last ones are the unread ones)
	// and kept for after this step or turn (queued). Taken back, they go
	// (rcDropUnread): a page never shows as sent what Kyro never read.
	told, queued []string
	todo         string
	todoTurn     int             // the turn the task list item was written in
	wf, wfKey    string          // the workflow item, and its fields as last sent
	wfLast       *tools.Workflow // the workflow it shows
	turn         int             // the turn running now (0: between turns)
	runs         map[int]bool
	runsEnded    map[int]bool // the runs whose item says how they ended (rcRunsEnded)
	from         *rcFrom      // the page message being sent now
	stopping     string       // the "Stopping…" notice, gone when the turn ends
	turnStarted  time.Time
	noticeAt     map[string]string // the latest notice id by tag
	thinkMs      int64             // the turn's reasoning so far, in ms
	inAt, outAt  int64             // the agent's tokens read and written as the turn began
}

// rcTurnBegin starts turn n's items: each carries it as its turn, and the
// turn's figures (rcTurnEnd) count from here.
func (m *model) rcTurnBegin(n int) {
	m.mirror().SetTurn(n)
	it := &m.rc.items
	it.turn = n
	it.thinkMs = 0
	it.replies = [2]string{}
	it.inAt, it.outAt = m.a.TokensInOut()
	m.regSync(true) // kyro ps: working
}

// rcFrom is a message from a page as it is being sent: the command and
// the browser, and its files as references to the page's own uploads.
type rcFrom struct {
	id, by      string
	attachments []any
	pastes      []any
	afterTurn   bool
	// shown is the message as Kyro Desktop's window shows it: as written,
	// without the lines naming its files, which show as chips under it
	// ("" for the text sent).
	shown string
}

// callItem is the item id of a call: "t." and its id (a made-up one when
// its id is not one the page takes).
func (m *model) callItem(e agent.Event) string {
	it := &m.rc.items
	if it.calls == nil {
		it.calls = map[string]string{}
	}
	key := e.CallID
	if key == "" {
		// No id (a call that ended before it began): the latest one of
		// this tool still open, else a new one.
		for k, v := range it.calls {
			if strings.HasSuffix(k, "|"+e.Tool) {
				return v
			}
		}
		return m.mirror().NewID("c")
	}
	if id, ok := it.calls[key]; ok {
		return id
	}
	id := "t." + key
	if !remote.ValidID(id) {
		id = m.mirror().NewID("c")
	}
	it.calls[key] = id
	it.calls[key+"|"+e.Tool] = id
	return id
}

// runItem is the agent item of a subagent's run, made when its first event
// comes ("" for the main agent's).
func (m *model) runItem(e agent.Event) string {
	if e.Run <= 0 {
		return ""
	}
	id := "run" + strconv.Itoa(e.Run)
	it := &m.rc.items
	if it.runs == nil {
		it.runs = map[int]bool{}
	}
	if !it.runs[e.Run] || !m.mirror().Has(id) {
		it.runs[e.Run] = true
		f := remote.Fields{"role": e.Sub, "title": fmt.Sprintf("agent %d", e.Run), "state": "running", "view": "work", "started_at": time.Now().UnixMilli()}
		for _, r := range m.a.Runs() {
			if r.ID == e.Run {
				f["task"], f["background"], f["started_at"] = r.Task, r.Background, r.Started.UnixMilli()
				if r.Phase != "" {
					f["phase"] = r.Phase
				}
				if r.BgID > 0 {
					f["title"] = fmt.Sprintf("agent %d", r.BgID)
				}
			}
		}
		m.mirror().Put(id, "agent", "", f)
	}
	return id
}

// rcEvent mirrors one agent event; it runs before the screen takes it.
func (m *model) rcEvent(e agent.Event) {
	mr := m.mirror()
	it := &m.rc.items
	parent := m.runItem(e)
	switch e.Kind {
	case agent.EvText:
		if e.Sub != "" || m.stopping || e.Text == "" {
			return
		}
		m.rcCloseReasoning() // the thought ends where the answer starts, as on the screen
		if it.text == "" {
			it.text = mr.Add("a", "assistant_message", "", remote.Fields{"text": "", "done": false})
		}
		mr.Append(it.text, "text", e.Text)
	case agent.EvReasoning:
		if e.Sub != "" || m.stopping || e.Text == "" {
			return
		}
		if it.reason == "" {
			it.reason, it.reasonAt = mr.Add("r", "reasoning", "", remote.Fields{"text": "", "done": false}), time.Now()
		}
		mr.Append(it.reason, "text", e.Text)
	case agent.EvReplyDone:
		if e.Sub != "" {
			return
		}
		m.rcReplyDone(e.Refusal)
	case agent.EvDraft:
		// The reply before the last was a draft Kyro asked for again: a
		// page folds it under the reply that says it all again.
		if e.Sub != "" || it.replies[0] == "" || !mr.Has(it.replies[0]) {
			return
		}
		mr.Update(it.replies[0], remote.Fields{"draft": true})
		it.replies[0] = ""
	case agent.EvToolArgs:
		m.rcCloseReasoning()
		id := m.callItem(e)
		if mr.Has(id) {
			mr.Update(id, remote.Fields{"size": e.Size, "summary": e.Summary})
			return
		}
		icon, _ := toolLook(e.Tool)
		f := remote.Fields{"name": e.Tool, "label": label(e.Tool), "icon": icon, "family": toolFamily(e.Tool), "status": "writing", "size": e.Size}
		if e.Summary != "" {
			f["summary"] = e.Summary
		}
		if e.Sub != "" && parent == "" {
			f["sub"] = e.Sub
		}
		mr.Put(id, "tool_call", parent, f)
	case agent.EvToolStart:
		if e.Sub == "" {
			m.rcCloseReasoning()
		}
		id := m.callItem(e)
		icon, _ := toolLook(e.Tool)
		f := remote.Fields{"name": e.Tool, "label": label(e.Tool), "icon": icon, "family": toolFamily(e.Tool), "status": "running", "summary": e.Summary, "started_at": time.Now().UnixMilli()}
		if e.Args != nil {
			f["input"] = map[string]any(e.Args)
		}
		if e.ModelSummary != "" && e.ModelSummary != e.Summary {
			f["model_summary"] = e.ModelSummary
		}
		if e.Auto {
			f["auto"] = true
		}
		if len(e.Flags) > 0 {
			f["flags"] = e.Flags
		}
		if e.Unasked {
			f["unasked"] = true
		}
		if e.Sub != "" {
			f["sub"] = e.Sub
		}
		if mr.Has(id) {
			f["size"] = nil
			mr.Update(id, f)
		} else {
			mr.Put(id, "tool_call", parent, f)
		}
	case agent.EvToolProgress:
		id := m.callItem(e)
		line := strings.TrimRight(remote.Clean(tools.TerminalText(e.Text)), " ")
		if strings.TrimSpace(line) == "" || !mr.Has(id) {
			return
		}
		if it.progress == nil {
			it.progress = map[string][]string{}
		}
		p := append(it.progress[id], line)
		if len(p) > 2 {
			p = p[len(p)-2:]
		}
		it.progress[id] = p
		mr.Update(id, remote.Fields{"progress": anyStrings(p)})
	case agent.EvToolEnd:
		m.rcToolEnd(e, parent)
	case agent.EvNotice:
		f := remote.Fields{"text": product.Say(e.Text), "level": levelOf(e.Level)} // Kyro Desktop's words in its window
		if e.Sub != "" {
			f["sub"] = e.Sub
		}
		if e.Sub != "" && (e.Level == "info" || e.Level == "ok" || e.Level == "") {
			mr.Add("n", "notice", parent, f) // a subagent's own news: under its agent
			return
		}
		if tag := noticeTag(e.Text); tag != "" {
			f["tag"] = tag
			if tag == "weekly_limit" {
				f["level"] = "limit"
			}
		}
		mr.Add("n", "notice", "", f)
	case agent.EvGuide:
		f := remote.Fields{"label": e.Text, "guide": e.Summary, "note": e.Output}
		if e.Sub != "" {
			f["sub"] = e.Sub
		}
		mr.Add("g", "guide", "", f)
	case agent.EvBackground:
		m.rcBackground(e)
	case agent.EvGoal:
		if e.Summary == "met" && e.Goal != nil {
			mr.Add("goal", "goal", "", remote.Fields{"card": "met", "text": e.Goal.Words(), "status": e.Goal.Status, "turns": e.Goal.Turns})
			return
		}
		if e.Text != "" {
			mr.Add("n", "notice", "", remote.Fields{"text": product.Say(e.Text), "level": levelOf(e.Level), "tag": "goal", "event": e.Summary, "turn": e.Turn})
		}
	case agent.EvCompacted:
		title := compactTitle(m.compacting)
		if m.idleCompact {
			title = "Conversation compacted while nothing was happening"
		}
		it.text, it.reason, it.turnUser, it.lastUser = "", "", nil, ""
		mr.Reset("compacted", remote.Item{ID: mr.NewID("k"), Kind: "compacted", Fields: remote.Fields{
			"title": title, "figures": e.Text, "summary": remote.Text(e.Output, "summary.md"), "request": e.Summary}})
	case agent.EvTurnEnd:
		if e.Sub != "" {
			return
		}
		m.rcReplyDone("")
		m.rcRunsEnded()
		m.rcTurnEnd(e)
		m.rcWorkflow(false)
	}
	if e.Sub == "" && (e.Kind == agent.EvToolEnd || e.Kind == agent.EvNotice) {
		m.rcRunsEnded()
	}
}

// rcRunsEnded ends the items of the subagent runs that ended: a run the
// turn waited for outside the background list (the reviewer of /review)
// has no background event to end its item, which said "running" for good.
func (m *model) rcRunsEnded() {
	it := &m.rc.items
	if len(it.runs) == len(it.runsEnded) {
		return
	}
	mr := m.mirror()
	for _, r := range m.a.Runs() {
		if r.State == "running" || !it.runs[r.ID] || it.runsEnded[r.ID] {
			continue
		}
		id := "run" + strconv.Itoa(r.ID)
		if !mr.Has(id) {
			continue
		}
		if it.runsEnded == nil {
			it.runsEnded = map[int]bool{}
		}
		it.runsEnded[r.ID] = true
		f := remote.Fields{"state": r.State}
		if !r.Ended.IsZero() {
			f["ended_at"] = r.Ended.UnixMilli()
		}
		if r.Report != "" {
			f["report"] = remote.Text(r.Report, "report.md")
		}
		mr.Update(id, f)
	}
}

// rcReplyDone closes the reply and reasoning being streamed: a refusal is
// its one line.
func (m *model) rcReplyDone(refusal string) {
	it := &m.rc.items
	mr := m.mirror()
	m.rcCloseReasoning()
	if it.text != "" {
		if refusal != "" {
			mr.Update(it.text, remote.Fields{"text": nil, "refusal": refusal, "done": true})
		} else {
			mr.Update(it.text, remote.Fields{"done": true})
			it.replies = [2]string{it.replies[1], it.text}
		}
		it.text = ""
	} else if refusal != "" {
		mr.Add("a", "assistant_message", "", remote.Fields{"refusal": refusal, "done": true})
	}
}

// rcCloseReasoning ends the reasoning being streamed, with how long it took.
func (m *model) rcCloseReasoning() {
	it := &m.rc.items
	if it.reason == "" {
		return
	}
	took := time.Since(it.reasonAt).Milliseconds()
	it.thinkMs += took
	m.mirror().Update(it.reason, remote.Fields{"done": true, "took_ms": took})
	it.reason = ""
}

// rcToolEnd ends a call's item: its whole output, its diff, its pictures.
func (m *model) rcToolEnd(e agent.Event, parent string) {
	mr := m.mirror()
	id := m.callItem(e)
	status := "done"
	switch {
	case e.IsError && notFailure(e.Display):
		status = "attention"
	case e.IsError && (e.Display == "declined" || strings.HasPrefix(e.Display, "blocked") || strings.HasPrefix(e.Display, "needs approval") || e.Display == "not allowed by this command"):
		status = "denied"
	case e.IsError && (e.Display == "stopped" || strings.HasPrefix(e.Display, "stopped ·")):
		status = "stopped" // "stopped · 1.1s": a command stopped with its agent or turn
	case e.IsError:
		status = "error"
	}
	icon, _ := toolLook(e.Tool)
	f := remote.Fields{"name": e.Tool, "label": label(e.Tool), "icon": icon, "family": toolFamily(e.Tool), "status": status, "display": e.Display, "progress": nil, "size": nil}
	if e.Summary != "" {
		f["summary"] = e.Summary
	}
	if e.Output != "" {
		f["result"] = remote.Text(e.Output, e.Tool+"-result.txt")
		switch e.Tool {
		case "agent":
			f["result_format"] = "markdown"
		}
	}
	if e.Diff != "" {
		f["diff"] = remote.Text(e.Diff, "diff.txt")
		f["diff_format"] = "numbered"
		add, rem := 0, 0
		for _, l := range strings.Split(e.Diff, "\n") {
			switch {
			case strings.HasPrefix(l, "+"):
				add++
			case strings.HasPrefix(l, "-"):
				rem++
			}
		}
		f["added"], f["removed"] = add, rem
		if e.DiffMore > 0 {
			f["diff_more"] = e.DiffMore
		}
	}
	if e.ChangedFile != "" {
		f["path"], f["added"], f["removed"] = e.ChangedFile, e.Added, e.Removed
	} else if p := toolPath(e); p != "" {
		f["path"] = p
	}
	if e.Link != "" {
		f["link"] = e.Link
	}
	if len(e.Images) > 0 {
		var pics []any
		var blobs []*remote.Blob
		for i, img := range e.Images {
			b := remote.NewBlob(img.Data, fmt.Sprintf("%s-%d%s", e.Tool, i+1, extFor(img.MIME)), img.MIME)
			b.Alt = img.Note
			pics = append(pics, b)
			blobs = append(blobs, b)
		}
		f["images"] = pics
		m.deskPicture(e, blobs) // Kyro Desktop's Pictures tab
	}
	if len(e.Media) > 0 {
		m.rcMedia(e, f) // what a Kyro Cloud call made: its pictures and songs
	}
	if e.Took > 0 {
		f["duration_ms"] = e.Took.Milliseconds()
	}
	if n, ok := exitCode(e.Display); ok {
		f["exit_code"] = n
	}
	if e.IsError {
		f["reason"] = failReason(e.Display, e.Output)
	}
	if e.Auto {
		f["auto"] = true
	}
	if len(e.Flags) > 0 {
		f["flags"] = e.Flags
	}
	if mr.Has(id) {
		mr.Update(id, f)
	} else {
		if e.Sub != "" {
			f["sub"] = e.Sub
		}
		mr.Put(id, "tool_call", parent, f)
	}
	delete(m.rc.items.progress, id)
	switch e.Tool {
	case "todo_write":
		m.rcTodo()
	case "workflow":
		if !e.IsError && e.Display != "" {
			mr.Add("w", "workflow_phase", "", remote.Fields{"text": e.Display})
		}
	}
	m.rcWorkflow(false) // a workflow call, or a verify whose final checks failed
}

// rcMedia puts what a call made for the user (Kyro Cloud's pictures,
// animations and songs) in its item: the pictures in images (an
// animation's still, never a picture that repaints for ever in the
// conversation, with the GIF it stands for in moving), the songs in audio,
// every file in saved. A picture of at most 8 MiB rides with its bytes
// (a remote page shows it too); a larger one, the GIF and the song are
// file-backed and local-only (remote.FileBlob): never held in memory,
// never uploaded to the console. The pictures go to Kyro Desktop's
// Pictures tab, never as proof of the work (deskMade).
func (m *model) rcMedia(e agent.Event, f remote.Fields) {
	var pics, moving, clips, saved []any
	var made []madePic
	anyMoving := false
	for _, md := range e.Media {
		saved = append(saved, md.Path)
		name := filepath.Base(md.Path)
		switch md.Kind {
		case "image":
			var b *remote.Blob
			switch {
			case md.Poster != nil: // a GIF: its still
				b = remote.NewBlob(md.Poster, strings.TrimSuffix(name, filepath.Ext(name))+".poster.png", "image/png")
			case md.Data != nil:
				b = remote.NewBlob(md.Data, name, md.MIME)
			default: // larger than 8 MiB: from the file
				b = remote.FileBlob(md.Path, md.SHA, name, md.MIME)
			}
			b.Alt = cmpOrStr(md.Title, name)
			pics = append(pics, b)
			pm := madePic{still: b, path: md.Path, mime: md.MIME}
			if md.Poster != nil {
				mv := remote.FileBlob(md.Path, md.SHA, name, md.MIME) // the Lightbox plays it
				moving = append(moving, mv)
				pm.moving, anyMoving = mv, true
			} else {
				moving = append(moving, nil)
			}
			made = append(made, pm)
		case "audio":
			clips = append(clips, clipFields(md.Path, md.SHA, md.MIME, md.Title, md.Style, md.Lyrics, md.Seconds))
		}
	}
	if len(pics) > 0 {
		f["images"] = append(anyList(f["images"]), pics...)
		m.deskMade(e.Tool, made)
	}
	if anyMoving {
		f["moving"] = moving
	}
	if len(clips) > 0 {
		f["audio"] = clips
	}
	f["saved"] = saved
}

// clipFields is a song as an item carries it: its file (file-backed,
// local-only), its type, title, length, style and lyrics.
func clipFields(path, sha, mime, title, style, lyrics string, seconds float64) map[string]any {
	c := map[string]any{"clip": remote.FileBlob(path, sha, filepath.Base(path), mime), "mime": mime, "path": path,
		"duration_ms": int64(seconds * 1000)}
	if title != "" {
		c["title"] = title
	}
	if style != "" {
		c["style"] = style
	}
	if lyrics != "" {
		c["lyrics"] = remote.Text(lyrics, "lyrics.txt")
	}
	return c
}

// anyList is a field's list, or none.
func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

func cmpOrStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// historyMediaMax is how many made files a reopened conversation's history
// shows with their files (the newest); the older ones are named only.
const historyMediaMax = 200

// historyMedia is what the calls of a reopened conversation made (its
// log's "media" events), by call id in log order, as the history item
// shows them, with the pictures for the Pictures tab by call id (rcHistory
// lists them with their turn). No file is read: each is file-backed by the
// SHA-256 the log says (the window's core copies it, checking the hash). A
// file gone, or of another size than when it was made (changed since), is
// missing; past the newest historyMediaMax, not loaded. Each says when it
// was made and by which tool (the viewer's When and From).
func (m *model) historyMedia() (map[string][]any, []string, map[string][]madePic) {
	log := m.a.LogPath()
	if log == "" {
		return nil, nil, nil
	}
	items := session.Media(log)
	if len(items) == 0 {
		return nil, nil, nil
	}
	by := map[string][]any{}
	var order []string
	made := map[string][]madePic{}
	for i, md := range items {
		name := filepath.Base(md.Path)
		row := map[string]any{"name": name, "path": md.Path, "mime": md.MIME}
		if md.Tool != "" {
			row["tool"] = md.Tool
		}
		if !md.At.IsZero() {
			row["at"] = md.At.UnixMilli()
		}
		if md.Title != "" {
			row["title"] = md.Title
		}
		if md.Kind == "audio" {
			row["kind"] = "song"
			row["duration_ms"] = int64(md.Seconds * 1000)
			if md.Style != "" {
				row["style"] = md.Style
			}
			if md.Lyrics != "" {
				row["lyrics"] = remote.Text(md.Lyrics, "lyrics.txt")
			}
		} else {
			row["kind"] = "picture"
			if md.W > 0 && md.H > 0 {
				row["width"], row["height"] = md.W, md.H
			}
		}
		switch {
		case len(items)-i > historyMediaMax:
			row["not_loaded"] = true
		case len(md.SHA) != 64 || !sameFile(md.Path, md.Bytes):
			row["missing"] = true
		case md.Kind == "audio":
			row["clip"] = remote.FileBlob(md.Path, md.SHA, name, md.MIME)
		default:
			pm := madePic{path: md.Path, mime: md.MIME, tool: md.Tool, at: md.At}
			if md.PosterSHA != "" {
				still := posterOf(md.Path)
				if still == "" {
					row["missing"] = true
					break
				}
				pm.still = remote.FileBlob(still, md.PosterSHA, filepath.Base(still), "image/png")
				pm.moving = remote.FileBlob(md.Path, md.SHA, name, md.MIME)
				row["moving"] = pm.moving
			} else {
				pm.still = remote.FileBlob(md.Path, md.SHA, name, md.MIME)
			}
			pm.still.Alt = cmpOrStr(md.Title, name)
			row["picture"] = pm.still
			made[md.ID] = append(made[md.ID], pm)
		}
		if _, ok := by[md.ID]; !ok {
			order = append(order, md.ID)
		}
		by[md.ID] = append(by[md.ID], row)
	}
	return by, order, made
}

// sameFile reports a file that is there with the size it was made with
// (0: the log did not say).
func sameFile(path string, size int64) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && (size <= 0 || st.Size() == size)
}

// posterOf is the still saved beside an animation (<name>.poster.png, or
// -2 … when one was there already), "" when there is none.
func posterOf(gif string) string {
	stem := strings.TrimSuffix(gif, filepath.Ext(gif)) + ".poster"
	for i := 1; i < 10; i++ {
		p := stem + ".png"
		if i > 1 {
			p = stem + "-" + strconv.Itoa(i) + ".png"
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// rcTodo puts the task list as one item, updated at each todo_write in its
// turn; a later turn's todo_write starts an item of its own, so a page shows
// each turn the list it wrote, never a later turn's list in an earlier one.
func (m *model) rcTodo() {
	s := m.a.State()
	if s == nil {
		return
	}
	var items []any
	for _, t := range s.Todos {
		one := map[string]any{"text": t.Content, "status": t.Status}
		if !t.Started.IsZero() {
			one["started_at"] = t.Started.UnixMilli()
		}
		items = append(items, one)
	}
	mr := m.mirror()
	it := &m.rc.items
	if it.todo == "" || !mr.Has(it.todo) || it.todoTurn != it.turn {
		it.todo = mr.Add("todo", "todo", "", remote.Fields{"items": items})
		it.todoTurn = it.turn
		return
	}
	mr.Update(it.todo, remote.Fields{"items": items})
}

// rcBackground puts a background job or agent as its work-view item, and
// a line when it ends.
func (m *model) rcBackground(e agent.Event) {
	bg := e.Background
	if bg == nil {
		return
	}
	mr := m.mirror()
	var id string
	f := remote.Fields{"view": "work", "state": bg.State, "started_at": bg.Started.UnixMilli()}
	if !bg.Ended.IsZero() {
		f["ended_at"] = bg.Ended.UnixMilli()
	}
	if bg.StoppedBy != "" {
		f["stopped_by"] = bg.StoppedBy
	}
	if bg.Kind == tools.KindAgent {
		id = ""
		for _, r := range m.a.Runs() {
			if r.BgID == bg.ID {
				id = "run" + strconv.Itoa(r.ID)
			}
		}
		if id == "" {
			id = "bg" + strconv.Itoa(bg.ID)
		}
		f["role"], f["title"], f["task"], f["activity"], f["tool_calls"], f["background"] = bg.Role, bg.Name(), bg.Task, agentActivity(*bg), bg.Tools, !bg.Inline
		if bg.Report != "" {
			f["report"] = remote.Text(bg.Report, "report.md")
		}
		if len(bg.Files) > 0 {
			var files []any
			for _, fc := range bg.Files {
				files = append(files, map[string]any{"path": fc.Path, "added": fc.Added, "removed": fc.Removed})
			}
			f["files"] = files
		}
		if bg.Words != "" {
			f["words"] = bg.Words
		}
		if !bg.Running {
			f["state"] = map[string]string{"finished": "finished", "failed": "failed", "stopped": "stopped"}[bg.State]
			if f["state"] == "" {
				f["state"] = "finished"
			}
		} else {
			f["state"] = "running"
		}
	} else {
		id = "job" + strconv.Itoa(bg.ID)
		f["label"], f["command"], f["pid"], f["log"] = bg.Label, bg.Command, bg.PID, bg.Log
		if len(bg.Tail) > 0 {
			f["tail"] = anyStrings(bg.Tail)
		}
		if !bg.Running {
			f["exit_code"] = bg.Exit
		}
	}
	if mr.Has(id) {
		mr.Update(id, f)
	} else {
		kind := "job"
		if bg.Kind == tools.KindAgent {
			kind = "agent"
		}
		mr.Put(id, kind, "", f)
	}
	if e.Text != "" && !bg.Running && !bg.Inline {
		mr.Add("n", "notice", "", remote.Fields{"text": e.Text, "level": levelOf(e.Level), "tag": "background", "item": id})
	}
}

// agentActivity is what an agent does now as the screen says it: the
// tool's label, not its name ("Shell npm test", not "run_shell_command
// npm test", which is how the model is told it).
func agentActivity(bg tools.BackgroundItem) string {
	a := bg.ScreenActivity()
	name, rest, _ := strings.Cut(a, " ")
	if l, known := toolLabel[name]; known {
		return strings.TrimSpace(l + " " + rest)
	}
	return a
}

// rcJobTails sends the last lines of each shell job that runs, when they
// change: a job's start and end come as events, its output does not, and
// the window's work view (and a console page) show it as it comes. Looked
// at with the state (four times a second in a turn, every 2 s idle while
// the window shows the session); a job's log is read once a second at most.
func (m *model) rcJobTails() {
	if m.a == nil {
		return
	}
	mr := m.mirror()
	for _, bg := range m.a.Background() {
		if bg.Kind != tools.KindShell || !bg.Running || len(bg.Tail) == 0 {
			continue
		}
		id := "job" + strconv.Itoa(bg.ID)
		if f := mr.Get(id); f == nil || sameLines(f["tail"], bg.Tail) {
			continue
		}
		mr.Update(id, remote.Fields{"tail": anyStrings(bg.Tail)})
	}
}

// sameLines reports whether a field sent before holds these lines (as
// the mirror keeps text: cleaned).
func sameLines(v any, lines []string) bool {
	was, _ := v.([]any)
	if len(was) != len(lines) {
		return false
	}
	for i, l := range lines {
		if s, _ := was[i].(string); s != remote.Clean(l) {
			return false
		}
	}
	return true
}

// rcTurnEnd is a turn's closing lines as an item.
func (m *model) rcTurnEnd(e agent.Event) {
	// The stop is done: "Stopping…" goes, and the turn's end says Stopped.
	if id := m.rc.items.stopping; id != "" {
		m.mirror().Remove(id)
		m.rc.items.stopping = ""
	}
	// The turn may have written files: the @ list reads the folder again
	// when next asked (rcComplete), not on a timer.
	m.rc.files.mu.Lock()
	m.rc.files.at = time.Time{}
	m.rc.files.mu.Unlock()
	status := ""
	switch {
	case e.Unverified && e.NoChecks:
		status = "no_checks"
	case e.ChecksFailed:
		status = "failing"
	case e.Unverified:
		status = "unchecked"
	case len(e.Evidence) > 0:
		status = "checked"
	default:
		status = "none"
	}
	outcome := "done"
	if m.stopping {
		outcome = "stopped"
	}
	f := remote.Fields{"outcome": outcome, "checks": status, "tool_calls": m.toolCount, "duration_ms": time.Since(m.turnStart).Milliseconds()}
	if len(e.Evidence) > 0 {
		f["evidence"] = anyStrings(e.Evidence)
	}
	if len(e.Changed) > 0 {
		f["changed"] = changesList(e.Changed)
	}
	var still []any
	for _, it := range m.a.Background() {
		if it.Running && it.Owner == "" {
			still = append(still, it.Name())
		}
	}
	if len(still) > 0 {
		f["still_working"] = still
	}
	if e.Suggest != "" {
		f["suggestion"] = e.Suggest
	}
	// The turn's figures, as the page's "This turn" shows them.
	it := &m.rc.items
	st := m.a.Stats()
	if st.LastTPS > 0 {
		f["write_tps"] = round1(st.LastTPS)
	}
	if it.thinkMs > 0 {
		f["think_ms"] = it.thinkMs
	}
	if st.TTFT > 0 {
		f["ttft_ms"] = int(st.TTFT * 1000)
	}
	in, out := m.a.TokensInOut()
	if d := in - it.inAt; d > 0 {
		f["tokens_in"] = d
	}
	if d := out - it.outAt; d > 0 {
		f["tokens_out"] = d
	}
	if used := m.ctxUsed(); used > 0 {
		f["context_used"] = used
	}
	m.mirror().Add("e", "turn_end", "", f)
}

// rcUser mirrors a message the user sent: from the terminal, or from a
// page (from), with its note.
func (m *model) rcUser(text, note string, shell, private bool) {
	m.rcUserAdd(m.rcUserFields(text, note, shell, private))
}

// rcUserFields are a user message's fields, as rcUser mirrors them.
func (m *model) rcUserFields(text, note string, shell, private bool) remote.Fields {
	// at: when it was sent (Kyro Desktop's sessions view shows the time).
	f := remote.Fields{"text": text, "from": "terminal", "at": time.Now().UnixMilli()}
	if note != "" {
		f["note"] = note
	}
	if shell {
		f["shell"] = true
	}
	if private {
		f["private"] = true
	}
	if fr := m.rc.items.from; fr != nil {
		f["from"], f["command_id"] = "remote", fr.id
		if fr.shown != "" {
			f["text"] = fr.shown
		}
		if len(fr.attachments) > 0 {
			f["attachments"] = fr.attachments
		}
		if len(fr.pastes) > 0 {
			f["pastes"] = fr.pastes
		}
	}
	return f
}

// rcUserAdd mirrors a user message with its fields (rcUserFields).
func (m *model) rcUserAdd(f remote.Fields) {
	turn := len(m.a.Turns()) + 1
	f["turn"] = turn
	id := m.mirror().Add("u", "user_message", "", f)
	it := &m.rc.items
	it.lastUser = id
	if it.turnUser == nil {
		it.turnUser = map[int]string{}
	}
	it.turnUser[turn] = id
}

// rcDropUnread takes away the last n of ids, user messages Kyro never read
// (taken back to the box, or given back by a stop), and forgets them all.
func (m *model) rcDropUnread(ids *[]string, n int) {
	all := *ids
	*ids = nil
	if n > len(all) {
		n = len(all)
	}
	it := &m.rc.items
	for _, id := range all[len(all)-n:] {
		m.mirror().Remove(id)
		if it.lastUser == id {
			it.lastUser = ""
		}
		for turn, u := range it.turnUser {
			if u == id {
				delete(it.turnUser, turn)
			}
		}
	}
}

// deskQuiet reports a line Kyro Desktop keeps out of the conversation and
// out of a page's command results: "Stopping…", which its activity strip
// says while the turn stops; the turn's end says Stopped. (A page watching
// the session kept it a minute as its Stop's answer, after the turn had
// stopped: in Kyro Code the notice is in the conversation and goes with
// the turn's end.)
func (m *model) deskQuiet(text string) bool {
	return text == "Stopping…" && m.desk != nil
}

// rcNotice mirrors a line the screen says, with the fields of a line that
// says what to do apart (sayHint: hint, code, action; nil for none).
func (m *model) rcNotice(text, level string, extra map[string]any) {
	if m.deskQuiet(text) {
		return
	}
	text = product.Say(text) // Kyro Desktop's words in its window
	f := remote.Fields{"text": text, "level": levelOf(level)}
	if tag := noticeTag(text); tag != "" {
		f["tag"] = tag
	}
	for k, v := range extra {
		if hint, ok := v.(string); ok && k == "hint" {
			v = product.Say(hint) // what to do, in the window's words too
		}
		f[k] = v
	}
	if code, _ := extra["code"].(string); code == "no_model" {
		f["tag"] = "no_model" // the page draws it as its own row while no model is chosen
	}
	id := m.mirror().Add("n", "notice", "", f)
	if text == "Stopping…" {
		m.rc.items.stopping = id
	}
}

// rcPrinted mirrors a block the screen prints that no item shows: its text
// without colours, as a command's output.
func (m *model) rcPrinted(b block) {
	if m.rc.cover > 0 {
		return
	}
	s := b(100)
	if s == hiddenBlock {
		return
	}
	text := strings.TrimRight(ansi.Strip(s), "\n ")
	if strings.TrimSpace(text) == "" {
		return
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	m.mirror().Add("o", "command_output", "", remote.Fields{"text": remote.Text(dedent(strings.Join(lines, "\n")), "output.txt")})
}

// rcReset starts the transcript again (/new, /fork, /resume), with the
// conversation in brief first when there is one.
func (m *model) rcReset(reason string) {
	it := &m.rc.items
	it.text, it.reason, it.turnUser, it.lastUser, it.todo = "", "", nil, "", ""
	mr := m.mirror()
	if !mr.Keeping() { // nothing to start again while remote control is off
		m.regSync(true)
		return
	}
	var items []remote.Item
	if reason == "new" {
		items = append(items, remote.Item{ID: mr.NewID("w"), Kind: "welcome", Fields: remote.Fields{"mode": m.a.Mode().String()}})
	} else if h := m.rcHistory(); h != nil {
		items = append(items, remote.Item{ID: mr.NewID("h"), Kind: "history", Fields: h})
	}
	mr.Reset(reason, items...)
	// The conversation changed (/new, /resume, /fork): while remote
	// control is on it keeps the chat, which the new conversation's log
	// records, so it comes back to this chat when it is opened again.
	if m.rcLinked() {
		m.rc.recorded = ""
		m.rcRecord()
	}
	m.regSync(true)
}

// rcHistory is the conversation in brief: each turn's message and replies,
// and what its calls made (media: Kyro Cloud's pictures and songs, from the
// log). What calls made that are not in the messages any more (a
// compaction took their turns) or in turns past the 50 shown comes first,
// as earlier_media: nothing made is hidden.
func (m *model) rcHistory() remote.Fields {
	msgs := m.a.Messages()
	if len(msgs) == 0 {
		return nil
	}
	byCall, order, pics := m.historyMedia()
	used := map[string]bool{}
	turnOf := map[string]int{} // the turn (from 1) each call's files are shown under
	var turns []any
	var cur map[string]any
	var replies, media []any
	tools := 0
	flush := func() {
		if cur != nil {
			cur["replies"], cur["tools"] = replies, tools
			if len(media) > 0 {
				cur["media"] = media
			}
			turns = append(turns, cur)
		}
	}
	for _, msg := range msgs {
		switch msg.Role {
		case "user":
			s, ok := session.TypedText(msg.Content)
			if !ok {
				continue // a tool's result or Kyro's own note
			}
			flush()
			cur, replies, media, tools = map[string]any{"user": s}, nil, nil, 0
		case "assistant":
			if s, _ := msg.Content.(string); strings.TrimSpace(s) != "" {
				replies = append(replies, s)
			}
			tools += len(msg.ToolCalls)
			if cur == nil {
				continue
			}
			for _, tc := range msg.ToolCalls {
				if made, ok := byCall[tc.ID]; ok && !used[tc.ID] {
					used[tc.ID] = true
					turnOf[tc.ID] = len(turns) + 1
					for _, r := range made {
						r.(map[string]any)["turn"] = len(turns) + 1 // the viewer's From
					}
					media = append(media, made...)
				}
			}
		}
	}
	flush()
	earlier := 0
	var before []any // the turns not shown
	if len(turns) > 50 {
		earlier = len(turns) - 50
		for _, t := range turns[:earlier] {
			before = append(before, anyList(t.(map[string]any)["media"])...)
		}
		turns = turns[earlier:]
	}
	var gone []any // the calls a compaction took, oldest first
	for _, id := range order {
		if !used[id] {
			gone = append(gone, byCall[id]...)
		}
	}
	h := remote.Fields{"turns": turns, "earlier": earlier}
	if all := append(gone, before...); len(all) > 0 {
		h["earlier_media"] = all
	}
	// The pictures in the Pictures tab again, each with the turn it was
	// made in (none for a call a compaction took: "earlier") and when.
	var made []madePic
	for _, id := range order {
		for _, pm := range pics[id] {
			pm.turn = turnOf[id]
			made = append(made, pm)
		}
	}
	if len(made) > 0 {
		m.deskMade("", made)
	}
	return h
}

// rcRewound takes the conversation back to before turn: the user's
// message of that turn and everything after it go.
func (m *model) rcRewound(turn int) {
	id := m.rc.items.turnUser[turn]
	if id == "" || !m.mirror().Truncate(id) {
		m.rcReset("rewind")
	}
	m.rc.items.text, m.rc.items.reason = "", ""
}

// ---- small helpers ----

// toolFamily is what kind of work a call does, as a page names its steps
// ("Ran npm test", "Read main.go", "Edited retry.ts"): command, read,
// edit, write, search, web, agent, media (Kyro Cloud's pictures and
// songs), mcp (a server's tool, server__tool) or other.
func toolFamily(tool string) string {
	switch tool {
	case "run_shell_command", "try_checks", "verify":
		return "command"
	case "read_file", "lsp":
		return "read"
	case "edit":
		return "edit"
	case "write_file":
		return "write"
	case "glob", "grep_search", "repo_map", "session_search":
		return "search"
	case "web_search", "web_fetch":
		return "web"
	case "agent":
		return "agent"
	case "make_picture", "retouch_picture", "make_song":
		return "media" // Kyro Cloud's: what they made shows in the row
	}
	if strings.Contains(tool, "__") {
		return "mcp"
	}
	return "other"
}

var noticeTags = []struct {
	prefix, tag string
}{
	{"Queued for when", "queued"}, {"Stopping…", "stopped"}, {"Stopped.", "stopped"}, {"Taken back", "taken_back"},
	{"Your messages Kyro had not read", "taken_back"}, {"Kyro carries on", "carry_on"}, {"Weekly", "weekly_limit"},
	{"Hook", "hook"}, {"Bypass", "bypass"}, {"No model is chosen", "no_model"},
	{"Auto: free hand", "mode"}, {"Ask: reads freely", "mode"}, // setMode's lines: a page draws them quiet
}

// noticeTag is what kind of line a notice is, from its words.
func noticeTag(text string) string {
	t := strings.TrimSpace(text)
	for _, n := range noticeTags {
		if strings.HasPrefix(t, n.prefix) {
			return n.tag
		}
	}
	if strings.Contains(t, "kept out of the chat as") {
		return "secrets"
	}
	return ""
}

func levelOf(l string) string {
	switch l {
	case "info", "warn", "error", "ok", "limit":
		return l
	}
	return "info"
}

func anyStrings(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func changesList(cs []snapshot.Change) []any {
	var out []any
	for _, c := range cs {
		out = append(out, map[string]any{"path": c.Path, "added": c.Added, "removed": c.Removed, "binary": c.Binary})
	}
	return out
}

var exitRE = regexp.MustCompile(`(?:^|\b)exit (-?\d+)\b`)

// exitCode is the exit code a command's line says.
func exitCode(display string) (int, bool) {
	if m := exitRE.FindStringSubmatch(display); m != nil {
		n, err := strconv.Atoi(m[1])
		return n, err == nil
	}
	return 0, false
}

// failReason is why a call failed, up to two lines, said once: a result
// line that is only the start of the output cut short (the line Kyro makes
// when a tool gives none) is left out, as the output says it in full; a
// result line of its own ("exit 1", "declined") comes first.
func failReason(display, output string) string {
	words := func(s string) string { return strings.Join(strings.Fields(remote.Clean(s)), " ") }
	d := words(strings.TrimSuffix(strings.TrimSpace(display), "…"))
	if d == "" || strings.HasPrefix(words(output), d) {
		return twoLines(output)
	}
	return twoLines(display + "\n" + output)
}

// twoLines is the first two lines of s that say something.
func twoLines(s string) string {
	var out []string
	for _, l := range strings.Split(remote.Clean(s), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, strings.TrimSpace(l))
		}
		if len(out) == 2 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// toolPath is the file a write or an edit changed, from its summary.
func toolPath(e agent.Event) string {
	switch e.Tool {
	case "write_file", "edit", "read_file":
		return strings.TrimSpace(strings.SplitN(e.Summary, " ", 2)[0])
	}
	return ""
}

func extFor(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav":
		return ".wav"
	}
	return ""
}

// dedent takes away the indent every line shares.
func dedent(s string) string {
	lines := strings.Split(s, "\n")
	cut := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " "))
		if cut < 0 || n < cut {
			cut = n
		}
	}
	if cut <= 0 {
		return s
	}
	for i, l := range lines {
		if len(l) >= cut {
			lines[i] = l[cut:]
		}
	}
	return strings.Join(lines, "\n")
}
