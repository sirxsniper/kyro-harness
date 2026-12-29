package permission

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Skill folders are where Kyro, and the agents whose skills it reads, keep
// skills and plugins. Kyro's own install (the skill tool, kyro skill add,
// update and remove, Settings › Skills, Kyro Desktop's import) writes there
// itself, never through a tool call, and keeps what it installs on the
// Skills list with on/off and updates. A tool call that writes into one
// itself (git clone, a copy, a download, a file) is asked about every time,
// in every mode, Bypass included, as a change to Kyro's own files is
// (CatKyro): skills put there by hand have no record, so nothing updates
// them, and from another agent's folder (.pi/skills) Kyro does not even
// load them. Reading them asks nothing, and deleting is judged as any
// delete.

// projectSkillDirs are the project's skill folders, from its root.
var projectSkillDirs = []string{".kyro/skills", ".kyro/plugins", ".agents/skills", ".claude/skills", ".pi/skills"}

// homeSkillDirs are the user's, from the home folder. Kyro's own folder
// (wherever KYRO_HOME puts it) and the other Kyro app's have their skills
// and plugins folders.
var homeSkillDirs = []string{".agents/skills", ".claude/skills", ".claude/plugins", ".pi/agent/skills"}

// skillDir is a skill folder in the form paths are compared here, and as
// the question names it (".pi/skills", "~/.claude/skills").
type skillDir struct{ abs, shown string }

// skillHit is a write into a skill folder: the folder, and what is
// written, as the question names them; change when it is a file there
// already (a skill's SKILL.md edited), not something new.
type skillHit struct {
	folder, path string
	change       bool
}

// shownDir is a folder as the question names it: under the home folder
// with ~, else as given.
func (e *pathEnv) shownDir(raw string) string {
	c := path.Clean(e.canon(raw))
	for _, h := range []string{e.home, e.realHome} {
		if h != "" && h != "/" && e.underFold(c, h) && len(c) >= len(h) {
			return "~" + c[len(h):]
		}
	}
	return filepath.ToSlash(filepath.Clean(raw))
}

// skillDirs lists the skill folders: the project's, and the user's under
// the home folder and in Kyro's own folders, each as written and as it
// really is: with links in the paths before it followed and the folder's
// own link too (~/.claude/skills a link or a junction to a dotfiles
// folder). A host's are not Kyro's. Worked out once for the check.
func (e *pathEnv) skillDirs() []skillDir {
	if e.remote {
		return nil
	}
	if e.skillsMade {
		return e.skills
	}
	e.skillsMade = true
	steps := e.steps
	e.steps = nil // the check's own lookups, not the line's (see spend)
	defer func() { e.steps = steps }()
	var out []skillDir
	seen := map[string]bool{}
	add := func(base, shown string, rels []string) {
		if base == "" {
			return
		}
		for _, r := range rels {
			s := r
			if shown != "" {
				s = shown + "/" + r
			}
			for _, abs := range []string{path.Join(base, r), e.realBelow(base, r)} {
				if !seen[abs] {
					seen[abs] = true
					out = append(out, skillDir{abs: abs, shown: s})
				}
			}
		}
	}
	for _, r := range []string{e.root, e.realRoot} {
		add(r, "", projectSkillDirs)
	}
	for _, h := range []string{e.home, e.realHome} {
		add(h, "~", homeSkillDirs)
	}
	for _, k := range append([]string{e.kyroHome, e.realKyroHome}, e.appHomes...) {
		shown := e.homeShown[k]
		if shown == "" {
			shown = e.shownDir(k)
		}
		add(k, shown, []string{"skills", "plugins"})
	}
	e.skills = out
	return out
}

// realBelow is base/rel as it really is, base being so already: a part of
// rel that is a link (on Windows a junction too) is followed with what
// comes after it. Mostly one look a part, and none past the first part
// that is not there.
func (e *pathEnv) realBelow(base, rel string) string {
	cur := base
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		next := path.Join(cur, part)
		fi, err := lstatPath(next)
		if err != nil {
			return path.Join(append([]string{next}, parts[i+1:]...)...)
		}
		if fi.Mode()&os.ModeSymlink != 0 || e.win && fi.Mode()&os.ModeIrregular != 0 {
			return e.realPath(path.Join(append([]string{next}, parts[i+1:]...)...))
		}
		cur = next
	}
	return cur
}

// skillWrite reports a write to abs (raw as the call wrote it) that lands
// in a skill folder, as written or with links followed. Not when the
// project itself is in that folder and abs in the project: the user works
// on a skill there.
func (e *pathEnv) skillWrite(abs, raw string) (skillHit, bool) {
	if abs == "" {
		return skillHit{}, false
	}
	dirs := e.skillDirs()
	for _, p := range []string{abs, e.realPath(abs)} {
		for _, d := range dirs {
			if !e.underFold(p, d.abs) || e.ownSkillProject(p, d.abs) {
				continue
			}
			rel := ""
			if len(p) > len(d.abs) {
				rel = strings.TrimPrefix(p[len(d.abs):], "/")
			}
			h := skillHit{folder: d.shown, path: d.shown}
			if rel != "" {
				h.path += "/" + keepCase(raw, rel)
				if fi, err := statPath(p); err == nil && fi.Mode().IsRegular() {
					h.change = true // a file there already: a change, not an install
				}
			}
			return h, true
		}
	}
	return skillHit{}, false
}

// ownSkillProject reports a path in the project when the project itself is
// in the skill folder dir.
func (e *pathEnv) ownSkillProject(p, dir string) bool {
	for _, r := range []string{e.root, e.realRoot} {
		if r != "" && e.underFold(r, dir) && e.underFold(p, r) {
			return true
		}
	}
	return false
}

// keepCase is rel (compared in Kyro's form, lower case on Windows) as the
// call wrote its end, when raw ends with it.
func keepCase(raw, rel string) string {
	w := strings.TrimRight(strings.ReplaceAll(raw, `\`, "/"), "/")
	if len(w) < len(rel) || !strings.EqualFold(w[len(w)-len(rel):], rel) {
		return rel
	}
	if len(w) > len(rel) && w[len(w)-len(rel)-1] != '/' {
		return rel
	}
	return w[len(w)-len(rel):]
}

// reasonSkill is the reason a write into a skill folder asks, and
// reasonSkillChange the reason a change to a file there does.
const (
	reasonSkill       = "writes into a skill folder outside Kyro's own install: asked every time"
	reasonSkillChange = "changes a skill's files in a skill folder: asked every time"
)

// skillWords are the words for writes into skill folders outside Kyro's
// own install (hits, in the order met; line when a shell line writes
// them, which may do more): the reason, the question, what the model is
// told where no one can be asked, and what it is told after a no. When
// every hit changes a file there already (a skill's SKILL.md edited, a
// project's own skills), nothing is installed: the question says what
// changes, and a no is answered with the plain words.
func skillWords(hits []skillHit, line bool) (reason, ask, noOne, declined string) {
	var paths, folders []string
	change := true
	for _, h := range hits {
		if h.path != h.folder && !contains(paths, h.path) {
			paths = append(paths, h.path)
		}
		if !contains(folders, h.folder) {
			folders = append(folders, h.folder)
		}
		change = change && h.change
	}
	// A folder the line makes for what it writes is named by what it
	// writes: mkdir -p .pi/skills/x && git clone ... .pi/skills/x/y.
	var kept []string
	for _, p := range paths {
		deeper := false
		for _, q := range paths {
			if q != p && strings.HasPrefix(q, p+"/") {
				deeper = true
				break
			}
		}
		if !deeper {
			kept = append(kept, p)
		}
	}
	where := "the skill folder " + folders[0]
	if len(folders) > 1 {
		where = "the skill folders " + andList(firstOf(folders, 3))
	}
	what := ""
	if len(kept) > 0 {
		what = andList(firstOf(kept, 3)) + " "
	}
	if change {
		ask = fmt.Sprintf("Change %sin %s? A skill's files are what Kyro and other agents follow, so a change there is asked every time.", what, where)
		return reasonSkillChange, ask, "", ""
	}
	rest, others := "", ""
	if line {
		rest, others = ", so none of that line ran", ", the rest of the line on its own"
	}
	ask = fmt.Sprintf("Write %sinto %s, outside Kyro's own install? Kyro's own install keeps skills on its Skills list, with on/off and updates; skills put there by hand get no updates. Say No and Kyro can install them that way.", what, where)
	noOne = fmt.Sprintf("Nothing was written: a write into %s outside Kyro's own install is asked every time, and no one can be asked here%s. For skills from a link, call the skill tool with install set to the link instead; do not put them in a skill folder another way (git, a copy, a script). %s", where, rest, notInstalled)
	declined = fmt.Sprintf("Nothing was written into %s%s. For skills from a link, call the skill tool with install set to the link instead: Kyro asks the user itself, and keeps them on its Skills list with on/off and updates. Otherwise do not try to reach the same effect another way (git, a copy, a script%s); ask or stop. %s", where, rest, others, notInstalled)
	return reasonSkill, ask, noOne, declined
}

// notInstalled ends the words after a write into a skill folder is not
// made: the reply must not say the skills are installed. After the skill
// tool's own question, v0.1.81's live run replied "I installed it via the
// skill tool — but you said no to the link, so nothing was installed".
const notInstalled = "Until the skill tool's result says installed, nothing is installed: your reply must not say that you installed these skills or put them there."

// firstOf is the first n of list, then how many more.
func firstOf(list []string, n int) []string {
	if len(list) <= n {
		return list
	}
	return append(append([]string{}, list[:n]...), fmt.Sprintf("%d more", len(list)-n))
}

// skillVerdict words v, the question for a line whose first change to
// Kyro's own files is f, for writes into skill folders: when every such
// change in the line (fs) is one, with all the line writes there.
func skillVerdict(v *Verdict, fs []Finding) {
	var hits []skillHit
	for _, f := range fs {
		if f.Category != CatKyro {
			continue
		}
		if f.ownKyro {
			return // one of Kyro's own files as well: the plain question
		}
		hits = append(hits, f.skills...)
	}
	if len(hits) == 0 {
		return
	}
	v.Reason, v.Ask, v.Unanswered, v.Declined = skillWords(hits, true)
}

// throughLinks are the paths a write to abs reaches through the links the
// line made before it (ln -s .pi/skills L && git clone ... L/x writes
// .pi/skills/x): the link itself too, as a write follows it.
func (cl *classifier) throughLinks(abs string) []string {
	var out []string
	for link, target := range cl.links {
		if under(abs, link) {
			out = append(out, path.Clean(target+strings.TrimPrefix(abs, link)))
		}
	}
	sort.Strings(out)
	return out
}

// skillAt reports a write to abs (raw as the line wrote it) that lands in
// a skill folder, as written or through a link the line made, and notes
// it for the question (see skillWords).
func (cl *classifier) skillAt(abs, raw string) bool {
	for _, p := range append([]string{abs}, cl.throughLinks(abs)...) {
		if h, ok := cl.pe.skillWrite(p, raw); ok {
			cl.skillHits = append(cl.skillHits, h)
			return true
		}
	}
	return false
}

// inSkillDir reports abs in a skill folder, as written or through a link
// the line made, noting nothing.
func (cl *classifier) inSkillDir(abs string) bool {
	for _, p := range append([]string{abs}, cl.throughLinks(abs)...) {
		if _, ok := cl.pe.skillWrite(p, p); ok {
			return true
		}
	}
	return false
}

// ownAt reports one of Kyro's own files at abs, as written or through a
// link the line made (ln -s . L && echo x > L/KYRO.md).
func (cl *classifier) ownAt(abs string) bool {
	for _, p := range append([]string{abs}, cl.throughLinks(abs)...) {
		if cl.pe.kyroFile(p) {
			return true
		}
	}
	return false
}

// skillInto judges where a copy or move into a folder puts each source:
// under its own name there (cp -r skills .claude/ writes .claude/skills),
// which may be a skill folder (see skillWrite). A destination is taken
// for a folder whether or not it is one yet (mkdir -p .claude && cp -r
// skills .claude, rsync, cp -t), as asking once too often costs less
// than a skill folder filled unasked; only one that is in a skill folder
// itself is a folder only when the line says so or it is one (a write
// there is judged as one, see writeCat). With contents, a source ending
// in / puts what it holds there instead (rsync); dir is set when every
// destination is a folder (-t, rsync).
func (cl *classifier) skillInto(srcs, dests []arg, sc *scope, contents, dir bool) Category {
	var names, into []string
	for _, s := range srcs {
		if !s.known || hasGlob(s.val) || contents && (strings.HasSuffix(s.val, "/") || strings.HasSuffix(s.val, `\`)) {
			continue
		}
		names = append(names, path.Base(strings.TrimRight(cl.pe.canon(s.val), "/")))
	}
	for _, d := range dests {
		abs, ok := cl.resolve(d, sc)
		if !ok {
			continue
		}
		isDir := dir || len(srcs) > 1 || strings.HasSuffix(d.val, "/") || strings.HasSuffix(d.val, `\`)
		if !isDir && !cl.pe.remote {
			fi, err := statPath(abs)
			isDir = err == nil && fi.IsDir()
		}
		if isDir || !cl.inSkillDir(abs) {
			into = append(into, abs)
		}
	}
	return cl.skillIntoAbs(names, into)
}

// skillIntoAbs judges each source name put under each destination folder
// (see skillInto): in a skill folder, or one of Kyro's own files (cp
// /tmp/KYRO.md . writes KYRO.md).
func (cl *classifier) skillIntoAbs(names, dests []string) Category {
	cat := CatShell
	for _, d := range dests {
		for _, name := range names {
			if name == "." || name == ".." || name == "/" || name == "" {
				continue
			}
			p := path.Join(d, name)
			switch {
			case cl.skillAt(p, name):
				cat = CatKyro
			case cl.ownAt(p):
				cl.ownHits++
				cat = CatKyro
			}
		}
	}
	return cat
}

// namedWrite judges a file a command names itself where it writes (curl
// -O and wget write the link's last part, in the folder the line is in or
// the one given): one of Kyro's own files or in a skill folder asks, as a
// write named in the line does; anything else is judged where the line
// says where (see writeCat), or not at all.
func (cl *classifier) namedWrite(a arg, sc *scope) Category {
	abs, ok := cl.resolve(a, sc)
	switch {
	case !ok:
		return CatShell
	case cl.skillAt(abs, a.val):
		return CatKyro
	case cl.ownAt(abs):
		cl.ownHits++
		return CatKyro
	}
	return CatShell
}

// leaving runs f with its writes judged as taking things away or leaving
// them as they are (see classifier.moving): none puts anything in a skill
// folder.
func (cl *classifier) leaving(f func()) {
	was := cl.moving
	cl.moving = true
	defer func() { cl.moving = was }()
	f()
}
