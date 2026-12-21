package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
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

// When the system key store refuses a key, it goes to keys.json and Kyro
// says so, instead of naming the store it is not in.
func TestKeyStoreSaysWhereTheKeyWent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses a stand-in secret-tool")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "secret-tool"), []byte("#!/bin/sh\nexit 1\n"), 0o755) // no Secret Service running
	t.Setenv("PATH", bin)
	lastInFile = false
	t.Cleanup(func() { lastInFile = false })
	if KeyStore() != "the system key store" {
		t.Fatalf("before: %q", KeyStore())
	}
	where, err := StoreKey("gw", "sk-test-1234")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, "keys.json") || KeyStore() != where {
		t.Fatalf("stored in %q, KeyStore says %q", where, KeyStore())
	}
	if GetKey("gw", "") != "sk-test-1234" {
		t.Fatal("the key is not found where it went")
	}
}

// The Keychain command carries the key on standard input, quoted; a key it
// cannot carry safely is refused (it then goes to keys.json).
func TestKeychainLine(t *testing.T) {
	line, ok := keychainLine("spark", "sk-ab_12.3/4+5=")
	if !ok || line != "add-generic-password -U -s kyro-harness -a 'spark' -w 'sk-ab_12.3/4+5='\n" {
		t.Fatalf("line = %q %v", line, ok)
	}
	for _, v := range []string{"", "it's", `a"b`, `a\b`, "two\nlines", "tab\there", strings.Repeat("k", 5000)} {
		if _, ok := keychainLine("spark", v); ok {
			t.Errorf("%q is accepted", v)
		}
	}
	if _, ok := keychainLine("my'server", "sk-1"); ok {
		t.Error("a name with a quote is accepted")
	}
}
