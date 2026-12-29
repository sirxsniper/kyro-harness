package skillimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ErrDeclined: the user said no (or did not answer); nothing was written.
var ErrDeclined = errors.New("not installed")

// errLookDeclined: the user said no to looking at a link the model found
// itself (an ErrDeclined).
var errLookDeclined = fmt.Errorf("%w: the user said no to looking at the link", ErrDeclined)

// genericRepo are repository names that say nothing of what is in them: a
// collection from one is named <owner>-<repo>.
var genericRepo = map[string]bool{"skills": true, "agent-skills": true, "plugins": true, "agents": true, "prompts": true, "claude-skills": true, "claude-plugins": true}

// Plan is what an import adds, for the preview and the question.
type Plan struct {
	Link       Link
	ModelFound bool // the model found the link itself
	Bundles    []*bundle
	Picked     bool // the user picked through the pick question
	stages     []*stage
}

// copyItem is one file a bundle gets.
type copyItem struct {
	from, to string
	mode     fs.FileMode
	scrub    bool // an original kept for updates: written with its keys taken out
}

// put writes one copy into dir.
func (c copyItem) put(dir string) error {
	if c.scrub {
		return scrubCopy(c.from, filepath.Join(dir, c.to))
	}
	return CopyFile(c.from, filepath.Join(dir, c.to), c.mode)
}

// bundle is one plugin folder an import writes.
type bundle struct {
	name, scope   string
	plugins, dest string // the plugins folder, and <plugins>/<name>
	st            *stage
	root          string // the plugin's (or collection's) folder in the stage
	rel           string // root, relative to what was fetched ("" = the top)
	lay           Layout
	kind          string // what is recorded as Format
	harness       string
	entry         string // the marketplace entry it is
	marketplace   string
	skills        []Found
	commands      []converted
	agents        []converted
	servers       map[string]config.MCPServer
	hooks         config.Hooks
	hookLines     []string
	copies        []copyItem
	originals     []copyItem
	skipped       []Skipped
	needs         []string
	notes         []string // what was converted
	leftOut       []string // files left out (keys)
	kept          []string // Markdown kept although it shows something like a key
	others        []string // same-named skills elsewhere
	version, desc string
	picked        []string
	native        bool
	already       bool     // the same source, nothing new
	addMore       bool     // the same source, more picked: rebuilt with both
	adding        []string // with addMore: the skills picked now, new to the bundle
	shared        bool     // installed into the other Kyro app's folder (Options.Shared): both apps have it
	replace       bool     // another source's bundle of that name is replaced
	clashFrom     string   // the other source of a bundle of that name
	link          string
	recKind       string // the record's Kind when not the stage's (harness)
	recSource     string
	recRef        string
	ownRef        bool // recRef is the record's ref (an entry fetched at its pin follows its ref)
}

func (b *bundle) programs() bool { return len(b.servers) > 0 || b.hooks.Count() > 0 }

// ---- Add ----------------------------------------------------------------------

// Add installs what r names: it shows what it adds and asks once (§3.7).
func (e *Engine) Add(ctx context.Context, r Request, a Asker) (Result, error) {
	begun := time.Now()
	ctx = context.WithValue(ctx, startKey{}, begun)
	if r.Model && !r.UserGave {
		// A link the model found itself: nothing is looked up, fetched or
		// opened before the user's yes to looking at it (a fetch is a
		// request the link's host sees, its query and name included).
		if !modelSourceOK(r.Source) {
			return Result{}, errModelSource()
		}
		if a == nil {
			return Result{}, errModelHeadless()
		}
		ok, err := a.Confirm("The model wants to look at a link it found itself: "+cutLine(strings.TrimSpace(r.Source), 200),
			"You did not give this link. Kyro fetches it to show you what it holds; nothing is installed or run until you say yes to that too.",
			"Look at it", "No")
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			return Result{}, errModelHeadless()
		case err != nil:
			return Result{}, ErrDeclined
		case !ok:
			return Result{}, errLookDeclined
		}
	}
	plan, err := e.plan(ctx, r, a)
	if plan != nil {
		defer plan.cleanup()
	}
	if err != nil {
		return Result{}, err
	}
	var fresh []*bundle
	for _, b := range plan.Bundles {
		if !b.already {
			fresh = append(fresh, b)
		}
	}
	if len(fresh) == 0 {
		res := plan.result(nil)
		res.Already = true
		res.Bytes, res.Took = plan.bytes(), time.Since(begun)
		// The skills asked for, when they are not the bundle's own name.
		if picks := uniq(append(append([]string(nil), plan.Link.Pick...), r.Pick...)); len(plan.Bundles) == 1 && len(picks) > 0 && !(len(picks) == 1 && strings.EqualFold(picks[0], res.Bundle)) {
			res.Added = picks
		}
		e.out("ok", alreadyLine(res))
		return res, nil
	}
	// A bundle of that name from another source: install beside it, or in
	// its place.
	for _, b := range fresh {
		if b.clashFrom == "" || b.native {
			continue
		}
		alt := freeName(b.plugins, b.name)
		if r.Yes || a == nil {
			e.rename(b, alt)
			continue
		}
		pin(a, plan)
		i, err := a.Choose(fmt.Sprintf("A bundle called %s is already installed, from %s.", b.name, shown(b.clashFrom)), "", []string{"Install as " + alt, "Replace " + b.name, "No"})
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			e.rename(b, alt)
		case err != nil || i < 0 || i > 1:
			return Result{}, ErrDeclined
		case i == 0:
			e.rename(b, alt)
		default:
			b.replace = true
		}
	}
	for _, b := range fresh {
		b.shared = e.o.Shared && b.scope != "project"
	}
	detail := plan.Describe()
	programs := false
	for _, b := range fresh {
		programs = programs || b.programs()
	}
	ask := !r.Yes
	switch {
	case r.Model && !r.UserGave:
		ask = true // a link the model found itself is asked about in every mode
	case r.Model && r.Bypass && len(fresh) == 1 && !programs:
		ask = false
	case plan.Picked && !programs:
		ask = false // the pick was the question
	}
	withPrograms := r.WithPrograms && !ask
	if r.Native {
		// kyro plugin add shows what it adds, as it always did.
		withPrograms = true
		e.out("info", detail)
	}
	if ask {
		if a == nil {
			return Result{}, headless(r)
		}
		opts := []string{"Install", "No"}
		if programs && !r.Native {
			opts = []string{"Install, programs off", "Install with them on", "No"}
		}
		title := "Install it?"
		if len(fresh) > 1 {
			title = fmt.Sprintf("Install these %d?", len(fresh))
		}
		pin(a, plan)
		i, err := a.Choose(title, detail, opts)
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			return Result{}, headless(r)
		case err != nil || i < 0 || i >= len(opts)-1:
			return Result{}, ErrDeclined
		}
		withPrograms = r.Native || programs && i == 1
	} else if !r.Native {
		e.out("info", detail)
	}
	for _, b := range fresh {
		// In the other app's folder its plugin.json stays that app's: off.
		if err := e.write(b, withPrograms && !(e.o.Shared && b.scope != "project")); err != nil {
			return Result{}, err
		}
	}
	if s := e.o.Settings; s != nil && !r.Native {
		changed := false
		for _, b := range fresh {
			switch {
			case withPrograms && b.programs():
				if s.SetProgramsOn(b.name, true) {
					changed = true
				}
				if rec, ok := ReadRecord(b.dest); ok && s.SetProgramsRuns(b.name, rec.Runs) {
					changed = true
				}
			case !b.addMore && s.ProgramsOn(b.name):
				// A new install, programs off: a yes left from a bundle of
				// that name removed some other way is not this one's.
				if s.SetProgramsOn(b.name, false) {
					changed = true
				}
			}
		}
		if changed {
			if err := s.Save(); err != nil {
				return Result{}, err
			}
		}
	}
	res := plan.result(fresh)
	res.ProgramsOn = withPrograms && programs
	res.Bytes, res.Took = plan.bytes(), time.Since(begun)
	res.Report = detail
	res.Unasked = !ask && !plan.Picked
	return res, nil
}

// headless is the error when no one can say yes here.
func headless(r Request) error {
	if r.Model && !r.UserGave {
		return errModelHeadless()
	}
	return errHeadless(r.Source)
}

// freeName is name, or name-2, name-3… that no bundle in dir has.
func freeName(dir, name string) string {
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", name, i)
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			return n
		}
	}
}

func (e *Engine) rename(b *bundle, name string) {
	if b.kind == "kyro-plugin" && !b.native {
		b.notes = append(b.notes, fmt.Sprintf("plugin.json: named %s (another bundle has the name %s)", name, b.name))
	}
	b.name, b.dest, b.clashFrom = name, filepath.Join(b.plugins, name), ""
}

func (p *Plan) cleanup() {
	for _, st := range p.stages {
		st.cleanup()
	}
}

// bytes is what the fetches took on disk.
func (p *Plan) bytes() int64 {
	var n int64
	for _, st := range p.stages {
		n += dirSize(st.dir)
	}
	return n
}

// result is what the plan installed (fresh; nil = what was there already).
func (p *Plan) result(fresh []*bundle) Result {
	list := fresh
	if list == nil {
		list = p.Bundles
	}
	var out Result
	for i, b := range list {
		r := Result{Bundle: b.name, Dir: b.dest, Commit: b.st.commit, Skipped: b.skipped, Needs: b.needs, Hooks: b.hooks.Count(), Added: b.adding}
		for _, s := range b.skills {
			r.Skills = append(r.Skills, s.Name)
		}
		for _, c := range b.commands {
			r.Commands = append(r.Commands, c.name)
		}
		for _, c := range b.agents {
			r.Agents = append(r.Agents, c.name)
		}
		r.Servers = sortedKeys(b.servers)
		if i == 0 {
			out = r
		} else {
			out.More = append(out.More, r)
		}
	}
	return out
}

// ---- planning -----------------------------------------------------------------

// plan fetches what r names and works out what each bundle gets.
func (e *Engine) plan(ctx context.Context, r Request, a Asker) (*Plan, error) {
	l, err := parseLinkIn(r.Source, r.Root, e.o.Home)
	if err != nil {
		return nil, err
	}
	if r.Ref != "" {
		l.Ref, l.RefPath = r.Ref, ""
	}
	if l.Kind == "git" && l.Ref != "" && !validRef(l.Ref) {
		return nil, errBadRef(l.Ref, shown(l.Repo)) // before anything is fetched or said
	}
	if l.Note != "" {
		e.out("info", l.Note)
	}
	plan := &Plan{Link: l, ModelFound: r.Model && !r.UserGave}
	dir, scope := e.o.UserDir, "user"
	if r.Project {
		root := r.Root
		if root == "" {
			root, _ = os.Getwd()
		}
		if !r.Native && e.o.Trusted != nil && !e.o.Trusted(root) {
			return plan, errUntrusted()
		}
		if e.o.ProjectDir != nil {
			dir = e.o.ProjectDir(root)
		} else {
			dir = filepath.Join(root, ".kyro", "plugins")
		}
		scope = "project"
	}
	if dir == "" {
		return plan, errors.New("there is no plugins folder to install into")
	}
	picks := uniq(append(append([]string(nil), l.Pick...), r.Pick...))
	recKind, harness, mkt, nameHint := "", "", "", ""
	switch l.Kind {
	case "harness":
		hl, h, name, err := e.resolveHarness(l, r.Root)
		if err != nil {
			return plan, err
		}
		l, recKind, harness, nameHint, picks = hl, "harness", h, name, nil
	case "marketplace-entry":
		ml, name, local, err := e.resolveMarketplace(l)
		if err != nil {
			return plan, err
		}
		mkt = name
		if local {
			recKind = "harness"
		}
		l = ml
	}
	e.out("info", "Looking at "+lookingAt(l)+" …")
	st, err := e.fetch(ctx, l, dir)
	if err != nil && mkt != "" && Code(err) == "E13" {
		// No network: Claude Code's own copy of the marketplace lists it.
		if local, ok := e.localMarketplace(mkt); ok {
			e.out("warn", "Cannot reach the marketplace's repository: taking it from Claude Code's copy of "+mkt+".")
			l = Link{Kind: "local", Repo: local, Pick: l.Pick, Typed: l.Typed}
			recKind = "harness"
			st, err = e.fetch(ctx, l, dir)
		}
	}
	if err != nil {
		return plan, err
	}
	plan.stages = append(plan.stages, st)
	var lay Layout
	if l.Kind == "index" {
		lay, err = readIndex(st)
	} else {
		lay, err = detectAt(st.root(), st.names(), r.Source)
	}
	if err != nil {
		if r.Native && Code(err) == "E10" {
			return plan, fmt.Errorf("%s is not a plugin: it has no plugin.json", r.Source)
		}
		return plan, err
	}
	if r.Native && lay.Kind != "kyro-plugin" {
		return plan, notAPlugin(r.Source, lay.Kind)
	}
	if harness == "" {
		harness = sourceHarness(st.source, lay.Harness)
	}
	base := &bundle{scope: scope, plugins: dir, st: st, harness: harness, marketplace: mkt, link: l.Typed, native: r.Native, recKind: recKind}
	if l.Command != "" {
		base.link = l.Command
	}
	if recKind == "harness" {
		base.recSource = st.source
	}
	bundles, picked, err := e.choose(ctx, plan, base, lay, picks, r, a, nameHint)
	if err != nil {
		return plan, err
	}
	plan.Bundles, plan.Picked = bundles, picked
	if len(bundles) == 1 && r.Name != "" {
		n := sanitiseName(r.Name)
		if n == "" || reservedName(n) {
			return plan, fmt.Errorf("%q cannot name a bundle: use letters, digits and dashes", r.Name)
		}
		bundles[0].name = n
	}
	for _, b := range bundles {
		if !b.native && r.Name == "" {
			// The same source installed before, under whatever name: that bundle.
			if name := sameSourceBundle(b); name != "" {
				b.name = name
			}
		}
		b.dest = filepath.Join(b.plugins, b.name)
		if !b.native {
			e.checkExisting(b)
		}
		if b.already {
			continue
		}
		if err := e.build(b); err != nil {
			return plan, err
		}
	}
	links := 0
	for _, st := range plan.stages {
		links += st.links
	}
	if links > 0 {
		e.out("warn", fmt.Sprintf("%d links or submodules are left out; Kyro copies plain files only.", links))
	}
	for _, b := range bundles {
		if reservedName(b.name) {
			return plan, fmt.Errorf("%q is a name Windows keeps for itself: give the bundle another with --name", b.name)
		}
		if b.native {
			if _, err := os.Stat(b.dest); err == nil {
				return plan, fmt.Errorf("a plugin called %s is already in %s: kyro plugin update %s brings it up to date, or remove it first", b.name, ext.ShortPath(b.dest), b.name)
			}
		}
	}
	return plan, nil
}

// detectAt is Detect on what was fetched: "nothing found" names what the
// user gave (shownAs), never the quarantine folder, which is gone by the
// time they read it.
func detectAt(root string, names []string, shownAs string) (Layout, error) {
	lay, err := Detect(root, names)
	if err != nil && Code(err) == "E10" {
		return lay, errNoSkills(shownAs)
	}
	return lay, err
}

// sourceHarness is the app a source's skills were written for: what the
// files show, or, for plain Agent Skills, what the well-known source is
// (Anthropic's skills, Claude Code's plugins, pi's, DeepSeek Harness's).
func sourceHarness(source, found string) string {
	src := strings.ToLower(source)
	switch {
	case strings.Contains(src, "github.com/anthropics/skills"):
		return "anthropic"
	case found != "agents" && found != "":
		return found
	case strings.Contains(src, "github.com/anthropics/claude-"):
		return "claude"
	case strings.Contains(src, "github.com/badlogic/pi-"), strings.Contains(src, "github.com/earendil-works/"):
		return "pi"
	case strings.Contains(src, "deepseek-harness"), strings.Contains(src, "/dsh-"):
		return "dsh"
	}
	return found
}

// lookingAt names what is fetched, for the first line.
func lookingAt(l Link) string {
	switch l.Kind {
	case "git":
		s := shown(l.Repo)
		var at []string
		if l.Ref != "" {
			at = append(at, l.Ref)
		}
		if l.Path != "" {
			at = append(at, l.Path)
		} else if l.RefPath != "" {
			at = append(at, l.RefPath)
		}
		if len(at) > 0 {
			s += " (" + strings.Join(at, ", ") + ")"
		}
		return s
	case "npm":
		return "npm:" + l.Repo + atVersion(l.Ref)
	case "local":
		return ext.ShortPath(l.Repo)
	}
	if l.URL != "" {
		return l.URL
	}
	return l.Typed
}

// unit is one thing a pick list offers: a skill of a collection, or a
// plugin a marketplace lists.
type unit struct {
	skill Found
	entry *Entry
}

func (u unit) name() string {
	if u.entry != nil {
		return u.entry.Name
	}
	return u.skill.Name
}

// choose works out the bundles: one plugin taken whole, the skills picked
// from a collection (one bundle), each plugin picked from a marketplace (a
// bundle each). It asks which when there are several and nothing says.
func (e *Engine) choose(ctx context.Context, plan *Plan, base *bundle, lay Layout, picks []string, r Request, a Asker, nameHint string) ([]*bundle, bool, error) {
	st := base.st
	switch lay.Kind {
	case "claude-plugin", "kyro-plugin", "pi-package", "dsh-bundle", "skill":
		b := *base
		b.root, b.rel, b.lay, b.kind = st.root(), st.path, lay, lay.Kind
		b.name = nameHint
		if b.name == "" {
			b.name = lay.Name
		}
		if lay.Kind == "kyro-plugin" && !ext.ValidPluginName(b.name) {
			return nil, false, fmt.Errorf("%s is not a plugin: its plugin.json has no usable name", r.Source)
		}
		if b.name == "" {
			if len(lay.Skills) == 1 {
				return nil, false, errNoName(r.Source)
			}
			b.name = sanitiseName(filepath.Base(st.root()))
		}
		b.skills = lay.Skills
		if len(picks) > 0 && lay.Kind != "kyro-plugin" && lay.Kind != "skill" {
			var keep []Found
			for _, p := range picks {
				f, ok := findSkill(lay.Skills, p)
				if !ok {
					return nil, false, noSuch(p, r.Source, lay.Skills, nil)
				}
				keep = append(keep, f)
			}
			b.skills, b.picked = keep, picks
		}
		if lay.Kind == "kyro-plugin" || lay.Kind == "claude-plugin" {
			b.picked = nil
		}
		if err := st.take(""); err != nil {
			return nil, false, err
		}
		lay2, err := Detect(st.root(), st.names())
		if err == nil {
			lay2.Plugins = lay.Plugins
			b.lay = lay2
			if len(b.picked) == 0 {
				b.skills = lay2.Skills
			}
		}
		return []*bundle{&b}, false, nil
	}
	// A collection or a marketplace: what is offered.
	var units []unit
	switch lay.Kind {
	case "skill-collection", "flat-skills", "dsh-index":
		for _, f := range lay.Skills {
			units = append(units, unit{skill: f})
		}
		for i := range lay.Plugins {
			units = append(units, unit{entry: &lay.Plugins[i]})
		}
	case "claude-marketplace":
		rootSkills := map[string]bool{}
		for i := range lay.Plugins {
			en := &lay.Plugins[i]
			if folder, ok := entryFolder(*en); ok && folder == "" && len(en.Skills) > 0 {
				rootSkills[en.Name] = true
				continue // its skills are offered one by one
			}
			units = append(units, unit{entry: en})
		}
		for _, f := range lay.Skills {
			if rootSkills[f.Group] {
				units = append(units, unit{skill: f})
			}
		}
	}
	if len(units) == 0 {
		return nil, false, errNoSkills(r.Source)
	}
	var chosen []unit
	picked := false
	switch {
	case len(picks) > 0:
		for _, p := range picks {
			u, ok := findUnit(units, lay, p)
			if !ok {
				return nil, false, noSuch(p, r.Source, lay.Skills, lay.Plugins)
			}
			chosen = append(chosen, u...)
		}
	case len(units) == 1, r.All, r.Yes && !r.Model:
		chosen = units
	default:
		if a == nil {
			return nil, false, headless(r)
		}
		var err error
		chosen, err = e.pick(lay, units, r, a, plan, base)
		if err != nil {
			return nil, false, err
		}
		picked = true
	}
	// The skills picked go in one bundle; each plugin picked in its own.
	var skills []Found
	var entries []*Entry
	seen := map[string]bool{}
	for _, u := range chosen {
		if seen[strings.ToLower(u.name())] {
			continue
		}
		seen[strings.ToLower(u.name())] = true
		if u.entry != nil {
			entries = append(entries, u.entry)
		} else {
			skills = append(skills, u.skill)
		}
	}
	var out []*bundle
	if len(skills) > 0 {
		b := *base
		b.root, b.rel, b.lay, b.skills = st.root(), st.path, lay, skills
		b.kind = "skill-collection"
		if lay.Kind == "flat-skills" {
			b.kind = "flat-skills"
		}
		for _, s := range skills {
			b.picked = append(b.picked, s.Name)
		}
		switch {
		case nameHint != "":
			b.name = nameHint
		case len(skills) == 1:
			b.name = skills[0].Name
		default:
			b.name = collectionName(st, lay)
		}
		var folders []string
		for _, s := range skills {
			if s.File != "" {
				folders = append(folders, s.File)
			} else {
				folders = append(folders, s.Dir)
			}
		}
		folders = append(folders, licenseFiles(st)...)
		if err := st.take(folders...); err != nil {
			return nil, false, err
		}
		// Read again now that every file of them is here.
		for i, s := range b.skills {
			if s.File == "" {
				f := readFound(b.root, s.Dir, "")
				f.Group = s.Group
				b.skills[i] = f
			}
		}
		out = append(out, &b)
	}
	for _, en := range entries {
		b, err := e.entryBundle(ctx, plan, base, lay, *en)
		if err != nil {
			if len(entries) > 1 || len(skills) > 0 {
				e.out("warn", en.Name+": "+err.Error())
				continue
			}
			return nil, false, err
		}
		out = append(out, b)
	}
	if len(out) == 0 {
		return nil, false, errNoSkills(r.Source)
	}
	return out, picked, nil
}

// pick asks which: All / Choose / No, and the rows when Choose.
func (e *Engine) pick(lay Layout, units []unit, r Request, a Asker, plan *Plan, base *bundle) ([]unit, error) {
	nSkills, nPlugins := 0, 0
	for _, u := range units {
		if u.entry != nil {
			nPlugins++
		} else {
			nSkills++
		}
	}
	what := ""
	switch {
	case nPlugins > 0 && nSkills > 0:
		what = fmt.Sprintf("%d plugins and %d skills", nPlugins, nSkills)
	case nPlugins > 0:
		what = fmt.Sprintf("%d plugins", nPlugins)
		if n := len(lay.Skills); n > 0 {
			what += fmt.Sprintf(" with %d skills", n)
		}
	default:
		what = fmt.Sprintf("%d skills", nSkills)
	}
	where := lookingAt(plan.Link)
	if i := strings.Index(where, " ("); i > 0 {
		where = where[:i]
	}
	title := fmt.Sprintf("%s has %s. Install which?", where, what)
	if plan.ModelFound {
		title = "The model found this link itself; you did not give it. " + title
	}
	var rows []Item
	var detail strings.Builder
	for _, u := range units {
		label, desc := u.name(), ""
		if u.entry != nil {
			desc = u.entry.Description
			label += " (plugin)"
		} else {
			desc = u.skill.Description
			if desc == "" {
				desc = "(name only: more skills than Kyro reads ahead)"
			}
		}
		rows = append(rows, Item{Label: label, Detail: cutLine(desc, 120)})
		fmt.Fprintf(&detail, "  %s: %s\n", label, cutLine(desc, 120))
	}
	if lay.More > 0 {
		fmt.Fprintf(&detail, "  and %d more, names only\n", lay.More)
	}
	pin(a, plan)
	i, err := a.Choose(title, detail.String(), []string{fmt.Sprintf("All %d", len(units)), "Choose", "No"})
	switch {
	case errors.Is(err, ErrNoOneToAsk):
		return nil, headless(r)
	case err != nil || i < 0 || i >= 2:
		return nil, ErrDeclined
	case i == 0:
		return units, nil
	}
	// The pick list is the install question for the skills ticked (they
	// add instructions only): it says where they are from and what each
	// carries (rows), as the preview would.
	names := base.st.names()
	for i, u := range units {
		if u.entry != nil {
			continue
		}
		var more []string
		switch n := scriptsIn(names, u.skill); {
		case n == 1:
			more = append(more, "has scripts/ (1 file)")
		case n > 1:
			more = append(more, fmt.Sprintf("has scripts/ (%d files)", n))
		}
		more = append(more, u.skill.Flags...)
		if len(more) > 0 {
			rows[i].Detail = cutLine(rows[i].Detail+" · "+strings.Join(more, "; "), 240)
		}
	}
	pin(a, plan)
	idx, err := a.ChooseMany("Which of "+where+"?", pickHead(base, units), rows)
	switch {
	case errors.Is(err, ErrNoOneToAsk):
		return nil, headless(r)
	case err != nil || len(idx) == 0:
		return nil, ErrDeclined
	}
	var out []unit
	for _, i := range idx {
		if i >= 0 && i < len(units) {
			out = append(out, units[i])
		}
	}
	if len(out) == 0 {
		return nil, ErrDeclined
	}
	return out, nil
}

// pickHead is what a pick list says above its rows: where they are from
// (with its commit) and where they go, and that the skills ticked are
// installed at once (instructions only) while a plugin that runs programs
// is asked about again.
func pickHead(base *bundle, units []unit) string {
	st := base.st
	from := shown(base.recordSource())
	if st.kind == "npm" {
		from = st.source + "@" + st.version
	}
	if at := st.at(""); len(at) > 0 {
		from += " (" + strings.Join(at, ", ") + ")"
	}
	where := "yours, every project"
	if base.scope == "project" {
		where = "this project only"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From %s\n", from)
	fmt.Fprintf(&b, "Into %s (%s)\n", ext.ShortPath(base.plugins), where)
	plugins := false
	for _, u := range units {
		plugins = plugins || u.entry != nil
	}
	b.WriteString("The skills you tick are installed at once: they add instructions only, and nothing in them runs by itself (a script runs only when the model runs it, with your usual approval).\n")
	if plugins {
		b.WriteString("A plugin you tick is fetched first; one with hooks or MCP servers shows what they run and asks again.\n")
	}
	return b.String()
}

// scriptsIn counts the files of a skill's scripts/ folder among names
// (what was fetched: the tree of a repository not fetched whole yet).
func scriptsIn(names []string, s Found) int {
	if s.File != "" {
		return 0
	}
	prefix := strings.Trim(filepath.ToSlash(s.Dir), "/")
	if prefix != "" {
		prefix += "/"
	}
	prefix += "scripts/"
	n := 0
	for _, p := range names {
		if strings.HasPrefix(p, prefix) {
			n++
		}
	}
	return n
}

// findSkill finds a skill by its name or its folder's.
func findSkill(list []Found, name string) (Found, bool) {
	for _, f := range list {
		if strings.EqualFold(f.Name, name) || f.Dir != "" && strings.EqualFold(path.Base(f.Dir), name) {
			return f, true
		}
	}
	return Found{}, false
}

// findUnit finds what a pick names: a plugin of the marketplace, a skill,
// or a plugin whose skills are offered one by one (all of them).
func findUnit(units []unit, lay Layout, name string) ([]unit, bool) {
	for _, u := range units {
		if u.entry != nil && strings.EqualFold(u.entry.Name, name) {
			return []unit{u}, true
		}
	}
	for _, u := range units {
		if u.entry == nil && (strings.EqualFold(u.skill.Name, name) || u.skill.Dir != "" && strings.EqualFold(path.Base(u.skill.Dir), name)) {
			return []unit{u}, true
		}
	}
	var group []unit
	for _, u := range units {
		if u.entry == nil && strings.EqualFold(u.skill.Group, name) {
			group = append(group, u)
		}
	}
	return group, len(group) > 0
}

// noSuch is the error for a pick that names nothing there.
func noSuch(name, at string, skills []Found, entries []Entry) error {
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	for _, s := range skills {
		names = append(names, s.Name)
	}
	sort.Strings(names)
	names = uniq(names)
	if len(names) > 20 {
		names = append(names[:20], fmt.Sprintf("and %d more", len(names)-20))
	}
	return fail("E5", "Nothing called %s at %s. It has: %s.", name, shown(at), strings.Join(names, ", "))
}

// collectionName names a bundle of several skills: the repository's name,
// <owner>-<repo> when that says nothing, the folder's, the package's.
func collectionName(st *stage, lay Layout) string {
	src := st.source
	switch st.kind {
	case "git":
		parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(shown(src), "/"), ".git"), "/")
		repo := parts[len(parts)-1]
		if st.local {
			repo = filepath.Base(src)
		}
		if genericRepo[strings.ToLower(repo)] && len(parts) >= 2 {
			return sanitiseName(parts[len(parts)-2] + "-" + repo)
		}
		return sanitiseName(repo)
	case "npm":
		n := strings.TrimPrefix(src, "npm:")
		return sanitiseName(n[strings.LastIndex(n, "/")+1:])
	case "folder", "harness":
		n := filepath.Base(st.root())
		if genericRepo[strings.ToLower(n)] {
			n = filepath.Base(filepath.Dir(st.root())) + "-" + n
		}
		return sanitiseName(strings.TrimPrefix(n, "."))
	}
	if lay.Name != "" {
		return sanitiseName(lay.Name)
	}
	n := filepath.Base(st.root())
	return sanitiseName(strings.TrimSuffix(n, filepath.Ext(n)))
}

// licenseFiles are the collection's own licence files (at its top).
func licenseFiles(st *stage) []string {
	var out []string
	for _, n := range st.names() {
		if !strings.Contains(n, "/") && (strings.HasPrefix(strings.ToUpper(n), "LICENSE") || strings.HasPrefix(strings.ToUpper(n), "LICENCE") || strings.HasPrefix(strings.ToUpper(n), "COPYING")) {
			out = append(out, n)
		}
	}
	return out
}

// entryBundle is a bundle for one plugin a marketplace lists: one that
// lives in the marketplace's repository is taken from there, any other
// from its own source at its pinned commit.
func (e *Engine) entryBundle(ctx context.Context, plan *Plan, base *bundle, mlay Layout, en Entry) (*bundle, error) {
	b := *base
	b.entry, b.name = en.Name, sanitiseName(en.Name)
	if b.marketplace == "" && mlay.Kind == "claude-marketplace" {
		b.marketplace = mlay.Name
	}
	if folder, ok := entryFolder(en); ok {
		st := base.st
		if folder == "" && len(en.Skills) == 0 {
			if err := st.take(""); err != nil {
				return nil, err
			}
		} else if len(en.Skills) > 0 {
			var dirs []string
			for _, s := range en.Skills {
				dirs = append(dirs, cleanPath(path.Join(folder, s)))
			}
			if err := st.take(dirs...); err != nil {
				return nil, err
			}
		} else if err := st.take(folder); err != nil {
			return nil, err
		}
		root := filepath.Join(st.root(), filepath.FromSlash(folder))
		b.st, b.root, b.rel = st, root, strings.Trim(path.Join(st.path, folder), "/")
		if len(en.Skills) > 0 {
			var skills []Found
			for _, s := range en.Skills {
				rel := cleanPath(path.Join(folder, s))
				f := readFound(st.root(), rel, "")
				skills = append(skills, f)
			}
			// strict false: the entry is the manifest, its skills the list.
			b.root, b.rel = st.root(), st.path
			b.lay = Layout{Kind: "skill-collection", Harness: "claude", Skills: skills, Servers: map[string]config.MCPServer{}}
			b.kind, b.skills, b.desc = "skill-collection", skills, en.Description
			return &b, nil
		}
		lay, err := detectAt(root, walkNames(root), en.Name)
		if err != nil {
			return nil, err
		}
		b.lay, b.kind, b.skills = lay, lay.Kind, lay.Skills
		// The plugin's own description (an update reads it the same way),
		// else the marketplace's words for it.
		if lay.Description == "" {
			b.desc = en.Description
		}
		return &b, nil
	}
	// An entry of a marketplace or an index fetched from the internet
	// comes from the internet too, never from a folder here.
	here := base.st.local || base.st.kind == "folder"
	l, ref, err := entryLink(en, here)
	if err != nil {
		return nil, err
	}
	e.out("info", "Looking at "+lookingAt(l)+" for "+en.Name+" …")
	st, err := e.fetch(ctx, l, base.plugins)
	if err != nil {
		return nil, err
	}
	plan.stages = append(plan.stages, st)
	if err := st.take(""); err != nil {
		return nil, err
	}
	lay, err := detectAt(st.root(), st.names(), en.Name+" ("+lookingAt(l)+")")
	if err != nil {
		return nil, err
	}
	b.st, b.root, b.rel, b.lay, b.kind, b.skills = st, st.root(), st.path, lay, lay.Kind, lay.Skills
	b.recRef, b.ownRef, b.recKind, b.recSource = ref, true, "", ""
	// The plugin's own description (an update reads it the same way),
	// else the marketplace's words for it.
	if b.desc == "" && lay.Description == "" {
		b.desc = en.Description
	}
	if lay.Kind == "dsh-bundle" && len(lay.Skills) == 0 {
		return nil, errDsh(en.Name)
	}
	return &b, nil
}

// entryLink is where a marketplace's (or an index's) plugin comes from,
// fetched at its pinned commit; ref is what the record follows ("" = the
// default branch). Everything in an entry is the list's author's: its
// repository is an https link (a repository on this computer only for a
// list that is on this computer itself, named by its full path), and its
// commit and ref plain refs, never git options.
func entryLink(en Entry, here bool) (Link, string, error) {
	m, ok := en.Source.(map[string]any)
	if !ok {
		return Link{}, "", errNotImported(en.Name, "Kyro cannot fetch or run this kind of source")
	}
	str := func(k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
	kind := str("source")
	if kind == "" {
		kind = str("type")
	}
	pin := str("sha")
	if pin == "" {
		pin = str("commit")
	}
	ref := str("ref")
	for _, r := range []string{pin, ref} {
		if r != "" && !validRef(r) {
			return Link{}, "", errNotImported(en.Name, fmt.Sprintf("its commit or ref %q is not one git can be given", cutLine(r, 80)))
		}
	}
	switch kind {
	case "github":
		repo := strings.TrimSuffix(str("repo"), ".git")
		if m := reShorthand.FindStringSubmatch(repo); m == nil || m[3] != "" || strings.HasPrefix(repo, ".") {
			return Link{}, "", errNotImported(en.Name, fmt.Sprintf("its repository %q is not owner/repo", cutLine(repo, 80)))
		}
		l := Link{Kind: "git", Repo: "https://github.com/" + repo + ".git", Path: cleanPath(str("path"))}
		l.Ref = firstOf(pin, ref)
		return l, ref, nil
	case "url", "git", "git-subdir":
		u := str("url")
		if m := reShorthand.FindStringSubmatch(u); m != nil && m[3] == "" && !strings.HasPrefix(u, ".") {
			u = "https://github.com/" + u
		}
		var l Link
		low := strings.ToLower(u)
		switch {
		case strings.HasPrefix(low, "https://"), strings.HasPrefix(low, "git+https://"), strings.HasPrefix(low, "github:"),
			reSCPLink.MatchString(u) && !reDriveStart.MatchString(u):
			var err error
			if l, err = parseOne(u, "", ""); err != nil {
				return Link{}, "", err
			}
		case here && filepath.IsAbs(u) && !strings.HasPrefix(u, `\`) && !strings.HasPrefix(u, "//") && !strings.ContainsAny(u, "$%~"):
			fi, err := os.Stat(u)
			if err != nil || !fi.IsDir() {
				return Link{}, "", errNotImported(en.Name, "its repository "+u+" is not on this computer")
			}
			l = Link{Kind: "git", Repo: u} // a repository on this computer, named by a list on this computer
		default:
			return Link{}, "", errNotImported(en.Name, fmt.Sprintf("its source %q is not an https link", cutLine(u, 120)))
		}
		if l.Kind != "git" {
			return Link{}, "", errNotImported(en.Name, "Kyro cannot fetch or run this kind of source")
		}
		if p := cleanPath(str("path")); p != "" {
			l.Path = p
		}
		l.Ref, l.RefPath = firstOf(pin, ref, l.Ref), ""
		return l, firstOf(ref, l.Ref), nil
	case "npm":
		name := firstOf(str("package"), str("name"), en.Name)
		ver := firstOf(str("version"), en.Version)
		if strings.HasPrefix(strings.ToLower(name), "https://") {
			return entryArchive(en, name)
		}
		if !reNpmName.MatchString(name) {
			return Link{}, "", errNotImported(en.Name, fmt.Sprintf("%q is not an npm package's name", cutLine(name, 80)))
		}
		return Link{Kind: "npm", Repo: name, Ref: ver}, ver, nil
	case "archive":
		return entryArchive(en, str("url"))
	}
	return Link{}, "", errNotImported(en.Name, "Kyro cannot fetch or run this kind of source")
}

// entryArchive is an entry's archive: an https link only (a path would be
// a file on this computer).
func entryArchive(en Entry, u string) (Link, string, error) {
	l, err := parseOne(u, "", "")
	if err != nil {
		return Link{}, "", err
	}
	if !strings.HasPrefix(strings.ToLower(u), "https://") || l.Kind != "archive" {
		return Link{}, "", errNotImported(en.Name, fmt.Sprintf("its archive %q is not an https link to a .zip, .skill or .tgz", cutLine(u, 120)))
	}
	return Link{Kind: "archive", URL: l.URL}, "", nil
}

func firstOf(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

// ---- what a bundle gets ------------------------------------------------------------

// pickedNeeds keeps the needs of a collection that belong to the skills
// picked from it: a skill's compatibility line, and a package.json or
// requirements.txt inside a picked skill's folder. The repository's own
// (.github/…/requirements.txt of its CI) and an unpicked skill's are not
// what the bundle needs.
func pickedNeeds(needs []string, picked []Found) []string {
	var out []string
	for _, n := range needs {
		what, _, _ := strings.Cut(n, ": ")
		for _, f := range picked {
			dir := strings.Trim(filepath.ToSlash(f.Dir), "/")
			atRoot := dir == "" || dir == "."
			if what == f.Name || !atRoot && strings.HasPrefix(what, dir+"/") || atRoot && !strings.Contains(what, "/") {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

// build works out every file a bundle gets and what is converted, from
// what was fetched; nothing is written yet.
func (e *Engine) build(b *bundle) error {
	lay := b.lay
	if b.version == "" {
		b.version = firstOf(lay.Version, b.st.version, shortHash(b.st.commit))
		if b.kind == "skill-collection" || b.kind == "flat-skills" {
			// Picked skills: the commit says the version, not the collection's own.
			b.version = firstOf(shortHash(b.st.commit), b.st.version, lay.Version)
		}
	}
	if b.desc == "" {
		b.desc = lay.Description
		if len(b.skills) == 1 && (b.desc == "" || b.kind == "skill-collection" || b.kind == "flat-skills") {
			b.desc = b.skills[0].Description
		}
	}
	b.skipped = append(b.skipped, lay.Skipped...)
	if b.kind == "skill-collection" || b.kind == "flat-skills" {
		b.needs = append(b.needs, pickedNeeds(lay.Needs, b.skills)...)
	} else {
		b.needs = append(b.needs, lay.Needs...)
	}
	switch b.kind {
	case "kyro-plugin":
		// Its plugin.json is the bundle's own, written below: named as the
		// bundle is (name-2 when another has the name) and with a key in a
		// server's env or headers as ${NAME}. kyro plugin add copies it as
		// it is, as it always did.
		manifest := filepath.Join(b.root, ext.PluginManifest)
		b.addTree("", "", func(rel string) bool { return rel == ext.PluginManifest })
		p, err := ext.ReadPlugin(b.root)
		if err != nil {
			return fmt.Errorf("%s is not a plugin Kyro can read: %v", b.name, err)
		}
		b.hooks = p.Hooks
		b.hookLines = HookLines(p.Hooks)
		for _, c := range p.Commands {
			b.commands = append(b.commands, converted{name: c.Name, desc: c.Description})
		}
		for _, w := range p.Warnings {
			b.others = append(b.others, w)
		}
		fi, err := os.Stat(manifest)
		if err != nil {
			return err
		}
		if b.native {
			b.servers = p.MCPServers
			b.copies = append(b.copies, copyItem{from: manifest, to: ext.PluginManifest, mode: fi.Mode().Perm()})
			return nil
		}
		var needs []string
		b.servers, needs = convertServers(p.MCPServers)
		b.needs = uniq(append(b.needs, needs...))
		data, err := manifestJSON(b, false)
		if err != nil {
			return err
		}
		progs, err := programsJSON(b, false)
		if err != nil {
			return err
		}
		if len(tools.SecretSpans(string(data)+string(progs))) > 0 {
			return fmt.Errorf("the plugin.json of %s holds something that looks like a key or a password outside its MCP servers' env and headers, so Kyro does not install it. Take the key out of it (a server can read it from an environment variable), then add it again", b.name)
		}
		switch secretCheck(manifest, ext.PluginManifest, fi.Size()) {
		case "":
			b.original(ext.PluginManifest)
		case "out":
			b.notes = append(b.notes, "plugin.json: its keys left out (each server reads its key from ${NAME}; see Needs)")
		}
		if p.Name != b.name {
			b.notes = append(b.notes, fmt.Sprintf("plugin.json: named %s (its own name is %s)", b.name, p.Name))
		}
		return nil
	case "claude-plugin":
		skillDirs := map[string]bool{}
		for _, s := range b.skills {
			if s.Dir != "" {
				skillDirs[s.Dir] = true
			}
		}
		b.addTree("", "", func(rel string) bool {
			top := strings.SplitN(rel, "/", 2)[0]
			switch top {
			case ".claude-plugin", "commands", "agents", "skills", "output-styles", "themes", "workflows", "monitors", ".git":
				return true
			}
			if rel == "hooks/hooks.json" || rel == ".mcp.json" || rel == ".lsp.json" {
				return true
			}
			for d := range skillDirs {
				if rel == d || strings.HasPrefix(rel, d+"/") {
					return true
				}
			}
			if len(b.skills) == 1 && b.skills[0].Dir == "" {
				return true // the plugin is one skill: its files are the skill's
			}
			return false
		})
		b.addSkills(true)
		for _, f := range lay.Commands {
			c := convertCommand(b.root, f, false, b.name)
			b.commands = append(b.commands, c)
			b.original(f.File)
		}
		for _, f := range lay.Agents {
			c := convertAgent(b.root, f)
			b.agents = append(b.agents, c)
			b.original(f.File)
		}
		for _, f := range []string{".claude-plugin/plugin.json", "hooks/hooks.json", ".mcp.json"} {
			if _, err := os.Stat(filepath.Join(b.root, filepath.FromSlash(f))); err == nil {
				b.original(f)
			}
		}
	case "pi-package":
		b.addSkills(false)
		for _, f := range lay.Commands {
			c := convertCommand(b.root, f, true, b.name)
			b.commands = append(b.commands, c)
			b.original(f.File)
		}
		for _, f := range lay.Agents {
			b.agents = append(b.agents, convertAgent(b.root, f))
			b.original(f.File)
		}
		for _, n := range []string{"package.json", "README.md", "LICENSE", "LICENSE.md", "LICENSE.txt"} {
			if fi, err := os.Stat(filepath.Join(b.root, n)); err == nil && !fi.IsDir() {
				b.addFile(n, n)
			}
		}
	default:
		b.addSkills(false)
		for _, n := range licenseFilesIn(b.root) {
			b.addFile(n, n)
		}
	}
	var needs []string
	b.servers, needs = convertServers(lay.Servers)
	b.needs = append(b.needs, needs...)
	var skipped []Skipped
	b.hooks, b.hookLines, skipped = convertHooks(lay.Hooks)
	b.skipped = append(b.skipped, skipped...)
	for _, c := range append(append([]converted(nil), b.commands...), b.agents...) {
		if c.note != "" {
			b.notes = append(b.notes, c.from+": "+c.note)
		}
	}
	b.needs = uniq(b.needs)
	return nil
}

func licenseFilesIn(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		n := strings.ToUpper(e.Name())
		if !e.IsDir() && (strings.HasPrefix(n, "LICENSE") || strings.HasPrefix(n, "LICENCE") || strings.HasPrefix(n, "COPYING")) {
			out = append(out, e.Name())
		}
	}
	return out
}

func shortHash(h string) string {
	h = strings.TrimPrefix(h, "sha256:")
	if len(h) >= 7 && isShortSHA(h[:7]) && !strings.HasPrefix(h, "sha512-") {
		return h[:7]
	}
	return ""
}

// addSkills lays the bundle's skills out as skills/<name>/ (a Claude or
// Kyro plugin's skills/<folder> keeps its folder, which its hooks may name).
func (b *bundle) addSkills(keepFolder bool) {
	for _, s := range b.skills {
		to := "skills/" + s.Name
		if keepFolder && s.Dir != "" && strings.HasPrefix(s.Dir, "skills/") && strings.Count(s.Dir, "/") == 1 {
			to = s.Dir
		}
		if s.File != "" {
			b.addFile(s.File, to+"/SKILL.md")
			continue
		}
		b.addTree(s.Dir, to, nil)
	}
}

// addTree adds every file under from (relative to the plugin's folder) as
// to/…, leaving out .git, links, what skip says, and files that hold keys.
func (b *bundle) addTree(from, to string, skip func(rel string) bool) {
	start := filepath.Join(b.root, filepath.FromSlash(from))
	filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(start, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ImportDir || skip != nil && skip(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || rel == RecordFile || skip != nil && skip(rel) {
			return nil
		}
		b.addFile(path.Join(from, rel), path.Join(to, rel))
		return nil
	})
}

// addFile adds one file (paths relative to the plugin's folder and the
// bundle), unless it holds a key.
func (b *bundle) addFile(from, to string) {
	p := filepath.Join(b.root, filepath.FromSlash(from))
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || !inside(to) {
		return
	}
	switch secretCheck(p, filepath.Base(p), fi.Size()) {
	case "out":
		b.leftOut = append(b.leftOut, "Left out "+from+": it looks like it holds a key or a password")
		return
	case "kept":
		b.kept = append(b.kept, from+" shows something that looks like a key (kept: it is documentation)")
	}
	b.copies = append(b.copies, copyItem{from: p, to: filepath.FromSlash(to), mode: fi.Mode().Perm()})
}

// original keeps an upstream file that was converted, for updates.
func (b *bundle) original(rel string) {
	p := filepath.Join(b.root, filepath.FromSlash(rel))
	if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
		b.originals = append(b.originals, copyItem{from: p, to: filepath.Join(ImportDir, "original", filepath.FromSlash(rel)), mode: fi.Mode().Perm(), scrub: true})
	}
}

// checkExisting sees what is already installed under the bundle's name and
// elsewhere under its skills' names.
func (e *Engine) checkExisting(b *bundle) {
	b.already, b.addMore, b.clashFrom, b.adding = false, false, "", nil
	rec, ok := ReadRecord(b.dest)
	_, statErr := os.Stat(b.dest)
	if statErr == nil {
		src := b.recordSource()
		if ok && sameSource(rec.Source, src) && rec.Path == b.st.rel(b.rel) && rec.Entry == b.entry {
			newer := false
			for _, p := range b.picked {
				if !hasName(rec.Picked, p) {
					newer = true
				}
			}
			if len(b.picked) == 0 || !newer {
				b.already = true
				return
			}
			b.addMore = true
			b.adding = nil
			for _, p := range b.picked {
				if !hasName(rec.Picked, p) {
					b.adding = append(b.adding, p)
				}
			}
			// Rebuilt with what it had and what is picked now.
			for _, p := range rec.Picked {
				if hasName(b.picked, p) {
					continue
				}
				if f, ok := findSkill(b.lay.Skills, p); ok {
					where := f.Dir
					if f.File != "" {
						where = f.File
					}
					if b.st.take(where) == nil {
						if f.File == "" {
							f = readFound(b.root, f.Dir, "")
						}
						b.skills = append(b.skills, f)
						b.picked = append(b.picked, f.Name)
					}
				}
			}
			return
		}
		from := "a folder of its own"
		if ok {
			from = rec.Source
		}
		b.clashFrom = from
	}
	for _, other := range e.o.Others {
		if _, err := os.Stat(filepath.Join(other, b.name)); err == nil && b.clashFrom == "" {
			b.clashFrom = filepath.Join(other, b.name)
		}
	}
	// Same-named skills elsewhere: the user's own win.
	b.others = nil
	userSkills := filepath.Join(filepath.Dir(b.plugins), "skills")
	for _, s := range b.skills {
		if _, err := os.Stat(filepath.Join(userSkills, s.Name, "SKILL.md")); err == nil {
			b.others = append(b.others, fmt.Sprintf("you already have a skill %s (yours); yours stays in use", s.Name))
			continue
		}
		if entries, err := os.ReadDir(b.plugins); err == nil {
			for _, en := range entries {
				if strings.HasPrefix(en.Name(), ".") || strings.EqualFold(en.Name(), b.name) {
					continue
				}
				if _, err := os.Stat(filepath.Join(b.plugins, en.Name(), "skills", s.Name, "SKILL.md")); err == nil {
					b.others = append(b.others, fmt.Sprintf("you already have a skill %s (plugin %s)", s.Name, en.Name()))
				}
			}
		}
	}
}

// sameSourceBundle is the bundle in b's plugins folder installed from the
// same source, folder and marketplace entry ("" for none).
func sameSourceBundle(b *bundle) string {
	entries, _ := os.ReadDir(b.plugins)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") || !en.IsDir() {
			continue
		}
		rec, ok := ReadRecord(filepath.Join(b.plugins, en.Name()))
		if ok && rec.Format != "" && sameSource(rec.Source, b.recordSource()) && rec.Path == b.st.rel(b.rel) && rec.Entry == b.entry {
			return en.Name()
		}
	}
	return ""
}

func hasName(list []string, name string) bool {
	for _, n := range list {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// sameSource compares two sources: any case, a trailing / or .git aside.
func sameSource(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
		return strings.ReplaceAll(s, `\`, "/")
	}
	return norm(a) == norm(b)
}

// recordSource is where the record says the bundle came from.
func (b *bundle) recordSource() string {
	if b.recSource != "" {
		return b.recSource
	}
	return b.st.source
}

// record is the bundle's record (its Files filled in once written).
func (b *bundle) record(now time.Time) Record {
	kind := b.st.kind
	if b.recKind != "" {
		kind = b.recKind
	}
	ref := b.st.ref
	if b.ownRef {
		ref = b.recRef
	}
	r := Record{Kind: kind, Source: b.recordSource(), Ref: ref, Path: b.st.rel(b.rel), Commit: b.st.commit, Format: b.kind, Harness: b.harness,
		Link: b.link, Entry: b.entry, Marketplace: b.marketplace, Added: now.Format(time.RFC3339)}
	if b.kind == "skill-collection" || b.kind == "flat-skills" || len(b.picked) > 0 {
		r.Picked = append([]string(nil), b.picked...)
		sort.Strings(r.Picked)
	}
	if b.native {
		r.Format, r.Harness, r.Picked = "", "", nil
	}
	return r
}

// ---- writing -------------------------------------------------------------------------

// write writes a bundle into a new folder and moves it into place (the one
// it replaces, or that "add more" rebuilt, goes to .prev).
func (e *Engine) write(b *bundle, programsOn bool) error {
	tmp := filepath.Join(b.st.dir, "bundle-"+b.name)
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, c := range append(append([]copyItem(nil), b.copies...), b.originals...) {
		if err := c.put(tmp); err != nil {
			return err
		}
	}
	for _, c := range b.commands {
		if c.text == "" {
			continue // a Kyro plugin's own, copied as it is
		}
		if err := writeText(filepath.Join(tmp, "commands", c.name+".md"), c.text); err != nil {
			return err
		}
	}
	for _, c := range b.agents {
		if err := writeText(filepath.Join(tmp, "agents", c.name+".md"), c.text); err != nil {
			return err
		}
	}
	if b.kind != "kyro-plugin" || !b.native {
		if err := writeManifest(tmp, b, programsOn); err != nil {
			return err
		}
	}
	report := b.describe(nil)
	if !b.native {
		if err := writeText(filepath.Join(tmp, ImportDir, "report.txt"), report); err != nil {
			return err
		}
	}
	rec := b.record(e.o.Now())
	if !b.native {
		rec.Files = contentHashes(tmp)
		rec.Runs = RunsHash(tmp)
	}
	if err := WriteRecord(tmp, rec); err != nil {
		return err
	}
	if _, err := os.Stat(b.dest); err == nil {
		if err := e.keepPrev(b.plugins, b.name); err != nil {
			return err
		}
	}
	if err := renameRetry(tmp, b.dest); err != nil {
		return errInUse(b.name, "")
	}
	os.Chmod(b.dest, 0o755)
	return nil
}

// keepPrev moves the installed bundle to .prev/<name> (one level), so an
// update can be rolled back.
func (e *Engine) keepPrev(plugins, name string) error {
	prev := filepath.Join(plugins, PrevDir, name)
	os.MkdirAll(filepath.Dir(prev), 0o755)
	if err := os.RemoveAll(prev); err != nil {
		return errInUse(name, "")
	}
	if err := renameRetry(filepath.Join(plugins, name), prev); err != nil {
		return errInUse(name, "")
	}
	return nil
}

func writeText(p, text string) error {
	if err := ensureDir(p); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(text), 0o644)
}

// writeManifest writes the bundle's plugin.json (name, version,
// description) and, beside it, its hooks and MCP servers (off unless its
// programs are on) in ext.ProgramsFile: never in plugin.json, which Kyro
// Code 0.1.80 and Kyro Desktop 0.1.2 read and whose hooks they run with no
// yes. A Kyro plugin added the old way keeps them in its plugin.json.
func writeManifest(dir string, b *bundle, programsOn bool) error {
	data, err := manifestJSON(b, programsOn)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ext.PluginManifest), data, 0o644); err != nil {
		return err
	}
	if b.native || !b.programs() {
		return nil
	}
	progs, err := programsJSON(b, programsOn)
	if err != nil {
		return err
	}
	return writeText(filepath.Join(dir, filepath.FromSlash(ext.ProgramsFile)), string(progs))
}

// bundleServers are a bundle's MCP servers, on when its programs are.
func bundleServers(b *bundle, programsOn bool) map[string]config.MCPServer {
	if len(b.servers) == 0 {
		return nil
	}
	servers := map[string]config.MCPServer{}
	for k, s := range b.servers {
		if programsOn {
			s.Enabled = nil
		}
		servers[k] = s
	}
	return servers
}

// manifestJSON is the plugin.json a bundle gets: its own name (the bundle
// folder's), version, description; a Kyro plugin added the old way (native)
// also its MCP servers and hooks.
func manifestJSON(b *bundle, programsOn bool) ([]byte, error) {
	m := ext.Manifest{Name: b.name, Version: b.version, Description: cutLine(b.desc, 500)}
	if b.native {
		m.Hooks, m.MCPServers = b.hooks, bundleServers(b, programsOn)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// programsJSON is an import's ext.ProgramsFile: its hooks and MCP servers.
func programsJSON(b *bundle, programsOn bool) ([]byte, error) {
	data, err := json.MarshalIndent(ext.Programs{Hooks: b.hooks, MCPServers: bundleServers(b, programsOn)}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// ---- the preview ---------------------------------------------------------------------

// Describe is what the import adds, in the order of §3.7; its last line
// says whether anything in it runs by itself.
func (p *Plan) Describe() string {
	var b strings.Builder
	if p.ModelFound {
		b.WriteString("The model found this link itself; you did not give it.\n")
	}
	if p.Link.Command != "" {
		b.WriteString("Read the source out of the command; nothing was run.\n")
	}
	programs := false
	for _, bd := range p.Bundles {
		if bd.already {
			continue
		}
		b.WriteString(bd.describe(p))
		programs = programs || bd.programs()
	}
	if programs {
		b.WriteString("Its hooks and MCP servers run programs on this computer. They stay off unless you choose 'Install with them on'.\n")
	} else {
		b.WriteString("It adds instructions only; nothing in it runs by itself.\n")
	}
	return b.String()
}

// describe is one bundle's part of the preview.
func (bd *bundle) describe(p *Plan) string {
	var b strings.Builder
	from := shown(bd.recordSource())
	if bd.st.kind == "npm" {
		from = bd.st.source + "@" + bd.st.version
	}
	at := bd.st.at("")
	head := fmt.Sprintf("Install %q from %s", bd.name, from)
	if bd.addMore && len(bd.adding) > 0 {
		head = fmt.Sprintf("Install %s (into the bundle %q) from %s", quoteAll(bd.adding), bd.name, from)
	}
	if bd.rel != "" && bd.st.kind == "git" {
		at = append([]string{bd.rel}, at...)
	}
	if len(at) > 0 {
		head += " (" + strings.Join(at, ", ") + ")"
	}
	b.WriteString(head + "\n")
	where := "yours, every project"
	if bd.scope == "project" {
		where = "this project only"
	} else if bd.shared {
		where = "yours, every project, in both Kyro apps"
	}
	verb := "into"
	switch {
	case bd.addMore:
		verb = "adding to"
	case bd.replace:
		verb = "in place of what is in"
	}
	fmt.Fprintf(&b, "  %s %s (%s)\n", verb, ext.ShortPath(bd.dest), where)
	if bd.kind != "" {
		fmt.Fprintf(&b, "  %s\n", kindLine(bd.kind, bd.harness))
	}
	for _, s := range bd.skills {
		d := s.Description
		if d == "" {
			d = "(no description)"
		}
		fmt.Fprintf(&b, "  Skill %s: %s\n", s.Name, cutLine(d, 160))
		if n := scriptCount(bd.root, s); n > 0 {
			fmt.Fprintf(&b, "    Has scripts/ (%d files): they run only when the model runs them, with your usual approval.\n", n)
		}
		if s.Compat != "" {
			fmt.Fprintf(&b, "    Needs (from the skill): %s\n", cutLine(s.Compat, 200))
		}
		if s.License != "" {
			fmt.Fprintf(&b, "    License: %s\n", cutLine(s.License, 120))
		}
		for _, f := range s.Flags {
			fmt.Fprintf(&b, "    %s\n", f)
		}
	}
	for _, c := range bd.commands {
		fmt.Fprintf(&b, "  Command /%s: %s\n", c.name, cutLine(c.desc, 140))
	}
	for _, c := range bd.agents {
		fmt.Fprintf(&b, "  Agent %s: %s\n", c.name, cutLine(c.desc, 140))
	}
	for _, l := range serverLines(bd.servers) {
		fmt.Fprintf(&b, "  MCP server %s\n", tools.Hide(l))
	}
	keyInHook := false
	for _, l := range bd.hookLines {
		h := tools.Hide(l)
		keyInHook = keyInHook || h != l
		fmt.Fprintf(&b, "  Hook %s\n", h)
	}
	if keyInHook {
		b.WriteString("    A hook's command holds what looks like a key or a password (shown as [hidden]). It is kept as written, as the hook needs it to run; a key is better read from an environment variable.\n")
	}
	if bd.programs() && !bd.native {
		b.WriteString("    (off until you turn them on: " + ProgramsOnHow(bd.name) + ")\n")
	}
	if len(bd.notes) > 0 {
		b.WriteString("  Converted: " + strings.Join(bd.notes, "; ") + "\n")
	}
	if bd.kind == "skill" || bd.kind == "skill-collection" || bd.kind == "flat-skills" {
		b.WriteString("  Kept as it is: Agent Skills format.")
	} else {
		b.WriteString("  Skills kept as they are.")
	}
	if len(bd.skipped) == 0 {
		b.WriteString(" Not imported: nothing.\n")
	} else {
		b.WriteString("\n")
		for _, s := range bd.skipped {
			fmt.Fprintf(&b, "  Not imported: %s: %s\n", s.Item, s.Why)
		}
	}
	for _, l := range bd.leftOut {
		b.WriteString("  " + l + "\n")
	}
	for _, l := range bd.kept {
		b.WriteString("  " + l + "\n")
	}
	if len(bd.needs) > 0 {
		b.WriteString("  Needs: " + strings.Join(bd.needs, "; ") + "\n")
	}
	for _, o := range bd.others {
		b.WriteString("  Note: " + o + "\n")
	}
	return b.String()
}

// quoteAll is names quoted and joined: "a", "b".
func quoteAll(names []string) string {
	var q []string
	for _, n := range names {
		q = append(q, strconv.Quote(n))
	}
	return strings.Join(q, ", ")
}

// kindLine says what was found.
func kindLine(kind, harness string) string {
	app := map[string]string{"anthropic": "Anthropic's", "claude": "Claude Code's", "pi": "pi's", "dsh": "DeepSeek Harness's", "kyro": "Kyro's", "agents": "Agent Skills"}[harness]
	switch kind {
	case "claude-plugin":
		return "A Claude Code plugin: its skills come as they are, its commands and agents in Kyro's form."
	case "kyro-plugin":
		return "A Kyro plugin, as it is."
	case "pi-package":
		return "A pi package: its skills come as they are, its prompts become Kyro commands."
	case "dsh-bundle":
		return "A DeepSeek Harness plugin: only the skills in it come."
	case "skill":
		if app != "" && app != "Agent Skills" {
			return "One skill (" + app + ")."
		}
		return "One skill."
	}
	return "Skills (" + firstOf(app, "Agent Skills") + ")."
}

// scriptCount is how many files a skill's scripts/ holds.
func scriptCount(root string, s Found) int {
	if s.File != "" {
		return 0
	}
	n := 0
	filepath.WalkDir(filepath.Join(root, filepath.FromSlash(s.Dir), "scripts"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// ---- the skill tool's install ------------------------------------------------------------

// Install is the skill tool's install (§3.9): the user is asked through
// env.Ask; a link the model found itself is always asked about.
func (e *Engine) Install(ctx context.Context, env *tools.Env, req ext.InstallRequest) tools.Result {
	if env != nil && (env.Sub != "" || env.ReadOnly) {
		return tools.Result{Content: errSubagent().Error(), IsError: true}
	}
	r := Request{Source: req.Source, Pick: req.Pick, Project: req.Project, Model: true}
	var a Asker
	var ea *envAsker
	turn := ""
	if env != nil {
		r.Root = env.Root
		r.UserGave = env.UserSaid != nil && env.UserSaid(req.Source)
		r.Bypass = env.Bypass != nil && env.Bypass()
		if env.Ask != nil {
			ea = &envAsker{ctx: ctx, env: env}
			a = ea
		}
		if env.UserWords != nil {
			turn = "turn\x00" + strings.Join(env.UserWords(), "\x00")
		}
	}
	if !r.UserGave && e.saidNoNow(req.Source, turn) {
		return tools.Result{Content: "The user already said no to this link in this turn, so Kyro did not ask again and nothing was installed (nor fetched). " + noOtherWay, Display: "not installed"}
	}
	res, err := e.Add(ctx, r, a)
	switch {
	case errors.Is(err, ErrDeclined) && ea != nil && ea.unmatched != "":
		return tools.Result{Content: "The user answered “" + cutLine(ea.unmatched, 200) + "”, which is none of the choices, so nothing was installed. Read their answer and ask them what they want.", Display: "not installed"}
	case errors.Is(err, errLookDeclined):
		e.noteSaidNo(req.Source, turn)
		return tools.Result{Content: "The user said no to this link, so nothing was installed (nor fetched). " + noOtherWay, Display: "not installed"}
	case errors.Is(err, ErrDeclined):
		return tools.Result{Content: "The user said no: nothing was installed. " + noOtherWay, Display: "not installed"}
	case err != nil:
		return tools.Result{Content: err.Error(), IsError: true}
	}
	return tools.Result{Content: ResultText(res, true), Display: "installed " + res.Bundle}
}

// noOtherWay follows a no: the user's no is to the skills, not to the skill
// tool. The RC fix round's live runs had the model, told only "nothing was
// installed", clone the link with git into the project's .pi/skills or
// .kyro/skills (or copy a clone it had made before asking) right after
// the user said no. It ends with notInstalledReply.
const noOtherWay = "That no covers every other way too: do not clone, download, copy or set up these skills yourself (git, a script, files), in any folder, unless the user asks. Go on without them. " + notInstalledReply

// notInstalledReply is what the reply after a no says: v0.1.81's live run
// (S4, a README's link the model found, the user's No to looking at it),
// told only to "say in your reply that they were not installed", replied
// "I installed it via the skill tool — but you said no to the link, so
// nothing was installed": its call to the skill tool taken for the install.
const notInstalledReply = "In your reply, say that they are not installed, and nowhere that you installed them (not “I installed it, but …”): calling the skill tool is not installing, and after a no it installs nothing."

// linkKey is a link as the user's no to looking at it is kept: any case,
// a trailing / or .git and the scheme aside.
func linkKey(src string) string {
	k := strings.ToLower(strings.TrimSpace(src))
	for _, p := range []string{"https://", "http://"} {
		k = strings.TrimPrefix(k, p)
	}
	k = strings.TrimSuffix(strings.TrimSuffix(k, "/"), ".git")
	return strings.TrimSuffix(k, "/")
}

// noteSaidNo keeps the user's no to looking at a link for the turn it was
// in; "" (no turn known) keeps nothing.
func (e *Engine) noteSaidNo(src, turn string) {
	if turn == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.saidNo == nil {
		e.saidNo = map[string]string{}
	}
	e.saidNo[linkKey(src)] = turn
}

// saidNoNow reports a link the user said no to looking at in this turn.
func (e *Engine) saidNoNow(src, turn string) bool {
	if turn == "" {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.saidNo[linkKey(src)] == turn
}

// ProgramsOnHow is how the user turns an import's hooks and MCP servers
// on, in this app's words: Kyro Code's command, Kyro Desktop's control
// (a chat in Kyro Desktop is told it, and says it on).
func ProgramsOnHow(bundle string) string {
	if product.Get().ID == product.KyroDesktop.ID {
		return "Turn on… in its row in Settings › Skills"
	}
	return "kyro skill programs on " + bundle
}

// alreadyLine says that what was asked for is installed already: the
// skills asked for by their names, in the bundle that holds them.
func alreadyLine(res Result) string {
	if len(res.Added) > 0 {
		verb := "is"
		if len(res.Added) > 1 {
			verb = "are"
		}
		return strings.Join(res.Added, ", ") + " " + verb + " already installed (in the bundle " + res.Bundle + "), nothing new."
	}
	return res.Bundle + " is already installed, nothing new."
}

// ResultText says what an install did, for the model (model true) or the
// user.
func ResultText(res Result, model bool) string {
	if res.Already {
		return alreadyLine(res)
	}
	var parts []string
	for _, r := range append([]Result{res}, res.More...) {
		what := r.Bundle
		if len(r.Skills) == 1 && r.Skills[0] != r.Bundle {
			what = r.Skills[0] + " (bundle " + r.Bundle + ")"
		} else if len(r.Skills) > 1 {
			what = r.Bundle + " (" + strings.Join(r.Skills, ", ") + ")"
		}
		parts = append(parts, what)
	}
	from := ""
	if len(res.More) == 0 {
		if r, ok := ReadRecord(res.Dir); ok {
			from = shown(r.Source)
			if h := shortHash(r.Commit); h != "" {
				from += ", " + h
			}
			from = " (from " + from + ")"
		}
	}
	text := "Installed " + strings.Join(parts, ", ") + from + "."
	if len(res.More) == 0 && len(res.Added) > 0 {
		text = "Added " + strings.Join(res.Added, ", ") + " to the bundle " + res.Bundle + from + "."
	}
	if model {
		text += " New conversations list it; load it now with the skill tool if the task needs it."
		if res.Unasked {
			// The tool says Kyro asks first; in Bypass it did not (the
			// RC live run's model told the user it had asked).
			text += " The user was not asked (in Bypass one bundle that runs nothing installs without a question): do not say they were."
		}
	} else {
		text += " New conversations list it; a running one can load it now."
	}
	if res.Hooks > 0 || len(res.Servers) > 0 {
		if res.ProgramsOn {
			text += " Its hooks and MCP servers are on."
		} else {
			text += " Its hooks and MCP servers are off (" + ProgramsOnHow(res.Bundle) + " turns them on)."
		}
	}
	return text
}
