package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// serverBin is the test server from testdata/mcpserver, built once.
var serverBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kyro-mcp-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	serverBin = filepath.Join(dir, "mcpserver")
	if runtime.GOOS == "windows" {
		serverBin += ".exe"
	}
	gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(gobin); err != nil {
		gobin = "go"
	}
	if out, err := exec.Command(gobin, "build", "-o", serverBin, "./testdata/mcpserver").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building the test server: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// syncBuffer is a goroutine-safe stderr sink.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newStdio(t *testing.T, args ...string) (*Client, *syncBuffer) {
	t.Helper()
	logBuf := &syncBuffer{}
	c := NewStdio(StdioOptions{Command: serverBin, Args: args, Env: []string{"MCP_TEST_VALUE=from-settings"}, Stderr: logBuf})
	t.Cleanup(func() { c.Close(context.Background()) })
	return c, logBuf
}

func TestStdioToolsAndCalls(t *testing.T) {
	c, logBuf := newStdio(t)
	if err := c.Initialize(ctx(t)); err != nil {
		t.Fatal(err)
	}
	tools, err := c.ListTools(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 10 {
		t.Fatalf("got %d tools across two pages, want 10", len(tools))
	}
	byName := map[string]Tool{}
	for _, tl := range tools {
		byName[tl.Name] = tl
	}
	if !byName["echo"].ReadOnly() || byName["echo"].Destructive() {
		t.Fatalf("echo annotations: %+v", byName["echo"].Annotations)
	}
	if byName["wipe"].ReadOnly() || !byName["wipe"].Destructive() {
		t.Fatalf("wipe annotations: %+v", byName["wipe"].Annotations)
	}
	if byName["fail"].ReadOnly() || byName["fail"].Destructive() {
		t.Fatal("a tool without annotations must be neither read-only nor destructive")
	}

	res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "hello over stdio"})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) != 1 || res.Content[0].Text != "hello over stdio" {
		t.Fatalf("echo = %+v", res)
	}

	res, err = c.CallTool(ctx(t), "picture", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 2 || res.Content[1].Type != "image" || res.Content[1].MimeType != "image/png" || res.Content[1].Data == "" {
		t.Fatalf("picture = %+v", res)
	}

	res, err = c.CallTool(ctx(t), "fail", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || res.Content[0].Text != "it broke" {
		t.Fatalf("fail = %+v", res)
	}

	_, err = c.CallTool(ctx(t), "nosuch", nil)
	var re *RPCError
	if !errors.As(err, &re) || re.Code != -32602 || !strings.Contains(re.Message, "unknown tool") {
		t.Fatalf("want RPCError -32602, got %v", err)
	}

	res, err = c.CallTool(ctx(t), "env", nil)
	if err != nil || res.Content[0].Text != "from-settings" {
		t.Fatalf("env = %+v, %v", res, err)
	}

	// The ping the server sent during echo was answered.
	res, err = c.CallTool(ctx(t), "pings", nil)
	if err != nil || res.Content[0].Text != "1" {
		t.Fatalf("pings answered = %+v, %v", res, err)
	}

	if !strings.Contains(logBuf.String(), "mcpserver: started") {
		t.Fatalf("stderr not captured: %q", logBuf.String())
	}
}

func TestStdioConcurrentCalls(t *testing.T) {
	c, _ := newStdio(t)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": i})
			if err != nil {
				errs <- err
				return
			}
			if res.Content[0].Text != fmt.Sprint(i) {
				errs <- fmt.Errorf("call %d got %q", i, res.Content[0].Text)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestStdioCancelledCall(t *testing.T) {
	c, logBuf := newStdio(t)
	if err := c.Initialize(ctx(t)); err != nil {
		t.Fatal(err)
	}
	cx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := c.CallTool(cx, "slow", map[string]any{"ms": 5000})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	// The server was told, and the client still works.
	res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "still here"})
	if err != nil || res.Content[0].Text != "still here" {
		t.Fatalf("after cancel: %+v, %v", res, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(logBuf.String(), "cancelled") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(logBuf.String(), "cancelled") {
		t.Fatalf("server not told about the cancel: %q", logBuf.String())
	}
}

func TestStdioCrashRestarts(t *testing.T) {
	c, logBuf := newStdio(t)
	_, err := c.CallTool(ctx(t), "crash", nil)
	if err == nil || !errors.Is(err, ErrServerStopped) {
		t.Fatalf("want a stopped-server error, got %v", err)
	}
	if !strings.Contains(err.Error(), "crashing now") || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("error should carry the exit status and stderr: %v", err)
	}
	// The next call starts the server again.
	res, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "back"})
	if err != nil || res.Content[0].Text != "back" {
		t.Fatalf("after crash: %+v, %v", res, err)
	}
	if n := strings.Count(logBuf.String(), "mcpserver: started"); n != 2 {
		t.Fatalf("server started %d times, want 2", n)
	}
}

func TestStdioStartFailures(t *testing.T) {
	c, _ := newStdio(t, "--fail-init")
	err := c.Initialize(ctx(t))
	if err == nil || !strings.Contains(err.Error(), "bad configuration") {
		t.Fatalf("want the server's stderr in the error, got %v", err)
	}

	missing := NewStdio(StdioOptions{Command: filepath.Join(t.TempDir(), "no-such-server")})
	if err := missing.Initialize(ctx(t)); err == nil || !strings.Contains(err.Error(), "cannot start") {
		t.Fatalf("missing command: %v", err)
	}

	hang, _ := newStdio(t, "--hang")
	cx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := hang.Initialize(cx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hanging server: %v", err)
	}
}

func TestStdioCloseStopsProcess(t *testing.T) {
	c, logBuf := newStdio(t)
	if err := c.Initialize(ctx(t)); err != nil {
		t.Fatal(err)
	}
	p := c.stdio.running()
	if p == nil {
		t.Fatal("no running process after initialize")
	}
	start := time.Now()
	c.Close(context.Background())
	select {
	case <-p.done:
	default:
		t.Fatal("process still running after Close")
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("closing stdin should be enough; took %s", time.Since(start))
	}
	if !strings.Contains(logBuf.String(), "stdin closed") {
		t.Fatalf("server did not see stdin close: %q", logBuf.String())
	}
	// A closed client stays closed: a later call fails at once and starts
	// no process that nothing would stop.
	if _, err := c.CallTool(ctx(t), "echo", map[string]any{"text": "hi"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("a call after Close: %v, want ErrClosed", err)
	}
	if _, err := c.ListTools(ctx(t)); !errors.Is(err, ErrClosed) {
		t.Fatalf("a list after Close: %v, want ErrClosed", err)
	}
	if c.stdio.running() != nil {
		t.Fatal("a call after Close started the server again")
	}
}

func TestStdioCommandLineInOneString(t *testing.T) {
	if strings.ContainsAny(serverBin, " \t") {
		t.Skip("temp path has spaces")
	}
	c := NewStdio(StdioOptions{Command: serverBin + " --unused-flag"})
	defer c.Close(context.Background())
	if _, err := c.ListTools(ctx(t)); err != nil {
		t.Fatal(err)
	}
}
