package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A stand-in for ssh that runs the command it is given here, in the folder
// that stands for the host.
const fakeSSHScript = `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    -O) exit 0 ;;
    -o) shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
shift
cd "$FAKE_SSH_HOME" || exit 255
HOME="$FAKE_SSH_HOME" exec sh -c "$*"
`

func TestHostModeTurn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh is a POSIX shell script")
	}
	bin, home := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSHScript), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_SSH_HOME", home)
	t.Setenv("KYRO_HOST_TMP", t.TempDir()) // the backups and scratch folder, not this machine's /tmp
	os.MkdirAll(filepath.Join(home, "etc"), 0o755)
	os.WriteFile(filepath.Join(home, "etc", "hosts"), []byte("10.0.0.1 old\n"), 0o644)

	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("read_file", map[string]string{"file_path": "hosts"}),
		call("edit", map[string]string{"file_path": "hosts", "old_string": "old", "new_string": "new"}),
		"Changed it.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{answers: []PermissionAnswer{{Allow: true, Always: true}}}
	a, root := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	h, err := a.ConnectHost(context.Background(), "root@box:etc")
	if err != nil {
		t.Fatal(err)
	}
	if a.Host() != h || !strings.HasSuffix(h.Dir, "/etc") {
		t.Fatalf("host: %+v", a.Host())
	}
	if err := a.Run(context.Background(), "change old to new in hosts"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "etc", "hosts")); string(b) != "10.0.0.1 new\n" {
		t.Fatalf("file on the host: %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "hosts")); err == nil {
		t.Fatal("the edit landed on this machine")
	}
	if !strings.Contains(fmt.Sprint(seen[0][len(seen[0])-1].Content), "Host mode is on") {
		t.Fatal("the model was not told about host mode")
	}
	key := "root@box:" + filepath.Join(h.Dir, "hosts")
	if len(ui.asked) != 1 || ui.asked[0].Preview == nil || ui.asked[0].Preview.Path != key || ui.asked[0].Preview.Added != 1 || !strings.Contains(ui.asked[0].Remember, "on root@box") {
		t.Fatalf("question: %+v", ui.asked)
	}
	var changed []string
	for _, e := range ui.events {
		if e.Kind == EvTurnEnd {
			for _, c := range e.Changed {
				changed = append(changed, c.Path)
			}
		}
	}
	if len(changed) != 1 || changed[0] != key {
		t.Fatalf("changed files at the turn's end: %v", changed)
	}
	if cs := a.SessionChanges(context.Background()); len(cs) != 1 || cs[0].Path != key {
		t.Fatalf("session changes: %+v", cs)
	}
	a.SetHost(nil)
	if a.Host() != nil || a.checker.Host != "" {
		t.Fatal("host mode did not turn off")
	}
}
