//go:build darwin

package bg

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kern.procargs2 gives the arguments' count, the program's path and its
// padding, the arguments and then the environment: the command line is
// the arguments only.
func TestProcArgs(t *testing.T) {
	b := binary.NativeEndian.AppendUint32(nil, 3)
	b = append(b, "/usr/bin/python3\x00\x00\x00\x00python3\x00-m\x00http.server\x00HOME=/Users/x\x00"...)
	if got := procArgs(b); got != "python3 -m http.server" {
		t.Errorf("procArgs: %q", got)
	}
}

// This test's own command line is read, as the stop check reads it.
func TestCmdlineHere(t *testing.T) {
	if got := cmdline(os.Getpid()); !strings.Contains(got, filepath.Base(os.Args[0])) {
		t.Errorf("cmdline of this test: %q, want %q in it", got, filepath.Base(os.Args[0]))
	}
}
