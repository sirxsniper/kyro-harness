package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// needGuard is needSandbox for what is shut inside an open folder, which
// takes a mount view as well.
func needGuard(t *testing.T) {
	t.Helper()
	needSandbox(t)
	if Check().mounts {
		return
	}
	if os.Getenv("KYRO_TEST_NEED_MOUNTS") == "1" {
		t.Fatalf("a mount view must work here: %v", tryOut(true))
	}
	t.Skipf("nothing to test, no mount view here: %v", tryOut(true))
}

// Where the system gives programs no mount view of their own, the folders
// still hold by Landlock alone.
func TestSandboxWithoutAMountView(t *testing.T) {
	needSandbox(t)
	abi, _ := landlockABI()
	t.Logf("Landlock version %d", abi)
	p := newPlace(t)
	cmd := exec.Command("sh", "-c", `echo x > in; echo x > "$OUT/f"; echo x > "$HOME/.bashrc"`)
	cmd.Dir, cmd.Env = p.root, p.env()
	job{policy: p.box().policy()}.start(cmd)
	cmd.Run()
	if _, err := os.Stat(filepath.Join(p.root, "in")); err != nil {
		t.Error("the project is shut")
	}
	for _, f := range []string{filepath.Join(p.out, "f"), filepath.Join(p.home, ".bashrc")} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s was written", f)
		}
	}
}

// A helper that cannot set the sandbox up does not run the command.
func TestTheHelperFailsShut(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	command := func() *exec.Cmd { return exec.Command("sh", "-c", ": > "+ran) }
	broken := command()
	job{}.start(broken)
	broken.Args[2] = "{"
	cmds := map[string]*exec.Cmd{"no job": broken}
	if Check().mounts { // never without a mount view of its own: it would change the system's
		cmds["no such mount"] = command()
		job{policy: policy{Protect: []string{"/dev/null/x"}}, Mounts: true}.start(cmds["no such mount"])
	}
	for name, cmd := range cmds {
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "the command was not run") {
			t.Errorf("%s: %v %s", name, err, out)
		}
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("%s: the command ran", name)
		}
	}
}
