//go:build e2e

package main

// Kyro Cloud end to end (SPEC 7.2): the real console code (KD_CONSOLE_DIR, a
// kyro-console checkout with Kyro Cloud) run by desktop/e2e/lib/console_up.py
// with KD_FAKE_CLOUD=1 (its tests/fake_cloud.py in place of the service, a
// throwaway key), a throwaway Kyro home signed in with the device flow
// ("approve tester <code>" on the console's stdin), then kyro -p with
// Sparky calling make_picture and make_song, the same tools called by a
// local fake model, the console's rows and the key nowhere, a run signed
// out, the member switched off (a new run, the model list, the tools not
// offered) and switched off in the middle of a kyro --rpc conversation.
// Run:
//
//	KD_CONSOLE_DIR=D:/Projects/kyro-console-cloud go test -tags e2e -run TestCloudE2E -timeout 30m ./cmd/kyro/ -v
//
// Without KD_CONSOLE_DIR it is skipped. KD_CONSOLE_PYTHON names the Python
// (else python, then python3).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

// localConsole is console_up.py running: its stdin commands, one answer
// line each ("ok …", "error …").
type localConsole struct {
	t     *testing.T
	in    io.WriteCloser
	lines *bufio.Scanner
	dir   string // its data folder (the fake service's key is in cloud.key there)
	base  string
	mu    sync.Mutex
}

func (c *localConsole) say(cmd string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	fmt.Fprintln(c.in, cmd)
	for c.lines.Scan() {
		if l := c.lines.Text(); strings.HasPrefix(l, "ok") || strings.HasPrefix(l, "error") {
			return l
		}
	}
	return ""
}

func (c *localConsole) must(cmd string) string {
	c.t.Helper()
	got := c.say(cmd)
	if !strings.HasPrefix(got, "ok") {
		c.t.Fatalf("%s: %s", cmd, got)
	}
	return strings.TrimSpace(strings.TrimPrefix(got, "ok"))
}

func pythonExe() string {
	if p := os.Getenv("KD_CONSOLE_PYTHON"); p != "" {
		return p
	}
	if _, err := exec.LookPath("python"); err == nil {
		return "python" // python3 on Windows may be the Store's stand-in
	}
	return "python3"
}

func startConsole(t *testing.T, dir, run string) *localConsole {
	t.Helper()
	port, tunnel := freePort(t), freePort(t)
	data := filepath.Join(run, "console")
	cons := exec.Command(pythonExe(), "-B", filepath.Join("..", "..", "desktop", "e2e", "lib", "console_up.py"), dir, data,
		filepath.Join(run, "creds.json"), fmt.Sprint(port), fmt.Sprint(tunnel))
	cons.Env = append(os.Environ(), "KD_FAKE_CLOUD=1", "PYTHONDONTWRITEBYTECODE=1")
	stdin, _ := cons.StdinPipe()
	out, _ := cons.StdoutPipe()
	cons.Stderr = os.Stderr
	if err := cons.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); cons.Wait() }) // EOF ends it
	c := &localConsole{t: t, in: stdin, lines: bufio.NewScanner(out), dir: data, base: fmt.Sprintf("http://localhost:%d/v1", port)}
	for c.lines.Scan() {
		if strings.TrimSpace(c.lines.Text()) == "ready" {
			return c
		}
	}
	t.Fatal("the console did not start")
	return nil
}

// fakeChat is a local OpenAI-compatible model: every chat request's tools
// are recorded; a user message holding "[picture]" is answered with a
// make_picture call, its tool result with words.
type fakeChat struct {
	*httptest.Server
	mu    sync.Mutex
	tools [][]string // the tools each chat request offered
	last  []string   // the last message of each
}

func newFakeChat(t *testing.T) *fakeChat {
	f := &fakeChat{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data": [{"id": "fake-model", "context_length": 131072, "capabilities": {"tools": true}}]}`)
			return
		}
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		var names []string
		for _, tl := range body.Tools {
			names = append(names, tl.Function.Name)
		}
		lastRole, last := "", ""
		if n := len(body.Messages); n > 0 {
			lastRole = body.Messages[n-1].Role
			b, _ := json.Marshal(body.Messages[n-1].Content)
			last = string(b)
		}
		f.mu.Lock()
		f.tools = append(f.tools, names)
		f.last = append(f.last, last)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if lastRole == "user" && strings.Contains(last, "[picture]") {
			args, _ := json.Marshal(map[string]any{"prompt": "a lighthouse at dusk, a photo"})
			a, _ := json.Marshal(string(args))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_pic\",\"type\":\"function\",\"function\":{\"name\":\"make_picture\",\"arguments\":%s}}]}}]}\n\n", a)
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done from the fake model.\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeChat) offered(i int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 {
		i += len(f.tools)
	}
	if i < 0 || i >= len(f.tools) {
		return nil
	}
	return f.tools[i]
}

func (f *fakeChat) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.tools)
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fakeServiceRequests are the requests that reached the fake service, by path.
func fakeServiceRequests(t *testing.T, c *localConsole) []string {
	t.Helper()
	var recs []struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(c.must("fake")), &recs); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range recs {
		out = append(out, r.Path)
	}
	return out
}

// grepTree counts needle in every file under dir.
func grepTree(dir, needle string) (n int) {
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil {
			n += bytes.Count(b, []byte(needle))
		}
		return nil
	})
	return n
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
	c := startConsole(t, dir, run)
	model := newFakeChat(t)
	base := c.base
	s := &config.Settings{Providers: []config.Provider{
		{Name: "kyro", Kind: "openai", BaseURL: base, Preset: "kyro"},
		{Name: "fake", Kind: "openai", BaseURL: model.URL + "/v1", Preset: "custom"},
	}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(run, "fox")
	os.MkdirAll(project, 0o755)
	kp := func(prompt, model string) (stdout, stderr string, err error) {
		cmd := exec.Command(kyro, "-p", prompt, "--model", model, "--mode", "auto", "--trust", "--output", "json")
		cmd.Dir, cmd.Env = project, os.Environ()
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		err = cmd.Run()
		return o.String(), e.String(), err
	}
	settingsNow := func() string {
		b, _ := os.ReadFile(filepath.Join(home, "settings.json"))
		return string(b)
	}

	t.Run("signed out", func(t *testing.T) {
		before := settingsNow()
		o, e, err := kp("Draw a fox [call:make_picture]", "Kyro Cloud/Sparky")
		if err == nil || !strings.Contains(o+e, "Not signed in to this Kyro console: sign in with /connect.") {
			t.Fatalf("signed out: %v\n%s\n%s", err, o, e)
		}
		if settingsNow() != before {
			t.Fatal("a signed-out start changed settings.json")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		s, _ := config.Load()
		found := false
		for _, p := range s.AllProviders() {
			if !isCloud(p) {
				continue
			}
			r := cloudRow(ctx, p, s) // /connect's row (connections asks the web search too)
			if r.Kind == kyroCloudName {
				found = true
				if !strings.Contains(r.Account, "sign in to kyro first") {
					t.Fatalf("the Kyro Cloud row signed out: %+v", r)
				}
			}
		}
		if !found {
			t.Fatal("no Kyro Cloud row in /connect")
		}
		_, e, err = kp("Draw a fox [picture]", "fake/fake-model")
		if err != nil {
			t.Fatalf("the fake model signed out: %v\n%s", err, e)
		}
		if has(model.offered(-1), "make_picture") {
			t.Fatalf("make_picture offered signed out: %v", model.offered(-1))
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d, err := signin.Begin(ctx, base, "e2e, Kyro Code test")
	if err != nil {
		t.Fatal(err)
	}
	c.must("approve tester " + d.UserCode)
	st, err := d.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signin.Save("kyro", st); err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(home, "media", config.ProjectSlug(project))

	t.Run("Sparky makes a picture and a song", func(t *testing.T) {
		o, e, err := kp("Draw a fox [call:make_picture] then a song [call:make_song wav 10s]", "Kyro Cloud/Sparky")
		if err != nil {
			t.Fatalf("%v\n%s\n%s", err, o, e)
		}
		var res struct {
			Media []map[string]any `json:"media"`
		}
		if err := json.Unmarshal([]byte(o), &res); err != nil || len(res.Media) != 2 {
			t.Fatalf("media: %v %s", err, o)
		}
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
				if txt, _ := os.ReadFile(strings.TrimSuffix(p, filepath.Ext(p)) + ".txt"); !bytes.HasPrefix(txt, []byte("Title:")) || !bytes.Contains(txt, []byte("Personal use only")) {
					t.Fatalf("txt: %q", txt)
				}
			} else if !bytes.HasPrefix(b, []byte("\x89PNG")) {
				t.Fatalf("%s is not a PNG", p)
			}
		}
		if strings.Count(e, "  · saved ") != 2 {
			t.Fatalf("stderr: %s", e)
		}
		var rows map[string]int
		json.Unmarshal([]byte(c.must("requests")), &rows)
		if rows["cloud_chat"] < 1 || rows["cloud_image"] < 1 || rows["cloud_song"] < 1 {
			t.Fatalf("the console's rows: %v", rows)
		}
	})

	t.Run("a local model calls Kyro Cloud's tools", func(t *testing.T) {
		before := len(fakeServiceRequests(t, c))
		o, e, err := kp("Draw a lighthouse [picture]", "fake/fake-model")
		if err != nil {
			t.Fatalf("%v\n%s\n%s", err, o, e)
		}
		var res struct {
			Media []map[string]any `json:"media"`
		}
		if json.Unmarshal([]byte(o), &res); len(res.Media) != 1 || res.Media[0]["kind"] != "image" {
			t.Fatalf("media: %s", o)
		}
		if !has(model.offered(-2), "make_picture") || !has(model.offered(-2), "make_song") {
			t.Fatalf("the tools offered: %v", model.offered(-2))
		}
		after := fakeServiceRequests(t, c)
		if len(after) <= before || !strings.HasPrefix(after[len(after)-1], "/v1/images/generations") {
			t.Fatalf("the service got: %v", after[before:])
		}
	})

	t.Run("the key is nowhere", func(t *testing.T) {
		kb, err := os.ReadFile(filepath.Join(c.dir, "cloud.key"))
		key := strings.TrimSpace(string(kb))
		if err != nil || len(key) < 20 {
			t.Fatalf("the fake service's key: %v", err)
		}
		if n := c.must("leaks"); n != "0" {
			t.Fatalf("the key is in the console's logs, rows or audit %s times", n)
		}
		if n := grepTree(home, key); n != 0 {
			t.Fatalf("the key is in Kyro's home %d times", n)
		}
	})

	t.Run("switched off in a conversation", func(t *testing.T) {
		cmd := exec.Command(kyro, "--rpc", "--model", "fake/fake-model", "--mode", "auto", "--trust")
		cmd.Dir, cmd.Env = project, os.Environ()
		in, _ := cmd.StdinPipe()
		out, _ := cmd.StdoutPipe()
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { in.Close(); cmd.Wait() }()
		evs := bufio.NewScanner(out)
		evs.Buffer(make([]byte, 1<<20), 64<<20)
		send := func(v map[string]any) {
			b, _ := json.Marshal(v)
			fmt.Fprintln(in, string(b))
		}
		var tools []map[string]any
		await := func(kind string) map[string]any {
			for evs.Scan() {
				var ev map[string]any
				if json.Unmarshal(evs.Bytes(), &ev) != nil {
					continue
				}
				if ev["type"] == "tool_end" {
					tools = append(tools, ev)
				}
				if ev["type"] == kind {
					return ev
				}
			}
			t.Fatalf("no %s", kind)
			return nil
		}
		send(map[string]any{"type": "prompt", "text": "hello"})
		await("done")
		first := model.offered(-1)
		if !has(first, "make_picture") {
			t.Fatalf("the first request: %v", first)
		}
		c.must("cloud tester off")
		before := len(fakeServiceRequests(t, c))
		send(map[string]any{"type": "prompt", "text": "now draw it [picture]"})
		await("done")
		if !has(model.offered(-2), "make_picture") {
			t.Fatalf("the tools left the conversation's list: %v", model.offered(-2))
		}
		if len(tools) == 0 || tools[len(tools)-1]["tool"] != "make_picture" || tools[len(tools)-1]["error"] != true ||
			!strings.Contains(fmt.Sprint(tools[len(tools)-1]["result"]), "Kyro Cloud is switched off for your account.") {
			t.Fatalf("the call while off: %v", tools)
		}
		if after := fakeServiceRequests(t, c); len(after) != before {
			t.Fatalf("the service got a request while off: %v", after[before:])
		}
		send(map[string]any{"type": "prompt", "text": "again [picture]"})
		await("done")
		if last := tools[len(tools)-1]; last["error"] != true || !strings.Contains(fmt.Sprint(last["result"]), "switched off") {
			t.Fatalf("the second call while off: %v", last)
		}
		send(map[string]any{"type": "new"})
		await("new_session")
		send(map[string]any{"type": "prompt", "text": "hello again"})
		await("done")
		if has(model.offered(-1), "make_picture") {
			t.Fatalf("after /new the tools are still offered: %v", model.offered(-1))
		}
		c.must("cloud tester on")
	})

	t.Run("switched off", func(t *testing.T) {
		c.must("cloud tester off")
		defer c.must("cloud tester on")
		o, e, err := kp("Draw a fox [call:make_picture]", "Kyro Cloud/Sparky")
		if err == nil || !strings.Contains(o+e, "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.") {
			t.Fatalf("off: %v\n%s\n%s", err, o, e)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		s, _ := config.Load()
		for _, m := range listModels(ctx, s) {
			if strings.HasPrefix(m.Provider, kyroCloudName) {
				t.Fatalf("Kyro Cloud listed while off: %+v", m)
			}
		}
		_, e, err = kp("Draw a fox [picture]", "fake/fake-model")
		if err != nil {
			t.Fatalf("the fake model: %v\n%s", err, e)
		}
		for i := model.requests() - 1; i >= 0 && i >= model.requests()-2; i-- {
			if has(model.offered(i), "make_picture") {
				t.Fatalf("make_picture offered while off: %v", model.offered(i))
			}
		}
	})
}
