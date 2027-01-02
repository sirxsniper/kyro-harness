package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// writeTimeout is how long a write to a server may block before the server is
// treated as hung and stopped.
const writeTimeout = 5 * time.Second

// maxDocument is the largest file sent to a server; bigger ones are skipped.
const maxDocument = 4 << 20

// Client talks to one running language server.
type Client struct {
	name string
	root string
	cmd  *exec.Cmd
	in   *os.File
	wmu  sync.Mutex

	syncMu sync.Mutex // keeps document versions in order

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan *message
	docs    map[string]*document
	diags   map[string]*fileDiags
	gen     uint64        // counts diagnostics notifications
	lastAt  time.Time     // when the last one arrived
	notify  chan struct{} // closed and replaced on every diagnostics notification
	caps    capabilities
	err     error // why the server stopped

	done   chan struct{} // closed when the server's output ends
	exited chan struct{} // closed when the process is gone
	stderr *tailBuffer
}

type document struct {
	version int
	text    string
}

type fileDiags struct {
	list []Diagnostic
	gen  uint64
}

type capabilities struct {
	save       bool
	saveText   bool
	definition bool
	references bool
	hover      bool
	symbols    bool
}

// startClient starts a server and completes the initialize handshake.
func startClient(ctx context.Context, name string, argv []string, root string) (*Client, error) {
	c := &Client{
		name: name, root: root,
		pending: map[int64]chan *message{}, docs: map[string]*document{}, diags: map[string]*fileDiags{},
		notify: make(chan struct{}), done: make(chan struct{}), exited: make(chan struct{}),
		stderr: &tailBuffer{max: 4096},
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = root
	cmd.Stderr = c.stderr
	setProcGroup(cmd)
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = inR
	out, err := cmd.StdoutPipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	inR.Close()
	c.cmd, c.in = cmd, inW
	go c.readLoop(bufio.NewReaderSize(out, 64<<10))

	var res struct {
		Capabilities struct {
			TextDocumentSync       json.RawMessage `json:"textDocumentSync"`
			DefinitionProvider     json.RawMessage `json:"definitionProvider"`
			ReferencesProvider     json.RawMessage `json:"referencesProvider"`
			HoverProvider          json.RawMessage `json:"hoverProvider"`
			DocumentSymbolProvider json.RawMessage `json:"documentSymbolProvider"`
		} `json:"capabilities"`
	}
	if err := c.call(ctx, "initialize", initializeParams(root), &res); err != nil {
		c.kill()
		return nil, c.startError(err)
	}
	caps := res.Capabilities
	c.caps = capabilities{
		definition: provided(caps.DefinitionProvider),
		references: provided(caps.ReferencesProvider),
		hover:      provided(caps.HoverProvider),
		symbols:    provided(caps.DocumentSymbolProvider),
	}
	c.caps.save, c.caps.saveText = saveOptions(caps.TextDocumentSync)
	if err := c.notifyServer("initialized", map[string]any{}); err != nil {
		c.kill()
		return nil, c.startError(err)
	}
	return c, nil
}

func (c *Client) startError(err error) error {
	if msg := c.lastMessage(); msg != "" {
		return fmt.Errorf("%v: %s", err, msg)
	}
	return err
}

// lastMessage is the last line the server printed on stderr.
func (c *Client) lastMessage() string {
	msg := strings.TrimSpace(c.stderr.String())
	if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
		msg = msg[i+1:]
	}
	return firstLineOf(msg, 200)
}

func initializeParams(root string) map[string]any {
	return map[string]any{
		"processId":  os.Getpid(),
		"clientInfo": map[string]any{"name": "kyro"},
		"rootUri":    PathToURI(root),
		"rootPath":   root,
		"workspaceFolders": []map[string]any{
			{"uri": PathToURI(root), "name": filepath.Base(root)},
		},
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-16"}},
			"workspace": map[string]any{
				"configuration":    true,
				"workspaceFolders": true,
			},
			"textDocument": map[string]any{
				"synchronization":    map[string]any{"didSave": true},
				"publishDiagnostics": map[string]any{"versionSupport": true},
				"definition":         map[string]any{"linkSupport": true},
				"references":         map[string]any{},
				"hover":              map[string]any{"contentFormat": []string{"plaintext", "markdown"}},
				"documentSymbol":     map[string]any{"hierarchicalDocumentSymbolSupport": true},
			},
			"window": map[string]any{"workDoneProgress": false},
		},
	}
}

// provided reads a "...Provider" capability: true or an options object.
func provided(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "false" && s != "null"
}

// saveOptions reads textDocumentSync.save.
func saveOptions(raw json.RawMessage) (save, includeText bool) {
	var o struct {
		Save json.RawMessage `json:"save"`
	}
	if json.Unmarshal(raw, &o) != nil || !provided(o.Save) {
		return false, false
	}
	var so struct {
		IncludeText bool `json:"includeText"`
	}
	json.Unmarshal(o.Save, &so)
	return true, so.IncludeText
}

// ---- reading -------------------------------------------------------------------------

func (c *Client) readLoop(r *bufio.Reader) {
	var err error
	for {
		var b []byte
		b, err = readMessage(r)
		if err != nil {
			break
		}
		var m message
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		hasID := len(m.ID) > 0 && string(m.ID) != "null"
		switch {
		case m.Method != "" && hasID:
			go c.answer(&m)
		case m.Method != "":
			c.handleNotification(&m)
		case hasID:
			id, perr := strconv.ParseInt(string(m.ID), 10, 64)
			if perr != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if ch != nil {
				ch <- &m
			}
		}
	}
	c.mu.Lock()
	if c.err == nil {
		c.err = errors.New("stopped")
	}
	c.mu.Unlock()
	close(c.done)
	c.cmd.Wait()
	close(c.exited)
}

// answer replies to a request from the server.
func (c *Client) answer(m *message) {
	result := json.RawMessage("null")
	switch m.Method {
	case "workspace/configuration":
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		json.Unmarshal(m.Params, &p)
		nulls := make([]any, len(p.Items))
		result, _ = json.Marshal(nulls)
	case "workspace/workspaceFolders":
		result, _ = json.Marshal([]map[string]string{{"uri": PathToURI(c.root), "name": filepath.Base(c.root)}})
	case "workspace/applyEdit":
		result = json.RawMessage(`{"applied":false,"failureReason":"this client does not apply edits"}`)
	}
	c.write(reply{JSONRPC: "2.0", ID: m.ID, Result: result})
}

func (c *Client) handleNotification(m *message) {
	if m.Method != "textDocument/publishDiagnostics" {
		return
	}
	var p publishParams
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	path := canonical(URIToPath(p.URI))
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.docs[path]; d != nil && p.Version != nil && *p.Version < d.version {
		return // for an older version of the text
	}
	c.gen++
	c.lastAt = time.Now()
	c.diags[path] = &fileDiags{list: p.Diagnostics, gen: c.gen}
	close(c.notify)
	c.notify = make(chan struct{})
}

// ---- writing -------------------------------------------------------------------------

func (c *Client) write(v any) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	select {
	case <-c.done:
		return c.stoppedErr()
	default:
	}
	c.in.SetWriteDeadline(time.Now().Add(writeTimeout))
	if err := writeMessage(c.in, v); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			c.fail(errors.New("stopped answering"))
		}
		return err
	}
	return nil
}

func (c *Client) notifyServer(method string, params any) error {
	m := message{JSONRPC: "2.0", Method: method}
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		m.Params = b
	}
	return c.write(m)
}

// call sends a request and waits for its answer.
func (c *Client) call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		// No time left: the request is not sent. Sent, its answer could
		// come before the wait below, which then took the answer or the
		// context's end by chance.
		return err
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan *message, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	drop := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	m := message{JSONRPC: "2.0", ID: json.RawMessage(strconv.FormatInt(id, 10)), Method: method}
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			drop()
			return err
		}
		m.Params = b
	}
	if err := c.write(m); err != nil {
		drop()
		return err
	}
	select {
	case r := <-ch:
		if r.Error != nil {
			return r.Error
		}
		if result != nil && len(r.Result) > 0 {
			if raw, ok := result.(*json.RawMessage); ok {
				*raw = r.Result
				return nil
			}
			return json.Unmarshal(r.Result, result)
		}
		return nil
	case <-ctx.Done():
		drop()
		c.notifyServer("$/cancelRequest", map[string]any{"id": id})
		return ctx.Err()
	case <-c.done:
		drop()
		return c.stoppedErr()
	}
}

// ---- state -----------------------------------------------------------------------------

// Alive reports whether the server is still running.
func (c *Client) Alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *Client) stoppedErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return fmt.Errorf("%s %w", c.name, c.err)
	}
	return fmt.Errorf("%s stopped", c.name)
}

// fail records why the server is unusable and stops it.
func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
	c.kill()
}

func (c *Client) kill() {
	c.in.Close()
	killGroup(c.cmd)
}

// Stop shuts the server down politely, then firmly.
func (c *Client) Stop() {
	if c.Alive() {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		if c.call(ctx, "shutdown", nil, nil) == nil {
			c.notifyServer("exit", nil)
		}
		cancel()
	}
	c.in.Close()
	select {
	case <-c.exited:
		return
	case <-time.After(time.Second):
	}
	killGroup(c.cmd)
	select {
	case <-c.exited:
	case <-time.After(3 * time.Second):
	}
}

// ---- documents and diagnostics ------------------------------------------------------------

// generation returns the diagnostics counter, to wait for news after it.
func (c *Client) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// syncFile makes the server's copy of path match the file on disk: didOpen
// the first time, didChange (full text) and didSave after that. The file is
// read under the lock, so the server always ends with the newest content. It
// reports whether anything was sent.
func (c *Client) syncFile(path, langID string) (bool, error) {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if len(b) > maxDocument {
		return false, fmt.Errorf("%s is too large to send to %s (%d MB)", filepath.Base(path), c.name, len(b)>>20)
	}
	text := string(b)
	uri := PathToURI(path)
	c.mu.Lock()
	d := c.docs[path]
	if d != nil && d.text == text {
		c.mu.Unlock()
		return false, nil
	}
	opened := d == nil
	if opened {
		d = &document{version: 1, text: text}
		c.docs[path] = d
	} else {
		d.version++
		d.text = text
	}
	version := d.version
	save, saveText := c.caps.save, c.caps.saveText
	c.mu.Unlock()
	if opened {
		return true, c.notifyServer("textDocument/didOpen", map[string]any{
			"textDocument": textDocumentItem{URI: uri, LanguageID: langID, Version: version, Text: text},
		})
	}
	if err := c.notifyServer("textDocument/didChange", map[string]any{
		"textDocument":   versionedDocID{URI: uri, Version: version},
		"contentChanges": []map[string]string{{"text": text}},
	}); err != nil {
		return true, err
	}
	if save {
		p := map[string]any{"textDocument": docID{URI: uri}}
		if saveText {
			p["text"] = text
		}
		return true, c.notifyServer("textDocument/didSave", p)
	}
	return true, nil
}

// hasDiagnostics reports whether the server ever published for path.
func (c *Client) hasDiagnostics(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.diags[path] != nil
}

// diagResult is what came back after a change.
type diagResult struct {
	file   []Diagnostic
	known  bool                    // the server published for the file at some point
	fresh  bool                    // ...and did so after the change
	others map[string][]Diagnostic // other files it published for after the change
}

// current returns what is known for path now, without waiting.
func (c *Client) current(path string) diagResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fd := c.diags[path]; fd != nil {
		return diagResult{file: fd.list, known: true}
	}
	return diagResult{}
}

// waitDiagnostics waits until the server has published for path after
// generation since and then stayed quiet for settle, or until budget runs out.
func (c *Client) waitDiagnostics(ctx context.Context, path string, since uint64, budget, settle time.Duration) diagResult {
	deadline := time.NewTimer(budget)
	defer deadline.Stop()
	quiet := time.NewTimer(time.Hour)
	defer quiet.Stop()
loop:
	for {
		c.mu.Lock()
		ch := c.notify
		fd := c.diags[path]
		last := c.lastAt
		c.mu.Unlock()
		if fd != nil && fd.gen > since {
			left := settle - time.Since(last)
			if left <= 0 {
				break
			}
			quiet.Reset(left)
		}
		select {
		case <-ch:
		case <-quiet.C:
		case <-deadline.C:
			break loop
		case <-ctx.Done():
			break loop
		case <-c.done:
			break loop
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var r diagResult
	if fd := c.diags[path]; fd != nil {
		r.file, r.known, r.fresh = fd.list, true, fd.gen > since
	}
	for p, fd := range c.diags {
		if p != path && fd.gen > since && len(fd.list) > 0 {
			if r.others == nil {
				r.others = map[string][]Diagnostic{}
			}
			r.others[p] = fd.list
		}
	}
	return r
}

// text returns the text the server has for path, if it is open.
func (c *Client) text(path string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.docs[path]; d != nil {
		return d.text, true
	}
	return "", false
}

func (c *Client) definition(ctx context.Context, path string, pos Position) ([]Location, error) {
	if !c.caps.definition {
		return nil, fmt.Errorf("%s does not answer definition questions", c.name)
	}
	var raw json.RawMessage
	if err := c.call(ctx, "textDocument/definition", posParams{docID{PathToURI(path)}, pos}, &raw); err != nil {
		return nil, err
	}
	return parseLocations(raw)
}

func (c *Client) references(ctx context.Context, path string, pos Position) ([]Location, error) {
	if !c.caps.references {
		return nil, fmt.Errorf("%s does not answer references questions", c.name)
	}
	p := map[string]any{
		"textDocument": docID{PathToURI(path)},
		"position":     pos,
		"context":      map[string]bool{"includeDeclaration": true},
	}
	var raw json.RawMessage
	if err := c.call(ctx, "textDocument/references", p, &raw); err != nil {
		return nil, err
	}
	return parseLocations(raw)
}

func (c *Client) hover(ctx context.Context, path string, pos Position) (string, error) {
	if !c.caps.hover {
		return "", fmt.Errorf("%s does not answer hover questions", c.name)
	}
	var raw json.RawMessage
	if err := c.call(ctx, "textDocument/hover", posParams{docID{PathToURI(path)}, pos}, &raw); err != nil {
		return "", err
	}
	return parseHover(raw), nil
}

func (c *Client) symbols(ctx context.Context, path string) ([]Symbol, error) {
	if !c.caps.symbols {
		return nil, fmt.Errorf("%s does not list symbols", c.name)
	}
	var raw json.RawMessage
	if err := c.call(ctx, "textDocument/documentSymbol", map[string]any{"textDocument": docID{PathToURI(path)}}, &raw); err != nil {
		return nil, err
	}
	return parseSymbols(raw)
}

// ---- helpers ------------------------------------------------------------------------------

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

func firstLineOf(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}

// canonical resolves symbolic links so paths from the server and from Kyro
// compare equal.
func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	// A file that does not exist yet: resolve its folder.
	if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(r, filepath.Base(p))
	}
	return filepath.Clean(p)
}
