package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Codemode is off unless the user's own settings turn it on, and a save of
// another setting keeps it.
func TestCodemodeSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	if err := (&Settings{Providers: []Provider{{Name: "spark", BaseURL: "http://a/v1"}}}).Save(); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil || s.Codemode {
		t.Fatalf("codemode is on by default: %v %+v", err, s)
	}
	b, _ := os.ReadFile(SettingsPath())
	if strings.Contains(string(b), "codemode") {
		t.Fatalf("an unset codemode is written: %s", b)
	}
	b = []byte(strings.Replace(string(b), "{", `{"codemode": true,`, 1))
	if err := os.WriteFile(filepath.Join(home, "settings.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = Load()
	if err != nil || !s.Codemode {
		t.Fatalf("codemode not read: %v %+v", err, s)
	}
	s.Mode = "auto"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if s, _ = Load(); !s.Codemode || s.Mode != "auto" {
		t.Fatalf("after another save: %+v", s)
	}
}
