package skillimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Installed is one bundle an import put in a plugins folder.
type Installed struct {
	Name, Dir string
	Record    Record
	Project   bool
}

// pluginsDir is the plugins folder of the user (project false) or of the
// project at root.
func (e *Engine) pluginsDir(project bool, root string) string {
	if !project {
		return e.o.UserDir
	}
	if root == "" {
		root, _ = os.Getwd()
	}
	if e.o.ProjectDir != nil {
		return e.o.ProjectDir(root)
	}
	return filepath.Join(root, ".kyro", "plugins")
}

// Installed are the imports in the user's plugins folder (project false)
// or the project's, by name.
func (e *Engine) Installed(project bool, root string) []Installed {
	dir := e.pluginsDir(project, root)
	var out []Installed
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") || !en.IsDir() {
			continue
		}
		d := filepath.Join(dir, en.Name())
		if r, ok := ReadRecord(d); ok && r.Format != "" {
			out = append(out, Installed{Name: en.Name(), Dir: d, Record: r, Project: project})
		}
	}
	return out
}

// find finds an import by its bundle's name.
func (e *Engine) find(name string, project bool, root string) (Installed, bool) {
	for _, in := range e.Installed(project, root) {
		if strings.EqualFold(in.Name, name) {
			return in, true
		}
	}
	return Installed{}, false
}

// ---- update ----------------------------------------------------------------------

// pending is a newer version of an import, built and not applied yet.
type pending struct {
	in       Installed
	plan     *Plan
	b        *bundle
	changes  []FileChange
	edits    []string // files changed here since it was installed
	hooks    []string // hook and server changes
	programs bool     // what runs changed: its programs go off again
	wasOn    bool     // its programs are on now
	from, to string
}

// Update brings an import (every one, for bundle "") up to date: it fetches
// the same source, ref and folder, shows what changed and asks once (§3.11).
func (e *Engine) Update(ctx context.Context, name string, o UpdateOptions, a Asker) ([]Result, error) {
	ctx = context.WithValue(ctx, startKey{}, time.Now())
	var list []Installed
	if name != "" {
		in, ok := e.find(name, o.Project, o.Root)
		if !ok {
			if _, err := os.Stat(filepath.Join(e.pluginsDir(o.Project, o.Root), name)); err == nil {
				return nil, fmt.Errorf("%s was not added with kyro skill add: kyro plugin update %s updates a plugin added the old way", name, name)
			}
			return nil, fmt.Errorf("no import called %s (kyro skill list shows them)", name)
		}
		list = []Installed{in}
	} else {
		list = e.Installed(o.Project, o.Root)
		if len(list) == 0 {
			e.out("info", "No imports to update.")
			return nil, nil
		}
	}
	var ready []*pending
	var results []Result
	defer func() {
		for _, p := range ready {
			p.plan.cleanup()
		}
	}()
	failed := 0
	for _, in := range list {
		rec := in.Record
		if o.Ref == "" && isFullSHA(rec.Ref) {
			e.out("info", fmt.Sprintf("%s is pinned to %s: nothing to update; kyro skill update %s --ref main follows main.", in.Name, rec.Ref[:7], in.Name))
			results = append(results, Result{Bundle: in.Name, Dir: in.Dir, Commit: rec.Commit, Already: true})
			continue
		}
		p, err := e.candidate(ctx, in, o.Ref)
		if err != nil {
			e.out("warn", in.Name+": "+err.Error())
			failed++
			continue
		}
		if p == nil {
			e.out("ok", in.Name+" is up to date.")
			results = append(results, Result{Bundle: in.Name, Dir: in.Dir, Commit: rec.Commit, Already: true})
			continue
		}
		ready = append(ready, p)
	}
	if len(ready) == 0 {
		if failed > 0 {
			return results, fmt.Errorf("%d of %d imports could not be checked", failed, len(list))
		}
		return results, nil
	}
	var detail strings.Builder
	for _, p := range ready {
		detail.WriteString(p.describe())
	}
	if o.Check {
		e.out("info", detail.String())
		for _, p := range ready {
			results = append(results, Result{Bundle: p.in.Name, Dir: p.in.Dir, Commit: p.b.st.commit})
		}
		return results, nil
	}
	apply := ready
	keepMine := false
	if !o.Yes {
		if a == nil {
			return results, errHeadlessDo("Updating", strings.TrimSpace("update "+name))
		}
		edits := false
		for _, p := range ready {
			edits = edits || len(p.edits) > 0
		}
		var plans []*Plan
		for _, p := range ready {
			plans = append(plans, p.plan)
		}
		pin(a, plans...)
		var i int
		var err error
		switch {
		case len(ready) == 1 && edits:
			i, err = a.Choose("Update "+ready[0].in.Name+"?", detail.String(), []string{"Update (your changed files are kept in .prev/" + ready[0].in.Name + ")", "Keep my version", "No"})
			if err == nil && i == 1 {
				keepMine = true
			}
		case len(ready) == 1:
			i, err = a.Choose("Update "+ready[0].in.Name+"?", detail.String(), []string{"Update", "No"})
			if err == nil && i == 1 {
				i = 2
			}
		default:
			i, err = a.Choose(fmt.Sprintf("%d imports have updates.", len(ready)), detail.String(), []string{fmt.Sprintf("Update all %d", len(ready)), "Choose", "No"})
			if err == nil && i == 1 {
				var items []Item
				for _, p := range ready {
					items = append(items, Item{Label: p.in.Name, Detail: p.change()})
				}
				// The rows ticked are updated at once: the list shows what
				// each update changes.
				idx, err2 := a.ChooseMany("Update which?", detail.String(), items)
				if err2 != nil || len(idx) == 0 {
					return results, ErrDeclined
				}
				apply = nil
				for _, n := range idx {
					if n >= 0 && n < len(ready) {
						apply = append(apply, ready[n])
					}
				}
				i = 0
			}
		}
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			return results, errHeadlessDo("Updating", strings.TrimSpace("update "+name))
		case err != nil || i >= 2 && !keepMine:
			return results, ErrDeclined
		}
	}
	if keepMine {
		e.out("info", "Kept your version of "+ready[0].in.Name+".")
		return results, nil
	}
	for _, p := range apply {
		if err := e.applyUpdate(p, o.Ref); err != nil {
			return results, err
		}
		r := p.plan.result([]*bundle{p.b})
		results = append(results, r)
		e.out("ok", fmt.Sprintf("Updated %s (%s). New conversations use it.", p.in.Name, p.change()))
	}
	return results, nil
}

// candidate builds the newer version of an import in a quarantine folder
// (nil when nothing changed).
func (e *Engine) candidate(ctx context.Context, in Installed, ref string) (*pending, error) {
	rec := in.Record
	l, err := recordLink(rec)
	if err != nil {
		return nil, err
	}
	if ref != "" {
		l.Ref = ref
	}
	dir := filepath.Dir(in.Dir)
	st, err := e.fetch(ctx, l, dir)
	if err != nil {
		return nil, err
	}
	plan := &Plan{Link: l, stages: []*stage{st}}
	lay, err := detectAt(st.root(), st.names(), shown(rec.Source))
	if err != nil {
		plan.cleanup()
		return nil, err
	}
	b := &bundle{name: in.Name, scope: map[bool]string{true: "project", false: "user"}[in.Project], plugins: dir, dest: in.Dir, st: st,
		root: st.root(), rel: st.path, lay: lay, kind: rec.Format, harness: rec.Harness, entry: rec.Entry, marketplace: rec.Marketplace, link: rec.Link}
	if rec.Kind == "harness" {
		b.recKind, b.recSource = "harness", rec.Source
	}
	if l.Ref != rec.Ref && ref == "" {
		b.recRef, b.ownRef = rec.Ref, true // fetched at its pin, follows its ref
	}
	if len(rec.Picked) > 0 && (rec.Format == "skill-collection" || rec.Format == "flat-skills" || rec.Format == "pi-package" || rec.Format == "dsh-bundle") {
		var folders []string
		for _, p := range rec.Picked {
			f, ok := findSkill(lay.Skills, p)
			if !ok {
				e.out("warn", fmt.Sprintf("%s: the skill %s is no longer in %s", in.Name, p, shown(rec.Source)))
				continue
			}
			b.skills = append(b.skills, f)
			b.picked = append(b.picked, f.Name)
			folders = append(folders, firstOf(f.File, f.Dir))
		}
		if rec.Format == "skill-collection" || rec.Format == "flat-skills" {
			folders = append(folders, licenseFiles(st)...)
			if err := st.take(folders...); err != nil {
				plan.cleanup()
				return nil, err
			}
			for i, s := range b.skills {
				if s.File == "" {
					b.skills[i] = readFound(b.root, s.Dir, "")
				}
			}
		}
	}
	if len(b.skills) == 0 || rec.Format != "skill-collection" && rec.Format != "flat-skills" {
		if err := st.take(""); err != nil {
			plan.cleanup()
			return nil, err
		}
		if lay2, err := Detect(st.root(), st.names()); err == nil {
			b.lay = lay2
			if len(b.picked) == 0 {
				b.skills = lay2.Skills
			}
		}
	}
	if rec.Entry != "" && lay.Kind == "claude-marketplace" {
		// A marketplace's own entry: its description is the marketplace's.
		for _, en := range lay.Plugins {
			if strings.EqualFold(en.Name, rec.Entry) {
				b.desc = en.Description
			}
		}
	}
	if rec.Format == "skill" && len(b.skills) == 1 {
		b.kind = "skill"
	}
	if b.kind == "" {
		b.kind = b.lay.Kind
	}
	if err := e.build(b); err != nil {
		plan.cleanup()
		return nil, err
	}
	plan.Bundles = []*bundle{b}
	// What it would write, against what is there.
	tmp := filepath.Join(st.dir, "candidate")
	if err := e.writeInto(b, tmp, ext.PluginManifest != "" && len(b.servers) == 0); err != nil {
		plan.cleanup()
		return nil, err
	}
	next := contentHashes(tmp)
	now := contentHashes(in.Dir)
	changes := diffHashes(now, next)
	edits := localEdits(in.Dir, rec)
	old, _ := ext.ReadPlugin(in.Dir)
	nm, _ := ext.ReadPlugin(tmp)
	nm = nm.WithPrograms() // the candidate has no record yet
	hookDiff := diffLines(HookLines(old.Hooks), HookLines(nm.Hooks))
	serverDiff := diffLines(serverLines(old.MCPServers), serverLines(nm.MCPServers))
	runs, runLines := runsChanged(old.Manifest, nm.Manifest, changes)
	// A description that differs at the same commit is no update (an
	// older install took a marketplace's words for a plugin's own).
	descDiff := old.Description != nm.Description && nm.Description != "" && (st.commit == "" || st.commit != rec.Commit)
	os.RemoveAll(tmp)
	if len(changes) == 0 && len(hookDiff) == 0 && len(serverDiff) == 0 && !descDiff {
		if st.commit != rec.Commit && st.commit != "" || ref != "" && ref != rec.Ref {
			// Nothing of it changed upstream: only the commit moves on (and
			// the ref asked for is the one followed from now on).
			rec.Commit, rec.Updated = st.commit, e.o.Now().Format(time.RFC3339)
			if ref != "" {
				rec.Ref = ref
			}
			WriteRecord(in.Dir, rec)
			if ref != "" {
				e.out("ok", fmt.Sprintf("%s follows %s now (%s); its files are the same.", in.Name, ref, shortOr(st.commit)))
			}
		}
		plan.cleanup()
		return nil, nil
	}
	p := &pending{in: in, plan: plan, b: b, changes: changes, edits: edits, from: shortOr(rec.Commit), to: shortOr(st.commit)}
	p.hooks = append(hookDiff, serverDiff...)
	if len(p.hooks) == 0 {
		p.hooks = runLines
	}
	p.programs = runs
	p.wasOn = e.o.Settings != nil && e.o.Settings.ProgramsOn(in.Name)
	if descDiff {
		p.hooks = append(p.hooks, "description: "+cutLine(nm.Description, 160))
	}
	return p, nil
}

// runsChanged reports whether what an import's hooks and MCP servers run
// differs between two versions: the hooks or the servers themselves (every
// setting, not only the command lines), or any file of the bundle that is
// not documentation (a hook's script, a server's code behind the same
// command). lines say what, when the command lines are the same.
func runsChanged(old, next ext.Manifest, changes []FileChange) (bool, []string) {
	if old.Hooks.Count() == 0 && len(old.MCPServers) == 0 && next.Hooks.Count() == 0 && len(next.MCPServers) == 0 {
		return false, nil
	}
	same := func(a, b any) bool {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return string(x) == string(y)
	}
	servers := func(m map[string]config.MCPServer) map[string]config.MCPServer {
		out := map[string]config.MCPServer{}
		for k, s := range m {
			s.Enabled = nil // on or off is the user's, not the version's
			out[k] = s
		}
		return out
	}
	var lines []string
	if !same(old.Hooks, next.Hooks) {
		lines = append(lines, "its hooks' settings changed")
	}
	if !same(servers(old.MCPServers), servers(next.MCPServers)) {
		lines = append(lines, "its MCP servers' settings changed")
	}
	var files []string
	for _, ch := range changes {
		if !docFile(ch.Path) {
			files = append(files, ch.Path)
		}
	}
	if len(files) > 0 {
		if len(files) > 8 {
			files = append(files[:8:8], fmt.Sprintf("and %d more", len(files)-8))
		}
		lines = append(lines, "files its hooks or servers may run changed: "+strings.Join(files, ", "))
	}
	return len(lines) > 0, lines
}

// docFile reports a file that is read, never run: Markdown, plain text, a
// licence or a readme.
func docFile(rel string) bool {
	base := strings.ToUpper(path.Base(rel))
	switch strings.ToLower(path.Ext(rel)) {
	case ".md", ".markdown", ".txt", ".rst":
		return true
	}
	for _, p := range []string{"LICENSE", "LICENCE", "COPYING", "README", "NOTICE", "CHANGELOG"} {
		if strings.HasPrefix(base, p) {
			return true
		}
	}
	return false
}

// arrow is "719bc4d → 2c4e1a9", or "" when neither side has a commit (a
// folder on this computer): "? → ?" says nothing.
func arrow(from, to string) string {
	if from == "?" && to == "?" {
		return ""
	}
	return from + " → " + to
}

func shortOr(c string) string {
	if h := shortHash(c); h != "" {
		return h
	}
	if c == "" {
		return "?"
	}
	if len(c) > 14 {
		return c[:14]
	}
	return c
}

// diffLines lists lines added (+) and removed (-).
func diffLines(old, next []string) []string {
	a, b := map[string]int{}, map[string]int{}
	for _, l := range old {
		a[l]++
	}
	for _, l := range next {
		b[l]++
	}
	var out []string
	for l, n := range b {
		for i := a[l]; i < n; i++ {
			out = append(out, "+ "+l)
		}
	}
	for l, n := range a {
		for i := b[l]; i < n; i++ {
			out = append(out, "- "+l)
		}
	}
	sort.Strings(out)
	return out
}

// describe is what an update changes.
// change is an update's versions, "719bc4d → 9f2c1e0", or what changed
// when there are none to say (a folder that is no git repository).
func (p *pending) change() string {
	if p.from != "?" || p.to != "?" {
		return p.from + " → " + p.to
	}
	switch n := len(p.changes); n {
	case 0:
		return "its settings changed"
	case 1:
		return "1 file changed"
	default:
		return fmt.Sprintf("%d files changed", n)
	}
}

func (p *pending) describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", p.in.Name, p.change())
	for i, ch := range p.changes {
		if i == 15 {
			fmt.Fprintf(&b, "    and %d more files\n", len(p.changes)-i)
			break
		}
		fmt.Fprintf(&b, "    %-8s %s\n", ch.Kind, ch.Path)
	}
	for _, l := range p.hooks {
		fmt.Fprintf(&b, "    %s\n", tools.Hide(l))
	}
	if p.programs && p.wasOn {
		b.WriteString("    What runs changed: its hooks and MCP servers are off again until you turn them on.\n")
	}
	if len(p.edits) > 0 {
		shownEdits := p.edits
		if len(shownEdits) > 8 {
			shownEdits = append(shownEdits[:8:8], fmt.Sprintf("and %d more", len(p.edits)-8))
		}
		fmt.Fprintf(&b, "    %s was changed here since it was installed (%s). Updating keeps your version in .prev/%s.\n", p.in.Name, strings.Join(shownEdits, ", "), p.in.Name)
	}
	return b.String()
}

// applyUpdate puts the new version in place; the one before goes to
// .prev/<name>.
func (e *Engine) applyUpdate(p *pending, ref string) error {
	s := e.o.Settings
	programsOn := s != nil && s.ProgramsOn(p.in.Name) && !p.programs
	manifestOn := programsOn
	if e.shared(p.in) {
		// The other app's plugin.json: its servers stay as that app had
		// them, off when what runs changed.
		manifestOn = serversOnIn(p.in.Dir) && !p.programs
	}
	if ref != "" {
		p.b.recRef, p.b.ownRef = ref, true
	}
	rec := p.in.Record
	if err := e.write(p.b, manifestOn); err != nil {
		return err
	}
	runs := ""
	if nr, ok := ReadRecord(p.b.dest); ok {
		nr.Added, nr.Updated = rec.Added, e.o.Now().Format(time.RFC3339)
		if ref == "" && !p.b.ownRef {
			nr.Ref = rec.Ref
		}
		WriteRecord(p.b.dest, nr)
		runs = nr.Runs
	}
	if s == nil {
		return nil
	}
	changed := false
	switch {
	case p.programs:
		changed = s.SetProgramsOn(p.in.Name, false)
	case programsOn:
		// What runs is the same: the yes holds for the new version.
		changed = s.SetProgramsRuns(p.in.Name, runs)
	}
	if changed {
		return s.Save()
	}
	return nil
}

// shared reports an import in the other Kyro app's folder (Options.Shared).
func (e *Engine) shared(in Installed) bool { return e.o.Shared && !in.Project }

// serversOnIn reports whether a bundle's plugin.json has an MCP server on.
func serversOnIn(dir string) bool {
	p, err := ext.ReadPlugin(dir)
	if err != nil {
		return false
	}
	for _, s := range p.MCPServers {
		if s.IsEnabled() {
			return true
		}
	}
	return false
}

// RunsHash is what an import's hooks and MCP servers run, as one hash: its
// hooks, its servers' settings (on or off left out) and every file in it
// that is not documentation; "" when it runs nothing. A yes to its
// programs is for this (plugin_programs_runs): an update or a rollback
// that changes it needs a new yes, in each app.
func RunsHash(dir string) string {
	p, err := ext.ReadPlugin(dir)
	p = p.WithPrograms() // also before its record is written
	if err != nil || !p.RunsPrograms() {
		return ""
	}
	servers := map[string]config.MCPServer{}
	for k, s := range p.MCPServers {
		s.Enabled = nil
		servers[k] = s
	}
	hooks, _ := json.Marshal(p.Hooks)
	srv, _ := json.Marshal(servers)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", hooks, srv)
	files := contentHashes(dir)
	var names []string
	for n := range files {
		if !docFile(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(h, "%s\x00%s\x00", n, files[n])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// writeInto writes a bundle into dir as it would be installed.
func (e *Engine) writeInto(b *bundle, dir string, _ bool) error {
	os.RemoveAll(dir)
	for _, c := range append(append([]copyItem(nil), b.copies...), b.originals...) {
		if err := c.put(dir); err != nil {
			return err
		}
	}
	for _, c := range b.commands {
		if c.text == "" {
			continue
		}
		if err := writeText(filepath.Join(dir, "commands", c.name+".md"), c.text); err != nil {
			return err
		}
	}
	for _, c := range b.agents {
		if err := writeText(filepath.Join(dir, "agents", c.name+".md"), c.text); err != nil {
			return err
		}
	}
	os.MkdirAll(dir, 0o755)
	if b.kind != "kyro-plugin" || !b.native {
		return writeManifest(dir, b, e.o.Settings != nil && e.o.Settings.ProgramsOn(b.name))
	}
	return nil
}

// recordLink is where an import's record says to fetch it again.
func recordLink(rec Record) (Link, error) {
	switch rec.Kind {
	case "git":
		return Link{Kind: "git", Repo: rec.Source, Ref: rec.Ref, Path: rec.Path, Typed: rec.Link}, nil
	case "folder", "harness":
		return Link{Kind: "local", Repo: rec.Source, Path: rec.Path, Typed: rec.Link}, nil
	case "archive":
		return Link{Kind: "archive", URL: rec.Source, Typed: rec.Link}, nil
	case "npm":
		return Link{Kind: "npm", Repo: strings.TrimPrefix(rec.Source, "npm:"), Ref: rec.Ref, Typed: rec.Link}, nil
	case "url":
		return Link{Kind: "file", URL: rec.Source, Typed: rec.Link}, nil
	}
	return Link{}, fmt.Errorf("its record says it came from %q, which Kyro cannot fetch again", rec.Kind)
}

// ---- remove and rollback ---------------------------------------------------------------

// Remove uninstalls an import, or one skill of it: a skill that is its
// bundle's only one takes the bundle; one of a bigger bundle asks which
// (§3.11). Its names leave skills_disabled, plugins_disabled and
// plugin_programs_on.
func (e *Engine) Remove(name string, project bool, root string, a Asker) error {
	if a == nil {
		a = nobody{}
	}
	in, ok := e.find(name, project, root)
	skillOnly := ""
	if ok {
		skills := bundleSkills(in.Dir)
		if len(skills) > 1 && hasName(skills, name) {
			// The bundle and one of its skills share the name: the skill is
			// meant only when the user says so below.
			skillOnly = ""
		}
	} else {
		for _, cand := range e.Installed(project, root) {
			if hasName(bundleSkills(cand.Dir), name) {
				in, ok, skillOnly = cand, true, name
				break
			}
		}
	}
	if !ok {
		if _, err := os.Stat(filepath.Join(e.pluginsDir(project, root), name)); err == nil {
			return fmt.Errorf("%s was not added with kyro skill add: kyro plugin remove %s removes it", name, name)
		}
		return fmt.Errorf("no skill or import called %s (kyro skill list shows them)", name)
	}
	skills := bundleSkills(in.Dir)
	if skillOnly != "" && len(skills) > 1 {
		i, err := a.Choose("Remove "+skillOnly+"?", ext.ShortPath(in.Dir), []string{"Remove only " + skillOnly, "Remove the whole bundle " + in.Name, "No"})
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			return errHeadlessDo("Removing "+name, "remove "+name)
		case err != nil || i >= 2 || i < 0:
			return ErrDeclined
		case i == 0:
			return e.removeSkill(in, skillOnly)
		}
	} else {
		detail := ext.ShortPath(in.Dir) + " is deleted."
		if len(skills) > 1 {
			detail += " Its skills go with it: " + strings.Join(skills, ", ") + "."
		}
		ok, err := a.Confirm("Remove "+in.Name+"?", detail, "Remove it", "No")
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			return errHeadlessDo("Removing "+name, "remove "+name)
		case err != nil || !ok:
			return ErrDeclined
		}
	}
	if err := removeAllRetry(in.Dir); err != nil {
		return errInUse(in.Name, "")
	}
	os.RemoveAll(filepath.Join(filepath.Dir(in.Dir), PrevDir, in.Name))
	if s := e.o.Settings; s != nil {
		changed := false
		for _, sk := range skills {
			if s.SetSkillEnabled(sk, true) {
				changed = true
			}
		}
		if s.SetPluginEnabled(in.Name, true) {
			changed = true
		}
		if s.SetProgramsOn(in.Name, false) {
			changed = true
		}
		if changed {
			return s.Save()
		}
	}
	return nil
}

// removeSkill takes one skill out of a bigger bundle.
func (e *Engine) removeSkill(in Installed, skill string) error {
	dir := filepath.Join(in.Dir, "skills")
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		p := filepath.Join(dir, en.Name())
		f := readFound(p, "", "")
		if strings.EqualFold(f.Name, skill) || strings.EqualFold(en.Name(), skill) {
			if err := removeAllRetry(p); err != nil {
				return errInUse(in.Name, "")
			}
			break
		}
	}
	rec := in.Record
	var keep []string
	for _, p := range rec.Picked {
		if !strings.EqualFold(p, skill) {
			keep = append(keep, p)
		}
	}
	rec.Picked = keep
	rec.Files = contentHashes(in.Dir)
	rec.Updated = e.o.Now().Format(time.RFC3339)
	if err := WriteRecord(in.Dir, rec); err != nil {
		return err
	}
	if s := e.o.Settings; s != nil && s.SetSkillEnabled(skill, true) {
		return s.Save()
	}
	return nil
}

// bundleSkills are the names of the skills in a bundle.
func bundleSkills(dir string) []string {
	var out []string
	entries, _ := os.ReadDir(filepath.Join(dir, "skills"))
	for _, en := range entries {
		if en.IsDir() && !strings.HasPrefix(en.Name(), ".") {
			if _, err := os.Stat(filepath.Join(dir, "skills", en.Name(), "SKILL.md")); err == nil {
				out = append(out, readFound(filepath.Join(dir, "skills", en.Name()), "", "").Name)
			}
		}
	}
	sort.Strings(out)
	return out
}

func removeAllRetry(dir string) error {
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	time.Sleep(renameDelay)
	return os.RemoveAll(dir)
}

// Rollback goes back to the version before an import's last update: it and
// .prev/<bundle> change places (one question).
func (e *Engine) Rollback(name string, project bool, root string, a Asker) error {
	bundle := name
	if a == nil {
		a = nobody{}
	}
	dir := e.pluginsDir(project, root)
	cur := filepath.Join(dir, bundle)
	prev := filepath.Join(dir, PrevDir, bundle)
	if _, err := os.Stat(prev); err != nil {
		return fmt.Errorf("there is no version of %s before its last update to go back to", bundle)
	}
	from, to := "?", "?"
	if r, ok := ReadRecord(cur); ok {
		from = shortOr(r.Commit)
	}
	if r, ok := ReadRecord(prev); ok {
		to = shortOr(r.Commit)
	}
	// What going back changes, as an update shows it; what runs changing
	// turns the programs off again.
	var detail strings.Builder
	if a := arrow(from, to); a != "" {
		detail.WriteString(a + "\n")
	}
	changes := diffHashes(contentHashes(cur), contentHashes(prev))
	for i, ch := range changes {
		if i == 15 {
			fmt.Fprintf(&detail, "    and %d more files\n", len(changes)-i)
			break
		}
		fmt.Fprintf(&detail, "    %-8s %s\n", ch.Kind, ch.Path)
	}
	now, _ := ext.ReadPlugin(cur)
	back, _ := ext.ReadPlugin(prev)
	lines := append(diffLines(HookLines(now.Hooks), HookLines(back.Hooks)), diffLines(serverLines(now.MCPServers), serverLines(back.MCPServers))...)
	runs, runLines := runsChanged(now.Manifest, back.Manifest, changes)
	if len(lines) == 0 {
		lines = runLines
	}
	for _, l := range lines {
		fmt.Fprintf(&detail, "    %s\n", tools.Hide(l))
	}
	on := e.o.Settings != nil && e.o.Settings.ProgramsOn(bundle)
	if runs && on {
		detail.WriteString("    What runs changed: its hooks and MCP servers are off again until you turn them on.\n")
	}
	pinDir(a, prev)
	ok, err := a.Confirm("Go back to the version of "+bundle+" before its last update?", detail.String(), "Go back", "No")
	switch {
	case errors.Is(err, ErrNoOneToAsk):
		return errHeadlessDo("Going back to the version before", "rollback "+bundle)
	case err != nil || !ok:
		return ErrDeclined
	}
	swap := filepath.Join(dir, PrevDir, "."+bundle+"-swap")
	os.RemoveAll(swap)
	if _, err := os.Stat(cur); err == nil {
		if err := renameRetry(cur, swap); err != nil {
			return errInUse(bundle, "")
		}
	}
	if err := renameRetry(prev, cur); err != nil {
		os.Rename(swap, cur)
		return errInUse(bundle, "")
	}
	if _, err := os.Stat(swap); err == nil {
		os.Rename(swap, prev)
	}
	// Its servers as its programs now are: off when what runs changed.
	if s := e.o.Settings; s != nil && on {
		changed := false
		if runs {
			on = false
			changed = s.SetProgramsOn(bundle, false)
		} else if r, ok := ReadRecord(cur); ok {
			changed = s.SetProgramsRuns(bundle, r.Runs)
		}
		if changed {
			if err := s.Save(); err != nil {
				return err
			}
		}
	}
	if back.Imported() && len(back.MCPServers) > 0 {
		if e.o.Shared && !project {
			// The other app's plugin.json: off when what runs changed,
			// else as it was.
			if runs {
				return setServersEnabled(cur, false)
			}
			return nil
		}
		return setServersEnabled(cur, on)
	}
	return nil
}

// ---- programs -----------------------------------------------------------------------

// SetPrograms lets an import's hooks and MCP servers run (after one
// question that shows them), or stops them (no question).
func (e *Engine) SetPrograms(name string, on bool, a Asker) error {
	return e.SetProgramsIn(name, false, "", on, a)
}

// SetProgramsIn is SetPrograms for an import of the user's (project false)
// or of the project at root.
func (e *Engine) SetProgramsIn(name string, project bool, root string, on bool, a Asker) error {
	bundle := name
	s := e.o.Settings
	if s == nil {
		return errors.New("there are no settings to change")
	}
	in, ok := e.find(bundle, project, root)
	if !ok {
		if _, err := os.Stat(filepath.Join(e.pluginsDir(project, root), bundle)); err == nil {
			return fmt.Errorf("%s was not added with kyro skill add: its hooks and MCP servers are its own, and run while it is on", bundle)
		}
		return fmt.Errorf("no import called %s (kyro skill list shows them)", bundle)
	}
	p, err := ext.ReadPlugin(in.Dir)
	if err != nil {
		return err
	}
	if !p.RunsPrograms() {
		return fmt.Errorf("%s has no hooks or MCP servers", bundle)
	}
	if on {
		if a == nil {
			a = nobody{}
		}
		var b strings.Builder
		for _, l := range HookLines(p.Hooks) {
			b.WriteString("  Hook " + tools.Hide(l) + "\n")
		}
		for _, l := range serverLines(p.MCPServers) {
			b.WriteString("  MCP server " + tools.Hide(l) + "\n")
		}
		b.WriteString("They run programs on this computer with your permissions, whenever Kyro starts or uses a tool.\n")
		pinDir(a, in.Dir)
		ok, err := a.Confirm("Let "+bundle+"'s hooks and MCP servers run?", b.String(), "Turn them on", "No")
		switch {
		case errors.Is(err, ErrNoOneToAsk):
			return errHeadlessDo("Turning its hooks and MCP servers on", "programs on "+bundle)
		case err != nil || !ok:
			return ErrDeclined
		}
	}
	if !e.shared(in) {
		if err := setServersEnabled(in.Dir, on); err != nil {
			return err
		}
	}
	changed := s.SetProgramsOn(in.Name, on)
	if on && s.SetProgramsRuns(in.Name, in.Record.Runs) {
		changed = true
	}
	if changed {
		return s.Save()
	}
	return nil
}

// setServersEnabled marks a bundle's MCP servers on (the field left out)
// or off in its ext.ProgramsFile (in its plugin.json for one installed
// before there was that file).
func setServersEnabled(dir string, on bool) error {
	mark := func(servers map[string]config.MCPServer) {
		off := false
		for k, s := range servers {
			if on {
				s.Enabled = nil
			} else {
				s.Enabled = &off
			}
			servers[k] = s
		}
	}
	if pr, ok := ext.ReadPrograms(dir); ok {
		if len(pr.MCPServers) == 0 {
			return nil
		}
		mark(pr.MCPServers)
		data, err := json.MarshalIndent(pr, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, filepath.FromSlash(ext.ProgramsFile)), append(data, 10), 0o644)
	}
	path := filepath.Join(dir, ext.PluginManifest)
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	m, _, err := ext.ParseManifest(b)
	if err != nil {
		return err
	}
	if len(m.MCPServers) == 0 {
		return nil
	}
	mark(m.MCPServers)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, 10), 0o644)
}

// FetchInto fetches all of the folder a record names (its source, ref and
// folder) and moves it to a new folder in dir, .update-<random>, for kyro
// plugin update; it returns that folder (the caller removes it) and the
// commit.
func (e *Engine) FetchInto(ctx context.Context, rec Record, dir string) (string, string, error) {
	l, err := recordLink(rec)
	if err != nil {
		return "", "", err
	}
	st, err := e.fetch(ctx, l, dir)
	if err != nil {
		return "", "", err
	}
	defer st.cleanup()
	if err := st.take(""); err != nil {
		return "", "", err
	}
	out, err := os.MkdirTemp(dir, ".update-")
	if err != nil {
		return "", "", err
	}
	os.Remove(out)
	if err := os.Rename(st.root(), out); err != nil {
		return "", "", err
	}
	os.RemoveAll(filepath.Join(out, ".git"))
	return out, st.commit, nil
}
