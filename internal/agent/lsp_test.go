package agent

import (
	"os"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
)

func hasTool(a *Agent, name string) bool {
	_, ok := a.reg.Get(name)
	return ok
}

func TestLSPToolOnlyWithAnInstalledServer(t *testing.T) {
	a := New(Config{Root: t.TempDir()}, &recUI{})
	if hasTool(a, "lsp") || a.env.Diagnose != nil || a.LanguageServers() != nil {
		t.Fatal("no manager: no lsp tool and no hooks")
	}
	missing := lsp.NewManager(t.TempDir(), lsp.Options{Servers: []lsp.Server{{Name: "none", Exts: []string{".x"}, Cmds: [][]string{{"kyro-no-such-server"}}}}})
	defer missing.Stop()
	if a = New(Config{Root: t.TempDir(), LSP: missing}, &recUI{}); hasTool(a, "lsp") {
		t.Fatal("nothing installed: no lsp tool")
	}
	// Any existing program counts as installed; it is never started here.
	present := lsp.NewManager(t.TempDir(), lsp.Options{Servers: []lsp.Server{{Name: "some", Exts: []string{".x"}, Cmds: [][]string{{os.Args[0]}}}}})
	defer present.Stop()
	a = New(Config{Root: t.TempDir(), LSP: present}, &recUI{})
	if !hasTool(a, "lsp") || a.env.Diagnose == nil || a.env.Warm == nil || a.env.Code == nil {
		t.Fatal("installed server: lsp tool and hooks expected")
	}
	if len(a.LanguageServers()) != 0 {
		t.Fatal("nothing has started yet")
	}
	if !subagentTools["lsp"] {
		t.Fatal("subagents may ask the language server")
	}
}

func TestSummariseLSP(t *testing.T) {
	for want, args := range map[string]map[string]any{
		"hover main.go:12:5":                  {"action": "hover", "file_path": "main.go", "line": float64(12), "column": float64(5)},
		"references internal/a.go Server.Run": {"action": "references", "file_path": "internal/a.go", "symbol": "Server.Run", "line": float64(3)},
		"symbols main.go":                     {"action": "symbols", "file_path": "main.go"},
	} {
		if got := Summarise("lsp", args); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}
