package config

import (
	"os"
	"strings"
	"testing"
)

func TestEnsureFilesMakesKyrosFilesOnce(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	EnsureFiles()
	b, err := os.ReadFile(Path("KYRO.md"))
	if err != nil || !strings.Contains(string(b), "Your instructions to Kyro for every project") {
		t.Fatalf("%v %q", err, b)
	}
	for _, d := range []string{"agents", "commands", "skills"} {
		if st, err := os.Stat(Path(d)); err != nil || !st.IsDir() {
			t.Fatalf("%s folder missing", d)
		}
	}
	os.WriteFile(Path("KYRO.md"), []byte("Use British English."), 0o600)
	EnsureFiles()
	if b, _ := os.ReadFile(Path("KYRO.md")); string(b) != "Use British English." {
		t.Fatal("an existing file is never replaced")
	}
}
