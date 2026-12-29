package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Found on this computer (and Kyro Desktop's Found on this computer) lists the
// other Kyro app once, under its own name, never this app under the
// other's; and Kyro Desktop sharing with Kyro Code never offers the shared
// plugins it loads already as imports (Kyro Code's own skills folder is
// still offered).
func TestImportFromThisPCListsOtherAppOnce(t *testing.T) {
	code, desk, user := t.TempDir(), t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(code, "settings.json"), "{}") // Kyro Code is on this computer
	t.Setenv("KYRO_HOME", code)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	t.Setenv("USERPROFILE", user) // no other app's folders of the real user's
	t.Setenv("HOME", user)
	writeTestFile(t, filepath.Join(desk, "skills", "desk-only", "SKILL.md"), "---\nname: desk-only\ndescription: Only in Kyro Desktop.\n---\nx\n")
	writeTestFile(t, filepath.Join(code, "skills", "code-only", "SKILL.md"), "---\nname: code-only\ndescription: Only in Kyro Code.\n---\nx\n")
	writeTestFile(t, filepath.Join(code, "plugins", "hookdemo", "skills", "hookdemo-guide", "SKILL.md"), "---\nname: hookdemo-guide\ndescription: An import.\n---\nx\n")
	found := func() map[string]string {
		t.Helper()
		s, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, h := range newImporter(s).Local(t.TempDir()) {
			if h.ID != "kyro" && h.ID != "desktop" {
				continue
			}
			var names []string
			for _, sk := range h.Skills {
				names = append(names, sk.Name)
			}
			out[h.ID] = strings.Join(names, ",")
		}
		return out
	}
	was := product.Get()
	defer product.Set(was)
	product.Set(product.KyroCode)
	if got := found(); len(got) != 1 || got["desktop"] != "desk-only" {
		t.Fatalf("in Kyro Code: %v", got)
	}
	product.Set(product.KyroDesktop) // shares with Kyro Code (the default)
	if got := found(); len(got) != 1 || got["kyro"] != "code-only" {
		t.Fatalf("in Kyro Desktop, sharing: %v", got)
	}
}
