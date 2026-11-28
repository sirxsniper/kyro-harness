//go:build windows

package tools

import (
	"os"
	"path/filepath"
	"testing"
)

// reservedPath is the path of name in dir in its \\?\ form, so a reserved
// name such as nul is a file there and not the null device.
func reservedPath(dir, name string) string {
	return extendedPath(dir) + `\` + name
}

// The \\?\ form of a folder, for a drive, a drive's root and a network
// share.
func TestExtendedPath(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`D:\test`, `\\?\D:\test`},
		{`D:/test/web/`, `\\?\D:\test\web`},
		{`D:\`, `\\?\D:`},
		{`\\server\share\city`, `\\?\UNC\server\share\city`},
		{`\\?\D:\test\`, `\\?\D:\test`},
	} {
		if got := extendedPath(c.in); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

// A real file named nul, which the plain path cannot reach, is removed.
func TestRemoveReservedNul(t *testing.T) {
	dir := t.TempDir()
	p := reservedPath(dir, "nul")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Skipf("cannot make a nul file here: %v", err)
	}
	if got := nulNames(dir); len(got) != 1 {
		t.Fatalf("listed: %v", got)
	}
	if err := removeReserved(dir, "nul"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(p); err == nil {
		t.Fatalf("%s is still there", filepath.Join(dir, "nul"))
	}
}
