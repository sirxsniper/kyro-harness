package signin

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// While another Kyro Code puts a refreshed sign-in in place, Windows lets
// nobody open the file: the read waits that moment out and does not ask the
// user to sign in again.
func TestASignInBeingReplacedIsReadAfterIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kyro.json")
	if err := writeFile(path, &Stored{Access: "a", Refresh: "r"}); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Fatal("this test needs a file nobody else can open")
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		syscall.CloseHandle(h)
	}()
	if st, err := readFile(path); err != nil || st == nil || st.Access != "a" {
		t.Fatalf("read %+v, %v", st, err)
	}
}
