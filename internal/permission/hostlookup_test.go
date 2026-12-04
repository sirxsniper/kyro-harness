package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// A host's files are never looked up on this machine: a command that asks
// here because a file exists asks on the host too, whatever this
// machine's disk holds.
func TestHostCommandsNotJudgedByLocalFiles(t *testing.T) {
	proj := t.TempDir()
	for _, f := range []string{"main.go", "data"} {
		if err := os.WriteFile(filepath.Join(proj, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	local := &Checker{Root: proj, Home: t.TempDir(), Mode: Auto}
	host := &Checker{Root: t.TempDir(), Home: t.TempDir(), Mode: Auto, Host: "root@box", HostRoot: "/srv/app-not-here", HostHome: "/root-not-here"}
	// The host's folder is also on this machine: the verdict is the same.
	same := &Checker{Root: t.TempDir(), Home: t.TempDir(), Mode: Auto, Host: "root@box", HostRoot: proj, HostHome: "/root-not-here"}
	for _, cmd := range []string{
		"git checkout main.go",
		"git checkout HEAD main.go",
		"git checkout -- main.go",
		"srun rm data",
		"xargs rm data",
		"rm data",
	} {
		args := map[string]any{"command": cmd}
		lv := local.Tool("run_shell_command", args)
		if lv.Decision != AskUser {
			t.Fatalf("%s here: %+v", cmd, lv)
		}
		for _, c := range []*Checker{host, same} {
			if v := c.Tool("run_shell_command", args); v.Decision != AskUser || v.Category != lv.Category {
				t.Errorf("%s on the host (folder %s): %+v, here %+v", cmd, c.HostRoot, v, lv)
			}
		}
	}
}

// Kyro's scratch folder on the host is its own there: work in it is
// allowed as it is here.
func TestHostScratchFolder(t *testing.T) {
	c := &Checker{Root: "/home/me/p", Home: "/home/me", Scratch: "/home/me/.kyro/tmp/p-1/scratch", Mode: Auto,
		Host: "root@box", HostRoot: "/srv/app", HostHome: "/root", HostScratch: "/tmp/kyro-0-abc123"}
	for _, cmd := range []string{
		`echo x > "$KYRO_TMP/out.txt"`,
		`rm -rf "$KYRO_TMP/copy"`,
		`echo x > /tmp/kyro-0-abc123/out.txt`,
	} {
		if v := c.Tool("run_shell_command", map[string]any{"command": cmd}); v.Decision != Allow {
			t.Errorf("%s on the host: %+v", cmd, v)
		}
	}
	// This machine's scratch folder is not the host's.
	if v := c.Tool("write_file", map[string]any{"file_path": "/home/me/.kyro/tmp/p-1/scratch/x"}); v.Decision != AskUser {
		t.Errorf("this machine's scratch path written on the host: %+v", v)
	}
}
