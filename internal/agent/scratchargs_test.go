package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// write_file given $KYRO_TMP/name writes into the scratch folder, not into
// a folder named $KYRO_TMP in the project.
func TestFileToolsTakeScratchPaths(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: call("write_file", map[string]string{"file_path": "$KYRO_TMP/probe/p.py", "content": "print(1)\n"})},
		{text: "Done."},
	}}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Auto, &recUI{}, true)
	defer a.bg.StopAll()
	if a.env.TmpDir == "" {
		a.env.TmpDir = t.TempDir()
	}
	if err := a.Run(context.Background(), "write a probe"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tools.ScratchDir(a.env), "probe", "p.py")); err != nil {
		t.Fatalf("not in the scratch folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "$KYRO_TMP")); err == nil {
		t.Fatal("a folder named $KYRO_TMP was made in the project")
	}
}

// A write to a guessed scratch path in Kyro's temporary area is refused with
// the real one, and nothing is written there.
func TestGuessedScratchPathIsRefused(t *testing.T) {
	s := &weekServer{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Auto, &recUI{}, true)
	defer a.bg.StopAll()
	home := t.TempDir()
	a.cfg.KyroHome = home
	a.env.TmpDir = filepath.Join(home, "tmp", "notes-1")
	guess := filepath.Join(filepath.Dir(a.env.TmpDir), "probe.py")
	msg := a.guessedScratch("write_file", map[string]any{"file_path": guess})
	if !strings.Contains(msg, "is not this session's scratch folder") || !strings.Contains(msg, "write the file as $KYRO_TMP/probe.py") {
		t.Fatalf("refusal: %q", msg)
	}
	if m := a.guessedScratch("write_file", map[string]any{"file_path": filepath.Join(tools.ScratchDir(a.env), "ok.py")}); m != "" {
		t.Fatalf("the real scratch folder is fine: %q", m)
	}
	if m := a.guessedScratch("write_file", map[string]any{"file_path": "notes/x.py"}); m != "" {
		t.Fatalf("project files are not this rule's: %q", m)
	}
}
