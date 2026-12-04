package tools

import (
	"os"
	"path/filepath"
	"testing"
)

// Closing a host removes the scratch folder Kyro made there when it
// connected, and nothing else: the backups stay, and a folder that is not
// one Kyro made is never removed.
func TestHostCloseRemovesItsScratchFolder(t *testing.T) {
	_, h, _ := hostEnv(t, "pi@pve1")
	scratch := h.Scratch
	if scratch == "" {
		t.Fatal("no scratch folder was made")
	}
	if err := os.WriteFile(filepath.Join(scratch, "probe.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(hostBackupRoot, "kyro-backup-1000")
	if err := os.MkdirAll(backups, 0o755); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Fatalf("the scratch folder is still there: %v", err)
	}
	if _, err := os.Stat(backups); err != nil {
		t.Fatalf("the backups went too: %v", err)
	}

	// A scratch path that is not a folder of Kyro's own is left alone.
	_, h2, home := hostEnv(t, "pi@pve1")
	keep := filepath.Join(home, "etc")
	h2.Scratch = keep
	h2.Close()
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a folder that is not Kyro's was removed: %v", err)
	}
}
