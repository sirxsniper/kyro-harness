package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// noisySSH is fakeSSH on a host whose shell start-up file prints a
// greeting on both outputs before it runs the command (an echo in
// ~/.bashrc).
const noisySSH = `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    -O) exit 0 ;;
    -o|-p|-i|-l|-F) shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
shift
cd "$FAKE_SSH_HOME" || exit 255
echo "Welcome to box"
echo "Last login: today" >&2
printf 'file\n'
HOME="$FAKE_SSH_HOME" exec sh -c "$*"
`

// The host's greeting is never read as the answer: a file reads as it is,
// and an existing file is not replaced without a read first.
func TestHostGreetingIsNotTheAnswer(t *testing.T) {
	env, h, _ := hostEnv(t, "root@box")
	if err := os.WriteFile(filepath.Join(filepath.Dir(os.Getenv("FAKE_SSH_LOG")), "ssh"), []byte(noisySSH), 0o755); err != nil {
		t.Fatal(err)
	}
	h2, err := ParseHost("root@box:etc", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h2.Connect(context.Background()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if h2.Dir != h.Dir || h2.Home != h.Home {
		t.Fatalf("connect read the greeting: %+v", h2)
	}
	env.Remote.Set(h2)
	ctx := context.Background()
	os.WriteFile(filepath.Join(h.Dir, "app.conf"), []byte("important = 1\n"), 0o644)
	if r := (WriteFile{}).Run(ctx, env, map[string]any{"file_path": "app.conf", "content": "replaced\n"}); !r.IsError || !strings.Contains(r.Content, "read it with read_file") {
		t.Fatalf("write without a read: %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Dir, "app.conf")); string(b) != "important = 1\n" {
		t.Fatalf("the file was replaced: %q", b)
	}
	if r := (ReadFile{}).Run(ctx, env, map[string]any{"file_path": "app.conf"}); r.IsError || !strings.Contains(r.Content, "important = 1") || strings.Contains(r.Content, "8 MB") {
		t.Fatalf("read: %+v", r)
	}
	if r := (Glob{}).Run(ctx, env, map[string]any{"pattern": "*.conf"}); r.IsError || strings.Contains(r.Content, "Welcome") || !strings.Contains(r.Content, "app.conf") {
		t.Fatalf("glob: %+v", r)
	}
	r := RunShell{}.Run(ctx, env, map[string]any{"command": "echo hi"})
	if r.IsError || strings.Contains(r.Content, "Welcome") || strings.Contains(r.Content, "Last login") || !strings.Contains(r.Content, "hi") {
		t.Fatalf("shell: %+v", r)
	}
}

// fetch takes no answer it does not know for a file that is not there.
func TestHostFetchRefusesUnknownAnswers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh is a POSIX shell script")
	}
	for _, out := range []string{"Welcome to box\n", "maybe\n/x\n", "file\n/x\nnot a size\nAAAA\n"} {
		bin := t.TempDir()
		// It prints the start line the script would, then the odd answer.
		script := "#!/bin/sh\nread -r first\nset -- $first\necho \"$3\" >&2\necho \"$3\"\nprintf '%s' " + shQuote(out) + "\ncat >/dev/null\n"
		os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		h := &Host{Target: "root@box", Dir: "/srv"}
		kind, _, _, _, err := h.fetch(context.Background(), "/srv/app.conf")
		if err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Errorf("answer %q: kind %q, err %v", out, kind, err)
		}
	}
}

// A command on the host that ends with code 255 itself, as one whose own
// ssh failed does, keeps its output; only a login that never ran the
// command reads as ssh's failure.
func TestHostCommandExit255IsTheCommands(t *testing.T) {
	env, _, _ := hostEnv(t, "root@pve1")
	r := RunShell{}.Run(context.Background(), env, map[string]any{"command": `echo "cluster status: ok"; echo "ssh: connect to host node2 port 22: Connection refused" >&2; exit 255`})
	if !strings.Contains(r.Content, "cluster status: ok") || !strings.Contains(r.Content, "exit_code: 255") || !strings.Contains(r.Content, "node2") || strings.Contains(r.Content, "root@pve1 refused") {
		t.Fatalf("result: %+v", r)
	}
	h, _ := ParseHost("refused@box", "")
	if err := h.Connect(context.Background()); err == nil || !strings.Contains(err.Error(), "refused the connection") || strings.Contains(err.Error(), "\n") {
		t.Fatalf("login refused: %v", err)
	}
}

// The control socket's path leaves ssh room for the 17 bytes it adds while
// it makes the socket; a tmp folder too deep for that moves it to a short
// folder of the user's own.
func TestHostControlSocketLength(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connection on Windows")
	}
	// A short folder: the test's own temp folder may be too deep for any
	// socket.
	short, err := os.MkdirTemp("/tmp", "ky")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	t.Setenv("TMPDIR", short)
	h, err := ParseHost("root@box", filepath.Join(short, "k"))
	if err != nil || !strings.HasPrefix(h.sock, filepath.Join(short, "k")+string(os.PathSeparator)) {
		t.Fatalf("a short tmp folder: %q %v", h.sock, err)
	}
	deep := filepath.Join(short, strings.Repeat("d", 60), "a-project-with-a-long-name-2026-1a2b3c4d")
	h, err = ParseHost("root@box", deep)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h.sock, short) || !sockFits(h.sock) || strings.HasPrefix(h.sock, deep) {
		t.Fatalf("socket %q (%d bytes)", h.sock, len(h.sock))
	}
	if fi, err := os.Stat(filepath.Dir(h.sock)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("socket folder: %v %v", fi, err)
	}
	for _, n := range []int{86, 87, 94, 99} {
		if got := sockFits(strings.Repeat("x", n)); got != (n <= 86) {
			t.Errorf("sockFits(%d bytes) = %v", n, got)
		}
	}
}

// A command on the host that times out is stopped there too, with all it
// started, and $KYRO_TMP is the host's own scratch folder.
func TestHostShellTimeoutStopsTheCommand(t *testing.T) {
	env, h, _ := hostEnv(t, "root@box")
	if h.Scratch == "" {
		t.Fatal("no scratch folder on the host")
	}
	if fi, err := os.Stat(h.Scratch); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("scratch folder: %v %v", fi, err)
	}
	ctx := context.Background()
	r := RunShell{}.Run(ctx, env, map[string]any{"command": `echo "$KYRO_TMP"`})
	if !strings.Contains(r.Content, h.Scratch) {
		t.Fatalf("KYRO_TMP: %+v", r)
	}
	pidFile := filepath.Join(h.Scratch, "pid")
	r = RunShell{}.Run(ctx, env, map[string]any{"command": `sleep 60 & echo $! > "$KYRO_TMP/pid"; wait`, "timeout": 1.0})
	if !strings.Contains(r.Content, "timed out") || !strings.Contains(r.Content, "nohup") || strings.Contains(r.Content, "use is_background") {
		t.Fatalf("timeout: %+v", r)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(b))
	// Stopped before the call returns, not by the host's own time limit later.
	deadline := time.Now().Add(time.Second)
	for exec.Command("kill", "-0", pid).Run() == nil {
		if time.Now().After(deadline) {
			exec.Command("kill", "-9", pid).Run()
			t.Fatalf("the command's child %s still runs on the host", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
