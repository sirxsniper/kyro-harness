package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// /skills: every skill Kyro loads here, grouped by where it came from, each
// turned on or off with enter; more from a link (/skills add <link>, or the
// first row), from another app on this computer, or another app's folders
// used in place. A change applies to the next new conversation; the one
// under way is told in a short note. Installing is the import engine's
// (internal/skillimport): the questions it asks come as the screen's own
// question box, and a pick list as a list where space or enter ticks a row.

// skillGroups are the /skills list's groups, in order.
var skillGroups = []string{"Installed (from links)", "Yours", "This project", "Plugins", "Other apps' skill folders", "Built into Kyro"}

// skillRow is one skill of the /skills list.
type skillRow struct {
	sk ext.Skill
	// bundle is the import or plugin it came with ("" none); bundleOff: the
	// bundle is turned off, so the skill is not loaded and enter turns the
	// bundle on.
	bundle    string
	bundleOff bool
	group     string
	where     string // the detail's first words: the bundle, or where it is from
}

// skillAct is one of the /skills list's first rows.
type skillAct string

const (
	skillActAdd     skillAct = "add"
	skillActLocal   skillAct = "local"
	skillActFolders skillAct = "folders"
)

// The marks of a skill's row: on, off, for the user to start only.
const (
	markOn       = "●"
	markOff      = "○"
	markUserOnly = "◐"
)

// cmdSkills is /skills: the list with no words, add <link> to install from
// a link, details for every skill's folder.
func (m *model) cmdSkills(args string) tea.Cmd {
	sub, rest, _ := strings.Cut(strings.TrimSpace(args), " ")
	switch strings.ToLower(sub) {
	case "":
		return m.skillsPicker(0)
	case "add", "install":
		link, project := skillAddArgs(rest)
		if link == "" {
			return m.skillsAddAsk(project)
		}
		return m.skillsAdd(link, project)
	case "details", "list":
		return m.extView("skills")
	case "folders":
		return m.skillsFolders()
	case "find", "import":
		return m.skillsLocal()
	}
	return m.say("/skills lists your skills to turn on or off; /skills add <link> installs from a link.", "info")
}

// skillAddArgs reads /skills add's words: the link, and --project.
func skillAddArgs(s string) (link string, project bool) {
	var words []string
	for _, w := range strings.Fields(s) {
		if w == "--project" {
			project = true
			continue
		}
		words = append(words, w)
	}
	return strings.Join(words, " "), project
}

// skillRows are the skills as /skills lists them: by group, then by name.
// The skills of a bundle that is turned off are listed too (they are not
// loaded): enter turns the bundle on.
func (m *model) skillRows() []skillRow {
	if m.o.Ext == nil {
		return nil
	}
	plugins := map[string]ext.Plugin{}
	for _, p := range m.pluginList() {
		plugins[strings.ToLower(p.Name)] = p
	}
	var rows []skillRow
	for _, sk := range m.o.Ext.Skills.List() {
		r := skillRow{sk: sk, bundle: sk.Bundle}
		p, isPlugin := plugins[strings.ToLower(sk.Bundle)]
		switch {
		case sk.Bundle != "" && isPlugin && p.Imported():
			r.group = skillGroups[0]
			r.where = importWhere(sk, p)
		case sk.Bundle != "" || strings.HasPrefix(sk.Source, "plugin "):
			r.group = skillGroups[3]
			r.where = strings.TrimPrefix(sk.Source, "plugin ")
		case sk.Source == "user":
			r.group = skillGroups[1]
		case strings.HasPrefix(sk.Source, "project"):
			r.group = skillGroups[2]
			if sk.Source != "project" {
				r.where = ".agents"
			}
		case strings.HasPrefix(sk.Source, "other ("):
			r.group = skillGroups[4]
			r.where = tildify(strings.TrimSuffix(strings.TrimPrefix(sk.Source, "other ("), ")"))
		default:
			r.group = skillGroups[5]
		}
		rows = append(rows, r)
	}
	for _, p := range m.pluginList() {
		if !p.Disabled || p.Problem != "" || p.Replaced {
			continue
		}
		group := skillGroups[3]
		if p.Imported() {
			group = skillGroups[0]
		}
		for _, sk := range p.Skills {
			rows = append(rows, skillRow{sk: sk, bundle: p.Name, bundleOff: true, group: group, where: p.Name + " (turned off)"})
		}
	}
	order := map[string]int{}
	for i, g := range skillGroups {
		order[g] = i
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].group != rows[j].group {
			return order[rows[i].group] < order[rows[j].group]
		}
		return strings.ToLower(rows[i].sk.Name) < strings.ToLower(rows[j].sk.Name)
	})
	return rows
}

// importWhere is where an imported skill is from, for its row: its
// bundle when the bundle has another name, else the link's place.
func importWhere(sk ext.Skill, p ext.Plugin) string {
	if !strings.EqualFold(p.Name, sk.Name) {
		return p.Name
	}
	from := firstNonEmpty(p.Import.Source, sk.From, p.Import.Link)
	from = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(from, "https://"), "github.com/"), ".git")
	if from == "" {
		return p.Name
	}
	return from
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// skillState is a row's state as the settings have it now: on, off or
// user-only, and whether the loaded list still says otherwise (a change
// made while Kyro works, applied when it finishes).
func (m *model) skillState(r skillRow) (mark, state string, pending bool) {
	s := m.o.Settings
	off := r.bundleOff || s.SkillDisabled(r.sk.Name)
	if r.bundleOff && s.PluginDisabled(r.bundle) != r.bundleOff {
		off, pending = false, true
	}
	if !r.bundleOff {
		pending = off != r.sk.Off
	}
	switch {
	case off:
		return markOff, "off", pending
	case r.sk.UserOnly:
		return markUserOnly, "yours to start (/skill:" + r.sk.Name + ")", pending
	}
	return markOn, "on", pending
}

// skillsPicker opens /skills, on the row at sel.
func (m *model) skillsPicker(sel int) tea.Cmd {
	items := []pickItem{
		{Label: "+ Add from a link", Detail: "a GitHub or GitLab link, owner/repo, a .zip or .skill, npm:<package>, a folder", Value: skillActAdd},
		{Label: "Found on this computer", Detail: "skills of Claude Code, pi, DeepSeek Harness, ~/.agents or Codex here", Value: skillActLocal},
		{Label: "Other apps' skill folders", Detail: m.otherFoldersLine(), Value: skillActFolders},
	}
	groups := map[int]string{}
	rows := m.skillRows()
	last := ""
	on, off := 0, 0
	for _, r := range rows {
		if r.group != last {
			groups[len(items)] = r.group
			last = r.group
		}
		mark, state, pending := m.skillState(r)
		if state == "off" {
			off++
		} else {
			on++
		}
		detail := drawableLine(r.sk.Description)
		if r.where != "" {
			detail = r.where + " · " + detail
		}
		if state != "on" {
			detail = state + " · " + detail
		}
		if pending {
			detail = "applies when Kyro finishes · " + detail
		}
		items = append(items, pickItem{Label: mark + " " + r.sk.Name, Detail: detail, Value: r})
	}
	title := "Skills · enter turns one on or off · new conversations use the change"
	p := &picker{title: title, items: items, groups: groups, labelMax: 30, sel: min(max(sel, 0), len(items)-1),
		note: fmt.Sprintf("%d on · %d off · %s on, %s off, %s yours to start with /skill:<name>", on, off, markOn, markOff, markUserOnly),
		onPick: func(it pickItem) tea.Cmd {
			at := 0
			for i, x := range items {
				if x.Label == it.Label && x.Detail == it.Detail {
					at = i
				}
			}
			switch v := it.Value.(type) {
			case skillAct:
				switch v {
				case skillActAdd:
					return m.skillsAddAsk(false)
				case skillActLocal:
					return m.skillsLocal()
				case skillActFolders:
					return m.skillsFolders()
				}
			case skillRow:
				return m.skillToggle(v, at)
			}
			return nil
		}}
	p.keys = []pickKey{{key: "d", label: "details", do: func(it pickItem) tea.Cmd {
		if r, ok := it.Value.(skillRow); ok {
			return tea.Batch(m.skillDetails(r), m.skillsPicker(indexOf(items, it)))
		}
		return tea.Batch(m.extView("skills"), m.skillsPicker(indexOf(items, it)))
	}}}
	if len(rows) == 0 {
		p.note = "No skills yet: add some from a link, or from another app on this computer."
	}
	m.pick = p
	return nil
}

// indexOf is the place of it among items (0 when it is not there).
func indexOf(items []pickItem, it pickItem) int {
	for i, x := range items {
		if x.Label == it.Label && x.Detail == it.Detail {
			return i
		}
	}
	return 0
}

// otherFoldersLine says how many other tools' folders are used in place.
func (m *model) otherFoldersLine() string {
	n := 0
	if s := m.o.Settings; s != nil {
		n = len(s.OtherSkills)
	}
	if n == 0 {
		return "use another app's skills in place, nothing copied"
	}
	return plural(n, "folder") + " used in place · add or stop using one"
}

// skillDetails prints one skill as the old /skills view did, with where it
// came from.
func (m *model) skillDetails(r skillRow) tea.Cmd {
	sk := r.sk
	_, state, pending := m.skillState(r)
	return m.emit(func(w int) string {
		w = max(w-10, 30)
		var b strings.Builder
		b.WriteString(sAccent.Render(drawableLine(sk.Name)) + sDim.Render(" · "+state+" · "+sk.Source) + "\n")
		if pending {
			b.WriteString(sWarn.Render("  the change applies when Kyro finishes") + "\n")
		}
		if sk.Description != "" {
			b.WriteString(wrap(drawableLine(sk.Description), w) + "\n")
		}
		line := func(k, v string) {
			if v != "" {
				fmt.Fprintf(&b, "%s %s\n", sDim.Render(fmt.Sprintf("%-10s", k)), truncate(drawableLine(v), w-11))
			}
		}
		line("bundle", r.bundle)
		line("from", sk.From)
		line("for", sk.Compat)
		line("licence", sk.License)
		if !strings.HasPrefix(sk.Dir, "builtin") {
			line("folder", tildify(sk.Dir))
		}
		if sk.Hides != nil {
			line("replaces", strings.Join(sk.Hides, ", "))
		}
		return boxLook{border: cLine, width: max(w+6, 40), padX: 2, padY: 1}.draw(strings.TrimRight(b.String(), "\n"))
	})
}

// skillToggle turns one skill (or the bundle a row of a turned-off bundle
// is from) on or off, saves it, applies it and opens the list again.
func (m *model) skillToggle(r skillRow, at int) tea.Cmd {
	s := m.o.Settings
	var line string
	if r.bundleOff {
		s.SetPluginEnabled(r.bundle, true)
		line = "Turned the bundle " + r.bundle + " on (its skills, commands and agents)."
	} else {
		on := s.SkillDisabled(r.sk.Name)
		s.SetSkillEnabled(r.sk.Name, on)
		line = fmt.Sprintf("Turned %s %s.", r.sk.Name, onOff(on))
	}
	if err := s.Save(); err != nil {
		return m.say("Could not save: "+err.Error(), "error")
	}
	apply := m.skillsApply(line)
	return tea.Sequence(apply, m.skillsPicker(at))
}

// skillsApply loads the skills again after a change saved here (when Kyro
// is idle; else once it finishes) and says line with when it applies.
func (m *model) skillsApply(line string) tea.Cmd {
	switch {
	case m.o.ReloadSkills == nil:
		return m.say(line+" /reload applies it; new conversations use it.", "ok")
	case m.running:
		m.skillsWait = true
		return m.say(line+" It applies when Kyro finishes; new conversations use it.", "ok")
	}
	if err := m.reloadSkillsNow(); err != nil {
		return m.say(line+" It could not be loaded yet: "+err.Error(), "warn")
	}
	return m.say(line+" New conversations use the change.", "ok")
}

// reloadSkillsNow loads the skills again (ReloadSkills) and takes the
// commands it gives.
func (m *model) reloadSkillsNow() error {
	if m.o.ReloadSkills == nil {
		return nil
	}
	res, err := m.o.ReloadSkills()
	if err != nil {
		return err
	}
	if res.Commands != nil {
		m.o.Commands = res.Commands
	}
	if res.NotesName != "" {
		m.o.NotesName = res.NotesName
	}
	m.o.MemoryCount = res.MemoryCount
	return nil
}

// skillsAfterTurn applies a skills change made while Kyro worked.
func (m *model) skillsAfterTurn() tea.Cmd {
	if !m.skillsWait {
		return nil
	}
	m.skillsWait = false
	if err := m.reloadSkillsNow(); err != nil {
		return m.say("The skills could not be loaded again: "+err.Error(), "warn")
	}
	return nil
}

// ---- installing ------------------------------------------------------------------

// skillAddedMsg is the end of an install from /skills.
type skillAddedMsg struct {
	res  skillimport.Result
	err  error
	what string
}

// skillsAddAsk asks for the link to install from.
func (m *model) skillsAddAsk(project bool) tea.Cmd {
	m.input = &inputState{label: "Add skills from a link", hint: "a GitHub/GitLab link, owner/repo, an install command, a .zip, npm:<package>, a folder, or pi:<name> · enter adds · esc cancels",
		onSubmit: func(v string) tea.Cmd {
			if v = strings.TrimSpace(v); v == "" {
				return m.skillsPicker(0)
			}
			link, p := skillAddArgs(v)
			return m.skillsAdd(link, project || p)
		}}
	return nil
}

// skillsAdd installs from a link (a folder, another app's harness:name):
// the engine fetches it in the background, shows what it adds and asks
// once in the question box.
func (m *model) skillsAdd(link string, project bool) tea.Cmd {
	e := m.o.Importer
	switch {
	case e == nil:
		return m.say("Installing skills from a link is not available here: kyro skill add "+link+" in a terminal does it.", "warn")
	case m.running:
		return m.say("Wait for Kyro to finish first, or ask for it in your message: add this skill "+link+".", "warn")
	case m.skillBusy:
		return m.say("An install is under way already: wait for it to finish.", "info")
	}
	m.skillBusy = true
	b := m.bridge
	m.importerOut(e)
	req := skillimport.Request{Source: link, Project: project, Root: m.o.Root, UserGave: true}
	return func() tea.Msg {
		res, err := e.Add(context.Background(), req, &tuiAsker{b: b, header: "Install"})
		return skillAddedMsg{res: res, err: err, what: link}
	}
}

// importerOut has the engine's progress lines said on the screen.
func (m *model) importerOut(e *skillimport.Engine) {
	b := m.bridge
	if e == nil || b == nil {
		return
	}
	e.SetOut(func(kind, text string) {
		b.send(funcMsg(func(m *model) tea.Cmd {
			if strings.Contains(strings.TrimSpace(text), "\n") {
				return m.emit(func(w int) string { return renderShown("Skills", text, w, true) }) // a preview: drawn as written
			}
			level := map[string]string{"ok": "ok", "warn": "warn"}[kind]
			if level == "" {
				level = "info"
			}
			return m.say(text, level)
		}))
	})
}

// skillAdded says how an install from /skills ended, and loads what it
// installed.
func (m *model) skillAdded(msg skillAddedMsg) tea.Cmd {
	m.skillBusy = false
	switch {
	case errors.Is(msg.err, skillimport.ErrDeclined):
		return m.say("Nothing was installed.", "info")
	case msg.err != nil:
		return m.say(msg.err.Error(), "error")
	case msg.res.Already:
		return nil // the engine said so
	}
	line := skillInstalledLine(msg.res)
	if m.running {
		m.skillsWait = true
	} else if err := m.reloadSkillsNow(); err != nil {
		line += " It could not be loaded yet: " + err.Error()
	}
	return m.say(line, "ok")
}

// skillInstalledLine says what an install did, in the screen's words.
func skillInstalledLine(res skillimport.Result) string {
	var names []string
	for _, r := range append([]skillimport.Result{res}, res.More...) {
		names = append(names, r.Bundle)
	}
	line := "Installed " + strings.Join(names, ", ") + ". New conversations list it; this one can load it now."
	if len(res.More) == 0 {
		off := res.Bundle
		if len(res.Skills) == 1 {
			off = res.Skills[0]
		}
		if len(res.Added) > 0 {
			line = "Added " + strings.Join(res.Added, ", ") + " to the bundle " + res.Bundle + ". New conversations list it; this one can load it now."
			off = strings.Join(res.Added, ", ")
		}
		line += " Turn it off in /skills (" + off + ")."
	}
	if res.Hooks > 0 || len(res.Servers) > 0 {
		if res.ProgramsOn {
			line += " Its hooks and MCP servers are on from /reload."
		} else {
			line += " Its hooks and MCP servers are off: " + programsOnLine() + "."
		}
	}
	return line
}

// programsOnLine is how an import's hooks and MCP servers are turned on,
// in this app's words.
func programsOnLine() string {
	if product.Get().ID == product.KyroDesktop.ID {
		return "Turn on… in its row in Settings › Skills turns them on"
	}
	return "/settings → Plugins, p turns them on"
}

// tuiAsker asks the import engine's questions on the screen: Confirm and
// Choose in the question box (what the import adds shown above it),
// ChooseMany as a list where space or enter ticks a row. A collection's
// "which?" takes the names typed for Only some; any other question takes a
// typed choice (its words or its number) and asks again for one that is
// none. No answer (Esc) or a closed screen is No.
type tuiAsker struct {
	b      *Bridge
	header string
	typed  string // the names typed for Only some, for the pick list next
}

func (a *tuiAsker) Confirm(title, detail, yes, no string) (bool, error) {
	i, err := a.Choose(title, detail, []string{yes, no})
	return err == nil && i == 0, err
}

func (a *tuiAsker) Choose(title, detail string, options []string) (int, error) {
	if a.b == nil {
		return -1, skillimport.ErrNoOneToAsk
	}
	q := tools.Question{Header: firstNonEmpty(a.header, "Skills"), Text: title, Show: detail, Plain: true, Options: options, Recommended: -1,
		Other: "Something else", OtherDetail: "type one of the choices, or its number"}
	pick := len(options) == 3 && options[1] == "Choose"
	if pick {
		q.Other, q.OtherDetail = "Only some", "type their names, separated by commas"
	}
	for {
		ans, err := a.b.Ask(context.Background(), q)
		if err != nil {
			return len(options) - 1, err
		}
		ans = strings.TrimSpace(ans)
		if i := typedChoice(options, ans); i >= 0 {
			return i, nil
		}
		switch {
		case ans == "" || ans == tools.NoAnswer:
			return len(options) - 1, nil
		case pick && !strings.EqualFold(ans, q.Other):
			a.typed = ans
			return 1, nil
		}
		// Not one of the choices: asked again (what it adds is shown already).
		q.Show, q.Text = "", "“"+truncate(ans, 60)+"” is not one of the choices. "+title
	}
}

// typedChoice is the option an answer names, by its words or its number
// as the question box shows it (-1: none).
func typedChoice(options []string, ans string) int {
	for i, o := range options {
		if strings.EqualFold(ans, o) {
			return i
		}
	}
	if n, err := strconv.Atoi(ans); err == nil && n >= 1 && n <= len(options) {
		return n - 1
	}
	return -1
}

// typedRows are the rows of a pick list typed by name (or by number), in
// the list's order.
func typedRows(items []skillimport.Item, typed string) []int {
	want := map[int]bool{}
	for _, w := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if n, err := strconv.Atoi(w); err == nil && n >= 1 && n <= len(items) {
			want[n-1] = true
			continue
		}
		for i, it := range items {
			if strings.EqualFold(strings.TrimSuffix(it.Label, " (plugin)"), w) {
				want[i] = true
			}
		}
	}
	var out []int
	for i := range items {
		if want[i] {
			out = append(out, i)
		}
	}
	return out
}

func (a *tuiAsker) ChooseMany(title, detail string, items []skillimport.Item) ([]int, error) {
	if a.b == nil {
		return nil, skillimport.ErrNoOneToAsk
	}
	if typed := a.typed; typed != "" {
		a.typed = ""
		if rows := typedRows(items, typed); len(rows) > 0 {
			return rows, nil
		}
		// None of the names typed: the pick list, to tick them.
	}
	reply := make(chan []int, 1)
	mp := &multiPick{title: title, items: items, reply: reply, ticked: map[int]bool{}}
	for i, it := range items {
		mp.ticked[i] = it.On
	}
	a.b.send(funcMsg(func(m *model) tea.Cmd { return m.openMulti(mp, 0) }))
	return <-reply, nil
}

// multiPick is a pick list of the import engine's: rows ticked with space
// or enter, then installed with the first row. However else it leaves the
// screen (esc, closed from Kyro Desktop's window or the console, another
// list opened in its place), it answers none, so the install ends.
type multiPick struct {
	title  string
	items  []skillimport.Item
	ticked map[int]bool
	reply  chan []int
	done   bool
	pk     *picker // the list as it is on the screen now
}

// multiLeft answers the engine's pick list with none once it is no longer
// on the screen (after each message; its own rows answer it themselves).
func (m *model) multiLeft() {
	if mp := m.multi; mp != nil && (mp.done || m.pick != mp.pk) {
		m.multi = nil
		mp.answer(true)
	}
}

// answer sends the ticked rows (nil: none, or cancelled), once.
func (mp *multiPick) answer(cancel bool) {
	if mp.done {
		return
	}
	mp.done = true
	var out []int
	if !cancel {
		for i := range mp.items {
			if mp.ticked[i] {
				out = append(out, i)
			}
		}
	}
	mp.reply <- out
}

// openMulti shows a pick list, on the row at sel.
func (m *model) openMulti(mp *multiPick, sel int) tea.Cmd {
	n := 0
	for i := range mp.items {
		if mp.ticked[i] {
			n++
		}
	}
	install := "Install the " + plural(n, "ticked one")
	if n == 0 {
		install = "Install nothing (tick some first)"
	}
	items := []pickItem{{Label: install, Detail: "esc: install nothing", Value: -1}}
	for i, it := range mp.items {
		box := "[ ]"
		if mp.ticked[i] {
			box = "[x]"
		}
		items = append(items, pickItem{Label: box + " " + it.Label, Detail: it.Detail, Value: i})
	}
	toggle := func(it pickItem) tea.Cmd {
		i, _ := it.Value.(int)
		if i < 0 {
			mp.answer(false)
			return nil
		}
		mp.ticked[i] = !mp.ticked[i]
		return m.openMulti(mp, i+1)
	}
	m.pick = &picker{title: mp.title + " · space or enter ticks one", items: items, labelMax: 40, wrap: true, sel: min(max(sel, 0), len(items)-1),
		onPick: toggle, onClose: func() tea.Cmd { mp.answer(true); return nil },
		keys: []pickKey{{key: " ", label: "ticks", do: toggle}}}
	mp.pk, m.multi = m.pick, mp
	return nil
}

// ---- other apps on this computer ---------------------------------------------------

// skillsLocal lists other apps' skills on this computer: one is installed
// (copied) with enter, or an app's folders are used in place.
func (m *model) skillsLocal() tea.Cmd {
	e := m.o.Importer
	if e == nil {
		return m.say("Importing skills is not available here: kyro skill find in a terminal lists them.", "warn")
	}
	root := m.o.Root
	return func() tea.Msg {
		hs := e.Local(root)
		return funcMsg(func(m *model) tea.Cmd { return m.localPicker(hs) })
	}
}

// localSkill is a row of the other apps' list: one skill to copy, or an
// app whose folders to use in place.
type localSkill struct {
	harness, name string
	link          bool
}

func (m *model) localPicker(hs []skillimport.Harness) tea.Cmd {
	loaded := map[string]bool{}
	if m.o.Ext != nil {
		for _, sk := range m.o.Ext.Skills.List() {
			loaded[strings.ToLower(sk.Name)] = true
		}
	}
	var items []pickItem
	groups := map[int]string{}
	for _, h := range hs {
		if len(h.Skills) == 0 && h.Note == "" {
			continue
		}
		groups[len(items)] = h.Title
		if len(h.Skills) > 0 {
			items = append(items, pickItem{Label: "Use " + h.Title + "'s folders in place", Detail: "nothing copied; they change when " + h.Title + " changes them", Value: localSkill{harness: h.ID, link: true}})
		}
		for _, sk := range h.Skills {
			detail := drawableLine(sk.Description)
			if loaded[strings.ToLower(sk.Name)] {
				detail = "already on · " + detail
			}
			items = append(items, pickItem{Label: sk.Name, Detail: detail, Value: localSkill{harness: h.ID, name: sk.Name}})
		}
		if len(h.Skills) == 0 {
			items = append(items, pickItem{Label: "(none here)", Detail: h.Note, Value: localSkill{}})
		}
	}
	if len(items) == 0 {
		return m.say("No other app's skills on this computer: Claude Code, pi, DeepSeek Harness, ~/.agents and Codex have none here.", "info")
	}
	m.pick = &picker{title: "Skills of other apps on this computer · enter copies one in", items: items, groups: groups, labelMax: 34,
		onPick: func(it pickItem) tea.Cmd {
			l, _ := it.Value.(localSkill)
			switch {
			case l.harness == "":
				return m.skillsLocal()
			case l.link:
				return m.skillsLink(l.harness)
			}
			return m.skillsAdd(l.harness+":"+l.name, false)
		}}
	return nil
}

// skillsLink uses an app's (or a folder's) skills in place, after the
// engine's one question.
func (m *model) skillsLink(target string) tea.Cmd {
	e := m.o.Importer
	if e == nil {
		return m.say("This is not available here: kyro skill link "+target+" in a terminal does it.", "warn")
	}
	b := m.bridge
	return func() tea.Msg {
		dirs, err := e.Link(target, &tuiAsker{b: b, header: "Skills"})
		return funcMsg(func(m *model) tea.Cmd {
			switch {
			case errors.Is(err, skillimport.ErrDeclined):
				return m.say("Nothing changed.", "info")
			case err != nil:
				return m.say(err.Error(), "error")
			case len(dirs) == 0:
				return m.say("Kyro uses those skills already.", "info")
			}
			var short []string
			for _, d := range dirs {
				short = append(short, ext.ShortPath(d))
			}
			return m.skillsApply("Kyro reads the skills in " + strings.Join(short, ", ") + " in place now.")
		})
	}
}

// skillsFolders is "Other apps' skill folders": the folders used in
// place, one to stop using, a typed one to add, or a found app's.
func (m *model) skillsFolders() tea.Cmd {
	s := m.o.Settings
	items := []pickItem{{Label: "+ Add a folder", Detail: "a folder of <name>/SKILL.md, used in place", Value: ""}}
	if m.o.Importer != nil {
		items = append(items, pickItem{Label: "+ Use another app's folders", Detail: "Claude Code, pi, DeepSeek Harness, ~/.agents, Codex", Value: "*"})
	}
	for _, d := range s.OtherSkills {
		n := m.otherSkillCount(d)
		detail := plural(max(n, 0), "skill")
		if n < 0 {
			detail = "not a folder Kyro can read skills from"
		}
		items = append(items, pickItem{Label: tildify(d), Detail: detail, Value: d})
	}
	m.pick = &picker{title: "Other apps' skill folders · read in place, below your own skills", items: items, labelMax: 50,
		onPick: func(it pickItem) tea.Cmd {
			d := it.Value.(string)
			switch d {
			case "":
				m.input = &inputState{label: "A folder of skills to use in place", hint: "a folder holding <name>/SKILL.md (~ works) · enter adds · esc cancels", onSubmit: func(v string) tea.Cmd {
					if v = strings.TrimSpace(v); v == "" {
						return m.skillsFolders()
					}
					return m.skillsLink(v)
				}}
				return nil
			case "*":
				return m.skillsLocal()
			}
			m.pick = &picker{title: "Stop using " + drawableLine(tildify(d)) + "?", items: []pickItem{
				{Label: "Stop using it", Detail: "its skills leave new conversations; nothing is deleted", Value: true},
				{Label: "Back", Value: false},
			}, onPick: func(it pickItem) tea.Cmd {
				if !it.Value.(bool) {
					return m.skillsFolders()
				}
				return m.skillsUnlink(d)
			}}
			return nil
		}}
	return nil
}

// skillsUnlink stops using a folder of other_skills.
func (m *model) skillsUnlink(d string) tea.Cmd {
	s := m.o.Settings
	if e := m.o.Importer; e != nil {
		gone, err := e.Unlink(d)
		if err != nil {
			return m.say(err.Error(), "error")
		}
		if len(gone) > 0 {
			return tea.Sequence(m.skillsApply("Kyro no longer reads "+tildify(d)+"."), m.skillsFolders())
		}
	}
	var keep []string
	for _, x := range s.OtherSkills {
		if x != d {
			keep = append(keep, x)
		}
	}
	s.OtherSkills = keep
	if err := s.Save(); err != nil {
		return m.say("Could not save: "+err.Error(), "error")
	}
	return tea.Sequence(m.skillsApply("Kyro no longer reads "+tildify(d)+"."), m.skillsFolders())
}

// skillCounts are how many skills are on and off, for /settings.
func (m *model) skillCounts() (on, off int) {
	for _, r := range m.skillRows() {
		if _, state, _ := m.skillState(r); state == "off" {
			off++
		} else {
			on++
		}
	}
	return on, off
}

// skillsRowLine is /settings' Skills row.
func (m *model) skillsRowLine() string {
	on, off := m.skillCounts()
	return fmt.Sprintf("%d on · %d off · turn on or off, add from a link", on, off)
}
