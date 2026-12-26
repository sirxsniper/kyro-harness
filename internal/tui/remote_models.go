package tui

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// A page chooses the model as /model does (the console's
// kyro-harness-remote.md, 14.12): the model, submodel and vision controls
// list the models the servers give, read in the background and kept, and a
// choice goes through the picker's own path, so a model the console has
// not loaded asks first and nothing loads without that answer.

// rcModels is the model list the page's controls show.
type rcModels struct {
	list    []ModelChoice
	at      time.Time // when it was read (zero: never)
	reading bool
}

// rcModelsEvery is how often the list is read again while a page is open.
const rcModelsEvery = time.Minute

// rcModelsMax is the most options a control may have.
const rcModelsMax = 100

// rcModelsRefresh reads the model list again in the background, while
// remote control is on: when it starts, after a connection, a sign-in or
// /model, and at most once a minute while a page is open (rcOnTick).
func (m *model) rcModelsRefresh() tea.Cmd {
	list := m.o.ListModels
	if !m.rcOn() || list == nil || m.rc.models.reading {
		return nil
	}
	m.rc.models.reading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		choices := list(ctx)
		return funcMsg(func(m *model) tea.Cmd {
			m.rc.models.reading = false
			return m.rcModelsTake(choices)
		})
	}
}

// rcModelsTake keeps a model list just read (by the page's refresh or a
// picker) for the controls. An empty one (no server answered) keeps the
// last.
func (m *model) rcModelsTake(choices []ModelChoice) tea.Cmd {
	if len(choices) == 0 {
		m.rc.models.at = time.Now() // tried: the next try waits its minute
		return nil
	}
	m.rc.models.list, m.rc.models.at = choices, time.Now()
	return m.rcStateNow()
}

// rcModelsDue reads the list again when a page is open and it is over a
// minute old.
func (m *model) rcModelsDue() tea.Cmd {
	if m.rc.status.Viewers <= 0 || time.Since(m.rc.models.at) < rcModelsEvery {
		return nil
	}
	return m.rcModelsRefresh()
}

// modelValue is a model as a control's value: "<server>/<model id>".
func modelValue(server, id string) string { return server + "/" + id }

// rcModelChoices is the list the controls offer: the one read, with the
// model in use first when it is not in it (not read yet).
func (m *model) rcModelChoices() []ModelChoice {
	list := m.rc.models.list
	if !m.a.HasModel() {
		return list
	}
	mm := m.a.Model()
	for _, c := range list {
		if c.Provider == mm.Provider && c.Info.ID == mm.Info.ID {
			return list
		}
	}
	return append([]ModelChoice{m.choiceOf(mm)}, list...)
}

// rcModelOptions are choices as a select's options: the model's name, the
// server's description, the server as the group when there are several,
// whether it is loaded where the server says, and its figures as the
// picker shows them (context size, tools, subagents beside it; asSub: as
// the subagent model).
func (m *model) rcModelOptions(choices []ModelChoice, keep func(ModelChoice) bool, asSub bool) []any {
	several := servers(choices) > 1
	var out []any
	for _, c := range choices {
		if keep != nil && !keep(c) {
			continue
		}
		if len(out) == rcModelsMax {
			break
		}
		opt := map[string]any{"value": modelValue(c.Provider, c.Info.ID), "label": orNoName(c.Info.Shown())}
		if d := c.Info.Description; d != "" {
			opt["description"] = d
		}
		if several {
			opt["group"] = c.Provider
		}
		if c.Info.LoadReported {
			opt["loaded"] = c.Info.Loaded
		}
		var figs []string
		for _, f := range m.modelFigures(c, asSub) {
			if f != "" {
				figs = append(figs, f)
			}
		}
		if len(figs) > 0 {
			opt["meta"] = strings.Join(figs, " · ")
		}
		out = append(out, opt)
	}
	if out == nil {
		out = []any{}
	}
	return out
}

// rcModelControls are the model controls: the conversation's model
// (always, listed first), and the subagent and vision models once the
// list is known.
func (m *model) rcModelControls() (model map[string]any, more []any) {
	choices := m.rcModelChoices()
	var value any
	if m.a.HasModel() {
		mm := m.a.Model()
		value = modelValue(mm.Provider, mm.Info.ID)
	}
	model = map[string]any{"name": "model", "label": "Model", "type": "select", "value": value, "group": "Model",
		"options": m.rcModelOptions(choices, nil, false),
		"help":    "This session's model. One not loaded on the console asks before it loads."}
	if len(m.rc.models.list) == 0 {
		return model, nil
	}
	s := m.o.Settings
	if s == nil {
		return model, nil
	}
	sub := "same"
	if s.SubagentModel.Model != "" {
		sub = modelValue(s.SubagentModel.Provider, s.SubagentModel.Model)
	}
	subOpts := append([]any{map[string]any{"value": "same", "label": "Same as main", "description": "subagents use the main model"}},
		m.rcModelOptions(m.rc.models.list, nil, true)...)
	if len(subOpts) > rcModelsMax {
		subOpts = subOpts[:rcModelsMax]
	}
	more = append(more, map[string]any{"name": "submodel", "label": "Subagent model", "type": "select", "value": sub, "group": "Model",
		"options": subOpts, "help": "The model helpers run on, saved. The ones running finish where they are."})
	vision := m.rcModelOptions(m.rc.models.list, func(c ModelChoice) bool { return c.Info.Vision }, false)
	if len(vision) > 0 {
		var v any
		if s.VisionModel.Model != "" {
			v = modelValue(s.VisionModel.Provider, s.VisionModel.Model)
		}
		more = append(more, map[string]any{"name": "vision", "label": "Vision model", "type": "select", "value": v, "group": "Model",
			"options": vision, "help": "It describes pictures when the main model cannot see, saved."})
	}
	return model, more
}

// findModel is the choice value names in choices.
func findModel(choices []ModelChoice, value string) (ModelChoice, bool) {
	for _, c := range choices {
		if modelValue(c.Provider, c.Info.ID) == value {
			return c, true
		}
	}
	return ModelChoice{}, false
}

// rcSetModel is a page's choice of the model (name: model, submodel or
// vision). A value not in the list kept is looked for in the list read
// again, and the result waits for it.
func (m *model) rcSetModel(name string, raw json.RawMessage, res *rcResult) tea.Cmd {
	var value string
	if json.Unmarshal(raw, &value) != nil || value == "" {
		return res.refuse("Choose a model.")
	}
	if name == "model" && m.running {
		return res.refuse("Kyro is working; wait for it to finish or press Esc first.")
	}
	if name == "submodel" && value == "same" {
		return m.useSubagent(nil)
	}
	if c, ok := findModel(m.rc.models.list, value); ok {
		return m.rcUseModel(name, c, m.rc.models.list, res)
	}
	list := m.o.ListModels
	if list == nil {
		return res.refuse(product.Name() + " has no model " + value + ".")
	}
	res.wait = true // settled once the list is read (rcModelFound)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		choices := list(ctx)
		return funcMsg(func(m *model) tea.Cmd { return m.rcModelFound(name, value, choices, res) })
	}
}

// rcModelFound settles a page's choice that waited for the list: the model
// is used through the picker's path, or the choice is refused.
func (m *model) rcModelFound(name, value string, choices []ModelChoice, res *rcResult) tea.Cmd {
	took := m.rcModelsTake(choices)
	p := m.rc.cmd.pending
	if p == nil || p.res != res {
		return took // settled meanwhile (it waited too long)
	}
	var cmd tea.Cmd
	c, ok := findModel(choices, value)
	switch {
	case !ok:
		res.refuse(product.Name() + " has no model " + value + ".")
	case name == "model" && m.running:
		res.refuse("Kyro is working; wait for it to finish or press Esc first.")
	default:
		m.rc.cmd.res = res
		cmd = m.rcUseModel(name, c, choices, res)
		m.rc.cmd.res = nil
		m.rcWatchPrompts() // a prompt it opened settles the result (rcPromptOpened)
	}
	if p := m.rc.cmd.pending; p != nil && p.res == res {
		m.rc.cmd.pending = nil
		if res.refused && res.message != "" && len(res.lines) == 0 {
			res.said(res.message, "warn")
		}
		m.rcAck(res, "")
	}
	return tea.Batch(took, cmd, m.rcStateNow())
}

// rcUseModel uses c as name says, through the same functions as /model's
// rows: the conversation's model (useMain: one not loaded asks first), the
// subagents' (one not loaded is refused, as there), or the vision model.
func (m *model) rcUseModel(name string, c ModelChoice, choices []ModelChoice, res *rcResult) tea.Cmd {
	switch name {
	case "submodel":
		if c.Info.NotLoaded() {
			return res.refuse(notLoadedLine(c, choices))
		}
		return m.useSubagent(&c)
	case "vision":
		if !c.Info.Vision {
			return res.refuse(c.Info.Shown() + " cannot see pictures.")
		}
		return m.useVision(c, choices)
	}
	cmd := m.useMain(c, choices)
	asks := c.Info.NotLoaded() && m.o.LoadModel != nil // the load's question: answered as a prompt
	if mm := m.a.Model(); !asks && (mm.Provider != c.Provider || mm.Info.ID != c.Info.ID) {
		// Not used: the line the screen said is the page's refusal.
		res.refused = true
		if n := len(res.lines); n > 0 {
			res.message = res.lines[n-1].Text
		}
	}
	return cmd
}
