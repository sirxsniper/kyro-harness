package lsp

import (
	"context"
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
