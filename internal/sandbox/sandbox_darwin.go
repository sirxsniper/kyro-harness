package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// guardsMissing: the profile goes by name, so what does not exist yet is
// held too.
const guardsMissing = true

const sandboxExec = "/usr/bin/sandbox-exec"

func writable(f string) bool { return unix.Access(f, unix.W_OK) == nil }

func wrap(cmd *exec.Cmd, p policy) {
	text, params := profile(p)
	args := []string{"sandbox-exec", "-p", text}
	for _, v := range params {
		args = append(args, "-D", v)
	}
	cmd.Args = append(append(args, cmd.Path), cmd.Args[1:]...)
	cmd.Path = sandboxExec
}

// check tries the sandbox out on a folder of its own.
func check() Support {
	if err := tryOut(); err != nil {
		return Support{Why: "sandbox-exec did not hold a test command: " + err.Error()}
	}
	return Support{Works: true, How: "sandbox-exec"}
}

// tryOut runs a command in the sandbox: its write inside must work, and the
// one outside must not.
func tryOut() error {
	dir, err := os.MkdirTemp("", "kyro-sandbox-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dir = realPath(dir)
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	for _, d := range []string{in, out} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return err
		}
	}
	// Not ":", at which a shell ends when it cannot open the file.
	cmd := exec.Command("/bin/sh", "-c", "true > in/f; true > out/f; exit 0")
	cmd.Dir = dir
	wrap(cmd, policy{Write: []string{in}})
	said, err := cmd.CombinedOutput()
	if _, e := os.Stat(filepath.Join(in, "f")); e != nil {
		return errors.New(strings.TrimSpace("a write inside failed: " + string(said)))
	}
	if _, e := os.Stat(filepath.Join(out, "f")); e == nil {
		return errors.New("a write outside worked")
	}
	return err
}
