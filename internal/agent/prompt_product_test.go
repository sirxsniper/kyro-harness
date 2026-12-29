package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// TestPromptNamesTheApp: Kyro Code's prompt says what it always said;
// Kyro Desktop's names its app and its own home folder.
func TestPromptNamesTheApp(t *testing.T) {
	defer product.Set(product.KyroCode)
	t.Setenv("KYRO_DESKTOP_HOME", t.TempDir())
	t.Setenv("KYRO_HOME", "") // ~/.kyro, as most users have it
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

// TestPromptNamesAMovedHome: Kyro Code with $KYRO_HOME elsewhere names
// that folder where its prompt says ~/.kyro, so a rule for every project
// goes in the KYRO.md Kyro reads (the RC live run's M4b: the model wrote
// the rule to ~/.kyro/KYRO.md, which Kyro did not read, and a later run's
// model wrote the owner's real one). ~/.kyro itself, by $KYRO_HOME or
// not, gives the prompt as it always was, byte for byte.
func TestPromptNamesAMovedHome(t *testing.T) {
	defer product.Set(product.KyroCode)
	product.Set(product.KyroCode)
	root := t.TempDir()
	user, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no user folder")
	}
	t.Setenv("KYRO_HOME", "")
	plain := SystemPrompt(root, "bash", "", "", "", "")
	if !strings.Contains(plain, "the user's for every project ~/.kyro/KYRO.md;") || !strings.Contains(plain, "(~/.kyro/KYRO.md for every project)") {
		t.Fatal("Kyro Code's prompt changed")
	}
	t.Setenv("KYRO_HOME", filepath.Join(user, ".kyro"))
	if got := SystemPrompt(root, "bash", "", "", "", ""); got != plain {
		t.Fatal("$KYRO_HOME set to ~/.kyro changed the prompt")
	}

	// A folder outside the user's (the prompt only names it).
	home := "/srv/kyro home"
	if runtime.GOOS == "windows" {
		home = `Z:\srv\kyro home`
	}
	t.Setenv("KYRO_HOME", home)
	moved := SystemPrompt(root, "bash", "", "", "", "")
	want := filepath.ToSlash(home) + "/KYRO.md"
	if strings.Contains(moved, "~/.kyro") || !strings.Contains(moved, "the user's for every project "+want+";") ||
		!strings.Contains(moved, "("+want+" for every project)") || !strings.Contains(moved, "or under "+filepath.ToSlash(home)+"/:") {
		t.Fatalf("the prompt with $KYRO_HOME=%s: %.2000s", home, moved)
	}
	if again := SystemPrompt(root, "bash", "", "", "", ""); again != moved {
		t.Fatal("the same home gave another prompt")
	}
	// Under the user's folder: ~/ and the rest.
	t.Setenv("KYRO_HOME", filepath.Join(user, ".kyro-work"))
	if got := SystemPrompt(root, "bash", "", "", "", ""); !strings.Contains(got, "the user's for every project ~/.kyro-work/KYRO.md;") {
		t.Fatalf("a home under the user's folder: %.2000s", got)
	}
}
