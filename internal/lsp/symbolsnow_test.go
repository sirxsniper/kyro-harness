package lsp

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// SymbolsNow asks a server that already runs, and starts none.
func TestSymbolsNowStartsNoServer(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "type Box\nfunc helper\n")
	ctx := context.Background()
	if syms := m.SymbolsNow(ctx, p); syms != nil || len(m.Running()) != 0 {
		t.Fatalf("no server runs yet: %v, running %v", syms, m.Running())
	}
	m.Diagnose(ctx, p)
	syms := m.SymbolsNow(ctx, p)
	found := map[string]bool{}
	for _, s := range syms {
		found[s.Name] = true
	}
	if !found["Box"] || !found["helper"] {
		t.Fatalf("the running server answers: %+v", syms)
	}
	other := filepath.Join(root, "a.unknown")
	writeFile(t, other, "x")
	if syms := m.SymbolsNow(ctx, other); syms != nil {
		t.Fatalf("no server knows this file: %+v", syms)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if syms := m.SymbolsNow(stopped, p); syms != nil {
		t.Fatalf("no time, no answer: %+v", syms)
	}
}

// A request with no time left is never sent. Sent, the fake server's
// answer could come before the wait for it, and the answer or the
// context's end was taken by chance: the last check above failed so on
// CI's Linux runner.
func TestCallWithNoTimeLeftSendsNothing(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := &Client{name: "fake", in: w, pending: map[int64]chan *message{}, done: make(chan struct{})}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := c.call(ctx, "textDocument/documentSymbol", map[string]any{"textDocument": docID{PathToURI("a.fk")}}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("a call with no time left: %v", err)
	}
	w.Close()
	if b, _ := io.ReadAll(r); len(b) != 0 {
		t.Fatalf("a call with no time left was sent: %q", b)
	}
	if len(c.pending) != 0 {
		t.Fatalf("a call with no time left still waits for an answer: %v", c.pending)
	}
}
