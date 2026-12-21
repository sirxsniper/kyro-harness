package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// credTest gives the test a home folder whose keys go to Credential Manager
// under the test's own prefix, never Kyro's, and removes them afterwards.
func credTest(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("KYRO_HOME", filepath.Join(home, ".kyro"))
	useCreds(t, home, fmt.Sprintf("kyro-test-%d-%s:", os.Getpid(), t.Name()))
	if !credUsable() {
		t.Skip("no Credential Manager in this session")
	}
	t.Cleanup(func() {
		if err := DeleteAllKeys(); err != nil {
			t.Error(err)
		}
		if left, err := credNames(); err != nil || len(left) > 0 {
			t.Errorf("left in Credential Manager: %q, %v", left, err)
		}
	})
}

// useCreds points the store at a home folder and a prefix for this test.
func useCreds(t *testing.T, home, prefix string) {
	oldPrefix, oldProfile := credPrefix, userProfile
	credPrefix, userProfile = prefix, func() string { return home }
	storeMu.Lock()
	lastInFile = false
	storeMu.Unlock()
	t.Cleanup(func() {
		credPrefix, userProfile, lastInFile = oldPrefix, oldProfile, false
	})
}

// fileHas puts these keys in keys.json, as Kyro Code up to v0.1.73 did.
func fileHas(t *testing.T, keys map[string]string) {
	t.Helper()
	if err := writeKeys(keys); err != nil {
		t.Fatal(err)
	}
}

func TestKeysGoToCredentialManager(t *testing.T) {
	credTest(t)
	where, err := StoreKey("gw", "sk-ключ-1234")
	if err != nil || where != "Windows Credential Manager" || KeyStore() != where {
		t.Fatalf("stored in %q (%q), %v", where, KeyStore(), err)
	}
	if _, err := os.Stat(keysFile()); !os.IsNotExist(err) {
		t.Fatalf("keys.json: %v", err)
	}
	if got := GetKey("gw", ""); got != "sk-ключ-1234" {
		t.Fatalf("got %q", got)
	}
	if GetKey("GW", "") != "" || credDelete("GW") != nil || !KeyStored("gw") {
		t.Fatal("a name counts only in its own letter case")
	}
	if err := SetKey("gw", "sk-new"); err != nil || GetKey("gw", "") != "sk-new" {
		t.Fatalf("replaced: %q, %v", GetKey("gw", ""), err)
	}
	if err := DeleteKey("gw"); err != nil || KeyStored("gw") {
		t.Fatalf("deleted: %v", err)
	}
	if err := DeleteKey("gw"); err != nil {
		t.Fatalf("one that is not there: %v", err)
	}
}

// What the store cannot hold goes to keys.json, and the key it replaces does
// not stay behind in the store.
func TestKeysTheStoreRefuses(t *testing.T) {
	credTest(t)
	long := strings.Repeat("k", credMaxValue+1)
	SetKey("gw", "sk-short")
	where, err := StoreKey("gw", long)
	if err != nil || !strings.Contains(where, "keys.json") || KeyStore() != where {
		t.Fatalf("too long: %q, %v", where, err)
	}
	if GetKey("gw", "") != long || credGet("gw") != "" {
		t.Fatal("the long key, and only it, is kept")
	}
	if where, _ := StoreKey("gw", long[1:]); where != winStoreName || GetKey("gw", "") != long[1:] || len(FileKeyNames()) != 0 {
		t.Fatalf("the longest that fits: %q, %q in keys.json", where, FileKeyNames())
	}
	// Credential Manager does not tell Exa from exa; keys.json does.
	SetKey("exa", "sk-lower")
	if where, _ := StoreKey("Exa", "sk-upper"); !strings.Contains(where, "keys.json") {
		t.Fatalf("other letter case: %q", where)
	}
	if GetKey("exa", "") != "sk-lower" || GetKey("Exa", "") != "sk-upper" {
		t.Fatalf("%q, %q", GetKey("exa", ""), GetKey("Exa", ""))
	}
	if got := StoredKeyNames(); !reflect.DeepEqual(got, []string{"Exa", "exa", "gw"}) {
		t.Fatalf("names: %q", got)
	}
	if note := KeyStoreNote(); KeyStore() == winStoreName && !strings.HasSuffix(note, ": Exa") {
		t.Fatalf("note: %q", note)
	}
}

// Keys an older Kyro Code left in keys.json move over once; one the store
// refuses stays and works; a newer one in the file wins over the store's.
func TestMoveKeys(t *testing.T) {
	credTest(t)
	long := strings.Repeat("k", credMaxValue+1)
	fileHas(t, map[string]string{"kyro": "sk-kyro", "exa": "sk-exa", "big": long})
	if got := GetKey("exa", ""); got != "sk-exa" {
		t.Fatalf("before: %q", got)
	}
	if moved := MoveKeys(); !reflect.DeepEqual(moved, []string{"exa", "kyro"}) {
		t.Fatalf("moved %q", moved)
	}
	if got := FileKeyNames(); !reflect.DeepEqual(got, []string{"big"}) {
		t.Fatalf("left in keys.json: %q", got)
	}
	for name, want := range map[string]string{"kyro": "sk-kyro", "exa": "sk-exa", "big": long} {
		if GetKey(name, "") != want {
			t.Errorf("%s is not the same key", name)
		}
	}
	if moved := MoveKeys(); moved != nil {
		t.Fatalf("moved again: %q", moved)
	}
	fileHas(t, map[string]string{"kyro": "sk-from-an-older-kyro"})
	if GetKey("kyro", "") != "sk-from-an-older-kyro" {
		t.Fatal("the key in the file is the newer one")
	}
	MoveKeys()
	if _, err := os.Stat(keysFile()); !os.IsNotExist(err) || credGet("kyro") != "sk-from-an-older-kyro" {
		t.Fatalf("the newer key moves too: %v", err)
	}
}

// Several Kyros start at once with keys in the file, and one of them stores
// a new key meanwhile: no key is lost, and none is ever unreadable.
func TestMoveKeysAtTheSameTime(t *testing.T) {
	if home := os.Getenv("KYRO_TEST_MOVE"); home != "" {
		useCreds(t, home, os.Getenv("KYRO_TEST_PREFIX"))
		MoveKeys()
		return
	}
	credTest(t)
	keys := map[string]string{}
	for i := range 12 {
		keys[fmt.Sprintf("server-%d", i)] = fmt.Sprintf("sk-%d", i)
	}
	fileHas(t, keys)
	var wg sync.WaitGroup
	for range 3 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMoveKeysAtTheSameTime$")
		cmd.Env = append(os.Environ(), "KYRO_TEST_MOVE="+filepath.Dir(Dir()), "KYRO_TEST_PREFIX="+credPrefix)
		wg.Go(func() {
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
	wg.Go(func() {
		if err := SetKey("server-3", "sk-new"); err != nil {
			t.Error(err)
		}
	})
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if got := GetKey("server-7", ""); got != "sk-7" {
			t.Fatalf("during the move: %q", got)
		}
	}
	keys["server-3"] = "sk-new"
	for name, want := range keys {
		if got := GetKey(name, ""); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if left := FileKeyNames(); len(left) != 0 {
		t.Errorf("left in keys.json: %q", left)
	}
}

// Only the user's own ~/.kyro uses the store: a throwaway home reads and
// deletes nothing there.
func TestAnotherHomeKeepsItsKeysInTheFile(t *testing.T) {
	credTest(t)
	SetKey("gw", "sk-real")
	real := os.Getenv("KYRO_HOME")
	os.Setenv("KYRO_HOME", t.TempDir())
	if KeyStored("gw") || credUsable() || credShut() || len(StoredKeyNames()) != 0 {
		t.Fatal("another home sees the real keys")
	}
	if where, _ := StoreKey("gw", "sk-other"); !strings.Contains(where, "keys.json") || MoveKeys() != nil {
		t.Fatalf("stored in %q", where)
	}
	if DeleteKey("gw") != nil || DeleteAllKeys() != nil {
		t.Fatal("deleting")
	}
	os.Setenv("KYRO_HOME", real)
	if GetKey("gw", "") != "sk-real" {
		t.Fatal("the real key is gone")
	}
}

// Kyro's own home is the profile Windows names, whatever HOME says.
func TestUserProfileIsReal(t *testing.T) {
	if p := userProfile(); !filepath.IsAbs(p) {
		t.Fatalf("profile %q", p)
	}
	t.Setenv("KYRO_HOME", "")
	t.Setenv("USERPROFILE", t.TempDir())
	if credHome() {
		t.Fatal("another HOME counts as the user's own")
	}
}
