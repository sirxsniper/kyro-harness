//go:build unix

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// TestDetachedOwnSession: a background session leads a session of its
// own, with no terminal, and reads nothing from one.
func TestDetachedOwnSession(t *testing.T) {
	e := newKyroEnv(t)
	out, code := e.runKyro(e.proj, "--rc", "--trust")
	if code != 0 {
		t.Fatalf("start: %s", out)
	}
	en, _ := bg.Read(started(t, out))
	if sid, err := unix.Getsid(en.PID); err != nil || sid != en.PID {
		t.Fatalf("session %d %v, want %d", sid, err, en.PID)
	}
	if runtime.GOOS == "linux" {
		if in, _ := os.Readlink(fmt.Sprintf("/proc/%d/fd/0", en.PID)); in != "/dev/null" {
			t.Fatalf("stdin is %q", in)
		}
	}
}

// TestDetachedIgnoresHangup: a hang-up never ends a background session.
func TestDetachedIgnoresHangup(t *testing.T) {
	e := newKyroEnv(t)
	out, code := e.runKyro(e.proj, "--rc", "--trust")
	if code != 0 {
		t.Fatalf("start: %s", out)
	}
	en, _ := bg.Read(started(t, out))
	syscall.Kill(en.PID, syscall.SIGHUP)
	time.Sleep(time.Second)
	if !bg.Alive(en.PID, en.Created) {
		t.Fatal("ended by SIGHUP")
	}
}

// TestTerminalGroupGone: the terminal's process group gets SIGHUP and
// SIGKILL after the start returned; the session is in no group of it.
func TestTerminalGroupGone(t *testing.T) {
	e := newKyroEnv(t)
	cmd := exec.Command(e.bin, "--rc", "--trust")
	cmd.Dir = e.proj
	cmd.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir, "NO_COLOR=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("start: %v\n%s", err, out.String())
	}
	en, _ := bg.Read(started(t, out.String()))
	pgid := cmd.Process.Pid
	syscall.Kill(-pgid, syscall.SIGHUP)
	syscall.Kill(-pgid, syscall.SIGKILL)
	time.Sleep(time.Second)
	if !bg.Alive(en.PID, en.Created) {
		t.Fatal("ended with the terminal's group")
	}
}

// TestKillEndsOnlyProvedByForce: a Kyro Code that cannot answer (stopped
// with SIGSTOP) is ended by force after the wait, and said so.
func TestKillEndsOnlyProvedByForce(t *testing.T) {
	e := newKyroEnv(t)
	cmd := exec.Command(e.bin, "--rpc", "--trust")
	cmd.Dir = e.proj
	cmd.Env = append(os.Environ(), "KYRO_HOME="+e.home)
	in, _ := cmd.StdinPipe()
	defer in.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer cmd.Process.Kill()
	e.wait("registered", func() bool {
		for _, p := range bg.ProcEntries() {
			if p.PID == cmd.Process.Pid {
				return true
			}
		}
		return false
	})
	syscall.Kill(cmd.Process.Pid, syscall.SIGSTOP)
	out, code := e.runKyro(e.proj, "--kill", "--timeout", "2")
	if code != 0 || !strings.Contains(out, fmt.Sprintf("PID %d", cmd.Process.Pid)) || !strings.Contains(out, "ended by force after 2 s") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it still runs")
	}
}

// TestInstallShWithoutShell: install.sh installs and writes the PATH line
// with SHELL unset (pct exec, docker exec, cron), where it stopped with
// "SHELL: parameter not set" before; zsh and fish get their own files;
// with HOME unset it stops before anything is downloaded.
func TestInstallShWithoutShell(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no sh")
	}
	script, _ := filepath.Abs("../../install.sh")
	run := func(home string, env ...string) (string, int, string) {
		t.Helper()
		fake := t.TempDir()
		log := filepath.Join(fake, "curl.log")
		asset := "#!/bin/sh\necho kyro v9.9.9\n"
		os.WriteFile(filepath.Join(fake, "asset"), []byte(asset), 0o644)
		sumOut, _ := exec.Command("sh", "-c", "cd "+fake+" && (sha256sum asset 2>/dev/null || shasum -a 256 asset) | cut -d' ' -f1").Output()
		sum := strings.TrimSpace(string(sumOut))
		// A fake curl: the latest release (its assets: the build for this
		// system and checksums.txt), and each asset by its id.
		name := "kyro-" + runtime.GOOS + "-" + runtime.GOARCH
		os.WriteFile(filepath.Join(fake, "sums"), []byte(sum+"  "+name+"\n"), 0o644)
		release := fmt.Sprintf(`{"tag_name": "v9.9.9", "assets": [{"id": 101, "name": %q, "size": %d}, {"id": 102, "name": "checksums.txt", "size": 80}]}`, name, len(asset))
		os.WriteFile(filepath.Join(fake, "release"), []byte(release), 0o644)
		curl := strings.Join([]string{
			"#!/bin/sh",
			`echo "$@" >> ` + log,
			`for a in "$@"; do url="$a"; done`,
			`case "$url" in`,
			"  *releases/latest) cat " + filepath.Join(fake, "release") + " ;;",
			"  */assets/101) cat " + filepath.Join(fake, "asset") + " ;;",
			"  */assets/102) cat " + filepath.Join(fake, "sums") + " ;;",
			"  *) exit 22 ;;",
			"esac",
			"",
		}, "\n")
		os.WriteFile(filepath.Join(fake, "curl"), []byte(curl), 0o755)
		args := []string{"-i"}
		if home != "" {
			args = append(args, "HOME="+home)
		}
		args = append(args, "PATH="+fake+":/usr/bin:/bin")
		args = append(args, env...)
		cmd := exec.Command("/usr/bin/env", append(args, "sh", script)...)
		b, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		calls, _ := os.ReadFile(log)
		return string(b), code, string(calls)
	}
	home := t.TempDir()
	out, code, _ := run(home)
	if code != 0 {
		t.Fatalf("SHELL unset: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(home, ".kyro", "bin", "kyro")); err != nil {
		t.Fatalf("kyro not installed:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".profile")); !strings.Contains(string(b), ".kyro/bin") {
		t.Fatalf(".profile: %q\n%s", b, out)
	}
	// It says Kyro checks GitHub for new versions, how to stop it and where
	// the privacy policy is.
	if !strings.Contains(out, "Kyro checks GitHub for new versions; set Updates to Off in /settings to stop it.") || !strings.Contains(out, "https://github.com/sirxsniper/kyro-harness/blob/main/docs/PRIVACY.md") {
		t.Fatalf("no word of the update check:\n%s", out)
	}
	home = t.TempDir()
	if out, code, _ := run(home, "SHELL=/bin/zsh"); code != 0 {
		t.Fatalf("zsh: %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".zshrc")); !strings.Contains(string(b), ".kyro/bin") {
		t.Fatalf(".zshrc: %q", b)
	}
	home = t.TempDir()
	if out, code, _ := run(home, "SHELL=/usr/bin/fish"); code != 0 {
		t.Fatalf("fish: %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".config", "fish", "config.fish")); !strings.Contains(string(b), ".kyro/bin") {
		t.Fatalf("fish config: %q", b)
	}
	out, code, calls := run("")
	if code != 1 || !strings.Contains(out, "HOME is not set") || calls != "" {
		t.Fatalf("HOME unset: exit %d\n%s\ncurl: %q", code, out, calls)
	}
}
