package agent

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"slices"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// fileListTools are the tools whose calls the summary lists, by the list
// each goes in.
var fileListTools = map[string]string{"read_file": "read", "write_file": "changed", "edit": "changed"}

// listedFiles is the most files each list names: the latest are kept.
const listedFiles = 150

// Headings of the lists the summary carries, written by Kyro, never by the
// model. A later summary reads them back from the one it replaces.
const (
	changedHead = "[Files changed in the summarised part, the latest last]"
	readHead    = "[Files read in the summarised part, the latest last]"
)

// fileTool is the tool a call to name runs, as execTool finds it: a
// familiar name stands for the tool here that it means.
func (a *Agent) fileTool(name string) string {
	has := func(n string) bool { _, ok := a.reg.Get(n); return ok }
	if !has(name) {
		if real, ok := toolAlias(name, has); ok {
			return real
		}
	}
	return name
}

// noteFileCall records what became of a call to a file tool, once its
// result is written: the file it read or changed, or "" when it did not
// work. Such a call stays out of the summary's lists.
func (a *Agent) noteFileCall(tc provider.ToolCall, result any, path string) {
	s, _ := result.(string)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fileCalls == nil {
		a.fileCalls = map[string]string{}
	}
	a.fileCalls[callKey(tc, s)] = path
}

// callKey stands for a call by what it asked and what came back, before
// the notes Kyro adds to a result: ids repeat (calls written as text are
// numbered within each reply), but two calls alike in all of it had the
// same outcome.
func callKey(tc provider.ToolCall, result string) string {
	h := fnv.New128a()
	for _, s := range []string{tc.ID, tc.Function.Name, tc.Function.Arguments, session.StripNotes(result)} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return string(h.Sum(nil))
}

// filePathOf is the file a call names, as the lists write it ("" for none).
func (a *Agent) filePathOf(args map[string]any) string {
	p, _ := args["file_path"].(string)
	if strings.TrimSpace(p) == "" {
		return ""
	}
	return relPath(a.cfg.Root, tools.Resolve(a.cfg.Root, p))
}

// isFolder reports whether a call names a folder (read_file lists one).
func isFolder(root string, args map[string]any) bool {
	p, _ := args["file_path"].(string)
	fi, err := os.Stat(tools.Resolve(root, p))
	return p != "" && err == nil && fi.IsDir()
}

// filesNow lists, exactly, the files read and the files changed in old,
// the part of the conversation a summary replaces, with those the summary
// it holds listed already. A file changed is listed as changed only. The
// calls are taken from the conversation; one that failed, was refused or
// never ran is left out (one from before Kyro was started again, of which
// nothing is known, counts unless it never ran).
func (a *Agent) filesNow(old []provider.Message) string {
	var read, changed []string
	var readMore, changedMore int
	if len(old) > 0 {
		if s, ok := old[0].Content.(string); ok && strings.HasPrefix(s, summaryHead) {
			read, readMore = listIn(s, readHead)
			changed, changedMore = listIn(s, changedHead)
		}
	}
	// What became of the calls in the part summarised: each is looked up
	// by its call and the result after it, once, here, and forgotten.
	type found struct {
		tc     provider.ToolCall
		tool   string // the tool it ran, its name repaired
		result string
		path   string
		known  bool
	}
	var calls []found
	a.mu.Lock()
	for i, m := range old {
		if len(m.ToolCalls) == 0 {
			continue
		}
		results := map[string]string{} // ids are unique within a round only
		for j := i + 1; j < len(old) && old[j].Role == "tool"; j++ {
			s, _ := old[j].Content.(string)
			results[old[j].ToolCallID] = s
		}
		for _, tc := range m.ToolCalls {
			tool := a.fileTool(tc.Function.Name)
			if fileListTools[tool] == "" {
				continue
			}
			k := callKey(tc, results[tc.ID])
			p, ok := a.fileCalls[k]
			delete(a.fileCalls, k)
			calls = append(calls, found{tc, tool, results[tc.ID], p, ok})
		}
	}
	a.mu.Unlock()
	for _, c := range calls {
		path := c.path
		if !c.known {
			// Run before Kyro was started again: nothing is known of it but
			// whether it ran. Its arguments are read as the tool read them.
			var args map[string]any
			if strings.HasPrefix(c.result, "Not run:") || json.Unmarshal([]byte(c.tc.Function.Arguments), &args) != nil || args == nil {
				continue
			}
			if t, ok := a.reg.Get(c.tool); ok {
				fitArgs(args, t.Schema(), false)
			}
			if isFolder(a.cfg.Root, args) {
				continue
			}
			path = a.filePathOf(args)
		}
		switch {
		case path == "":
		case fileListTools[c.tool] == "read":
			read = latest(read, path)
		default:
			changed = latest(changed, path)
		}
	}
	read = slices.DeleteFunc(read, func(p string) bool { return slices.Contains(changed, p) })
	return fileList(changedHead, changed, changedMore) + fileList(readHead, read, readMore)
}

// latest moves p to the end of list, adding it when it is not there.
func latest(list []string, p string) []string {
	if i := slices.Index(list, p); i >= 0 {
		list = slices.Delete(list, i, i+1)
	}
	return append(list, p)
}

// fileList writes one list, its latest listedFiles files, saying how many
// earlier ones are not named.
func fileList(head string, files []string, more int) string {
	if len(files) == 0 {
		return ""
	}
	if n := len(files) - listedFiles; n > 0 {
		files, more = files[n:], more+n
	}
	var b strings.Builder
	b.WriteString("\n\n" + head)
	if more > 0 {
		fmt.Fprintf(&b, "\n(%d earlier not listed)", more)
	}
	for _, f := range files {
		b.WriteString("\n" + f)
	}
	return b.String()
}

// listIn reads back a list fileList wrote in s: its files, and how many
// earlier ones it did not name.
func listIn(s, head string) (files []string, more int) {
	i := strings.LastIndex(s, "\n\n"+head+"\n")
	if i < 0 {
		return nil, 0
	}
	body := s[i+len(head)+3:]
	if j := strings.Index(body, "\n\n"); j >= 0 {
		body = body[:j]
	}
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "(") && strings.HasSuffix(line, " earlier not listed)") {
			fmt.Sscanf(line, "(%d", &more)
			continue
		}
		files = append(files, line)
	}
	return files, more
}
