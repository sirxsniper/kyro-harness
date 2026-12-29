package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// SessionSearch finds words in earlier sessions (what was said, and the
// commands run), so the model can look up what was said or done before
// ("as we did last week"): this project's, or every project's.
type SessionSearch struct{}

func (SessionSearch) Name() string { return "session_search" }
func (SessionSearch) Description() string {
	return "Search earlier sessions (what the user and you said, and the commands run), newest first, for lines with all the query's words, when the user refers to earlier work. scope all searches every project."
}
func (SessionSearch) Schema() map[string]any {
	return schema([]string{"query"}, map[string]any{
		"query": map[string]any{"type": "string"},
		"limit": prop("integer", "Most sessions (default 5)."),
		"scope": map[string]any{"type": "string", "enum": []string{"project", "all"}},
	})
}

// The most a search of every project reads: the newest sessions, and
// their bytes.
const (
	allSessions = 200
	allBytes    = 50 << 20
)

// sessionFile is a saved session's file, and the project folder it is in.
type sessionFile struct {
	path, project string
	mod           time.Time
	size          int64
}

// allSessionFiles are the newest session files of every project under the
// sessions folder, at most allSessions and allBytes; capped reports that
// it stopped there.
func allSessionFiles(root string) (files []sessionFile, capped bool) {
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		list, _ := os.ReadDir(filepath.Join(root, d.Name()))
		for _, e := range list {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			files = append(files, sessionFile{path: filepath.Join(root, d.Name(), e.Name()), project: d.Name(), mod: info.ModTime(), size: info.Size()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	total := int64(0)
	for i, f := range files {
		if i == allSessions || total+f.size > allBytes && i > 0 {
			return files[:i], true
		}
		total += f.size
	}
	return files, false
}

// projectLabel names a project's sessions folder (a slug, <name>-<hash>)
// by its folder: as memory knows it, else the name in the slug.
func projectLabel(env *Env, slug string) string {
	if env.Memory != nil {
		if f := env.Memory.Folder(slug); f != "" {
			return f
		}
	}
	if i := strings.LastIndex(slug, "-"); i > 0 {
		return slug[:i]
	}
	return slug
}

func (SessionSearch) Run(ctx context.Context, env *Env, args map[string]any) Result {
	q := strings.Fields(strings.ToLower(str(args, "query")))
	if len(q) == 0 {
		return errResult("give query: the words to look for")
	}
	if env.SessionsDir == "" {
		return errResult("earlier sessions are not saved here")
	}
	limit := max(1, min(num(args, "limit", 5), 20))
	all := strings.EqualFold(strings.TrimSpace(str(args, "scope")), "all")
	var infos []session.Info
	labels := map[string]string{} // a session's path: its project, for scope all
	capped, read := false, 0
	if all {
		var files []sessionFile
		files, capped = allSessionFiles(filepath.Dir(env.SessionsDir))
		read = len(files)
		for _, f := range files {
			if ctx.Err() != nil {
				break
			}
			if info, ok := session.Read(f.path); ok {
				infos = append(infos, info)
				labels[f.path] = projectLabel(env, f.project)
			}
		}
		sort.SliceStable(infos, func(i, j int) bool { return infos[i].Started.After(infos[j].Started) })
	} else {
		infos = session.List(env.SessionsDir)
	}
	var out strings.Builder
	found, sessions := 0, 0
	for _, s := range infos {
		if s.Path == env.SessionPath {
			continue // this conversation is in the context already
		}
		var lines []string
		for _, line := range strings.Split(s.Text, "\n") {
			// What a session said or ran can hold a password or a token
			// (a command the model wrote, mysql -pX, a Bearer header):
			// shown here, maybe in another project, with each hidden, as
			// a machine's record keeps it.
			if rest, ok := strings.CutPrefix(line, "$ "); ok {
				line = "$ " + memory.HideCommand(rest)
			}
			line = Hide(line)
			low := strings.ToLower(line)
			every := true
			for _, w := range q {
				if !strings.Contains(low, w) {
					every = false
					break
				}
			}
			if every && strings.TrimSpace(line) != "" {
				lines = append(lines, strings.TrimSpace(line))
			}
		}
		if len(lines) == 0 {
			continue
		}
		sessions++
		if sessions > limit {
			continue
		}
		found += len(lines)
		where := ""
		if all {
			where = " · in " + labels[s.Path]
		}
		fmt.Fprintf(&out, "%q · %s · %s%s\n", s.Title, s.Started.Format("Mon 2 Jan 2006 15:04"), countText(s.Turns, "turn", "turns"), where)
		for i, l := range lines {
			if i == 3 {
				fmt.Fprintf(&out, "  … %d more lines\n", len(lines)-3)
				break
			}
			if r := []rune(l); len(r) > 240 {
				l = string(r[:240]) + "…"
			}
			out.WriteString("  " + l + "\n")
		}
		out.WriteString("\n")
	}
	stopped := ""
	if capped {
		stopped = fmt.Sprintf(" (searched the newest %d sessions)", read)
	}
	if sessions == 0 {
		where := "in this project"
		if all {
			where = "in any project"
		}
		return Result{Content: "No earlier session " + where + " has all of: " + strings.Join(q, " ") + "." + stopped, Display: "no match"}
	}
	head := fmt.Sprintf("%s match", countText(sessions, "session", "sessions"))
	if sessions > limit {
		head += fmt.Sprintf(" (the newest %d shown)", limit)
	}
	return Result{Content: head + stopped + ":\n\n" + strings.TrimRight(out.String(), "\n"), Display: head}
}
