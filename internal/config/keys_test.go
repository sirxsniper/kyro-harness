package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestKeysFileWhenThereIsNoKeyStore(t *testing.T) {
	if runtime.GOOS == "darwin" || hasSecretTool() {
		t.Skip("this system has a key store")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	if err := SetKey("gw", "sk-test-1234"); err != nil {
		t.Fatal(err)
	}
	if got := GetKey("gw", ""); got != "sk-test-1234" {
		t.Fatalf("got %q", got)
	}
	fi, err := os.Stat(filepath.Join(Dir(), "keys.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("keys.json must be readable only by the user: %v %v", fi.Mode(), err)
	}
	if b, _ := os.ReadFile(filepath.Join(Dir(), "settings.json")); len(b) > 0 && string(b) != "" {
		t.Fatal("keys never go into settings.json")
	}
	DeleteKey("gw")
	if GetKey("gw", "") != "" {
		t.Fatal("deleted")
	}
	if _, err := os.Stat(filepath.Join(Dir(), "keys.json")); !os.IsNotExist(err) {
		t.Fatal("an empty keys file is removed")
	}
}
