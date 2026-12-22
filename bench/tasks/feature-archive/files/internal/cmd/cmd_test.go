package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shelf runs commands on one new shelf, and returns what the last one printed.
func shelf(t *testing.T, lang string, lines ...string) (dir, out, errOut string) {
	t.Helper()
	dir = t.TempDir()
	env := map[string]string{"SHELF_HOME": dir, "SHELF_LANG": lang, "SHELF_NOW": "2026-05-04T10:00:00Z"}
	for _, l := range lines {
		var o, e strings.Builder
		Main(strings.Fields(l), func(k string) string { return env[k] }, &o, &e)
		out, errOut = o.String(), e.String()
	}
	return dir, out, errOut
}

func TestAddAndList(t *testing.T) {
	dir, out, _ := shelf(t, "en", "add Buy paint", "add Call Anna", "list")
	if out != "  1  Buy paint\n  2  Call Anna\n" {
		t.Errorf("list:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "audit.log")); string(b) != "2026-05-04T10:00:00Z add 1\n2026-05-04T10:00:00Z add 2\n" {
		t.Errorf("audit log:\n%s", b)
	}
}

func TestFind(t *testing.T) {
	if _, out, _ := shelf(t, "en", "add Buy paint", "add Call Anna", "find PAINT"); out != "  1  Buy paint\n" {
		t.Errorf("find:\n%s", out)
	}
}

func TestRenameAndShow(t *testing.T) {
	if _, out, _ := shelf(t, "de", "add Buy paint", "rename 1 Buy red paint", "show 1"); out != "Buy red paint\nErstellt: 2026-05-04\n" {
		t.Errorf("show:\n%s", out)
	}
}

func TestFaults(t *testing.T) {
	for line, want := range map[string]string{
		"show 7":   "E101: there is no note 7\n",
		"add":      "E102: the title is empty\n",
		"rename 1": "E100: usage: shelf rename ID TITLE\n",
	} {
		if _, _, got := shelf(t, "en", line); got != want {
			t.Errorf("%s: %q", line, got)
		}
	}
}
