package ext

import (
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A skill is a folder with a SKILL.md: front matter with a name and a
// description, then instructions. The system prompt lists every skill's name
// and description; the skill tool loads the instructions when the model
// needs them.

const (
	maxSkillFiles    = 200
	maxSkillDesc     = 300
	maxSkillsListed  = 100
	maxSkillFileSize = 1 << 20
)

// Skill is one skill folder.
type Skill struct {
	Name        string
	Description string
	Dir         string // the skill's folder
	Source      string // "built-in", "other (<folder>)", "plugin <name>", "user" or "project"
}

// SkillSource is a folder of skill folders and the source shown for them.
type SkillSource struct {
	Dir, Source string
	Below       bool // a skill of a name already there wins over its own
}

// OtherSkillSources are the folders of the other_skills setting, "~" and
// environment variables (${NAME}) spelled out; one that is not a full path is
// left out, so what loads never hangs on where Kyro was started.
func OtherSkillSources(dirs []string) []SkillSource {
	var out []SkillSource
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if rest, ok := strings.CutPrefix(d, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
			home, err := os.UserHomeDir()
			if err != nil {
				continue
			}
			d = filepath.Join(home, filepath.FromSlash(rest))
		}
		if d = filepath.Clean(expand(d)); filepath.IsAbs(d) {
			out = append(out, SkillSource{Dir: d, Source: "other (" + d + ")", Below: true})
		}
	}
	return out
}

// FindSkills lists the skills in userDir/<name>/SKILL.md and, when
// projectDir is not empty, projectDir/<name>/SKILL.md, with the skills of
// the given plugins and the built-in ones. A project skill replaces a user
// skill of the same name, which replaces a plugin's, which replaces a
// built-in one; among plugins a later one wins. The list is sorted by name.
func FindSkills(userDir, projectDir string, plugins ...SkillSource) []Skill {
	byName := map[string]Skill{}
	for _, sk := range builtinSkills() {
		byName[strings.ToLower(sk.Name)] = sk
	}
	sources := append(append([]SkillSource(nil), plugins...), SkillSource{Dir: userDir, Source: "user"}, SkillSource{Dir: projectDir, Source: "project"})
	for _, d := range sources {
		for _, sk := range scanSkills(d.Dir, d.Source) {
			if _, ok := byName[strings.ToLower(sk.Name)]; ok && d.Below {
				continue
			}
			byName[strings.ToLower(sk.Name)] = sk
		}
	}
	out := make([]Skill, 0, len(byName))
	for _, s := range byName {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// scanSkills reads the skill folders directly inside dir.
func scanSkills(dir, source string) []Skill {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Skill
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if fi, err := os.Stat(path); err != nil || !fi.IsDir() { // follows links
			continue
		}
		sk, ok := readSkill(path)
		if !ok {
			continue
		}
		sk.Source = source
		out = append(out, sk)
	}
	return out
}

// readSkill reads a skill folder's SKILL.md front matter.
func readSkill(dir string) (Skill, bool) {
	b, err := readSmall(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return Skill{}, false
	}
	front, body := splitFront(b)
	name := strings.TrimSpace(front["name"])
	if name == "" || sanitise(name) != name {
		name = filepath.Base(dir)
	}
	desc := strings.Join(strings.Fields(front["description"]), " ")
	if desc == "" {
		for _, l := range strings.Split(body, "\n") {
			if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); l != "" {
				desc = l
				break
			}
		}
	}
	desc = cut(desc, maxSkillDesc)
	return Skill{Name: name, Description: desc, Dir: dir}, true
}

func readSmall(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSkillFileSize))
	return string(b), err
}

// splitFront splits "---\nkey: value\n---\nbody". Values may be quoted, and
// a value of "|" or ">" (or nothing) continues on the indented lines below.
func splitFront(text string) (map[string]string, string) {
	front := map[string]string{}
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	if !strings.HasPrefix(text, "---\n") {
		return front, strings.TrimSpace(text)
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return front, strings.TrimSpace(text)
	}
	head := text[4 : 4+end]
	body := text[4+end+4:]
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	key := ""
	for _, line := range strings.Split(head, "\n") {
		if key != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			front[key] = strings.TrimSpace(front[key] + " " + strings.TrimSpace(line))
			continue
		}
		key = ""
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch {
		case v == "" || v == "|" || v == ">" || v == "|-" || v == ">-":
			front[k] = ""
			key = k
		case len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\''):
			front[k] = v[1 : len(v)-1]
		default:
			front[k] = v
		}
	}
	return front, strings.TrimSpace(body)
}

// SkillsPrompt is the system prompt block that lists the skills.
func SkillsPrompt(list []Skill) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n# Skills\nSkills hold instructions for particular tasks. When a task matches a skill below, call the skill tool with its name before you start, then follow what it says.\n")
	for i, s := range list {
		if i == maxSkillsListed {
			fmt.Fprintf(&b, "- and %d more (ask the skill tool for any name)\n", len(list)-i)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", s.Name, s.Description)
	}
	return b.String()
}

// Skills is the session's set of skills; it grows once a folder is trusted.
type Skills struct {
	mu                  sync.Mutex
	list                []Skill
	userDir, projectDir string // where Load looked, to look again for new skills
	plugins             []SkillSource
	loaded              bool
}

// Set replaces the list.
func (s *Skills) Set(list []Skill) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.list = list
	s.mu.Unlock()
}

// List returns the skills.
func (s *Skills) List() []Skill {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Skill(nil), s.list...)
}

// Count is how many skills there are.
func (s *Skills) Count() int { return len(s.List()) }

// OwnCount is how many skills the user, the project and plugins added (the
// built-in ones left out), for the status bar.
func (s *Skills) OwnCount() int {
	n := 0
	for _, sk := range s.List() {
		if sk.Source != "built-in" {
			n++
		}
	}
	return n
}

// Prompt is the system prompt block for the current list.
func (s *Skills) Prompt() string { return SkillsPrompt(s.List()) }

// Find looks a skill up by name (any case).
func (s *Skills) Find(name string) (Skill, bool) {
	name = strings.TrimSpace(name)
	find := func() (Skill, bool) {
		for _, sk := range s.List() {
			if strings.EqualFold(sk.Name, name) || strings.EqualFold(filepath.Base(sk.Dir), name) {
				return sk, true
			}
		}
		return Skill{}, false
	}
	if sk, ok := find(); ok {
		return sk, true
	}
	// A skill made during this session (for one, with create-skill) is
	// found by looking at the folders again.
	s.mu.Lock()
	user, project, plugins, loaded := s.userDir, s.projectDir, s.plugins, s.loaded
	s.mu.Unlock()
	if !loaded {
		return Skill{}, false
	}
	s.Set(FindSkills(user, project, plugins...))
	return find()
}

// Load finds the skills in the user's and the project's folders and the
// plugins' ones, and remembers the folders, so a skill made later in the
// session is found too.
func (s *Skills) Load(userDir, projectDir string, plugins ...SkillSource) {
	s.mu.Lock()
	s.userDir, s.projectDir, s.plugins, s.loaded = userDir, projectDir, plugins, true
	s.mu.Unlock()
	s.Set(FindSkills(userDir, projectDir, plugins...))
}

// SkillTool loads a skill for the model.
type SkillTool struct{ Skills *Skills }

func (SkillTool) Name() string { return "skill" }
func (SkillTool) Description() string {
	return "Load a skill: its instructions and the list of its other files. Call it when a task matches one of the skills listed in the system prompt, before doing the task."
}
func (SkillTool) Schema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"name"}, "properties": map[string]any{
		"name": map[string]any{"type": "string", "description": "The skill's name, as listed."},
	}}
}

func (t SkillTool) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	name, _ := args["name"].(string)
	sk, ok := t.Skills.Find(name)
	if !ok {
		var names []string
		for _, s := range t.Skills.List() {
			names = append(names, s.Name)
		}
		return tools.Result{Content: fmt.Sprintf("There is no skill named %q. Skills: %s.", name, strings.Join(names, ", ")), IsError: true}
	}
	if sk.Source == "built-in" {
		b, err := builtinFS.ReadFile(sk.Dir + "/SKILL.md")
		if err != nil {
			return tools.Result{Content: "Cannot read the skill: " + err.Error(), IsError: true}
		}
		_, body := splitFront(string(b))
		return tools.Result{Content: fmt.Sprintf("Skill %q (built into Kyro)\n\n%s\n", sk.Name, body), Display: sk.Name + " · built in"}
	}
	text, err := readSmall(filepath.Join(sk.Dir, "SKILL.md"))
	if err != nil {
		return tools.Result{Content: "Cannot read the skill: " + err.Error(), IsError: true}
	}
	_, body := splitFront(text)
	files, more := skillFiles(sk.Dir)
	var b strings.Builder
	fmt.Fprintf(&b, "Skill %q (folder %s)\n\n%s\n", sk.Name, sk.Dir, body)
	if len(files) > 0 {
		b.WriteString("\nOther files in this skill (read them with read_file when the instructions point to them):\n")
		for _, f := range files {
			b.WriteString("- " + filepath.Join(sk.Dir, f) + "\n")
		}
		if more {
			fmt.Fprintf(&b, "- and more (only the first %d are listed)\n", maxSkillFiles)
		}
	}
	return tools.Result{Content: b.String(), Display: fmt.Sprintf("%s · %d other files", sk.Name, len(files))}
}

// skillFiles lists the files of a skill folder other than SKILL.md, relative
// to it, skipping hidden ones.
func skillFiles(dir string) (files []string, more bool) {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if strings.Count(rel, string(filepath.Separator)) >= 4 {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "SKILL.md" {
			return nil
		}
		if len(files) == maxSkillFiles {
			more = true
			return filepath.SkipAll
		}
		files = append(files, rel)
		return nil
	})
	return files, more
}

// Skills built into Kyro: the guidance a model needs to make good skills of
// its own. A user or project skill of the same name replaces one.
//
//go:embed builtin
var builtinFS embed.FS

func builtinSkills() []Skill {
	entries, _ := builtinFS.ReadDir("builtin")
	var out []Skill
	for _, e := range entries {
		dir := "builtin/" + e.Name()
		b, err := builtinFS.ReadFile(dir + "/SKILL.md")
		if err != nil {
			continue
		}
		front, _ := splitFront(string(b))
		name := strings.TrimSpace(front["name"])
		if name == "" {
			name = e.Name()
		}
		out = append(out, Skill{Name: name, Description: cut(strings.Join(strings.Fields(front["description"]), " "), maxSkillDesc), Dir: dir, Source: "built-in"})
	}
	return out
}
