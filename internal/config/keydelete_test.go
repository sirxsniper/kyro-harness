package config

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

// keysIn writes keys.json with these keys, whatever store the system has.
func keysIn(t *testing.T, names ...string) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	for _, n := range names {
		if err := writeFileKey(n, "sk-"+n+"-1234"); err != nil {
			t.Fatal(err)
		}
	}
}

// Deleting keys one by one: each goes, and with the last the file goes.
func TestDeleteKeyLastKeyGoes(t *testing.T) {
	keysIn(t, "kyro", "skynest", "exa")
	if got := FileKeyNames(); !reflect.DeepEqual(got, []string{"exa", "kyro", "skynest"}) {
		t.Fatalf("names: %q", got)
	}
	if !KeyStored("kyro") || KeyStored("missing") || KeyStored("") {
		t.Fatal("KeyStored")
	}
	for _, n := range []string{"kyro", "skynest", "missing"} {
		if err := DeleteKey(n); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if got := FileKeyNames(); !reflect.DeepEqual(got, []string{"exa"}) || KeyStored("kyro") {
		t.Fatalf("left: %q", got)
	}
	if err := DeleteKey("exa"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keysFile()); !os.IsNotExist(err) {
		t.Fatalf("the empty file stays: %v", err)
	}
}

// A keys.json that cannot be removed is left holding no key.
func TestDeleteKeyFallsBackToEmptyFile(t *testing.T) {
	keysIn(t, "kyro")
	removeFile = func(string) error { return errors.New("held open") }
	t.Cleanup(func() { removeFile = os.Remove })
	if err := DeleteKey("kyro"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(keysFile())
	if err != nil || string(b) != "{}" || KeyStored("kyro") {
		t.Fatalf("keys.json = %q, %v", b, err)
	}
}
