package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"
)

// host is the host the tools work on, nil for this machine.
func (env *Env) host() *Host { return env.Remote.Get() }

// hostRead is read_file on a host.
func hostRead(ctx context.Context, env *Env, h *Host, args map[string]any) Result {
	p := h.Abs(str(args, "file_path"))
	key := h.Key(p)
	kind, real, data, full, err := h.fetch(ctx, p)
	if err == nil {
		if r, ok := throughLink(h, p, real); ok {
			return r
		}
	}
	switch {
	case err != nil:
		return errResult("%s cannot be read: %v", key, err)
	case kind == hostNone:
		return errResult("%s does not exist", key)
	case kind == hostDenied:
		return errResult("%s cannot be read: permission denied", key)
	case kind == hostDir:
		return hostFolder(ctx, h, p)
	}
	if m, ok := imageExt[strings.ToLower(path.Ext(p))]; ok {
		if !full {
			return errResult("%s is over %d MB; images over 8 MB are not sent", key, hostReadMax>>20)
		}
		env.State.MarkHostRead(key, data)
		env.State.MarkLast(env.Owner, key, "read")
		return Result{Content: fmt.Sprintf("Image %s (%d KB) attached.", key, len(data)>>10), Images: []Image{{MIME: m, Data: data, Note: key}}, Display: key + " · image"}
	}
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return errResult("%s looks like a binary file", key)
	}
	offset := num(args, "offset", 0)
	limit := num(args, "limit", 2000)
	if limit <= 0 {
		limit = 2000
	}
	var nb *notebookScan
	if strings.ToLower(path.Ext(p)) == ".ipynb" {
		nb = &notebookScan{}
	}
	text, shown, total, binary, err := numberLines(bytes.NewReader(data), offset, limit, nb)
	if err != nil {
		return errResult("%s cannot be read: %v", key, err)
	}
	if binary {
		return errResult("%s looks like a binary file", key)
	}
	if total > 0 && offset >= total {
		return errResult("%s has %d line%s; offset %d is past the end (offset is 0-based)", key, total, plural(total), offset)
	}
	if full {
		// Only a file read whole can be written whole.
		env.State.MarkHostRead(key, data)
	}
	env.State.MarkLast(env.Owner, key, "read")
	r := linesResult(key, text, shown, total, offset, nb)
	if !full {
		r.Content += fmt.Sprintf("\n[only the first %d MB of %s were read; it is too large to change with write_file or edit]", hostReadMax>>20, key)
	}
	return r
}

// throughLink refuses a call on p when a link on the host leads it to
// another path: the call is to be made again with the path it really
// reaches, so that it is judged for where it goes.
func throughLink(h *Host, p, real string) (Result, bool) {
	if real == "" || real == p {
		return Result{}, false
	}
	return errResult("%s leads through a link to %s; call again with that path, so the call is judged for the file it really reaches", h.Key(p), h.Key(real)), true
}

// hostFolder is read_file's answer for a folder on a host: its folders
// first, then its files.
func hostFolder(ctx context.Context, h *Host, dir string) Result {
	key := h.Key(dir)
	names, err := h.list(ctx, dir)
	if err != nil {
		return errResult("%s cannot be listed: %v", key, err)
	}
	var dirs, files []string
	for _, n := range names {
		if strings.HasSuffix(n, "/") {
			if !SkipDirs[strings.TrimSuffix(n, "/")] {
				dirs = append(dirs, n)
			}
			continue
		}
		files = append(files, n)
	}
	sort.Strings(dirs)
	sort.Strings(files)
	all := append(dirs, files...)
	if len(all) == 0 {
		return Result{Content: key + " is an empty folder.", Display: key + " · empty folder"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s is a folder; read_file reads files. It holds:\n", key)
	for i, n := range all {
		if i == folderShow {
			fmt.Fprintf(&b, "[%d more not shown]\n", len(all)-i)
			break
		}
		b.WriteString(n + "\n")
	}
	return Result{Content: b.String(), Display: fmt.Sprintf("%s · folder, %s", key, countText(len(all), "entry", "entries"))}
}

// hostWritable refuses a change on a host where the tools may not change
// files: a reviewer, critic, explorer or judge changes nothing, and a
// workflow phase may hold changes.
func hostWritable(env *Env, p string) (Result, bool) {
	if readOnlyRole(env) {
		return errResult("the %s changes nothing; it only reads, on the host too", env.Sub), false
	}
	if r, held := heldByPhase(env, p, p, false, false); held {
		return r, false
	}
	return Result{}, true
}

// hostWrite is write_file on a host.
func hostWrite(ctx context.Context, env *Env, h *Host, args map[string]any) Result {
	p := h.Abs(str(args, "file_path"))
	key := h.Key(p)
	if r, ok := hostWritable(env, p); !ok {
		return r
	}
	content := str(args, "content")
	kind, real, old, full, err := h.fetch(ctx, p)
	if err == nil {
		if r, ok := throughLink(h, p, real); ok {
			return r
		}
	}
	switch {
	case err != nil:
		return errResult("%s cannot be read before writing: %v", key, err)
	case kind == hostDir:
		return errResult("%s is a folder", key)
	case kind == hostDenied:
		return errResult("%s cannot be read: permission denied", key)
	case kind != hostFile && kind != hostNone:
		return errResult("%s cannot be read before writing: the host gave an answer Kyro cannot read", key)
	}
	exists := kind == hostFile
	if exists {
		if !full {
			return errResult("%s is over %d MB; host mode does not replace files that large", key, hostReadMax>>20)
		}
		read, unchanged := env.State.HostReadUnchanged(key, old)
		if !read {
			return errResult("%s already exists; read it with read_file before replacing it (cat in the shell does not count); to change part of it, use edit", key)
		}
		if !unchanged {
			return errResult("%s changed since you read it; read it again before writing", key)
		}
		content = keepLineEnds(old, content)
	}
	backup, err := h.write(ctx, p, []byte(content))
	if err != nil {
		return errResult("%s cannot be written: %v", key, err)
	}
	env.State.MarkHostRead(key, []byte(content))
	env.State.MarkLast(env.Owner, key, "changed")
	add, del := diffCounts(old, []byte(content))
	env.State.AddHostChange(key, add, del)
	lines := strings.Count(content, "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		lines++
	}
	if !exists {
		return Result{Content: fmt.Sprintf("Created %s (%d line%s).", key, lines, plural(lines)), Display: fmt.Sprintf("%s · new, %d line%s", key, lines, plural(lines)),
			Diff: lineDiff(nil, []byte(content), 1), Change: &FileChange{Path: key, New: []byte(content)}}
	}
	display := atPlace(fmt.Sprintf("%s · %d line%s", key, lines, plural(lines)), key, Place(key, old, []byte(content)))
	return Result{Content: fmt.Sprintf("Replaced %s (%d line%s).%s", key, lines, plural(lines), backupNote(backup)), Display: display,
		Diff: lineDiff(old, []byte(content), 1), Change: &FileChange{Path: key, Old: old, New: []byte(content)}}
}

// backupNote says where the copy of the file a write replaced is kept.
func backupNote(backup string) string {
	if backup == "" {
		return ""
	}
	return " The old copy is kept on the host at " + backup + "."
}

// hostEdit is edit on a host.
func hostEdit(ctx context.Context, env *Env, h *Host, args map[string]any) Result {
	p := h.Abs(str(args, "file_path"))
	key := h.Key(p)
	list := EditList(args)
	if len(list) == 0 {
		return errResult("give old_string and new_string, or edits: a list of them")
	}
	if r, ok := hostWritable(env, p); !ok {
		return r
	}
	kind, real, b, full, err := h.fetch(ctx, p)
	if err == nil {
		if r, ok := throughLink(h, p, real); ok {
			return r
		}
	}
	switch {
	case err != nil:
		return errResult("%s cannot be read: %v", key, err)
	case kind == hostDir:
		return errResult("%s is a folder", key)
	case kind == hostDenied:
		return errResult("%s cannot be read: permission denied", key)
	case kind != hostFile && kind != hostNone:
		return errResult("%s cannot be read: the host gave an answer Kyro cannot read", key)
	}
	if len(list) == 1 && list[0].Old == "" {
		if kind == hostFile {
			return errResult("%s already exists; give old_string to change it", key)
		}
		return hostWrite(ctx, env, h, map[string]any{"file_path": p, "content": list[0].New})
	}
	if kind == hostNone {
		return errResult("%s does not exist: give the path of the file to change.", key)
	}
	if !full {
		return errResult("%s is over %d MB; host mode does not change files that large", key, hostReadMax>>20)
	}
	read, unchanged := env.State.HostReadUnchanged(key, b)
	stale := staleNote(key, read, unchanged)
	out, total, hows, fail := applyEdits(list, b, key, stale)
	if fail != nil {
		return *fail
	}
	backup, err := h.write(ctx, p, []byte(out))
	if err != nil {
		return errResult("%s cannot be written: %v", key, err)
	}
	if stale == "" {
		env.State.MarkHostRead(key, []byte(out))
	}
	env.State.MarkLast(env.Owner, key, "changed")
	add, del := diffCounts(b, []byte(out))
	env.State.AddHostChange(key, add, del)
	content := fmt.Sprintf("Edited %s (%d replacement%s).", key, total, plural(total))
	if len(hows) > 0 {
		content += " Note: " + strings.Join(hows, "; ") + "."
	}
	lines, _ := editedLines(b, []byte(out))
	return Result{
		Content: content + backupNote(backup) + lines,
		Display: atPlace(fmt.Sprintf("%s  +%d -%d", key, add, del), key, Place(key, b, []byte(out))),
		Diff:    lineDiff(b, []byte(out), 1),
		Change:  &FileChange{Path: key, Old: b, New: []byte(out)},
	}
}

// hostGlob is glob on a host.
func hostGlob(ctx context.Context, env *Env, h *Host, args map[string]any) Result {
	pat := str(args, "pattern")
	if pat == "" {
		return errResult("pattern is required")
	}
	re, err := globRegexp(pat)
	if err != nil {
		return errResult("bad pattern: %v", err)
	}
	base := h.Abs(str(args, "path"))
	paths, mods, err := h.find(ctx, base)
	if err != nil {
		return errResult("%s cannot be searched: %v", h.Key(base), err)
	}
	type hit struct {
		path string
		mod  float64
	}
	var hits []hit
	for i, p := range paths {
		rel := strings.TrimPrefix(strings.TrimPrefix(p, base), "/")
		if re.MatchString(rel) || (!strings.Contains(pat, "/") && re.MatchString(path.Base(rel))) {
			hits = append(hits, hit{p, mods[i]})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].mod != hits[j].mod {
			return hits[i].mod > hits[j].mod
		}
		return hits[i].path < hits[j].path
	})
	total := len(hits)
	if total == 0 {
		return Result{Content: "No files match " + pat + " on " + h.Key(base), Display: "no matches"}
	}
	var out strings.Builder
	for i, x := range hits {
		if i == 100 {
			fmt.Fprintf(&out, "[%d more not shown; narrow the pattern]\n", total-100)
			break
		}
		out.WriteString(h.rel(x.path) + "\n")
	}
	return Result{Content: out.String(), Display: pat + " on " + h.Target + " · " + countText(total, "file", "files")}
}

// hostGrep is grep_search on a host.
func hostGrep(ctx context.Context, env *Env, h *Host, args map[string]any) Result {
	pat := str(args, "pattern")
	if pat == "" {
		return errResult("pattern is required")
	}
	limit := num(args, "limit", 100)
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	base := h.Abs(str(args, "path"))
	lines, err := h.grep(ctx, pat, base, str(args, "glob"), limit)
	if err != nil {
		return errResult("search failed: %v", err)
	}
	if len(lines) == 0 {
		return Result{Content: "No matches for " + pat + " in " + h.Key(base) + ".", Display: "no matches"}
	}
	out := groupByFile(lines)
	if len(lines) >= limit {
		out += fmt.Sprintf("\n[stopped at %d matches; narrow the search]", limit)
	}
	out, _ = Cap(out, 30000)
	return Result{Content: out, Display: countText(len(lines), "match", "matches") + " on " + h.Target}
}

// hostShell is run_shell_command on a host.
func hostShell(ctx context.Context, env *Env, h *Host, args map[string]any) Result {
	command := strings.TrimSpace(str(args, "command"))
	if command == "" {
		return errResult("command is required")
	}
	if boolean(args, "is_background") {
		return errResult("is_background does not work in host mode; start it on %s with nohup and & in the command, or turn host mode off with /host off", h.Target)
	}
	if msg := sleepWait(env, command); msg != "" {
		return errResult("%s", msg)
	}
	dir := h.Dir
	if d := str(args, "directory"); d != "" {
		dir = h.Abs(d)
	}
	timeout := 2 * time.Minute
	if t := num(args, "timeout", 0); t > 0 {
		timeout = min(time.Duration(t)*time.Second, 10*time.Minute)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var live io.Writer
	var feed *lineFeed
	if env.Progress != nil {
		feed = newLineFeed(env.Progress, env.Secrets.Scrub, realClock{})
		live = feed.stream()
	}
	start := time.Now()
	stdout, stderr, code, err := h.shell(cctx, dir, command, timeout, live)
	took := time.Since(start)
	feed.flush()
	if err != nil {
		return errResult("%v", err)
	}
	timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded)
	if code < 0 {
		code = -1
	}
	return commandResult(ctx, env, command, code, string(stdout), string(stderr), took, timeout, timedOut, "")
}

// HostPreview works out what a write_file or edit call would do to its file
// on the host, as PreviewChange does for a file here; path is the file as
// host:path.
func HostPreview(ctx context.Context, h *Host, tool string, args map[string]any) (diff string, added, removed int, isNew bool, path string, err error) {
	raw, _ := args["file_path"].(string)
	p := h.Abs(raw)
	diff, added, removed, isNew, err = previewChange(tool, args, h.Key(p), func() ([]byte, error) { return h.ReadAll(ctx, p) })
	return diff, added, removed, isNew, h.Key(p), err
}
