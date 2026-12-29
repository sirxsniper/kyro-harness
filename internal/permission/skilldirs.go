package permission

import (
	"fmt"
	"path"
	"path/filepath"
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
// written, as the question names them.
type skillHit struct{ folder, path string }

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
// the home folder and in Kyro's own folders, each as written and with
// links followed. A host's are not Kyro's.
func (e *pathEnv) skillDirs() []skillDir {
	if e.remote {
		return nil
	}
	var out []skillDir
	add := func(base, shown string, rels []string) {
		if base == "" {
			return
		}
		for _, r := range rels {
			s := r
			if shown != "" {
				s = shown + "/" + r
			}
			out = append(out, skillDir{abs: path.Join(base, r), shown: s})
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
	return out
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

// reasonSkill is the reason a write into a skill folder asks.
const reasonSkill = "writes into a skill folder outside Kyro's own install: asked every time"

// skillWords are the words for writes into skill folders outside Kyro's
// own install (hits, in the order met): the question, what the model is
// told where no one can be asked, and what it is told after a no.
func skillWords(hits []skillHit) (ask, noOne, declined string) {
	var paths, folders []string
	for _, h := range hits {
		if h.path != h.folder && !contains(paths, h.path) {
			paths = append(paths, h.path)
		}
		if !contains(folders, h.folder) {
			folders = append(folders, h.folder)
		}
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
	ask = fmt.Sprintf("Write %sinto %s, outside Kyro's own install? Kyro's own install keeps skills on its Skills list, with on/off and updates; skills put there by hand get no updates. Say No and Kyro can install them that way.", what, where)
	noOne = fmt.Sprintf("Nothing was written: a write into %s outside Kyro's own install is asked every time, and no one can be asked here. For skills from a link, call the skill tool with install set to the link instead; do not put them in a skill folder another way (git, a copy, a script).", where)
	declined = fmt.Sprintf("Nothing was written into %s. For skills from a link, call the skill tool with install set to the link instead: Kyro asks the user itself, and keeps them on its Skills list with on/off and updates. Do not put them in a skill folder another way (git, a copy, a script); ask or stop.", where)
	return ask, noOne, declined
}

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
	v.Reason = reasonSkill
	v.Ask, v.Unanswered, v.Declined = skillWords(hits)
}
