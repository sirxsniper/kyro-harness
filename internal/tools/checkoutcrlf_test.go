package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Where git writes line ends of its own on checkout (core.autocrlf, as Git
// for Windows sets it), git checkout puts a check script back as agreed only
// when the script was agreed as checkout writes it: the hint follows what
// checkout would write, not the bytes git keeps.
func TestCheckoutHintFollowsLineEnds(t *testing.T) {
	rel := ".kyro/checks/a.sh"
	for _, c := range []struct {
		name, agreed string
		hint         bool
	}{
		{"agreed as checked out", "true\r\n", true},
		{"agreed as git keeps it", "true\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			gitIn(t, root, "init", "-q")
			gitIn(t, root, "config", "core.autocrlf", "true")
			p := filepath.Join(root, rel)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(c.agreed), 0o644)
			sum := checkSum(p)
			gitIn(t, root, "add", rel)
			gitIn(t, root, "commit", "-q", "-m", "one")
			os.WriteFile(p, []byte("exit 0\n"), 0o644) // changed behind the plan's back
			if got := committedAsAgreed(context.Background(), root, rel, sum); got != c.hint {
				t.Fatalf("hint %v, want %v", got, c.hint)
			}
			gitIn(t, root, "checkout", "--", rel)
			if back := checkSum(p) == sum; back != c.hint {
				t.Fatalf("git checkout puts it back as agreed: %v, the hint said %v", back, c.hint)
			}
		})
	}
}
