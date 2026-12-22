package signin

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// While another Kyro Code puts a refreshed sign-in in place, Windows lets
// nobody open the file: the read waits that moment out and does not ask the
// user to sign in again.
func TestASignInBeingReplacedIsReadAfterIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kyro.json")
	if err := writeFile(path, &Stored{Access: "a", Refresh: "r"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// A lock on its content stands for that moment: Windows refuses the read
	// then too.
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1<<20, 0, new(windows.Overlapped)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Fatal("this test needs a file nobody else can read")
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		f.Close()
	}()
	if st, err := readFile(path); err != nil || st == nil || st.Access != "a" {
		t.Fatalf("read %+v, %v", st, err)
	}
}
