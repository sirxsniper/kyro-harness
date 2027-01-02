package ext

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/mcp"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/picture"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// CallIDMeta is the _meta key of a tools/call that carries the model's
// call id.
const CallIDMeta = "kyro/call_id"

const (
	connectTimeout = 10 * time.Second // per server, at start
	callTimeout    = 10 * time.Minute // one tool call, unless the server's timeout_s says otherwise
	maxImageBytes  = 8 << 20
	maxDescription = 1500
	logTailBytes   = 8 << 10 // how much of a log's end LogTail reads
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
	Target    string // the command line or the URL, secrets masked
	State     string
	Tools     []string // registered tool names
	Err       string
	Log       string // where a stdio server's stderr goes
	Took      time.Duration

	SignedIn    bool // the user has signed in to it
	NeedsSignIn bool // it refused Kyro, and a sign-in may help
}

type server struct {
	status  ServerStatus
	cfg     config.MCPServer // what it was started with, to connect it again
	key     string           // its saved settings, to see on a reload whether they changed
	wanted  bool             // named again by the reload going on
	dropped bool             // stopped by a reload while still connecting
	client  *mcp.Client
	auth    *mcpauth.Transport // the sign-in of a server at an address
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
				m.report.ToolsGone = append(m.report.ToolsGone, m.stopLocked(prev)...)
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
		s := newServer(name, source, key, cfg)
		m.servers = append(m.servers, s)
		m.byName[name] = s
		m.mu.Unlock()
		m.begin(s)
	}
}

func newServer(name, source, key string, cfg config.MCPServer) *server {
	s := &server{status: ServerStatus{Name: name, Source: source, State: StateConnecting}, cfg: cfg, key: key, wanted: true, done: make(chan struct{})}
	describe(s, cfg)
	return s
}

// begin connects a server in the background; one that is off, or has
// nothing to connect to, is finished at once.
func (m *MCP) begin(s *server) {
	switch {
	case !s.cfg.IsEnabled():
		m.finish(s, StateOff, "", nil)
	case strings.TrimSpace(s.cfg.Command) == "" && strings.TrimSpace(s.cfg.URL) == "":
		m.finish(s, StateFailed, "needs a command or a url in its settings", nil)
	default:
		go m.connect(s, s.cfg)
	}
}

// Reconnect stops a server and connects it again in the background. gone is
// its tools, to take out of the model's list as a reload does; they come
// back under the same names with the next Wait.
func (m *MCP) Reconnect(name string) (gone []string, err error) {
	return m.again(name, func(s *server) error {
		if !s.cfg.IsEnabled() {
			return fmt.Errorf("the MCP server %s is off: turn it on to connect it", name)
		}
		return nil
	})
}

// SetOn turns a server on or off. saved says the choice is in the user's
// settings too; otherwise it lasts while Kyro runs, a reload included, until
// the server's settings change.
func (m *MCP) SetOn(name string, on, saved bool) (gone []string, err error) {
	return m.again(name, func(s *server) error {
		if on == s.cfg.IsEnabled() {
			return fmt.Errorf("the MCP server %s is already %s", name, map[bool]string{true: "on", false: "off"}[on])
		}
		s.cfg.Enabled = nil
		if !on {
			s.cfg.Enabled = &on
		}
		if saved {
			s.key = settingsKey(s.cfg)
		}
		return nil
	})
}

// again stops a server and begins it afresh in its place, with what change
// made of its settings; an error from change leaves it running.
func (m *MCP) again(name string, change func(*server) error) ([]string, error) {
	if m == nil {
		return nil, fmt.Errorf("no MCP server called %s", name)
	}
	m.mu.Lock()
	old := m.byName[name]
	if old == nil || m.closed {
		m.mu.Unlock()
		return nil, fmt.Errorf("no MCP server called %s", name)
	}
	next := newServer(name, old.status.Source, old.key, old.cfg)
	if err := change(next); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	at := slices.Index(m.servers, old)
	gone := m.stopLocked(old)
	m.servers = slices.Insert(m.servers, at, next)
	m.byName[name] = next
	m.mu.Unlock()
	m.begin(next)
	return gone, nil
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
			m.report.ToolsGone = append(m.report.ToolsGone, m.stopLocked(s)...)
			m.report.Stopped = append(m.report.Stopped, s.status.Name)
		}
	}
	m.reloading = false
	return m.report
}

// stopLocked takes a server out and closes it (m.mu held). Its tool names
// are freed and returned, so the model's list loses them and a restarted
// server gets the same names again.
func (m *MCP) stopLocked(s *server) (gone []string) {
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
		gone = append(gone, n)
	}
	select {
	case <-s.done:
	default:
		s.dropped = true // still connecting: finish closes it
		return gone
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
	return gone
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

// describe fills the transport and target of a server's status, any secret
// in them masked.
func describe(s *server, cfg config.MCPServer) {
	s.status.Transport, s.status.Target = Transport(cfg), Target(cfg)
}

// Transport is how Kyro talks to a server: "stdio" or "http".
func Transport(cfg config.MCPServer) string {
	if strings.TrimSpace(cfg.Command) != "" {
		return "stdio"
	}
	return "http"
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
		at := authServer(s.status.Name, cfg)
		s.auth = mcpauth.NewTransport(at)
		s.client = mcp.NewHTTP(at.URL, at.Headers, &http.Client{Transport: s.auth})
	}

	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	list, err := s.client.ListTools(ctx)
	why, needs := denied(s.status.Name, cfg, s.auth, err)
	if s.auth != nil {
		signedIn := s.auth.SignedIn()
		m.mu.Lock()
		s.status.SignedIn, s.status.NeedsSignIn = signedIn, needs
		m.mu.Unlock()
	}
	if err != nil {
		msg := err.Error()
		if ctx.Err() != nil {
			msg = fmt.Sprintf("no answer within %d seconds", int(m.timeout.Seconds()))
		}
		msg = cmp.Or(why, msg)
		s.client.Close(context.Background())
		m.finish(s, StateFailed, serverHider(cfg)(cleanErr(msg)), nil)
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
		nt := newTool(name, s.status.Name, s.client, t)
		nt.refused = func(err error) string { return m.refused(s, err) }
		if cfg.TimeoutS >= 1 && cfg.TimeoutS <= 3600 {
			nt.timeout = CallTimeout(cfg) // else the 10 minutes every call has
		}
		ts = append(ts, nt)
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

// LogTail is the last n lines a stdio server wrote to its stderr since it
// was started, its secrets hidden; "" when there are none.
func (m *MCP) LogTail(name string, n int) string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	s := m.byName[name]
	var path string
	var cfg config.MCPServer
	if s != nil {
		path, cfg = s.status.Log, s.cfg
	}
	m.mu.Unlock()
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > logTailBytes {
		f.Seek(-logTailBytes, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, logTailBytes))
	var lines []string
	for _, l := range strings.Split(serverHider(cfg)(string(b)), "\n") {
		if l = strings.TrimRight(l, " \t"); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(len(lines)-n, 0):], "\n")
}

// WhyFailed says why a server failed and, apart from it, the last n lines
// it wrote.
func (m *MCP) WhyFailed(name string, n int) (why, log string) {
	for _, st := range m.Status() {
		if st.Name == name {
			why, log = st.Err, m.LogTail(name, n)
		}
	}
	// The error of a server that stopped ends with the same lines.
	if head, _, ok := strings.Cut(why, "): "); ok && log != "" && strings.HasPrefix(why, "the server process stopped (") {
		why = head + ")"
	}
	return why, log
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

// CallTimeout is how long one call of a server's tools may take: its
// timeout_s, 1 to 3600 seconds, else 10 minutes.
func CallTimeout(cfg config.MCPServer) time.Duration {
	if cfg.TimeoutS >= 1 && cfg.TimeoutS <= 3600 {
		return time.Duration(cfg.TimeoutS) * time.Second
	}
	return callTimeout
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
	refused    func(error) string // what the user can do about a missing sign-in; "" for other errors
	timeout    time.Duration      // how long one call may take (0: callTimeout)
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
	limit := t.timeout
	if limit <= 0 {
		limit = callTimeout
	}
	var meta map[string]any
	if id := tools.CallID(ctx); id != "" {
		// The model's call id, so a server that asks the user about the
		// call can say which of the calls it is.
		meta = map[string]any{CallIDMeta: id}
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := t.client.CallToolMeta(ctx, t.remote, args, meta)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		why := fmt.Sprintf("The %s MCP server did not answer %s within %d seconds", t.server, t.remote, int(limit.Seconds()))
		if t.timeout > 0 {
			why += " (its timeout_s)"
		}
		return tools.Result{Content: why + ".", IsError: true}
	}
	if err != nil {
		why := strings.TrimPrefix(err.Error(), "mcp: ")
		if t.refused != nil {
			why = cmp.Or(t.refused(err), why)
		}
		return tools.Result{Content: fmt.Sprintf("The %s MCP server could not run %s: %s", t.server, t.remote, why), IsError: true}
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
