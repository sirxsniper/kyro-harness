//go:build e2e

package main

// Kyro Cloud end to end (SPEC 7.2): the real console code (KD_CONSOLE_DIR, a
// kyro-console checkout with Kyro Cloud) run by desktop/e2e/lib/console_up.py
// with KD_FAKE_CLOUD=1 (its tests/fake_cloud.py in place of the service, a
// throwaway key), a throwaway Kyro home signed in with the device flow
// ("approve tester <code>" on the console's stdin), then kyro -p with
// Sparky calling make_picture and make_song. Run:
//
//	KD_CONSOLE_DIR=D:/Projects/kyro-console-cloud go test -tags e2e -run TestCloudE2E -timeout 30m ./cmd/kyro/ -v
//
// It needs console_up.py's stdin commands (approve, cloud) and its
// KD_FAKE_CLOUD: without KD_CONSOLE_DIR it is skipped.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// freePort is a free local port, never one of this PC's reserved ones.
func freePort(t *testing.T) int {
	for range 20 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := l.Addr().(*net.TCPAddr).Port
		l.Close()
		switch p {
		case 8080, 8090, 8091, 8092, 8888, 18080:
			continue
		}
		return p
	}
	t.Fatal("no free port")
	return 0
}

func TestCloudE2E(t *testing.T) {
	dir := os.Getenv("KD_CONSOLE_DIR")
	if dir == "" {
		t.Skip("KD_CONSOLE_DIR is not set")
	}
	kyro := kyroBinary(t)
	run := t.TempDir()
	home := filepath.Join(run, "home")
	t.Setenv("KYRO_HOME", home)
	t.Setenv("KYRO_DESKTOP_HOME", home)
	t.Setenv("KYRO_NO_LOCAL_SCAN", "1")
	port, tunnel := freePort(t), freePort(t)
	py := "python"
	if _, err := exec.LookPath("python3"); err == nil {
		py = "python3"
	}
	cons := exec.Command(py, "-B", filepath.Join("..", "..", "desktop", "e2e", "lib", "console_up.py"), dir, filepath.Join(run, "console"),
		filepath.Join(run, "creds.json"), fmt.Sprint(port), fmt.Sprint(tunnel))
	cons.Env = append(os.Environ(), "KD_FAKE_CLOUD=1")
	stdin, _ := cons.StdinPipe()
	out, _ := cons.StdoutPipe()
	cons.Stderr = os.Stderr
	if err := cons.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); cons.Wait() }) // EOF ends it
	lines := bufio.NewScanner(out)
	say := func(cmd string) string {
		fmt.Fprintln(stdin, cmd)
		for lines.Scan() {
			if l := lines.Text(); strings.HasPrefix(l, "ok") || strings.HasPrefix(l, "error") {
				return l
			}
		}
		return ""
	}
	for lines.Scan() {
		if strings.TrimSpace(lines.Text()) == "ready" {
			break
		}
	}
	base := fmt.Sprintf("http://localhost:%d/v1", port)
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: base, Preset: "kyro"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d, err := signin.Begin(ctx, base, "e2e, Kyro Code test")
	if err != nil {
		t.Fatal(err)
	}
	if got := say("approve tester " + d.UserCode); !strings.HasPrefix(got, "ok") {
		t.Fatalf("approve: %s", got)
	}
	st, err := d.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signin.Save("kyro", st); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(run, "fox")
	os.MkdirAll(project, 0o755)
	kp := func(prompt string) (stdout, stderr string, err error) {
		cmd := exec.Command(kyro, "-p", prompt, "--model", "Kyro Cloud/Sparky", "--mode", "auto", "--trust", "--output", "json")
		cmd.Dir, cmd.Env = project, os.Environ()
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		err = cmd.Run()
		return o.String(), e.String(), err
	}
	o, e, err := kp("Draw a fox [call:make_picture] then a song [call:make_song wav 2s]")
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, o, e)
	}
	var res struct {
		Media []map[string]any `json:"media"`
	}
	if err := json.Unmarshal([]byte(o), &res); err != nil || len(res.Media) != 2 {
		t.Fatalf("media: %v %s", err, o)
	}
	media := filepath.Join(home, "media", config.ProjectSlug(project))
	for _, m := range res.Media {
		p, _ := m["path"].(string)
		b, err := os.ReadFile(p)
		if err != nil || filepath.Dir(p) != media {
			t.Fatalf("%s: %v", p, err)
		}
		if m["kind"] == "audio" {
			if !bytes.HasPrefix(b, []byte("RIFF")) {
				t.Fatalf("%s is not a WAV", p)
			}
			if txt, _ := os.ReadFile(strings.TrimSuffix(p, filepath.Ext(p)) + ".txt"); !bytes.HasPrefix(txt, []byte("Title:")) {
				t.Fatalf("txt: %q", txt)
			}
		} else if !bytes.HasPrefix(b, []byte("\x89PNG")) {
			t.Fatalf("%s is not a PNG", p)
		}
	}
	if strings.Count(e, "  · saved ") != 2 {
		t.Fatalf("stderr: %s", e)
	}
	// Switched off: a new run says the console's line.
	if got := say("cloud tester off"); !strings.HasPrefix(got, "ok") {
		t.Fatalf("cloud off: %s", got)
	}
	_, e, err = kp("Draw a fox [call:make_picture]")
	if err == nil || !strings.Contains(e, "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.") {
		t.Fatalf("off: %v\n%s", err, e)
	}
	io.Copy(io.Discard, out)
}
