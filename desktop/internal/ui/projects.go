package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/internal/desktop/home"
	"github.com/sirxsniper/kyro-harness/internal/flock"
)

// The folders the sidebar lists (Home\desktop\projects.json) and their
// saved conversations: the engine's own sessions folders in the app's
// home, read with the engine's own code (session.Read, in the core's
// program: tool.go), so a conversation is listed, named, searched and
// deleted exactly as /resume does it. Reading
// a conversation reads its whole log, so what was read is kept by file size
// and time (Home\desktop\conversations.json): the sidebar never waits on a
// long log twice, and Boot never waits on one at all.

// projectRec is one folder in projects.json.
type projectRec struct {
	Folder     string `json:"folder"`
	Pinned     bool   `json:"pinned,omitempty"`
	LastOpened int64  `json:"lastOpened,omitempty"` // Unix ms
	Added      int64  `json:"added,omitempty"`      // Unix ms
	// Left is the conversation (its log's path) of the session of this
	// folder the user last looked at: On start's Reopen goes on with it.
	Left string `json:"left,omitempty"`
}

// projects is the list and its file.
type projects struct {
	mu   sync.Mutex
	path string
	list []projectRec
}

func loadProjects(dir string) *projects {
	p := &projects{path: filepath.Join(dir, "projects.json")}
	if b, err := os.ReadFile(p.path); err == nil {
		var f struct {
			Projects []projectRec `json:"projects"`
		}
		if json.Unmarshal(b, &f) == nil {
			for _, r := range f.Projects {
				if r.Folder != "" && filepath.IsAbs(r.Folder) {
					p.list = append(p.list, r)
				}
			}
		}
	}
	return p
}

// save writes the list (the caller holds mu).
func (p *projects) save() error {
	b, err := json.MarshalIndent(struct {
		Projects []projectRec `json:"projects"`
	}{p.list}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p.path, b)
}

// find is the folder's index in the list (-1: not there).
func (p *projects) find(folder string) int {
	for i, r := range p.list {
		if sameFile(r.Folder, folder) {
			return i
		}
	}
	return -1
}

// change runs f on the folder's record, adding it first when add is set;
// false when it is not in the list (and add is not set).
func (p *projects) change(folder string, add bool, f func(r *projectRec)) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.find(folder)
	if i < 0 {
		if !add {
			return false, nil
		}
		p.list = append(p.list, projectRec{Folder: folder, Added: time.Now().UnixMilli()})
		i = len(p.list) - 1
	}
	f(&p.list[i])
	return true, p.save()
}

func (p *projects) remove(folder string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.find(folder)
	if i < 0 {
		return false, nil
	}
	p.list = append(p.list[:i], p.list[i+1:]...)
	return true, p.save()
}

// all is a copy of the list, pinned first, then the newest.
func (p *projects) all() []projectRec {
	p.mu.Lock()
	out := append([]projectRec(nil), p.list...)
	p.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return max(out[i].LastOpened, out[i].Added) > max(out[j].LastOpened, out[j].Added)
	})
	return out
}

// writeFileAtomic writes a file whole or not at all.
func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ---- the conversations' cache ----

// convEntry is what was read of one log, valid while its size and time
// stay the same.
type convEntry struct {
	Size int64            `json:"size"`
	Mod  int64            `json:"mod"` // UnixNano
	Conv api.Conversation `json:"conv"`
	OK   bool             `json:"ok"` // it has a turn (List shows it)
}

type convCache struct {
	// reader reads logs with the engine (the core's program); tests give
	// their own.
	reader func(files []string) ([]convRead, error)
	dir    string // the app's home: its sessions folders are under it
	mu     sync.Mutex
	path   string
	m      map[string]convEntry // by the log's path, as the system writes it
	dirty  bool
	save   *time.Timer
	// filling: the folders whose logs are being read in the background.
	filling map[string]bool
}

// convRead is a log as the engine read it (internal/desktop/tool's
// Conversation).
type convRead struct {
	api.Conversation
	OK   bool  `json:"ok"`
	Size int64 `json:"size"`
	Mod  int64 `json:"mod"`
}

func loadConvCache(dir, homeDir string, reader func([]string) ([]convRead, error)) *convCache {
	c := &convCache{path: filepath.Join(dir, "conversations.json"), m: map[string]convEntry{}, filling: map[string]bool{},
		reader: reader, dir: homeDir}
	if b, err := os.ReadFile(c.path); err == nil {
		json.Unmarshal(b, &c.m)
		if c.m == nil {
			c.m = map[string]convEntry{}
		}
	}
	return c
}

// sessionsDir is a folder's saved conversations: the engine's own folder
// for it in the app's home.
func (c *convCache) sessionsDir(folder string) string { return home.SessionsDir(c.dir, folder) }

// logFile is one log in a sessions folder.
type logFile struct {
	path string
	size int64
	mod  int64
}

// logs are a folder's logs, the newest first (their names are the times
// they started).
func (c *convCache) logs(folder string) []logFile {
	dir := c.sessionsDir(folder)
	entries, _ := os.ReadDir(dir)
	var out []logFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		// os.Stat, not the directory entry: on Windows the entry's size
		// and time stay as they were while a session core keeps its log
		// open and appends to it, so a live conversation looked unchanged
		// (and empty) to the cache until the core closed it.
		p := filepath.Join(dir, e.Name())
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		out = append(out, logFile{path: p, size: fi.Size(), mod: fi.ModTime().UnixNano()})
	}
	sort.Slice(out, func(i, j int) bool { return filepath.Base(out[i].path) > filepath.Base(out[j].path) })
	return out
}

// cached is a log's entry when it is still right.
func (c *convCache) cached(f logFile) (convEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[f.path]
	return e, ok && e.Size == f.size && e.Mod == f.mod
}

// read reads logs (each whole, with the engine) and keeps what it found.
func (c *convCache) read(files []logFile) map[string]convEntry {
	out := map[string]convEntry{}
	if len(files) == 0 {
		return out
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.path
	}
	got, err := c.reader(paths)
	if err != nil {
		return out
	}
	c.mu.Lock()
	for _, r := range got {
		e := convEntry{Size: r.Size, Mod: r.Mod, OK: r.OK, Conv: r.Conversation}
		c.m[r.Path] = e
		out[r.Path] = e
	}
	c.dirty = true
	if c.save != nil {
		c.save.Stop()
	}
	c.save = time.AfterFunc(2*time.Second, c.flush)
	c.mu.Unlock()
	return out
}

// forget drops a log's entry (deleted).
func (c *convCache) forget(path string) {
	c.mu.Lock()
	if _, ok := c.m[path]; ok {
		delete(c.m, path)
		c.dirty = true
	}
	c.mu.Unlock()
	c.flush()
}

// flush writes the cache when it changed; entries whose logs are gone are
// dropped.
func (c *convCache) flush() {
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return
	}
	for p := range c.m {
		if _, err := os.Stat(p); err != nil {
			delete(c.m, p)
		}
	}
	b, err := json.Marshal(c.m)
	c.dirty = false
	c.mu.Unlock()
	if err == nil {
		writeFileAtomic(c.path, b)
	}
}

// list is a folder's conversations, the newest first: at most n (0: all).
// With wait false it reads no log: the ones not read yet are read in the
// background, and then fill is called.
func (c *convCache) list(folder string, n int, wait bool, fill func()) []api.Conversation {
	all := c.logs(folder)
	pick := func() ([]api.Conversation, []logFile) {
		out := []api.Conversation{}
		var missing []logFile
		for _, f := range all {
			if n > 0 && len(out) >= n {
				break
			}
			e, ok := c.cached(f)
			if !ok {
				missing = append(missing, f)
				if n > 0 && len(missing) >= 2*n {
					break // enough to find the newest n
				}
				continue
			}
			if e.OK {
				out = append(out, e.Conv)
			}
		}
		return out, missing
	}
	out, missing := pick()
	if len(missing) == 0 {
		return out
	}
	if wait {
		for len(missing) > 0 {
			before := len(missing)
			c.read(missing)
			out, missing = pick()
			if n > 0 && len(out) >= n || len(missing) >= before {
				break // done, or the engine could not read them
			}
		}
		return out
	}
	if fill != nil {
		c.mu.Lock()
		busy := c.filling[folder]
		c.filling[folder] = true
		c.mu.Unlock()
		if !busy {
			go func() {
				defer func() {
					c.mu.Lock()
					delete(c.filling, folder)
					c.mu.Unlock()
				}()
				for len(missing) > 0 {
					before := len(missing)
					c.read(missing)
					var got []api.Conversation
					got, missing = pick()
					if n > 0 && len(got) >= n || len(missing) >= before {
						break
					}
				}
				fill()
			}()
		}
	}
	return out
}

// ---- the methods ----

// recentShown is how many conversations a project shows in the sidebar.
const recentShown = 5

// Projects are the folders the sidebar lists.
func (d *Desktop) Projects() ([]api.Project, error) {
	out := []api.Project{}
	for _, r := range d.projects.all() {
		out = append(out, d.project(r, false))
	}
	return out, nil
}

// project is one folder as the sidebar shows it; wait reads its newest
// logs now rather than in the background.
func (d *Desktop) project(r projectRec, wait bool) api.Project {
	p := api.Project{Folder: r.Folder, Name: filepath.Base(r.Folder), Pinned: r.Pinned, LastOpened: r.LastOpened, Live: []string{}}
	if st, err := os.Stat(r.Folder); err != nil || !st.IsDir() {
		p.Missing = true
	} else {
		p.Trusted = home.Trusted(d.Paths.Home, r.Folder)
		p.Branch = gitBranch(r.Folder)
	}
	p.Recent = d.convs.list(r.Folder, recentShown, wait, func() { d.emit(api.EvProjects, nil) })
	open := d.openConversations()
	for i := range p.Recent {
		p.Recent[i].Session = open[convKey(p.Recent[i].Path)]
	}
	d.mu.Lock()
	for i := 1; i <= d.next; i++ {
		if s := d.sessions[sid(i)]; s != nil && s.info.State != "ended" && (sameFile(s.project, r.Folder) || sameFile(s.info.Folder, r.Folder)) {
			p.Live = append(p.Live, s.info.ID)
		}
	}
	d.mu.Unlock()
	return p
}

// openConversations are the logs open in running sessions, by convKey.
func (d *Desktop) openConversations() map[string]string {
	out := map[string]string{}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.sessions {
		if s.info.State != "ended" && s.info.Conversation != "" {
			out[convKey(s.info.Conversation)] = s.info.ID
		}
	}
	return out
}

func convKey(p string) string { return strings.ToLower(filepath.Clean(p)) }

// folderOf checks a folder the frontend names: absolute, and there.
func folderOf(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return "", errors.New("no folder given")
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is not a folder", abs)
	}
	return filepath.Clean(abs), nil
}

// AddProject adds a folder to the list.
func (d *Desktop) AddProject(folder string) (api.Project, error) {
	f, err := folderOf(folder)
	if err != nil {
		return api.Project{}, err
	}
	if _, err := d.projects.change(f, true, func(*projectRec) {}); err != nil {
		return api.Project{}, err
	}
	d.emit(api.EvProjects, nil)
	for _, r := range d.projects.all() {
		if sameFile(r.Folder, f) {
			return d.project(r, false), nil
		}
	}
	return api.Project{}, errors.New("the folder could not be added")
}

// noteLeft keeps the conversation of a session the user looks at as the
// one its folder goes on with at the next start (On start: Reopen, which
// asks for "continue"): the newest conversation -c would find is the one
// started last, not the one the user went back to and left. A session in
// a worktree keeps its conversation in the worktree's folder, so it is not
// kept for its project.
func (d *Desktop) noteLeft(s *session) {
	d.mu.Lock()
	conv, folder, project := s.info.Conversation, s.info.Folder, s.project
	d.mu.Unlock()
	if conv == "" || !sameFile(folder, project) {
		return
	}
	d.projects.mu.Lock()
	i := d.projects.find(project)
	if i < 0 || sameFile(d.projects.list[i].Left, conv) {
		d.projects.mu.Unlock()
		return
	}
	d.projects.list[i].Left = conv
	err := d.projects.save()
	d.projects.mu.Unlock()
	if err != nil {
		d.log.warn("the conversation left in %s could not be kept: %v", filepath.Base(project), err)
	}
}

// leftIn is the conversation the user left in folder (noteLeft), when it
// can be gone on with: one of the folder's own saved conversations, with
// a turn, not open in a session here or in another Kyro. "" otherwise.
func (d *Desktop) leftIn(folder string) string {
	left := ""
	for _, r := range d.projects.all() {
		if sameFile(r.Folder, folder) {
			left = r.Left
		}
	}
	if left == "" || !sameFile(filepath.Dir(left), home.SessionsDir(d.Paths.Home, folder)) {
		return ""
	}
	if d.openConversations()[convKey(left)] != "" || !d.resumable(left) || inUse(left) {
		return ""
	}
	return left
}

// opened marks a folder opened now (a session of it started).
func (d *Desktop) opened(folder string) {
	d.projects.change(folder, true, func(r *projectRec) { r.LastOpened = time.Now().UnixMilli() })
	d.emit(api.EvProjects, nil)
}

// ForgetProject takes a folder off the list.
func (d *Desktop) ForgetProject(folder string) error {
	ok, err := d.projects.remove(strings.TrimSpace(folder))
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("that folder is not in the list")
	}
	d.emit(api.EvProjects, nil)
	return nil
}

// PinProject keeps a folder at the top.
func (d *Desktop) PinProject(folder string, pinned bool) error {
	ok, err := d.projects.change(strings.TrimSpace(folder), false, func(r *projectRec) { r.Pinned = pinned })
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("that folder is not in the list")
	}
	d.emit(api.EvProjects, nil)
	return nil
}

// Conversations are a folder's saved conversations.
func (d *Desktop) Conversations(folder string) ([]api.Conversation, error) {
	f, err := filepath.Abs(strings.TrimSpace(folder))
	if err != nil || folder == "" {
		return nil, errors.New("no folder given")
	}
	out := d.convs.list(f, 0, true, nil)
	open := d.openConversations()
	for i := range out {
		out[i].Session = open[convKey(out[i].Path)]
	}
	return out, nil
}

// logPath checks a conversation's path the frontend names: a log in the
// app's own sessions folder, nowhere else.
func (d *Desktop) logPath(path string) (string, error) {
	p, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil || path == "" || !strings.HasSuffix(strings.ToLower(p), ".jsonl") {
		return "", errors.New("that is not a saved conversation")
	}
	root := filepath.Join(d.Paths.Home, "sessions")
	if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("that is not a saved conversation of Kyro Desktop's")
	}
	if _, err := os.Stat(p); err != nil {
		return "", errors.New("that conversation is not there any more")
	}
	return p, nil
}

// RenameConversation names a saved conversation, as /name does: in a
// running session, that session names it; else a name record is added to
// its log, as /resume's rename does.
func (d *Desktop) RenameConversation(path, title string) error {
	p, err := d.logPath(path)
	if err != nil {
		return err
	}
	title = strings.TrimSpace(strings.ReplaceAll(title, "\n", " "))
	if title == "" {
		return errors.New("give it a name")
	}
	if r := []rune(title); len(r) > 200 {
		title = string(r[:200])
	}
	if id := d.openConversations()[convKey(p)]; id != "" {
		raw, _ := json.Marshal(api.Command{Type: "run_command", ID: "r" + fmt.Sprint(time.Now().UnixNano()), Name: "name", Args: title})
		if s, err := d.live(id); err == nil {
			return s.core.SendCmd(raw, nil)
		}
	}
	if err := d.runTool(map[string]any{"op": "rename", "path": p, "title": title}, nil); err != nil {
		return err
	}
	d.emit(api.EvProjects, nil)
	return nil
}

// ConversationTurns are a saved conversation's exchanges (what the user
// wrote, Kyro's answers without its thinking, its tool calls), for the
// sessions view's timeline of one not open in a session.
func (d *Desktop) ConversationTurns(path string) ([]api.ConversationTurn, error) {
	p, err := d.logPath(path)
	if err != nil {
		return nil, err
	}
	out := []api.ConversationTurn{}
	err = d.runTool(map[string]any{"op": "turns", "path": p}, &out)
	return out, err
}

// DeleteConversation deletes a saved conversation, as /resume's delete
// does; never one open in a session (here or in another Kyro Desktop).
func (d *Desktop) DeleteConversation(path string) error {
	p, err := d.logPath(path)
	if err != nil {
		return err
	}
	if d.openConversations()[convKey(p)] != "" || inUse(p) {
		return errors.New("it is open in a session: close the session first")
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	d.convs.forget(p)
	d.emit(api.EvProjects, nil)
	return nil
}

// SearchConversations finds words in a folder's conversations, as
// /resume's search does: every word, in its title or anything said (the
// engine reads them).
func (d *Desktop) SearchConversations(folder, query string) ([]api.Conversation, error) {
	f, err := filepath.Abs(strings.TrimSpace(folder))
	if err != nil || folder == "" {
		return nil, errors.New("no folder given")
	}
	if strings.TrimSpace(query) == "" {
		return []api.Conversation{}, nil
	}
	var got []convRead
	if err := d.runTool(map[string]any{"op": "search", "folder": f, "query": query}, &got); err != nil {
		return nil, err
	}
	open := d.openConversations()
	out := make([]api.Conversation, 0, len(got))
	for _, r := range got {
		c := r.Conversation
		c.Session = open[convKey(c.Path)]
		out = append(out, c)
	}
	return out, nil
}

// inUse reports whether another program (Kyro Code, another Kyro Desktop)
// has a saved conversation open: its lock is taken and given back at once,
// as the engine's session.InUse does.
func inUse(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	ok, err := flock.Lock(f)
	if !ok {
		return true
	}
	if err == nil {
		flock.Unlock(f)
	}
	return false
}

// gitBranch is the git branch of a folder (or the repository above it),
// read from its HEAD file: "" when it is not in a git repository; a short
// commit id when no branch is checked out.
func gitBranch(folder string) string {
	dir := folder
	for i := 0; i < 40; i++ {
		g := filepath.Join(dir, ".git")
		if st, err := os.Stat(g); err == nil {
			if !st.IsDir() {
				b, err := os.ReadFile(g)
				if err != nil {
					return ""
				}
				line := strings.TrimSpace(string(b))
				gd, ok := strings.CutPrefix(line, "gitdir:")
				if !ok {
					return ""
				}
				gd = strings.TrimSpace(gd)
				if !filepath.IsAbs(gd) {
					gd = filepath.Join(dir, gd)
				}
				g = gd
			}
			b, err := os.ReadFile(filepath.Join(g, "HEAD"))
			if err != nil {
				return ""
			}
			head := strings.TrimSpace(string(b))
			if ref, ok := strings.CutPrefix(head, "ref:"); ok {
				return strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/")
			}
			if len(head) >= 7 {
				return head[:7]
			}
			return head
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return ""
}
