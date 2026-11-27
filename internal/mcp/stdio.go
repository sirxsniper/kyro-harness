package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The stdio transport runs the server as a child process and exchanges
// newline-delimited JSON-RPC messages over its stdin and stdout. Whatever the
// server writes to stderr goes to the writer given in StdioOptions.

// ErrServerStopped is matched (errors.Is) by every error that comes from the
// child process not running.
var ErrServerStopped = errors.New("the server process is not running")

// errNotRunning marks a request that was never sent because the process had
// already stopped, so it is safe to start the server again and retry.
var errNotRunning = errors.New("not running")

// stoppedError says why the process stopped; it matches ErrServerStopped,
// and errNotRunning when nothing was sent.
type stoppedError struct {
	msg     string
	notSent bool
}

func (e *stoppedError) Error() string { return e.msg }
func (e *stoppedError) Is(target error) bool {
	return target == ErrServerStopped || (e.notSent && target == errNotRunning)
}

// StdioOptions describe a local server started as a child process.
type StdioOptions struct {
	Command string
	Args    []string
	Env     []string  // extra KEY=VALUE pairs on top of this process's environment
	Dir     string    // working folder ("" = the current one)
	Stderr  io.Writer // where the server's stderr goes (nil = only kept for error messages)
}

// NewStdio returns a client for a server started as a child process. The
// process starts on first use (Initialize) and stops on Close.
func NewStdio(o StdioOptions) *Client {
	return &Client{stdio: &stdioTransport{opts: o}}
}

type stdioTransport struct {
	opts   StdioOptions
	nextID atomic.Int64

	mu     sync.Mutex
	proc   *stdioProc
	closed bool // close ran: no process is started again
}

type rpcReply struct {
	result json.RawMessage
	err    error
}

type stdioProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	tail  *tailBuffer

	wmu sync.Mutex // one message written at a time

	pmu     sync.Mutex
	pending map[int64]chan rpcReply

	done    chan struct{} // closed when the process has exited
	exitErr error         // why it ended; set before done closes
	closing atomic.Bool
}

// start launches a fresh process, stopping any earlier one.
func (t *stdioTransport) start() (*stdioProc, error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, ErrClosed
	}
	old := t.proc
	t.proc = nil
	t.mu.Unlock()
	if old != nil {
		old.stop()
	}

	name, args := t.opts.Command, t.opts.Args
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("mcp: no command given")
	}
	if len(args) == 0 && strings.ContainsAny(strings.TrimSpace(name), " \t") {
		if _, err := exec.LookPath(name); err != nil {
			f := strings.Fields(name)
			name, args = f[0], f[1:]
		}
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = t.opts.Dir
	cmd.Env = append(os.Environ(), t.opts.Env...)
	setProcGroup(cmd)
	tail := &tailBuffer{max: 4 << 10}
	if t.opts.Stderr != nil {
		cmd.Stderr = io.MultiWriter(t.opts.Stderr, tail)
	} else {
		cmd.Stderr = tail
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("mcp: cannot start %s: %w", name, err)
	}
	p := &stdioProc{cmd: cmd, stdin: stdin, tail: tail, pending: map[int64]chan rpcReply{}, done: make(chan struct{})}
	go p.readLoop(stdout)

	t.mu.Lock()
	if t.closed { // close ran while the process started
		t.mu.Unlock()
		p.stop()
		return nil, ErrClosed
	}
	t.proc = p
	t.mu.Unlock()
	return p, nil
}

// running returns the live process, or nil.
func (t *stdioTransport) running() *stdioProc {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.proc == nil {
		return nil
	}
	select {
	case <-t.proc.done:
		return nil
	default:
		return t.proc
	}
}

// request sends one request and waits for its reply. "initialize" starts a
// fresh process; every other method needs one already running.
func (t *stdioTransport) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var p *stdioProc
	if method == "initialize" {
		var err error
		if p, err = t.start(); err != nil {
			return nil, err
		}
	} else if p = t.running(); p == nil {
		return nil, fmt.Errorf("mcp: %s: %w", method, &stoppedError{msg: "the server process is not running", notSent: true})
	}

	id := t.nextID.Add(1)
	ch := make(chan rpcReply, 1)
	p.pmu.Lock()
	p.pending[id] = ch
	p.pmu.Unlock()
	defer func() {
		p.pmu.Lock()
		delete(p.pending, id)
		p.pmu.Unlock()
	}()

	if err := p.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, fmt.Errorf("mcp: %s: %w", method, p.stoppedErr(err))
	}
	got := func(r rpcReply) (json.RawMessage, error) {
		if errors.Is(r.err, ErrServerStopped) {
			return nil, fmt.Errorf("mcp: %s: %w", method, p.stoppedErr(nil))
		}
		if r.err != nil {
			return nil, r.err
		}
		return r.result, nil
	}
	select {
	case r := <-ch:
		return got(r)
	case <-p.done:
		select {
		case r := <-ch:
			return got(r)
		default:
		}
		return nil, fmt.Errorf("mcp: %s: %w", method, p.stoppedErr(nil))
	case <-ctx.Done():
		_ = p.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled",
			"params": map[string]any{"requestId": id, "reason": "cancelled by the client"}})
		return nil, fmt.Errorf("mcp: %s: %w", method, ctx.Err())
	}
}

// notify sends a notification to the running process.
func (t *stdioTransport) notify(method string, params any) error {
	p := t.running()
	if p == nil {
		return fmt.Errorf("mcp: %s: %w", method, &stoppedError{msg: "the server process is not running"})
	}
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	if err := p.write(msg); err != nil {
		return fmt.Errorf("mcp: %s: %w", method, p.stoppedErr(err))
	}
	return nil
}

// close stops the process: stdin is closed first so a well-behaved server
// exits by itself, then it is asked to stop, then killed.
func (t *stdioTransport) close() {
	t.mu.Lock()
	p := t.proc
	t.proc, t.closed = nil, true
	t.mu.Unlock()
	if p != nil {
		p.stop()
	}
}

func (p *stdioProc) write(msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	p.wmu.Lock()
	defer p.wmu.Unlock()
	_, err = p.stdin.Write(append(b, '\n'))
	return err
}

func (p *stdioProc) stop() {
	if !p.closing.CompareAndSwap(false, true) {
		<-p.done
		return
	}
	p.stdin.Close()
	select {
	case <-p.done:
		return
	case <-time.After(2 * time.Second):
	}
	terminate(p.cmd)
	select {
	case <-p.done:
		return
	case <-time.After(2 * time.Second):
	}
	kill(p.cmd)
	<-p.done
}

// stoppedErr explains why the process is gone, with the end of its stderr.
func (p *stdioProc) stoppedErr(writeErr error) error {
	select {
	case <-p.done:
	case <-time.After(500 * time.Millisecond):
		if writeErr != nil {
			return writeErr
		}
		return &stoppedError{msg: "the server process is not answering"}
	}
	msg := "the server process stopped"
	if p.exitErr != nil {
		msg += " (" + p.exitErr.Error() + ")"
	}
	if t := p.tail.lastLines(3); t != "" {
		msg += ": " + t
	}
	return &stoppedError{msg: msg}
}

func (p *stdioProc) readLoop(stdout io.Reader) {
	br := bufio.NewReaderSize(stdout, 64<<10)
	var readErr error
	for {
		line, err := readLine(br, maxResponseBody)
		if len(line) > 0 {
			p.dispatch(line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
				kill(p.cmd)
			}
			break
		}
	}
	werr := p.cmd.Wait()
	switch {
	case readErr != nil:
		p.exitErr = readErr
	case werr != nil && !p.closing.Load():
		p.exitErr = werr
	}
	p.pmu.Lock()
	for id, ch := range p.pending {
		delete(p.pending, id)
		select {
		case ch <- rpcReply{err: ErrServerStopped}:
		default:
		}
	}
	p.pmu.Unlock()
	close(p.done)
}

// readLine reads one line, refusing lines longer than limit.
func readLine(br *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := br.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > limit {
			return nil, fmt.Errorf("the server sent a message larger than %d MB", limit>>20)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		return line, err
	}
}

// dispatch handles one line from the server: replies go to their waiting
// request, server requests get an answer, notifications and stray output
// are ignored.
func (p *stdioProc) dispatch(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || (line[0] != '{' && line[0] != '[') {
		return
	}
	var msgs []rpcMessage
	if line[0] == '[' {
		if json.Unmarshal(line, &msgs) != nil {
			return
		}
	} else {
		var m rpcMessage
		if json.Unmarshal(line, &m) != nil {
			return
		}
		msgs = []rpcMessage{m}
	}
	for _, m := range msgs {
		hasID := len(m.ID) > 0 && string(m.ID) != "null"
		if m.Method != "" {
			if hasID {
				p.answer(m)
			}
			continue
		}
		if !hasID {
			continue
		}
		id, err := strconv.ParseInt(strings.Trim(string(m.ID), `"`), 10, 64)
		if err != nil {
			continue
		}
		p.pmu.Lock()
		ch := p.pending[id]
		delete(p.pending, id)
		p.pmu.Unlock()
		if ch == nil {
			continue
		}
		var r rpcReply
		switch {
		case m.Error != nil:
			r.err = &RPCError{Code: m.Error.Code, Message: m.Error.Message, Data: m.Error.Data}
		case len(m.Result) == 0:
			r.result = json.RawMessage("null")
		default:
			r.result = m.Result
		}
		ch <- r
	}
}

// answer replies to a request from the server: ping gets an empty result,
// roots/list an empty list, anything else "method not found".
func (p *stdioProc) answer(m rpcMessage) {
	reply := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	switch m.Method {
	case "ping":
		reply["result"] = map[string]any{}
	case "roots/list":
		reply["result"] = map[string]any{"roots": []any{}}
	default:
		reply["error"] = map[string]any{"code": -32601, "message": "method not supported by this client: " + m.Method}
	}
	go func() { _ = p.write(reply) }()
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.max:]...)
	}
	return len(p), nil
}

// lastLines returns up to n of the last non-empty lines, joined with " · ".
func (b *tailBuffer) lastLines(n int) string {
	b.mu.Lock()
	s := string(b.buf)
	b.mu.Unlock()
	var out []string
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			if len(l) > 200 {
				l = l[:200] + "..."
			}
			out = append([]string{l}, out...)
		}
	}
	return strings.Join(out, " · ")
}
