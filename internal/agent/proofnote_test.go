package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A desktop program's change is never proven by a picture of its window
// alone, and the ask for it speaks of its window and a test of its logic,
// not of a browser.
func TestWindowProofAsksForItsLogic(t *testing.T) {
	old := tools.WindowShotsWork
	tools.WindowShotsWork = func() bool { return true }
	t.Cleanup(func() { tools.WindowShotsWork = old })
	root := t.TempDir()
	app := filepath.Join(root, "counter.py")
	os.WriteFile(app, []byte("import tkinter as tk\nroot = tk.Tk()\nroot.mainloop()\n"), 0o644)
	st := tools.NewState()
	st.MarkChange(app, tools.ChangeOf(root, app, nil, []byte("import tkinter as tk\nroot = tk.Tk()\nroot.mainloop()\n"), true))
	st.AddPicture(tools.Pic{Place: "window \"counter\"", W: 300, H: 200, Window: true})
	st.ReviewPictures("", "seen: the count; wrong: none; missing: none")
	if st.PicturedOnly() {
		t.Fatal("a window's picture alone proves nothing of its buttons")
	}
	n := proveNote(st, root, false)
	if strings.Contains(n, "browser") || !strings.Contains(n, "test those by calling what they call") || !strings.Contains(n, "curl -fsS localhost:$KYRO_PORT/") {
		t.Fatalf("the ask: %s", n)
	}
}
