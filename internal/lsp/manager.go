package lsp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Server is a language server Kyro uses when it is installed.
type Server struct {
	Name string     // shown when it is missing, e.g. "gopls"
	Lang string     // the languages it serves, as the model is told, e.g. "Go"
	Exts []string   // file extensions it handles, with the dot
	Cmds [][]string // commands to try in order; the first one on PATH is used
}

// Builtin lists the language servers Kyro knows.
var Builtin = []Server{
	{Name: "gopls", Lang: "Go", Exts: []string{".go"}, Cmds: [][]string{{"gopls"}}},
	{Name: "typescript-language-server", Lang: "TypeScript and JavaScript", Exts: []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}, Cmds: [][]string{{"typescript-language-server", "--stdio"}}},
	{Name: "pyright", Lang: "Python", Exts: []string{".py"}, Cmds: [][]string{{"pyright-langserver", "--stdio"}, {"pylsp"}}},
	{Name: "rust-analyzer", Lang: "Rust", Exts: []string{".rs"}, Cmds: [][]string{{"rust-analyzer"}}},
	{Name: "clangd", Lang: "C and C++", Exts: []string{".c", ".h", ".cpp", ".hpp", ".cc", ".cxx", ".hh"}, Cmds: [][]string{{"clangd"}}},
	{Name: "intelephense", Lang: "PHP", Exts: []string{".php"}, Cmds: [][]string{{"intelephense", "--stdio"}, {"phpactor", "language-server"}}},
}

var languageIDs = map[string]string{
	".go": "go", ".ts": "typescript", ".tsx": "typescriptreact", ".js": "javascript", ".jsx": "javascriptreact",
	".mjs": "javascript", ".cjs": "javascript", ".py": "python", ".rs": "rust", ".c": "c", ".h": "c",
	".cpp": "cpp", ".hpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hh": "cpp", ".php": "php",
}

func languageID(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if id, ok := languageIDs[ext]; ok {
		return id
	}
	return strings.TrimPrefix(ext, ".")
}

// Options set up a Manager.
type Options struct {
	// Allow says whether servers may start now (the folder is trusted); nil
	// means always. Servers can run project code, such as build scripts.
	Allow func() bool
	// Servers replaces the built-in list (tests).
	Servers []Server
}

// Manager starts language servers for a project when they are first needed,
// one per language, and reuses them.
type Manager struct {
	root    string
	allow   func() bool
	servers []Server

	budget      time.Duration // how long an edit waits for diagnostics
	settle      time.Duration // quiet time after the last diagnostics notification
	startWait   time.Duration // how long an edit waits for a starting server
	queryWait   time.Duration // the same for a question from the lsp tool
	queryBudget time.Duration // how long the lsp tool waits for diagnostics

	mu     sync.Mutex
	langs  map[string]*langServer
	closed bool
}

type langServer struct {
	spec     *Server
	argv     []string
	looked   bool
	client   *Client
	ready    chan struct{} // closed when the latest start finished
	starting bool
	startErr error
	lastMsg  string // the last line a stopped server printed
	starts   int
}

func (ls *langServer) name() string {
	if len(ls.argv) > 0 {
		n := filepath.Base(ls.argv[0])
		return strings.TrimSuffix(strings.TrimSuffix(n, ".exe"), ".cmd")
	}
	return ls.spec.Name
}

var (
	allMu sync.Mutex
	all   []*Manager
)

// NewManager makes a manager for the project at root. It starts nothing.
func NewManager(root string, o Options) *Manager {
	m := &Manager{
		root: canonical(root), allow: o.Allow, servers: o.Servers,
		budget: 2500 * time.Millisecond, settle: 300 * time.Millisecond,
		startWait: 3 * time.Second, queryWait: 15 * time.Second, queryBudget: 5 * time.Second,
		langs: map[string]*langServer{},
	}
	if m.servers == nil {
		m.servers = Builtin
	}
	allMu.Lock()
	all = append(all, m)
	allMu.Unlock()
	return m
}

// StopAll stops every language server Kyro started (called on exit).
func StopAll() {
	allMu.Lock()
	ms := append([]*Manager(nil), all...)
	allMu.Unlock()
	var wg sync.WaitGroup
	for _, m := range ms {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.Stop()
		}()
	}
	wg.Wait()
}

// Stop shuts down this manager's servers; it starts no more after this.
func (m *Manager) Stop() {
	allMu.Lock()
	for i, x := range all {
		if x == m {
			all = append(all[:i], all[i+1:]...)
			break
		}
	}
	allMu.Unlock()
	m.mu.Lock()
	m.closed = true
	var cs []*Client
	for _, ls := range m.langs {
		if ls.client != nil {
			cs = append(cs, ls.client)
		}
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range cs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Stop()
		}()
	}
	wg.Wait()
}

func (m *Manager) specFor(path string) *Server {
	ext := strings.ToLower(filepath.Ext(path))
	for i := range m.servers {
		for _, e := range m.servers[i].Exts {
			if e == ext {
				return &m.servers[i]
			}
		}
	}
	return nil
}

func findCommand(cmds [][]string) []string {
	for _, c := range cmds {
		if len(c) == 0 {
			continue
		}
		if p, err := exec.LookPath(c[0]); err == nil {
			return append([]string{p}, c[1:]...)
		}
	}
	return nil
}

// state returns the server entry for spec, looking for its binary once.
// m.mu must be held.
func (m *Manager) state(spec *Server) *langServer {
	ls := m.langs[spec.Name]
	if ls == nil {
		ls = &langServer{spec: spec}
		m.langs[spec.Name] = ls
	}
	if !ls.looked {
		ls.looked = true
		ls.argv = findCommand(spec.Cmds)
	}
	return ls
}

// Available reports whether any known language server is installed.
func (m *Manager) Available() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.servers {
		if m.state(&m.servers[i]).argv != nil {
			return true
		}
	}
	return false
}

// Installed names the languages whose server is installed, each with its
// file extensions and the server, e.g. "Go (.go, gopls)"; "" when none is.
func (m *Manager) Installed() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var langs []string
	for i := range m.servers {
		spec := &m.servers[i]
		ls := m.state(spec)
		if ls.argv == nil {
			continue
		}
		lang := spec.Lang
		if lang == "" {
			lang = spec.Name
		}
		langs = append(langs, fmt.Sprintf("%s (%s, %s)", lang, strings.Join(spec.Exts, ", "), ls.name()))
	}
	switch len(langs) {
	case 0:
		return ""
	case 1:
		return langs[0]
	}
	return strings.Join(langs[:len(langs)-1], ", ") + " and " + langs[len(langs)-1]
}

// Handles reports, without starting anything, whether a server could work
// on path now.
func (m *Manager) Handles(path string) bool {
	spec := m.specFor(path)
	if spec == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || (m.allow != nil && !m.allow()) {
		return false
	}
	ls := m.state(spec)
	if ls.argv == nil {
		return false
	}
	return ls.starts < 2 || ls.starting || (ls.client != nil && ls.client.Alive())
}

// Running lists the language servers running now, by name.
func (m *Manager) Running() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, ls := range m.langs {
		if ls.client != nil && ls.client.Alive() {
			out = append(out, ls.name())
		}
	}
	sort.Strings(out)
	return out
}

// lookup returns the server for path, starting it in the background when it
// has not started yet, or restarting it once when it died.
func (m *Manager) lookup(path string) (*langServer, error) {
	spec := m.specFor(path)
	if spec == nil {
		ext := filepath.Ext(path)
		if ext == "" {
			ext = filepath.Base(path)
		}
		return nil, fmt.Errorf("no language server handles %s files", ext)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errors.New("language servers are stopped")
	}
	if m.allow != nil && !m.allow() {
		return nil, errors.New("language servers only start in a trusted folder")
	}
	ls := m.state(spec)
	if ls.argv == nil {
		return nil, fmt.Errorf("no language server for %s files is installed (Kyro uses %s when it is on PATH); use grep_search and read_file instead, and do not install one", strings.ToLower(filepath.Ext(path)), spec.Name)
	}
	if ls.starting || (ls.client != nil && ls.client.Alive()) {
		return ls, nil
	}
	if ls.client != nil {
		ls.lastMsg = ls.client.lastMessage()
		ls.client = nil
	}
	if ls.starts >= 2 {
		if ls.startErr != nil {
			return nil, fmt.Errorf("%s could not start: %v", ls.name(), ls.startErr)
		}
		msg := fmt.Sprintf("%s stopped working twice and stays off for this session", ls.name())
		if ls.lastMsg != "" {
			msg += ". Its last message: " + ls.lastMsg
		}
		return nil, errors.New(msg)
	}
	ls.starts++
	ls.starting = true
	ls.ready = make(chan struct{})
	go m.start(ls, ls.ready)
	return ls, nil
}

func (m *Manager) start(ls *langServer, ready chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := startClient(ctx, ls.name(), ls.argv, m.root)
	m.mu.Lock()
	closed := m.closed
	if !closed {
		ls.client, ls.startErr = c, err
	}
	ls.starting = false
	m.mu.Unlock()
	if closed && c != nil {
		c.Stop()
	}
	close(ready)
}

// client returns a running server for path, waiting up to wait for one
// that is starting.
func (m *Manager) client(ctx context.Context, path string, wait time.Duration) (*Client, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		ls, err := m.lookup(path)
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		ready := ls.ready
		m.mu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-ready:
			t.Stop()
		case <-t.C:
			return nil, fmt.Errorf("%s is still starting; try again in a moment", ls.name())
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		}
		m.mu.Lock()
		c, serr := ls.client, ls.startErr
		m.mu.Unlock()
		if c != nil && c.Alive() {
			return c, nil
		}
		if serr != nil {
			lastErr = fmt.Errorf("%s could not start: %v", ls.name(), serr)
		} else {
			lastErr = fmt.Errorf("%s stopped", ls.name())
		}
	}
	return nil, lastErr
}

// Warm starts the server for path in the background and opens the file, so
// diagnostics after the next edit come quickly. It never blocks.
func (m *Manager) Warm(path string) {
	path = canonical(path)
	if !m.Handles(path) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c, err := m.client(ctx, path, 30*time.Second)
		if err != nil {
			return
		}
		c.syncFile(path, languageID(path))
	}()
}

// SymbolsNow lists what a file defines, as its server says, when that server
// already runs; it starts none. nil means there is no answer.
func (m *Manager) SymbolsNow(ctx context.Context, path string) []Symbol {
	path = canonical(path)
	spec := m.specFor(path)
	if spec == nil {
		return nil
	}
	m.mu.Lock()
	var c *Client
	if ls := m.langs[spec.Name]; ls != nil && !m.closed && (m.allow == nil || m.allow()) {
		c = ls.client
	}
	m.mu.Unlock()
	if c == nil || !c.Alive() {
		return nil
	}
	if _, err := c.syncFile(path, languageID(path)); err != nil {
		return nil
	}
	syms, err := c.symbols(ctx, path)
	if err != nil {
		return nil
	}
	return syms
}

// Diagnose sends the file's new content to its language server and waits
// briefly for the problems it reports. The summary lists errors and
// warnings for the model; count is how many there are, or -1 when no server
// answered (callers then change nothing).
func (m *Manager) Diagnose(ctx context.Context, path string) (summary string, count int) {
	path = canonical(path)
	if !m.Handles(path) {
		return "", -1
	}
	c, err := m.client(ctx, path, m.startWait)
	if err != nil {
		return "", -1
	}
	since := c.generation()
	changed, err := c.syncFile(path, languageID(path))
	if err != nil {
		return "", -1
	}
	var r diagResult
	if !changed && c.hasDiagnostics(path) {
		r = c.current(path)
	} else {
		r = c.waitDiagnostics(ctx, path, since, m.budget, m.settle)
	}
	if !r.known || (changed && !r.fresh) {
		return "", -1
	}
	rep := report{server: c.name, root: m.root, path: path, file: r.file, others: r.others, limit: 20, lineOf: m.lines(c).get}
	return rep.format()
}

// Query is a question for the lsp tool.
type Query struct {
	Action       string // diagnostics, definition, references, hover, symbols
	Path         string
	Line, Column int    // 1-based; Column counts characters
	Symbol       string // used instead of Line and Column when set
}

// Answer is the reply to a Query.
type Answer struct {
	Text  string
	Count int // problems, locations or symbols found
}

// Query asks the file's language server a question.
func (m *Manager) Query(ctx context.Context, q Query) (Answer, error) {
	path := canonical(q.Path)
	c, err := m.client(ctx, path, m.queryWait)
	if err != nil {
		return Answer{}, err
	}
	since := c.generation()
	changed, err := c.syncFile(path, languageID(path))
	if err != nil {
		return Answer{}, err
	}
	lines := m.lines(c)
	rel := relPath(m.root, path)
	switch q.Action {
	case "diagnostics":
		r := c.current(path)
		if changed || !r.known {
			r = c.waitDiagnostics(ctx, path, since, m.queryBudget, m.settle)
		}
		if !r.known {
			return Answer{Text: fmt.Sprintf("%s has reported nothing for %s yet.", c.name, rel)}, nil
		}
		rep := report{server: c.name, root: m.root, path: path, file: r.file, all: true, limit: 50, lineOf: lines.get}
		text, n := rep.format()
		return Answer{Text: text, Count: n}, nil
	case "symbols":
		syms, err := c.symbols(ctx, path)
		if err != nil {
			return Answer{}, err
		}
		text, n := formatSymbols(rel, syms, 200)
		return Answer{Text: text, Count: n}, nil
	case "definition", "references", "hover":
		pos, where, err := m.position(ctx, c, path, q)
		if err != nil {
			return Answer{}, err
		}
		if q.Action == "hover" {
			h, err := c.hover(ctx, path, pos)
			if err != nil {
				return Answer{}, err
			}
			if h == "" {
				return Answer{Text: "Nothing to show at " + where + "."}, nil
			}
			h, _ = capText(h, 4000)
			return Answer{Text: h, Count: 1}, nil
		}
		var locs []Location
		if q.Action == "definition" {
			locs, err = c.definition(ctx, path, pos)
		} else {
			locs, err = c.references(ctx, path, pos)
		}
		if err != nil {
			return Answer{}, err
		}
		if len(locs) == 0 {
			return Answer{Text: fmt.Sprintf("No %s found at %s.", q.Action, where)}, nil
		}
		text, n := m.formatLocations(locs, lines, q.Action == "references", 50)
		return Answer{Text: text, Count: n}, nil
	}
	return Answer{}, fmt.Errorf("unknown action %q", q.Action)
}

// position finds where a question points: a symbol's declaration in the
// file, the symbol's first appearance, or the given line and column.
func (m *Manager) position(ctx context.Context, c *Client, path string, q Query) (Position, string, error) {
	text, _ := c.text(path)
	lines := strings.Split(text, "\n")
	rel := relPath(m.root, path)
	if sym := strings.TrimSpace(q.Symbol); sym != "" {
		if syms, err := c.symbols(ctx, path); err == nil {
			if s, ok := findSymbol(syms, sym); ok {
				return s.Range.Start, fmt.Sprintf("%s:%d (%s)", rel, s.Range.Start.Line+1, sym), nil
			}
		}
		if l, u16, ok := findWord(lines, sym); ok {
			return Position{Line: l, Character: u16}, fmt.Sprintf("%s:%d (%s)", rel, l+1, sym), nil
		}
		return Position{}, "", fmt.Errorf("%s: %s does not appear in it", rel, sym)
	}
	if q.Line < 1 || q.Line > len(lines) {
		n := len(lines)
		if strings.HasSuffix(text, "\n") {
			n-- // the end of the last line is no line of its own
		}
		return Position{}, "", fmt.Errorf("%s has %d line%s; line %d is outside it", rel, n, plural(n), q.Line)
	}
	line := lines[q.Line-1]
	col := q.Column
	if col < 1 {
		col = 1 + len([]rune(line)) - len([]rune(strings.TrimLeft(line, " \t")))
	}
	return Position{Line: q.Line - 1, Character: utf16Offset(line, col)}, fmt.Sprintf("%s:%d:%d", rel, q.Line, col), nil
}

// findSymbol looks for name in an outline, depth first. "Type.Method" and
// gopls's "(*Type).Method" both match "Method" and "Type.Method".
func findSymbol(syms []Symbol, name string) (Symbol, bool) {
	want := normSymbol(name)
	var walk func(list []Symbol, parent string) (Symbol, bool)
	walk = func(list []Symbol, parent string) (Symbol, bool) {
		for _, s := range list {
			got := normSymbol(s.Name)
			full := got
			if parent != "" && !strings.Contains(got, ".") {
				full = parent + "." + got
			}
			last := full[strings.LastIndexByte(full, '.')+1:]
			if full == want || (!strings.Contains(want, ".") && last == want) {
				return s, true
			}
			if f, ok := walk(s.Children, full); ok {
				return f, true
			}
		}
		return Symbol{}, false
	}
	return walk(syms, "")
}

func normSymbol(s string) string {
	return strings.NewReplacer("(", "", ")", "", "*", "", " ", "").Replace(strings.TrimSpace(s))
}

// findWord finds the first whole-word appearance of name (the part after
// the last dot) and returns its 0-based line and UTF-16 offset.
func findWord(lines []string, name string) (int, int, bool) {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		return 0, 0, false
	}
	for li, line := range lines {
		from := 0
		for {
			i := strings.Index(line[from:], name)
			if i < 0 {
				break
			}
			i += from
			end := i + len(name)
			if (i == 0 || !identByte(line[i-1])) && (end >= len(line) || !identByte(line[end])) {
				return li, utf16Len(line[:i]), true
			}
			from = i + 1
		}
	}
	return 0, 0, false
}

func identByte(b byte) bool {
	return b == '_' || b == '$' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}
