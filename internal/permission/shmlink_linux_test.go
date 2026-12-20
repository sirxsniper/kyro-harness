package permission

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// /dev/shm is a folder for throwaway files like /tmp, and a link in it is
// followed as any other: a write or delete through one, or through a
// project link that leads there, lands where it leads.
func TestLinksInDevShm(t *testing.T) {
	home := scratchFreeHome(t)
	root := filepath.Join(home, "code", "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "plain.txt"), []byte("x\n"), 0o644)
	shm := "/dev/shm/kyro-test-" + strconv.Itoa(os.Getpid())
	if err := os.Symlink(home, shm); err != nil {
		t.Skip("no /dev/shm here:", err)
	}
	defer os.Remove(shm)
	os.Symlink(shm, filepath.Join(root, "shmlink"))
	c := &Checker{Mode: Auto, Root: root, Home: home}
	for _, l := range []string{`echo x >> ` + shm + `/.bashrc`, `cp plain.txt ` + shm + `/.bashrc`, `echo x >> shmlink/.bashrc`} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatSystem {
			t.Errorf("%q should ask as a write outside: %+v", l, v)
		}
	}
	for _, l := range []string{`rm -rf ` + shm + `/*`, `rm -rf shmlink/*`} {
		if v := c.Shell(l); v.Decision != Deny {
			t.Errorf("%q should be denied: %+v", l, v)
		}
	}
	allowed(t, c, `echo x > /dev/shm/kyro-test-out.txt`, `echo x > /dev/null`, `cat < /dev/stdin`)
}
