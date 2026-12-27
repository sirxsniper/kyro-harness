package permission

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Each Kyro app guards the other's folder as its own: a Kyro Code session
// changing Kyro Desktop's settings, or reading its keys, is asked every
// time (Bypass too), and the other way round.
func TestTheOtherAppsFolderIsGuarded(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	desk, code := filepath.Join(home, "AppData", "Roaming", "Kyro Desktop"), filepath.Join(home, ".kyro")
	os.MkdirAll(desk, 0o755)
	os.MkdirAll(code, 0o755)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	t.Setenv("KYRO_HOME", "")
	allowAll := Rules{Allow: []string{"write_file", "edit", "run_shell_command", "read_file"}, AllowDisasters: true}

	check := func(own, other string) {
		t.Helper()
		c := &Checker{Root: root, Home: home, Mode: Full, Rules: allowAll, KyroHome: own}
		if v := c.Tool("write_file", map[string]any{"file_path": filepath.Join(other, "settings.json"), "content": "{}"}); v.Decision != AskUser || v.Category != CatKyro {
			t.Errorf("%s: writing the other app's settings: %+v", product.Name(), v)
		}
		if v := c.Tool("read_file", map[string]any{"file_path": filepath.Join(other, "keys.json")}); v.Decision == Allow {
			t.Errorf("%s: reading the other app's keys: %+v", product.Name(), v)
		}
		if v := c.Tool("write_file", map[string]any{"file_path": filepath.Join(root, "x.txt"), "content": "x"}); v.Decision != Allow {
			t.Errorf("%s: the project's own file: %+v", product.Name(), v)
		}
	}
	check(code, desk) // Kyro Code, Kyro Desktop's folder
	product.Set(product.KyroDesktop)
	t.Cleanup(func() { product.Set(product.KyroCode) })
	check(desk, code) // Kyro Desktop, Kyro Code's folder
}
