package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// What the screen shows around the transcript, as the state parts of the
// console's kyro-harness-remote.md (4.7): the status bar and header, the
// working line, the sidebar's sections, the box's suggestion, the settings
// a page may change, the slash commands it may run, what it may send, and
// the messages waiting. The mirror sends a part only when it changed.

// rcState sets every state part; first: remote control just started.
func (m *model) rcState(first bool) {
	if !m.rcOn() && !first {
		return
	}
	mr := m.mirror()
	mr.SetState("status", m.rcStatusPart())
	mr.SetState("live", m.rcLive())
	mr.SetState("panels", m.rcPanels())
	in := map[string]any{}
	if m.suggest != "" {
		in["suggestion"] = m.suggest
	}
	if m.desk != nil && m.desk.backN > 0 {
		in["back"] = map[string]any{"text": m.desk.back, "n": m.desk.backN}
	}
	mr.SetState("input", in)
	mr.SetState("controls", m.rcControls())
	mr.SetState("commands", m.rcCommandsList())
	mr.SetState("capabilities", m.rcCapabilities())
	mr.SetState("queue", m.rcQueue())
	if m.desk != nil {
		mr.SetState("desktop", m.deskPart()) // Kyro Desktop's own (desktop_state.go)
	}
}

// rcStatusPart is the status bar and the header.
func (m *model) rcStatusPart() map[string]any {
	s := m.stats
	st := map[string]any{"title": m.rcTitle(), "folder": m.o.Root, "version": m.o.Version, "mode": m.a.Mode().String()}
	if h := m.a.Host(); h != nil {
		st["host"] = h.Label()
	}
	state := "idle"
	switch {
	case m.connecting:
		state = "connecting"
	case !m.a.HasModel():
		state = "no_model"
	case m.perm != nil || m.ask != nil:
		state = "waiting"
	case m.running:
		state = "working"
	}
	st["state"] = state
	if m.a.HasModel() {
		mm := m.a.Model()
		st["model"], st["provider"] = mm.Info.ID, mm.Provider
		st["model_name"] = mm.Info.Shown()
		if mm.Info.Description != "" {
			st["model_description"] = mm.Info.Description
		}
		if mm.Info.LoadReported {
			st["model_loaded"] = mm.Info.Loaded
		}
		st["context_max"] = m.a.Window()
	}
	st["reasoning"] = m.effortShown()
	if used := m.ctxUsed(); used > 0 {
		st["context_used"] = used
	}
	if s.CompactAt > 0 {
		st["compact_at"] = s.CompactAt
	}
	if s.CachePct > 0 {
		st["cache_percent"] = s.CachePct
	}
	switch {
	case m.running && s.LiveTPS > 0:
		word := "writing "
		if m.thinking {
			word = "thinking "
		}
		st["activity"] = word + fmt.Sprintf("%.1f tok/s", s.LiveTPS)
		st["live_tps"] = round1(s.LiveTPS)
	case m.running:
		st["activity"] = "working"
	case s.LastTPS > 0:
		st["activity"] = fmt.Sprintf("last reply %.1f tok/s", s.LastTPS)
	}
	if s.LastTPS > 0 {
		st["last_tps"] = round1(s.LastTPS)
	}
	if s.PrefillTPS > 0 {
		st["prefill_tps"] = round1(s.PrefillTPS)
	}
	if s.TTFT > 0 {
		st["ttft_ms"] = int(s.TTFT * 1000)
	}
	if wk := m.a.Week(); wk != nil && wk.Limited {
		if wk.UsedPct >= 0 {
			st["week_used_percent"] = wk.UsedPct
		}
		if !wk.ResetsAt.IsZero() {
			st["week_resets_at"] = wk.ResetsAt.UTC().Format(time.RFC3339)
		}
		if wk.State != "" {
			st["week_state"] = wk.State
		}
		if wk.LimitTokens > 0 {
			st["week_limit_tokens"], st["week_remaining_tokens"] = wk.LimitTokens, wk.RemainingTokens
		}
	}
	if br := m.statusBranch(); br != "" {
		st["branch"] = br
	}
	var chips []any
	// Each chip says what it is (kind), so a page can make it a button
	// without reading its words: bypass, ultracode (moving while its wave
	// does), filters, goal, jobs, agents, checks.
	add := func(text, style, kind string) map[string]any {
		if text = strings.TrimSpace(ansi.Strip(text)); text != "" {
			c := map[string]any{"text": text, "style": style, "kind": kind}
			chips = append(chips, c)
			return c
		}
		return nil
	}
	if m.a.Mode() == permission.Full {
		add("▲ BYPASS", "danger", "bypass")
	}
	if m.ultraOn() {
		if c := add(m.ultraChipNow(), "warn", "ultracode"); c != nil && m.ultraWaves() {
			c["moving"] = true
		}
	}
	if _, on, ok := m.a.Toggle("filters"); ok && !on {
		add(uncensoredChip(), "warn", "filters")
	}
	add(m.goalChip(), "default", "goal")
	jobs, agents := m.backgroundCounts()
	if jobs > 0 {
		add("↻ "+plural1(jobs, "job", "jobs"), "warn", "jobs")
	}
	if agents > 0 {
		add("◇ "+plural1(agents, "agent", "agents"), "default", "agents")
	}
	add(m.checksChip(s), "warn", "checks")
	if len(chips) > 0 {
		st["chips"] = chips
	}
	logo := "idle"
	if m.running {
		logo = "working"
	}
	st["logo"] = logo
	if m.hw.CPU != "" {
		st["machine"] = rcMachine(m.hw)
	}
	if m.statusText != "" {
		st["hint"] = m.statusText
	}
	return st
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// rcMachine is the header's machine as the page shows it: the loads in
// whole percents and the memory in steps of 100 MiB (so an idle session's
// state changes when the figures shown do, not at every sample), the GPU's
// memory as the header has it, and nothing that is not known yet; gpus is
// every GPU (the first is gpu), host the computer's name.
func rcMachine(hw hwInfo) map[string]any {
	mc := map[string]any{"cpu": hw.CPU, "threads": hw.Threads, "system": hw.OS}
	if hw.Host != "" {
		mc["host"] = hw.Host
	}
	if len(hw.GPUs) > 0 {
		gpus := make([]any, 0, len(hw.GPUs))
		for _, g := range hw.GPUs {
			row := map[string]any{"name": g.Name}
			if g.Pct >= 0 {
				row["load"] = math.Round(g.Pct)
			}
			if g.MemTotal > 0 {
				row["mem_used"], row["mem_total"] = memStep(g.MemUsed), g.MemTotal
			}
			gpus = append(gpus, row)
		}
		mc["gpus"] = gpus
	}
	if hw.CPUPct >= 0 {
		mc["cpu_load"] = math.Round(hw.CPUPct)
	}
	if hw.MemTotal > 0 {
		mc["ram_used"], mc["ram_total"] = memStep(hw.MemUsed), hw.MemTotal
	}
	if hw.GPU != "" {
		mc["gpu"] = hw.GPU
		if hw.GPUPct >= 0 {
			mc["gpu_load"] = math.Round(hw.GPUPct)
		}
		if hw.GPUMemTotal > 0 {
			mc["gpu_mem_used"], mc["gpu_mem_total"] = memStep(hw.GPUMemUsed), hw.GPUMemTotal
		}
	}
	return mc
}

// memStep is n bytes to the nearest 100 MiB.
func memStep(n uint64) uint64 {
	const step = 100 << 20
	return (n + step/2) / step * step
}

// rcLive is what shows only while it happens: the working line and the
// compaction's progress.
func (m *model) rcLive() map[string]any {
	live := map[string]any{}
	if m.running {
		text := "Working"
		switch {
		case m.compacting:
			text = "Compacting the conversation"
		case m.stats.Waiting != "":
			text = m.stats.Waiting
		case m.stats.Stage == "waiting":
			text = "Waiting for " + m.waitName()
		case m.activeTool != nil:
			text = strings.TrimSpace(label(m.activeTool.Tool) + " " + m.activeTool.Summary)
		case m.thinking:
			text = "Thinking"
		}
		w := map[string]any{"text": text, "started_at": m.started.UnixMilli()}
		if h := m.answerNowHint(); h != "" {
			w["answer_now"] = "offered"
		}
		live["working"] = w
	}
	if c := m.compact; c != nil {
		live["compaction"] = map[string]any{"phase": c.p.Phase, "tokens": c.p.Tokens, "written": c.p.Written, "summary": c.p.Summary, "expected": c.p.Expected}
	}
	return live
}

// rcPanels are the sidebar's sections: the tasks, the work running, the
// session.
func (m *model) rcPanels() []any {
	var out []any
	if s := m.a.State(); s != nil && len(s.Todos) > 0 {
		done := 0
		var rows []any
		for _, t := range s.Todos {
			mark := map[string]string{"completed": "done", "in_progress": "doing", "pending": "todo", "cancelled": "skipped"}[t.Status]
			if t.Status == "completed" {
				done++
			}
			rows = append(rows, map[string]any{"text": t.Content, "mark": orTodo(mark)})
		}
		out = append(out, map[string]any{"id": "tasks", "title": "Tasks", "figure": fmt.Sprintf("%d of %d", done, len(s.Todos)),
			"progress": float64(done) / float64(len(s.Todos)), "rows": rows})
	}
	var running []any
	for _, it := range m.a.Background() {
		if !it.Running {
			continue
		}
		item := fmt.Sprintf("job%d", it.ID)
		for _, r := range m.a.Runs() {
			if it.Kind == "agent" && r.BgID == it.ID {
				item = fmt.Sprintf("run%d", r.ID)
			}
		}
		running = append(running, map[string]any{"text": it.Name() + " · " + it.Label, "mark": "running", "item": item})
	}
	if len(running) > 0 {
		out = append(out, map[string]any{"id": "running", "title": "Running", "figure": fmt.Sprint(len(running)), "rows": running})
	}
	rows := []any{map[string]any{"label": "Turns", "text": fmt.Sprint(len(m.a.Turns()))}}
	if m.a.HasModel() {
		rows = append(rows, map[string]any{"label": "Server", "text": m.a.Model().Provider})
	}
	if s := m.stats; s.CtxMax > 0 {
		rows = append(rows, map[string]any{"label": "Context", "text": fmt.Sprintf("%s of %s", kTokens(m.ctxUsed()), kTokens(s.CtxMax))})
	}
	out = append(out, map[string]any{"id": "session", "title": "Session", "rows": rows})
	return out
}

func orTodo(s string) string {
	if s == "" {
		return "todo"
	}
	return s
}

// rcControls are the settings a page may change: each is the setter its
// picker calls.
func (m *model) rcControls() []any {
	mode := map[string]any{"name": "mode", "label": "Mode", "type": "select", "value": m.a.Mode().String(), "cycle": true, "group": "Session",
		"options": []any{
			map[string]any{"value": "ask", "label": "Ask", "description": "reads freely; asks before every edit and any command that can change something"},
			map[string]any{"value": "auto", "label": "Auto", "description": "free hand; asks before deleting, pushing, stopping, system changes"},
			map[string]any{"value": "bypass", "label": "Bypass", "description": bypassDetail}},
		"help": "This session's mode, as Shift+Tab steps it."}
	var levels []any
	cur := m.a.Effort()
	value := "default"
	for _, it := range m.effortItems() {
		v, _ := it.Value.(string)
		name := v
		if v == "" {
			name = "default"
		}
		if v == cur && v != "" {
			value = name
		}
		levels = append(levels, m.rcEffortOption(name))
	}
	effort := map[string]any{"name": "effort", "label": "Reasoning", "type": "select", "value": value, "options": levels, "group": "Model",
		"help": "This session's reasoning level; Default sends none."}
	model, models := m.rcModelControls()
	out := []any{model, mode, effort}
	for _, control := range []string{"ultracode", "filters"} {
		if _, on, ok := m.a.Toggle(control); ok {
			help := "Extra passes: slower and smarter."
			if control == "filters" {
				help = "Off: the replies are uncensored."
			}
			out = append(out, map[string]any{"name": control, "label": switchNames[control], "type": "toggle", "value": on, "group": "Model", "help": help})
		}
	}
	agents := []any{map[string]any{"value": "auto", "label": "Auto"}}
	for i := 0; i <= 8; i++ {
		agents = append(agents, map[string]any{"value": fmt.Sprint(i), "label": fmt.Sprint(i)})
	}
	control := map[string]any{"name": "agents", "label": "Subagents at once", "type": "select", "value": m.agentsValue(), "options": agents, "group": "Session"}
	if n, why, ok := m.consoleAgents(); ok {
		// The console's number: the one option that can be had, the others
		// shown and turned off.
		value := fmt.Sprint(n)
		for _, o := range agents {
			if opt := o.(map[string]any); opt["value"] != value {
				opt["disabled"], opt["description"] = true, "set by the Kyro console"
			}
		}
		control["value"], control["help"] = value, why+"."
	}
	out = append(out, control)
	return append(out, models...)
}

// rcEffortOption is a reasoning level as the effort control offers it: a
// short label (Default, Max, High, Medium, Low, Off), what it does, and
// how much it thinks from 0 (off) to 3 (the most), which a page draws as
// bars. Default is the model's own: its level, where the server says which.
func (m *model) rcEffortOption(value string) map[string]any {
	opt := map[string]any{"value": value}
	if value == "default" {
		d := ""
		if m.a.HasModel() {
			d = m.a.DefaultEffort()
		}
		opt["label"], opt["level"] = "Default", effortLevel(d)
		switch {
		case d != "" && m.a.HasModel():
			opt["description"] = "The model's own: " + d + " on " + m.a.Model().Info.Shown()
		case m.a.HasModel() && len(m.a.EffortLevels()) == 0:
			opt["description"] = "This model lists no levels: the server's own default applies"
		default:
			opt["description"] = "The server's own default for the model, no level sent"
		}
		return opt
	}
	opt["label"], opt["level"] = effortLabel(value), effortLevel(value)
	if w := effortWords[value]; w != "" {
		opt["description"] = strings.ToUpper(w[:1]) + w[1:]
	}
	return opt
}

// effortLabel is a level's short name.
func effortLabel(level string) string {
	switch level {
	case "none", "off":
		return "Off"
	case "xhigh":
		return "Extra high"
	case "":
		return "Default"
	}
	return strings.ToUpper(level[:1]) + level[1:]
}

// effortLevel is how much a level thinks, 0 to 3: none 0, minimal and low
// 1, medium and high 2, xhigh and max 3; a level not known (or a default
// the server does not name) 2.
func effortLevel(level string) int {
	switch level {
	case "none", "off":
		return 0
	case "minimal", "low":
		return 1
	case "xhigh", "max":
		return 3
	}
	return 2
}

// agentsValue is the subagents setting as the control offers it.
func (m *model) agentsValue() string {
	if n := m.a.Subagents(); n >= 0 {
		return fmt.Sprint(n)
	}
	return "auto"
}

// rcCommandsList is every slash command a page may run, with the names it
// is also found by and the fixed words of its first argument.
func (m *model) rcCommandsList() []any {
	aliases := map[string][]string{}
	for _, a := range menuAliases {
		if !commandsOffPage[a[1]] {
			aliases[a[1]] = append(aliases[a[1]], a[0])
		}
	}
	choices := map[string][]string{
		"mode": {"ask", "auto", "bypass"}, "model": {"vision", "sub"}, "ultracode": {"on", "off"}, "filter": {"on", "off"},
		"agents": {"auto", "0", "1", "2", "3", "4", "5", "6", "7", "8"}, "goal": {"status", "pause", "resume", "clear"},
		"diff": {"turn", "earlier", "session", "uncommitted"},
		"jobs": {"stop all", "stop bench"}, "export": {"md", "html"}, "remote-control": {"off", "status"},
	}
	var effort []string
	for _, it := range m.effortItems() {
		if v, _ := it.Value.(string); v != "" {
			effort = append(effort, v)
		}
	}
	choices["effort"] = append(effort, "off")
	refused := map[string]string{"compact": "refused", "undo": "refused", "redo": "refused", "new": "refused", "rewind": "refused", "fork": "refused"}
	seen := map[string]bool{}
	var out []any
	addCmd := func(name, desc, group string) {
		if seen[name] || commandsOffPage[name] || !remote.ValidID(name) {
			return
		}
		seen[name] = true
		c := map[string]any{"name": name, "description": desc, "group": group}
		if al := aliases[name]; len(al) > 0 {
			c["aliases"] = anyStrings(al)
		}
		if w, ok := refused[name]; ok {
			c["while_working"] = w
		}
		if ch := choices[name]; len(ch) > 0 {
			var cs []any
			for _, v := range ch {
				cs = append(cs, map[string]any{"value": v})
			}
			c["choices"] = cs
		}
		out = append(out, c)
	}
	for _, own := range []bool{true, false} {
		for _, c := range commands.Sorted(m.o.Commands) {
			if !hidesScreenCommand(c) && (c.Source == "built-in") == own {
				group := "Work"
				if !own {
					group = "Your commands"
				}
				addCmd(c.Name, c.Description, group)
				if _, ok := m.o.Commands[c.Name]; ok {
					if row, ok := out[len(out)-1].(map[string]any); ok && row["name"] == c.Name {
						row["while_working"] = "refused"
					}
				}
			}
		}
	}
	for _, c := range m.screenCommands() {
		addCmd(c.Name, c.Desc, menuGroups[c.Group])
	}
	if m.o.Ext != nil {
		for _, sk := range m.o.Ext.Skills.List() {
			addCmd("skill:"+sk.Name, sk.Description, "Skills")
		}
	}
	if len(out) > 500 {
		out = out[:500]
	}
	return out
}

// rcCapabilities is what a page may send.
// Any kind of file, up to the console's largest (ready.limits): a picture
// or a small text is attached as at the terminal, any other file saved in
// the working folder for the model's tools (uploadNote).
func (m *model) rcCapabilities() map[string]any {
	most := int64(remote.DefaultLimits.BlobMax)
	if l := m.rc.link; l != nil && l.FileMax() > 0 {
		most = l.FileMax()
	}
	return map[string]any{"attachments": true, "attachment_max": most, "pastes": true, "queue": true, "after_turn": true, "take_back": true,
		"cancel_queued": false, "stop_target": true, "answer_now": m.a.HasModel() && m.a.Model().Client != nil && m.a.Model().Client.ConsolePreset(),
		"shell": true, "complete": []any{"file", "history"}}
}

// rcQueue is the messages waiting: told for the next step, or kept for
// after this step or turn.
func (m *model) rcQueue() []any {
	var out []any
	for i, t := range m.told {
		out = append(out, map[string]any{"id": fmt.Sprintf("t%d", i+1), "text": t.box, "when": "next_step"})
	}
	when := "after_turn"
	if m.running && !m.agentTurn {
		when = "after_step"
	}
	for i, q := range m.queued {
		out = append(out, map[string]any{"id": fmt.Sprintf("q%d", i+1), "text": q, "when": when})
	}
	if len(out) > 100 {
		out = out[:100]
	}
	return out
}
