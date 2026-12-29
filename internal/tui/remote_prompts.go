package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Prompts as items a page answers (the console's kyro-harness-remote.md,
// 4.3 and 14.5): the one on the screen, as the screen shows them (a
// permission box, then a question, then a one-line field, then a picker),
// added when it opens and settled with resolved when it closes, whoever
// answered. A page's answer goes through the box's own functions.

// rcPrompts is the prompt on the screen as the page knows it.
type rcPrompts struct {
	shown   any    // the open prompt (*permState, *askState, *inputState or *picker)
	id      string // its item id
	opts    []pickItem
	answer  *rcAnswer // how it was just answered
	remote  string    // the page command answering it now ("" for the terminal)
	doc     string    // the document item printed before the question being opened
	options map[string]int
}

// rcAnswer is how a prompt was answered, for its resolved field.
type rcAnswer struct {
	option, action, text, label string
	dismissed                   bool
	cmd                         string // the page command that answered ("" for the terminal)
}

// note keeps how the prompt was answered, by the page command answering
// now when there is one.
func (p *rcPrompts) note(a *rcAnswer) {
	a.cmd = p.remote
	p.answer = a
}

// visiblePrompt is the prompt the screen shows now and its kind.
func (m *model) visiblePrompt() (any, string) {
	switch {
	case m.perm != nil:
		return m.perm, "permission"
	case m.ask != nil:
		return m.ask, "question"
	case m.input != nil:
		return m.input, "field"
	case m.pick != nil:
		return m.pick, "picker"
	}
	return nil, ""
}

// rcWatchPrompts settles the prompt that closed and adds the one that
// opened; it runs after every message the screen takes.
func (m *model) rcWatchPrompts() string {
	cur, kind := m.visiblePrompt()
	p := &m.rc.ask
	if cur == p.shown {
		return ""
	}
	mr := m.mirror()
	if p.id != "" {
		res := map[string]any{"by": "cancelled"}
		if a := p.answer; a != nil {
			res["by"] = "terminal"
			if a.cmd != "" {
				res["by"], res["command_id"] = "remote", a.cmd
			}
			if a.option != "" {
				res["option_id"] = a.option
			}
			if a.action != "" {
				res["action"] = a.action
			}
			if a.text != "" {
				res["text"] = a.text
			}
			if a.label != "" {
				res["label"] = a.label
			}
			if a.dismissed {
				res["dismissed"] = true
			}
		}
		mr.Update(p.id, remote.Fields{"resolved": res})
	}
	p.shown, p.id, p.answer, p.opts = cur, "", nil, nil
	m.regSync(true) // kyro ps: an answer is waiting on the page, or no more
	if cur == nil {
		return ""
	}
	var f remote.Fields
	switch kind {
	case "permission":
		f = m.rcPermission(m.perm)
	case "question":
		f = m.rcQuestion(m.ask)
	case "field":
		f = rcField(m.input)
	case "picker":
		f = m.rcPicker(m.pick)
	}
	p.id = mr.Add("p", kind, "", f)
	m.rcPromptOpened(p.id)
	return p.id
}

// rcPromptsOff settles the prompt the page knew, as remote control ends.
func (m *model) rcPromptsOff() { m.rc.cmd.pending = nil }

// rcPermission is a permission box as an item.
func (m *model) rcPermission(ps *permState) remote.Fields {
	r := ps.req
	opts := permOptions(r)
	title := "Allow " + label(r.Tool) + "?"
	switch r.Tool {
	case "run_shell_command":
		title = "Run this command?"
	case "write_file", "edit":
		title = "Change this file?"
	}
	f := remote.Fields{"title": title, "tool": r.Tool, "summary": r.Summary, "category": string(r.Verdict.Category)}
	if r.Args != nil {
		f["input"] = map[string]any(r.Args)
	}
	if r.Verdict.Reason != "" {
		f["reason"] = r.Verdict.Reason
	}
	if r.Verdict.Ask != "" {
		f["reason"] = r.Verdict.Ask // the check's own question, as the box shows it
	}
	if r.Verdict.Detail != "" {
		f["detail"] = r.Verdict.Detail
	}
	if r.Sub != "" {
		f["sub"] = r.Sub
	}
	if r.Remember != "" {
		f["remember"] = r.Remember
	}
	pv := r.Preview
	if pv == nil && (r.Tool == "write_file" || r.Tool == "edit") {
		// A file here: the change as the box shows it (changeLook).
		path, _ := r.Args["file_path"].(string)
		diff, added, removed, isNew, err := tools.PreviewChange(m.o.Root, r.Tool, r.Args)
		pv = &agent.ChangePreview{Diff: diff, Added: added, Removed: removed, IsNew: isNew, Path: tools.ShowPath(m.o.Root, path), Err: err}
	}
	if pv != nil {
		prev := map[string]any{"path": pv.Path, "added": pv.Added, "removed": pv.Removed, "new_file": pv.IsNew, "diff_format": "numbered"}
		if pv.Diff != "" {
			prev["diff"] = remote.Text(pv.Diff, "preview.txt")
		}
		if pv.Err != nil {
			prev["error"] = pv.Err.Error()
		}
		f["preview"] = prev
	}
	options := []any{map[string]any{"id": "once", "label": opts[0], "style": "primary"}}
	if len(opts) == 3 {
		options = append(options, map[string]any{"id": "always", "label": opts[1]})
	}
	options = append(options, map[string]any{"id": "no", "label": opts[len(opts)-1], "style": "danger", "with_text": true})
	f["options"] = options
	return f
}

// rcQuestion is a question box as an item.
func (m *model) rcQuestion(a *askState) remote.Fields {
	q := a.q
	f := remote.Fields{"text": q.Text, "allow_text": true, "text_max": 4000}
	if q.Header != "" {
		f["header"] = q.Header
	}
	other := q.Other
	if other == "" {
		other = "Something else"
	}
	f["text_label"] = other
	if q.OtherDetail != "" {
		f["placeholder"] = q.OtherDetail
	} else {
		f["placeholder"] = "type your own answer"
	}
	var options []any
	for i, o := range q.Options {
		one := map[string]any{"id": "o" + strconv.Itoa(i), "label": o}
		if i < len(q.Details) && q.Details[i] != "" {
			one["description"] = q.Details[i]
		}
		if i == q.Recommended {
			one["recommended"] = true
		}
		options = append(options, one)
	}
	if len(options) > 0 {
		f["options"] = options
	}
	if m.rc.ask.doc != "" {
		f["document"] = m.rc.ask.doc
		m.rc.ask.doc = ""
	}
	return f
}

// rcField is a one-line field as an item: a key's never shown.
func rcField(in *inputState) remote.Fields {
	f := remote.Fields{"label": in.label, "text_max": 4096}
	if in.hint != "" {
		f["hint"] = in.hint
	}
	if in.mask {
		f["mask"] = true
	} else if in.text != "" {
		f["value"] = in.text
	}
	return f
}

var keyIDRE = regexp.MustCompile(`[^A-Za-z0-9._:-]`)

// rcPicker is a picker as an item: its rows (every row, before any
// filter), its own keys as actions.
func (m *model) rcPicker(p *picker) remote.Fields {
	items := p.items
	if p.all != nil {
		items = p.all
	}
	m.rc.ask.opts = items
	f := remote.Fields{"title": remote.Clean(product.Say(p.title))}
	var options []any
	nTurns := 0
	if p.turns {
		nTurns = len(m.a.Turns())
	}
	for i, it := range items {
		if i >= 1000 {
			break
		}
		one := map[string]any{"id": "i" + strconv.Itoa(i), "label": orNoName(it.Label)}
		if t, ok := it.Value.(int); ok && p.turns && t >= 0 && t < nTurns {
			one["turn"] = t + 1 // as the user message's own turn says it (fork's "All of it" has none)
		}
		if it.Detail != "" {
			one["description"] = it.Detail
		}
		if cells := p.cells; p.all != nil {
			if i < len(p.allCells) {
				one["description"] = rcFigures(it, p.allCells[i])
			}
		} else if i < len(cells) {
			one["description"] = rcFigures(it, cells[i])
		}
		if g, ok := p.groups[i]; ok && p.all == nil {
			one["group"] = g
		}
		if p.cur > 0 && p.cur-1 == i && p.all == nil {
			one["current"] = true
		}
		if why := m.pickOffPage(it); why != "" {
			one["disabled"], one["description"] = true, why
		}
		options = append(options, one)
	}
	f["options"] = options
	if len(items) > 0 {
		f["selected"] = "i" + strconv.Itoa(clampSel(p.sel, len(items)))
	}
	if p.filter {
		f["filter"] = true
	}
	if p.required {
		f["required"] = true
	}
	if p.wrap {
		f["wrap"] = true
	}
	if p.note != "" {
		f["note"] = product.Say(p.note)
	}
	var actions []any
	for _, k := range p.keys {
		actions = append(actions, map[string]any{"id": keyIDRE.ReplaceAllString(k.key, "_"), "label": orNoName(k.label)})
	}
	if len(actions) > 0 {
		f["actions"] = actions
	}
	return f
}

// pickTerminalOnly says why a picker row only the terminal can do is not
// offered on a page ("" for a row a page can choose).
func pickTerminalOnly(it pickItem) string {
	if _, ok := it.Value.(terminalPick); ok {
		return "Only in the terminal"
	}
	l := strings.ToLower(it.Label)
	switch {
	case strings.HasPrefix(l, "no, quit"):
		return "Only in the terminal"
	case strings.Contains(l, "open in the editor") || strings.Contains(l, "in your editor"):
		return "Only in the terminal"
	}
	return ""
}

// pickOffPage is pickTerminalOnly for the prompt as this session shows it.
// A session of Kyro Desktop's runs on the user's own computer, as the
// terminal does: what a terminalPick row does (a browser page opened, the
// clipboard) happens there, so the window offers it. What needs the
// terminal itself stays off: an editor that would hold a terminal (the
// window opens files in their own app), and quitting (the window's own).
// /instructions' "Open in" is the window's to do: its editor opens the
// file beside it (Desktop.Edit).
func (m *model) pickOffPage(it pickItem) string {
	if m.desk == nil {
		return pickTerminalOnly(it)
	}
	if _, ok := it.Value.(terminalPick); ok {
		return ""
	}
	if it.Value == "edit" && m.desk.edit != nil {
		return ""
	}
	l := strings.ToLower(it.Label)
	switch {
	case strings.HasPrefix(l, "no, quit"):
		return "Quit from Kyro Desktop's window"
	case strings.HasPrefix(l, "open in ") && strings.Contains(strings.ToLower(it.Detail), "saved when you close it"),
		strings.Contains(l, "open in the editor") || strings.Contains(l, "in your editor"):
		return "Not in Kyro Desktop: open the file itself"
	}
	return ""
}

// orNoName is a label, or "(no name)" for an empty one: the page needs one.
func orNoName(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(no name)"
	}
	return s
}

// The screen's answers, noted for resolved.

// rcAnsweredPerm notes a permission answer.
func (m *model) rcAnsweredPerm(a agent.PermissionAnswer) {
	if m.perm == nil {
		return
	}
	opts := permOptions(m.perm.req)
	switch {
	case a.Allow && a.Always:
		m.rc.ask.note(&rcAnswer{option: "always", label: opts[1]})
	case a.Allow:
		m.rc.ask.note(&rcAnswer{option: "once", label: opts[0]})
	default:
		m.rc.ask.note(&rcAnswer{option: "no", label: opts[len(opts)-1], text: a.Reason})
	}
}

// rcStoppedBox notes the permission box just closed by a stop (ctrl+c on
// it, or Stop on the page) as dismissed: nobody picked "No" in it.
func (m *model) rcStoppedBox() {
	if a := m.rc.ask.answer; a != nil {
		*a = rcAnswer{dismissed: true, cmd: a.cmd}
	}
}

// rcAnsweredAsk notes a question's answer.
func (m *model) rcAnsweredAsk(s string) {
	if m.ask == nil {
		return
	}
	if s == tools.NoAnswer {
		m.rc.ask.note(&rcAnswer{dismissed: true})
		return
	}
	for i, o := range m.ask.q.Options {
		if o == s {
			m.rc.ask.note(&rcAnswer{option: "o" + strconv.Itoa(i), label: o})
			return
		}
	}
	m.rc.ask.note(&rcAnswer{text: s})
}

// rcAnsweredPick notes a picker's row (or one of its keys, or Esc).
func (m *model) rcAnsweredPick(p *picker, it *pickItem, key string) {
	if it == nil {
		m.rc.ask.note(&rcAnswer{dismissed: true})
		return
	}
	all := p.items
	if p.all != nil {
		all = p.all
	}
	a := &rcAnswer{label: it.Label}
	defer m.rc.ask.note(a)
	for i, x := range all {
		if x.Label == it.Label && x.Detail == it.Detail {
			a.option = "i" + strconv.Itoa(i)
			break
		}
	}
	if key != "" {
		a.action = keyIDRE.ReplaceAllString(key, "_")
	}
}

// rcAnsweredField notes a field's answer: a key's text is never kept.
func (m *model) rcAnsweredField(in *inputState, text string, dismissed bool) {
	a := &rcAnswer{dismissed: dismissed}
	if !dismissed && !in.mask {
		a.text = text
	}
	m.rc.ask.note(a)
}

// rcAnswer applies a page's answer to the prompt on the screen, through the
// prompt's own functions.
func (m *model) rcAnswer(c rcCmdMsg, res *rcResult) tea.Cmd {
	p := &m.rc.ask
	cur, kind := m.visiblePrompt()
	if cur == nil || c.RequestID != p.id || cur != p.shown {
		return res.refuse("No prompt waits with that id: it was answered or closed.")
	}
	text := c.Text
	p.remote = c.ID
	defer func() { p.remote = "" }()
	res.what = "answered"
	switch kind {
	case "permission":
		r := m.perm.req
		switch {
		case c.Dismiss:
			m.rcAnsweredPerm(agent.PermissionAnswer{})
			return m.answerPerm(agent.PermissionAnswer{})
		case c.OptionID == "once":
			m.rcAnsweredPerm(agent.PermissionAnswer{Allow: true})
			return m.answerPerm(agent.PermissionAnswer{Allow: true})
		case c.OptionID == "always":
			if len(permOptions(r)) != 3 {
				return res.refuse("Don't ask again is not offered here.")
			}
			m.rcAnsweredPerm(agent.PermissionAnswer{Allow: true, Always: true})
			return m.answerPerm(agent.PermissionAnswer{Allow: true, Always: true})
		case c.OptionID == "no":
			a := agent.PermissionAnswer{Reason: strings.TrimSpace(text)}
			m.rcAnsweredPerm(a)
			return m.answerPerm(a)
		}
	case "question":
		q := m.ask.q
		switch {
		case c.Dismiss:
			m.rcAnsweredAsk(tools.NoAnswer)
			return m.answerAsk(tools.NoAnswer)
		case c.OptionID != "":
			i, err := strconv.Atoi(strings.TrimPrefix(c.OptionID, "o"))
			if err != nil || i < 0 || i >= len(q.Options) {
				break
			}
			m.rcAnsweredAsk(q.Options[i])
			return m.answerAsk(q.Options[i])
		case strings.TrimSpace(text) != "":
			m.rcAnsweredAsk(text)
			return m.answerAsk(text)
		}
	case "field":
		in := m.input
		if c.Dismiss {
			m.rcAnsweredField(in, "", true)
			m.input = nil
			if in.onCancel != nil {
				return tea.Batch(m.say("Cancelled.", "info"), in.onCancel())
			}
			return m.say("Cancelled.", "info")
		}
		m.rcAnsweredField(in, text, false)
		m.input, in.offered = nil, false
		return in.onSubmit(strings.TrimSpace(text))
	case "picker":
		pk := m.pick
		if c.Dismiss {
			if pk.required {
				return res.refuse("This choice has to be made: it cannot be closed here.")
			}
			m.rcAnsweredPick(pk, nil, "")
			m.pick = nil
			m.fromSettings = false
			if pk.onClose != nil { // closed in the window or on the console: as esc here
				return pk.onClose()
			}
			return nil
		}
		i, err := strconv.Atoi(strings.TrimPrefix(c.OptionID, "i"))
		if err != nil || i < 0 || i >= len(p.opts) {
			break
		}
		it := p.opts[i]
		if res.desk && m.desk != nil {
			if why := m.pickOffPage(it); why != "" {
				return res.refuse(why + ".")
			}
		} else if pickTerminalOnly(it) != "" {
			return res.refuse("That choice is made in the terminal only.")
		}
		if c.Action != "" {
			for _, k := range pk.keys {
				if keyIDRE.ReplaceAllString(k.key, "_") == c.Action {
					m.rcAnsweredPick(pk, &it, k.key)
					m.pick = nil
					cmd := k.do(it)
					if in := m.input; in != nil && text != "" {
						// The key opened a field and the page sent its text
						// along: it is typed and entered.
						m.rcWatchPrompts()
						m.rcAnsweredField(in, text, false)
						m.input, in.offered = nil, false
						return tea.Batch(cmd, in.onSubmit(strings.TrimSpace(text)))
					}
					return cmd
				}
			}
			break
		}
		m.rcAnsweredPick(pk, &it, "")
		m.pick = nil
		if pk.onPick != nil {
			return pk.onPick(it)
		}
		return nil
	}
	return res.refuse(fmt.Sprintf("That answer does not fit the %s on the screen.", kind))
}
