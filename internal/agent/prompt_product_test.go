package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// TestPromptNamesTheApp: Kyro Code's prompt says what it always said;
// Kyro Desktop's names its app and its own home folder.
func TestPromptNamesTheApp(t *testing.T) {
	defer product.Set(product.KyroCode)
	t.Setenv("KYRO_DESKTOP_HOME", t.TempDir())
	root := t.TempDir()
	code := SystemPrompt(root, "bash", "", "", "", "")
	if !strings.Contains(code, "You are Kyro, a coding agent in the user's terminal.") || !strings.Contains(code, "~/.kyro/KYRO.md") || !strings.Contains(code, "under ~/.kyro/:") {
		t.Fatal("Kyro Code's prompt changed")
	}
	product.Set(product.KyroDesktop)
	desk := SystemPrompt(root, "bash", "", "", "", "")
	home := os.Getenv("KYRO_DESKTOP_HOME")
	if strings.Contains(desk, "terminal. You do") || strings.Contains(desk, "~/.kyro") || !strings.Contains(desk, "in the Kyro Desktop app on the user's computer") ||
		!strings.Contains(desk, home+string(os.PathSeparator)+"KYRO.md") {
		t.Fatalf("Kyro Desktop's prompt: %.400s", desk)
	}
	// The user's own words are never changed.
	desk = SystemPrompt(root, "bash", "", "", "my notes mention ~/.kyro/x", "")
	if !strings.Contains(desk, "my notes mention ~/.kyro/x") {
		t.Fatal("the user's instructions were changed")
	}
}
