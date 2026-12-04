package agent

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// In host mode $KYRO_TMP in a file tool's path is the scratch folder on
// the host, never this machine's path written there; the tools that stay
// on this machine keep this machine's.
func TestHostScratchArgs(t *testing.T) {
	a := &Agent{env: &tools.Env{TmpDir: t.TempDir(), Remote: &tools.HostLink{}}}
	h := &tools.Host{Target: "root@box", Dir: "/srv/app", Home: "/root", Scratch: "/tmp/kyro-0-abcd1234"}
	a.env.Remote.Set(h)
	args := map[string]any{"file_path": "$KYRO_TMP/notes/out.txt"}
	a.scratchArgs("write_file", args)
	if args["file_path"] != "/tmp/kyro-0-abcd1234/notes/out.txt" {
		t.Fatalf("on the host: %v", args["file_path"])
	}
	if msg := a.guessedScratch("write_file", args); msg != "" {
		t.Fatalf("the host's scratch folder taken for a guess: %s", msg)
	}
	args = map[string]any{"path": "${KYRO_TMP}"}
	a.scratchArgs("glob", args)
	if args["path"] != "/tmp/kyro-0-abcd1234" {
		t.Fatalf("glob on the host: %v", args["path"])
	}
	args = map[string]any{"file_path": "$KYRO_TMP/shot.png"}
	a.scratchArgs("screenshot", args)
	if p, _ := args["file_path"].(string); p != filepath.Join(tools.ScratchDir(a.env), "shot.png") {
		t.Fatalf("a tool on this machine: %v", p)
	}
	if n := hostOnNote(h); !strings.Contains(n, "$KYRO_TMP is /tmp/kyro-0-abcd1234 on that machine") {
		t.Fatalf("note: %s", n)
	}
	// No scratch folder there: the path is left as written, and the
	// model is told.
	h2 := &tools.Host{Target: "root@box", Dir: "/srv/app", Home: "/root"}
	a.env.Remote.Set(h2)
	args = map[string]any{"file_path": "$KYRO_TMP/x"}
	a.scratchArgs("write_file", args)
	if args["file_path"] != "$KYRO_TMP/x" {
		t.Fatalf("without a scratch folder: %v", args["file_path"])
	}
	if n := hostOnNote(h2); !strings.Contains(n, "$KYRO_TMP is not set there") {
		t.Fatalf("note: %s", n)
	}
}
