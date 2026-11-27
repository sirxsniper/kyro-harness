package lsp

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakePath puts scripts named names on an empty PATH: those servers count as
// installed, and no other.
func fakePath(t *testing.T, names ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts stand in for the servers")
	}
	bin := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

// Only the languages whose server is on PATH are named, and a file of
// another language is answered with what to use instead.
func TestInstalledNamesOnlyTheServersOnPath(t *testing.T) {
	fakePath(t, "gopls")
	root := t.TempDir()
	m := NewManager(root, Options{})
	defer m.Stop()
	if got := m.Installed(); got != "Go (.go, gopls)" {
		t.Fatalf("installed: %q", got)
	}
	p := filepath.Join(root, "a.py")
	writeFile(t, p, "x = 1\n")
	_, err := m.Query(context.Background(), Query{Action: "diagnostics", Path: p})
	if err == nil || !strings.HasSuffix(err.Error(), "(Kyro uses pyright when it is on PATH); use grep_search and read_file instead, and do not install one") {
		t.Fatalf("a .py file with no Python server: %v", err)
	}
}

func TestInstalledListsEachLanguageOnce(t *testing.T) {
	fakePath(t, "gopls", "pylsp", "clangd")
	m := NewManager(t.TempDir(), Options{})
	defer m.Stop()
	want := "Go (.go, gopls), Python (.py, pylsp) and C and C++ (.c, .h, .cpp, .hpp, .cc, .cxx, .hh, clangd)"
	if got := m.Installed(); got != want {
		t.Fatalf("installed:\n got %q\nwant %q", got, want)
	}
	fakePath(t)
	none := NewManager(t.TempDir(), Options{})
	defer none.Stop()
	if got := none.Installed(); got != "" {
		t.Fatalf("nothing installed: %q", got)
	}
}
