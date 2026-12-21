package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A variable set right after a cd into a folder that exists is known after
// the chain's ';', as it is when set as a statement of its own.
func TestAssignAfterCdIntoAFolderThatExists(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "notes")
	scratch := filepath.Join(home, ".kyro", "tmp", "notes-1", "scratch")
	for _, d := range []string{root, scratch} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch, KyroHome: filepath.Join(home, ".kyro")}
	r := func(s string) string { return strings.ReplaceAll(s, "ROOT", filepath.ToSlash(root)) }
	allowed(t, c,
		r(`cd ROOT && d="$KYRO_TMP/dash"; mkdir -p "$d" && export NOTES_FILE="$d/n.json" && printf '[]' > "$NOTES_FILE"`),
		r(`cd ROOT && d="$KYRO_TMP/dash2"; mkdir -p "$d"; rm -rf "$d"`),
		r(`cd ROOT && a=x && d="$KYRO_TMP/w"; rm -rf "$d"`),
	)
	notAllowed(t, c,
		r(`cd ROOT/missing && d="$KYRO_TMP/x"; rm -rf "$d/../.."`),
		r(`cd /nonexistent-folder-kyro && d="$KYRO_TMP/x"; rm -rf "$d"/../../../../code`),
		r(`cd "$X" && d="$KYRO_TMP/x"; rm -rf "$d"/../../../../code`),
		r(`false && d="$KYRO_TMP/x"; rm -rf "$d"/../../../../code`),
		r(`cd ROOT && d=$(pwd); rm -rf "$d"`),
		r(`cd ROOT && d="$KYRO_TMP/x"; d=/; rm -rf "$d"`),
	)
}
