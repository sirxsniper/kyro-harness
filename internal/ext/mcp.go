package ext

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/mcp"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/picture"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

const (
	connectTimeout = 10 * time.Second // per server, at start
	callTimeout    = 10 * time.Minute // one tool call
	maxImageBytes  = 8 << 20
	maxDescription = 1500
)

// Server states shown by /mcp.
const (
	StateConnecting = "connecting"
	StateConnected  = "connected"
	StateFailed     = "failed"
	StateOff        = "off"
)

// ServerStatus is one MCP server as /mcp shows it.
type ServerStatus struct {
	Name      string
	Source    string // "user", "project" or "plugin <name>"
	Transport string // "stdio" or "http"
	Target    string // the command line or the URL
	State     string
	Tools     []string // registered tool names
	Err       string
	Log       string // where a stdio server's stderr goes
	Took      time.Duration
}

type server struct {
	status  ServerStatus
	key     string // its settings, to see on a reload whether they changed
	wanted  bool   // named again by the reload going on
	dropped bool   // stopped by a reload while still connecting
	client  *mcp.Client
	tools   []tools.Tool
	log     *os.File
	done    chan struct{} // closed when the connection attempt has finished
}

// MCP connects the user's MCP servers and offers their tools.
type MCP struct {
	root    string
	logDir  string
	timeout time.Duration // per connection

	mu      sync.Mutex
	servers []*server
	byName  map[string]*server
	taken   map[string]bool // registered tool names
	handed  map[string]bool // tool names already given to the agent
	notices []string        // failures not yet reported
	closed  bool

	reloading bool
	report    ReloadReport
	clashSaid map[string]bool // same-name clashes already reported
}

// ReloadReport is what a reload changed among the servers.
type ReloadReport struct {
	Started, Restarted, Stopped []string
	ToolsGone                   []string // tool names to take out of the model's list
}

// NewMCP makes a manager; stdio servers run in root and log their stderr to
// logDir/mcp-<name>.log.
func NewMCP(root, logDir string) *MCP {
	return &MCP{root: root, logDir: logDir, timeout: connectTimeout, byName: map[string]*server{}, taken: map[string]bool{}, handed: map[string]bool{}}
}

// Start connects the given servers in the background, all at once, each
// with its own 10 second limit. A name that was already started is kept as
// it is, so the user's own server wins over a project's or a plugin's server
// of the same name and calling Start again is harmless.
func (m *MCP) Start(servers map[string]config.MCPServer, source string) {
	if m == nil {
		return
	}
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		cfg := servers[name]
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return
		}
		key := settingsKey(cfg)
		restarted := false
		if prev, ok := m.byName[name]; ok {
			if m.reloading && !prev.wanted {
				// Not named yet in this reload: kept if nothing changed,
				// else started again with its new settings.
				if prev.status.Source == source && prev.key == key && prev.status.State != StateFailed {
					prev.wanted = true
					m.mu.Unlock()
					continue
				}
				m.stopLocked(prev)
				restarted = true
			} else {
				if prev.status.Source != source && (m.clashSaid == nil || !m.clashSaid[name+"\x00"+source]) {
					if m.clashSaid == nil {
						m.clashSaid = map[string]bool{}
					}
					m.clashSaid[name+"\x00"+source] = true
					m.notices = append(m.notices, fmt.Sprintf("The MCP server %q from %s has the same name as the one from %s, which is used.", name, sourceName(source), sourceName(prev.status.Source)))
				}
				m.mu.Unlock()
				continue
			}
		}
		if m.reloading {
			if restarted {
				m.report.Restarted = append(m.report.Restarted, name)
			} else {
				m.report.Started = append(m.report.Started, name)
			}
		}
		s := &server{status: ServerStatus{Name: name, Source: source, State: StateConnecting}, key: key, wanted: true, done: make(chan struct{})}
		describe(s, cfg)
		m.servers = append(m.servers, s)
		m.byName[name] = s
		m.mu.Unlock()

		switch {
		case !cfg.IsEnabled():
			m.finish(s, StateOff, "", nil)
		case strings.TrimSpace(cfg.Command) == "" && strings.TrimSpace(cfg.URL) == "":
			m.finish(s, StateFailed, "needs a command or a url in its settings", nil)
		default:
			go m.connect(s, cfg)
		}
	}
}

// BeginReload starts a reload: the Start calls that follow name the servers
// wanted now, and EndReload stops the rest.
func (m *MCP) BeginReload() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloading, m.report = true, ReloadReport{}
	for _, s := range m.servers {
		s.wanted = false
	}
}

// EndReload stops the servers no Start named since BeginReload and reports
// what changed.
func (m *MCP) EndReload() ReloadReport {
	if m == nil {
		return ReloadReport{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range append([]*server(nil), m.servers...) {
		if !s.wanted {
			m.stopLocked(s)
			m.report.Stopped = append(m.report.Stopped, s.status.Name)
		}
	}
	m.reloading = false
	return m.report
}

// stopLocked takes a server out and closes it (m.mu held). Its tool names
// are freed and reported, so the model's list loses them and a restarted
// server gets the same names again.
func (m *MCP) stopLocked(s *server) {
	for i, x := range m.servers {
		if x == s {
			m.servers = append(m.servers[:i:i], m.servers[i+1:]...)
			break
		}
	}
	delete(m.byName, s.status.Name)
	for _, n := range s.status.Tools {
		delete(m.taken, n)
		delete(m.handed, n)
		m.report.ToolsGone = append(m.report.ToolsGone, n)
	}
	select {
	case <-s.done:
	default:
		s.dropped = true // still connecting: finish closes it
		return
	}
	go func() {
		if s.client != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			s.client.Close(ctx)
			cancel()
		}
		if s.log != nil {
			s.log.Close()
		}
	}()
}

// settingsKey is a server's settings as one string, to compare.
func settingsKey(cfg config.MCPServer) string {
	b, _ := json.Marshal(cfg)
	return string(b)
}

// sourceName says where a server's settings came from.
func sourceName(source string) string {
	switch source {
	case "user":
		return "your settings"
	case "project":
		return "the project's settings"
	}
	return source // "plugin <name>"
}

// describe fills the transport and target of a server's status.
func describe(s *server, cfg config.MCPServer) {
	if strings.TrimSpace(cfg.Command) != "" {
		s.status.Transport = "stdio"
		s.status.Target = strings.TrimSpace(cfg.Command + " " + strings.Join(cfg.Args, " "))
	} else {
		s.status.Transport = "http"
		s.status.Target = cfg.URL
	}
}

func (m *MCP) connect(s *server, cfg config.MCPServer) {
	start := time.Now()
	if strings.TrimSpace(cfg.Command) != "" {
		opts := mcp.StdioOptions{Command: expand(cfg.Command), Dir: m.root}
		for _, a := range cfg.Args {
			opts.Args = append(opts.Args, expand(a))
		}
		for k, v := range cfg.Env {
			opts.Env = append(opts.Env, k+"="+expand(v))
		}
		if m.logDir != "" && os.MkdirAll(m.logDir, 0o700) == nil {
			path := filepath.Join(m.logDir, "mcp-"+sanitise(s.status.Name)+".log")
			if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
				m.mu.Lock()
				s.log = f
				s.status.Log = path
				m.mu.Unlock()
				opts.Stderr = f
			}
		}
		s.client = mcp.NewStdio(opts)
	} else {
		headers := map[string]string{}
		for k, v := range cfg.Headers {
			headers[k] = expand(v)
		}
		s.client = mcp.NewHTTP(expand(cfg.URL), headers, &http.Client{})
	}

	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	list, err := s.client.ListTools(ctx)
	if err != nil {
		msg := err.Error()
		if ctx.Err() != nil {
			msg = fmt.Sprintf("no answer within %d seconds", int(m.timeout.Seconds()))
		}
		s.client.Close(context.Background())
		m.finish(s, StateFailed, cleanErr(msg), nil)
		return
	}
	m.mu.Lock()
	var ts []tools.Tool
	for _, t := range list {
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		name := ToolName(s.status.Name, t.Name, m.taken)
		m.taken[name] = true
		ts = append(ts, newTool(name, s.status.Name, s.client, t))
	}
	s.status.Took = time.Since(start)
	m.mu.Unlock()
	m.finish(s, StateConnected, "", ts)
}

// finish records the end of a connection attempt.
func (m *MCP) finish(s *server, state, errText string, ts []tools.Tool) {
	m.mu.Lock()
	s.status.State = state
	s.status.Err = errText
	s.tools = ts
	for _, t := range ts {
		s.status.Tools = append(s.status.Tools, t.Name())
	}
	if state == StateFailed && !s.dropped {
		m.notices = append(m.notices, fmt.Sprintf("MCP server %q is not available: %s", s.status.Name, errText))
	}
	if s.dropped { // a reload stopped it while it connected: its names are free
		for _, n := range s.status.Tools {
			delete(m.taken, n)
		}
	}
	closed := m.closed || s.dropped
	m.mu.Unlock()
	close(s.done)
	if closed { // Close ran while this server was still connecting
		if s.client != nil {
			s.client.Close(context.Background())
		}
		if s.log != nil {
			s.log.Close()
		}
	}
}

// WaitAll waits until every connection begun so far has finished.
func (m *MCP) WaitAll(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	var waits []chan struct{}
	for _, s := range m.servers {
		waits = append(waits, s.done)
	}
	m.mu.Unlock()
	for _, w := range waits {
		select {
		case <-w:
		case <-ctx.Done():
			return
		}
	}
}

// Wait waits for the connections begun so far and returns the tools not
// handed out before, in a stable order.
func (m *MCP) Wait(ctx context.Context) []tools.Tool {
	if m == nil {
		return nil
	}
	m.WaitAll(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []tools.Tool
	for _, s := range m.servers {
		for _, t := range s.tools {
			if !m.handed[t.Name()] {
				m.handed[t.Name()] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// AddNotice queues a problem to report with the servers' own, such as a
// project settings file (which may hold servers) that cannot be read.
func (m *MCP) AddNotice(text string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notices = append(m.notices, text)
}

// TakeNotices returns the failures not reported yet.
func (m *MCP) TakeNotices() []string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.notices
	m.notices = nil
	return n
}

// Status lists the servers in the order they were started.
func (m *MCP) Status() []ServerStatus {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ServerStatus, 0, len(m.servers))
	for _, s := range m.servers {
		st := s.status
		st.Tools = append([]string(nil), s.status.Tools...)
		out = append(out, st)
	}
	return out
}

// Connected is how many servers are connected.
func (m *MCP) Connected() int {
	n := 0
	for _, s := range m.Status() {
		if s.State == StateConnected {
			n++
		}
	}
	return n
}

// Close stops every server (child processes included), in parallel.
func (m *MCP) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	servers := append([]*server(nil), m.servers...)
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range servers {
		select {
		case <-s.done:
		default:
			continue // still connecting: finish() closes it
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.client != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				s.client.Close(ctx)
				cancel()
			}
			if s.log != nil {
				s.log.Close()
			}
		}()
	}
	wg.Wait()
}

// cleanErr drops the protocol prefixes from a connection error.
func cleanErr(msg string) string {
	for _, p := range []string{"mcp: ", "initialize: ", "tools/list: "} {
		msg = strings.TrimPrefix(msg, p)
	}
	return msg
}

var reVar = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// expand replaces ${NAME} with the environment variable NAME, so keys can
// stay out of settings files.
func expand(s string) string {
	return reVar.ReplaceAllStringFunc(s, func(v string) string {
		return os.Getenv(v[2 : len(v)-1])
	})
}

// ---- the tool wrapper -------------------------------------------------------

// mcpTool is one tool of an MCP server, registered as <server>__<tool>.
type mcpTool struct {
	name, desc string
	schema     map[string]any
	declared   map[string]any // the server's own input schema
	server     string
	remote     string
	client     *mcp.Client
	cat        permission.Category
}

func newTool(name, server string, c *mcp.Client, t mcp.Tool) *mcpTool {
	desc := strings.TrimSpace(t.Description)
	if desc == "" {
		desc = strings.TrimSpace(t.Title)
	}
	if desc == "" {
		desc = fmt.Sprintf("The %s tool of the %s MCP server.", t.Name, server)
	}
	desc = cut(desc, maxDescription)
	mt := &mcpTool{name: name, desc: desc, schema: CleanSchema(t.InputSchema), declared: t.InputSchema, server: server, remote: t.Name, client: c}
	switch {
	case t.ReadOnly():
		mt.cat = permission.CatRead
	case t.Destructive():
		mt.cat = permission.CatDelete
	}
	return mt
}

func (t *mcpTool) Name() string           { return t.name }
func (t *mcpTool) Description() string    { return t.desc }
func (t *mcpTool) Schema() map[string]any { return t.schema }

// CheckSchema is what a call's arguments are checked against: the cleaned
// schema with the server's own properties, whose types and null CleanSchema
// makes plain for the wire.
func (t *mcpTool) CheckSchema() map[string]any {
	props, ok := t.declared["properties"].(map[string]any)
	if !ok {
		return t.schema
	}
	out := maps.Clone(t.schema)
	out["properties"] = props
	return out
}

// Category is how the permission checker treats the tool ("" = an outside
// tool that said nothing about itself).
func (t *mcpTool) Category() permission.Category { return t.cat }

func (t *mcpTool) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := t.client.CallTool(ctx, t.remote, args)
	if err != nil {
		return tools.Result{Content: fmt.Sprintf("The %s MCP server could not run %s: %s", t.server, t.remote, strings.TrimPrefix(err.Error(), "mcp: ")), IsError: true}
	}
	return convert(t.name, res)
}

// convert turns a tool result into text for the model and pictures.
func convert(name string, res *mcp.CallResult) tools.Result {
	var texts []string
	var imgs []tools.Image
	for _, c := range res.Content {
		switch c.Type {
		case "image":
			data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(c.Data))
			switch {
			case err != nil || len(data) == 0:
				texts = append(texts, "[an image that could not be read]")
			case len(data) > maxImageBytes:
				texts = append(texts, fmt.Sprintf("[an image of %d MB, too large to show]", len(data)>>20))
			default:
				mime := c.MimeType
				if mime == "" {
					mime = http.DetectContentType(data)
				}
				note := fmt.Sprintf("image %d from %s", len(imgs)+1, name)
				data, scaled := picture.Fit(mime, data) // the copy sent, and kept in the history
				if scaled != "" {
					note += ", " + scaled
				}
				imgs = append(imgs, tools.Image{MIME: mime, Data: data, Note: note})
			}
		case "audio":
			texts = append(texts, fmt.Sprintf("[audio (%s) not shown]", c.MimeType))
		case "resource":
			if c.Text != "" {
				texts = append(texts, c.Text)
			} else if c.Data != "" {
				texts = append(texts, fmt.Sprintf("[binary content (%s) not shown]", c.MimeType))
			}
		default:
			if c.Text != "" {
				texts = append(texts, c.Text)
			}
		}
	}
	content := strings.Join(texts, "\n")
	if content == "" && len(imgs) > 0 {
		content = fmt.Sprintf("[%d image(s), attached below]", len(imgs))
	}
	if content == "" {
		content = "(no output)"
	}
	disp := firstLine(content, 80)
	if len(imgs) > 0 {
		disp += fmt.Sprintf(" · %d image(s)", len(imgs))
	}
	return tools.Result{Content: content, Display: disp, Images: imgs, IsError: res.IsError}
}

// cut shortens s to at most n bytes on a character boundary, adding "...".
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "..."
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return cut(s, n)
}
