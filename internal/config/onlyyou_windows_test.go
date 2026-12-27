package config

import (
	"path/filepath"
	"testing"
)

// Kyro sets no permissions of its own on Windows: a keys or sign-in file is
// said to be readable only by you only inside the user's own folder, whose
// permissions keep other accounts out. A folder anywhere else (a KYRO_HOME
// on another drive, the portable Kyro Desktop's) gets its path alone.
func TestOnlyYouOnWindowsIsTheUsersOwnFolder(t *testing.T) {
	old := userProfile
	userProfile = func() string { return `C:\Users\Dana` }
	t.Cleanup(func() { userProfile = old })
	for path, want := range map[string]string{
		`C:\Users\Dana\.kyro\keys.json`:                               ", readable only by you",
		`c:\users\dana\AppData\Roaming\Kyro Desktop\signin\kyro.json`: ", readable only by you",
		`D:\Tools\Kyro Desktop Data\keys.json`:                        "",
		`D:\Tools\Kyro Desktop Data\signin\kyro.json`:                 "",
		`C:\Users\Dana2\.kyro\keys.json`:                              "",
		`C:\Users\Dana`:                                               "",
		"":                                                            "",
	} {
		if got := OnlyYou(path); got != want {
			t.Errorf("OnlyYou(%q) = %q, want %q", path, got, want)
		}
	}

	elsewhere := t.TempDir()
	t.Setenv("KYRO_HOME", elsewhere)
	if got, want := fileStore(), filepath.Join(elsewhere, "keys.json"); got != want {
		t.Errorf("keys outside the user's folder: %q, want %q", got, want)
	}
	userProfile = func() string { return filepath.Dir(elsewhere) }
	if got, want := fileStore(), filepath.Join(elsewhere, "keys.json")+" (readable only by you)"; got != want {
		t.Errorf("keys in the user's folder: %q, want %q", got, want)
	}
}
