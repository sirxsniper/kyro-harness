package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
)

// The lsp tool names the languages whose server is installed, so the model
// does not ask it about the others.
func TestLSPToolNamesTheInstalledLanguages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for gopls")
	}
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "gopls"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv("PATH", bin)
	m := lsp.NewManager(t.TempDir(), lsp.Options{})
	defer m.Stop()
	a := New(Config{Root: t.TempDir(), LSP: m}, &recUI{})
	tool, ok := a.reg.Get("lsp")
	if !ok {
		t.Fatal("gopls is installed: the lsp tool is offered")
	}
	d := tool.Description()
	if !strings.Contains(d, "Ask the language server about Go (.go, gopls) files only:") || strings.Contains(d, "Python") || !strings.Contains(d, "edit and write_file already list a changed file's problems") {
		t.Fatalf("description: %q", d)
	}
}
