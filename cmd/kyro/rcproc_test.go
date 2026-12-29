package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// The process tests run the built kyro, as a release is built, and only
// ever stop or end processes they started: every run goes through runKyro,
// which sets KYRO_HOME to the test's own folder and KYRO_KILL_SCOPE to the
// folder this package's tests start everything from, so kyro --kill, kyro
// stop all and kyro ps --all look at nothing else.

const rcToken = "kyro_at_0000000000000000000000000000000000000000r1"

var (
	procOnce sync.Once
	procDir  string // KYRO_KILL_SCOPE: the built kyro and every program the tests start
	procBin  string
	procErr  error
	procOut  []byte
)

// standInEnv makes a copy of the test program wait two minutes: go test's
// binary is not Kyro Code. A copy of the system's sleep does not do
// everywhere: where all of coreutils is one program, it goes by its name.
const standInEnv = "KYRO_TEST_STAND_IN"

// standIn is a program that is not Kyro Code, and what makes it run for two
// minutes.
func standIn() (src string, args, env []string) {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"), []string{"-n", "120", "127.0.0.1"}, nil
	}
	return os.Args[0], nil, []string{standInEnv + "=1"}
}

func TestMain(m *testing.M) {
	if os.Getenv(standInEnv) != "" {
		time.Sleep(2 * time.Minute)
		return
	}
	done := testHome()
	code := m.Run()
	done()
	if procDir != "" {
		os.RemoveAll(procDir)
	}
	os.Exit(code)
}

// kyroBinary is Kyro Code built once per package run, as a release is.
func kyroBinary(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("starts Kyro Code processes")
	}
	procOnce.Do(func() {
		if procDir, procErr = os.MkdirTemp("", "kyro-cmd-test-"); procErr != nil {
			return
		}
		procBin = filepath.Join(procDir, "bin", "kyro"+exe())
		gobin := filepath.Join(runtime.GOROOT(), "bin", "go")
		if _, err := os.Stat(gobin + exe()); err != nil {
			gobin = "go"
		}
		procOut, procErr = exec.Command(gobin, "build", "-trimpath", "-ldflags",
			"-s -w -X github.com/sirxsniper/kyro-harness/internal/version.Version=v0.1.69-test", "-o", procBin, ".").CombinedOutput()
	})
	if procErr != nil {
		t.Fatalf("building kyro: %v\n%s", procErr, procOut)
	}
	return procBin
}

func exe() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// fakeModelServer is an OpenAI-compatible model server: its models (with
// load state when loaded is set), and a reply for each chat request from
// reply (the stream's data lines; nil: a plain reply), recording the last
// message of each.
type fakeModelServer struct {
	*httptest.Server
	mu     sync.Mutex
	loaded map[string]bool
	reply  func(last string, n int) []string
	got    []string
}

func newFakeModelServer(t *testing.T) *fakeModelServer {
	f := &fakeModelServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			f.mu.Lock()
			var rows []string
			for _, id := range []string{"velo", "kryo"} {
				row := fmt.Sprintf(`{"id": %q, "name": %q, "context_length": 262144`, id, strings.ToUpper(id[:1])+id[1:])
				if l, ok := f.loaded[id]; ok {
					row += fmt.Sprintf(`, "loaded": %v`, l)
				}
				rows = append(rows, row+"}")
			}
			f.mu.Unlock()
			fmt.Fprintf(w, `{"data": [%s]}`, strings.Join(rows, ","))
			return
		}
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		last := ""
		if len(body.Messages) > 0 {
			last = session.FlatText(body.Messages[len(body.Messages)-1].Content)
		}
		f.mu.Lock()
		if len(body.Messages) > 0 {
			f.got = append(f.got, last)
		}
		n := len(f.got)
		reply := f.reply
		f.mu.Unlock()
		var chunks []string
		if reply != nil && len(body.Messages) > 0 {
			chunks = reply(last, n)
		}
		if chunks == nil {
			chunks = []string{`{"choices":[{"delta":{"content":"Hello from the fake model."},"finish_reason":"stop"}]}`}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeModelServer) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

// shellCall is a model's reply calling run_shell_command with command.
func shellCall(id, command string) []string {
	a, _ := json.Marshal(map[string]string{"command": command})
	b, _ := json.Marshal(string(a))
	return []string{fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":"run_shell_command","arguments":%s}}]}}]}`, id, b),
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`}
}

// saveSignIn signs the console at base in with the fake console's token.
func saveSignIn(t *testing.T, base string) {
	t.Helper()
	if _, err := signin.Save("kyro", &signin.Stored{Console: base, TokenURL: base + "/oauth/token", RevokeURL: base + "/oauth/revoke",
		Access: rcToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_000000000000000000000000000000000000000000r1",
		RefreshUntil: time.Now().Add(24 * time.Hour), SignedIn: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07]*\x07`)

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

// kyroEnv is a Kyro folder signed in to a fake console, with a fake model,
// and a project folder.
type kyroEnv struct {
	t       *testing.T
	bin     string
	home    string
	proj    string
	console *remotetest.Console
	model   *fakeModelServer
}

func newKyroEnv(t *testing.T) *kyroEnv {
	t.Helper()
	bin := kyroBinary(t)
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home) // the registry this test reads is the processes'
	t.Setenv("KYRO_KILL_SCOPE", procDir)
	c := remotetest.New(t, rcToken)
	m := newFakeModelServer(t)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{
  "providers": [
    {"name": "kyro", "base_url": "`+c.Base()+`/v1", "preset": "kyro"},
    {"name": "fake", "base_url": "`+m.URL+`/v1"}
  ],
  "model": {"provider": "fake", "model": "velo"}
}`)
	saveSignIn(t, c.Base())
	e := &kyroEnv{t: t, bin: bin, home: home, proj: t.TempDir(), console: c, model: m}
	t.Cleanup(e.endAll)
	return e
}

// runKyro runs kyro with args in dir and returns what it printed and its
// exit code. It is the only way the tests run kyro: KYRO_HOME and
// KYRO_KILL_SCOPE are always set.
func (e *kyroEnv) runKyro(dir string, args ...string) (string, int) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir, "NO_COLOR=1")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatalf("kyro %v: %v", args, err)
	}
	return stripANSI(out.String()), code
}

// endAll stops every background session the test started, and ends what is
// left of the processes it started.
func (e *kyroEnv) endAll() {
	e.runKyro(e.proj, "stop", "all", "--timeout", "5")
	for _, en := range append(bg.Entries(), bg.ProcEntries()...) {
		if p, err := os.FindProcess(en.PID); err == nil && strings.HasPrefix(en.Exe, procDir) {
			p.Kill()
		}
	}
	time.Sleep(200 * time.Millisecond)
}

// wait waits up to 20 seconds for cond.
func (e *kyroEnv) wait(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("%s: not within 20s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var sessionRE = regexp.MustCompile(`Session ([0-9a-f]{6,}) `)

// started is the run id kyro --rc printed.
func started(t *testing.T, out string) string {
	t.Helper()
	m := sessionRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no session id in:\n%s", out)
	}
	return m[1]
}

// psJSON is kyro ps --output json.
func (e *kyroEnv) psJSON(all bool) []bg.Entry {
	args := []string{"ps", "--output", "json"}
	if all {
		args = append(args, "--all")
	}
	out, _ := e.runKyro(e.proj, args...)
	var es []bg.Entry
	json.Unmarshal([]byte(strings.TrimSpace(out)), &es)
	return es
}

func (e *kyroEnv) frames() string {
	b, _ := json.Marshal(e.console.All())
	return string(b)
}

// TestBackgroundStartDetaches: kyro --rc starts a session in the
// background and gives the prompt back with the page's address; the
// session keeps running, works on the first message, and kyro ps, kyro
// logs and kyro stop see it; stopped, it says bye and leaves ended.json.
func TestBackgroundStartDetaches(t *testing.T) {
	e := newKyroEnv(t)
	e.model.reply = func(last string, n int) []string {
		if strings.Contains(last, "hello") {
			return []string{`{"choices":[{"delta":{"content":"Hi from the fake model."},"finish_reason":"stop"}]}`}
		}
		return nil
	}
	start := time.Now()
	out, code := e.runKyro(e.proj, "--rc", "--trust", "--bypass", "hello")
	if code != 0 || time.Since(start) > 25*time.Second {
		t.Fatalf("exit %d after %s:\n%s", code, time.Since(start), out)
	}
	url := e.console.Base() + "/remote/" + remotetest.RemoteID
	if !strings.Contains(out, url) || !strings.Contains(out, "Kyro Code runs in the background with remote control on") || !strings.Contains(out, "Bypass") {
		t.Fatalf("output:\n%s", out)
	}
	id := started(t, out)
	en, err := bg.Read(id)
	if err != nil || !liveCode(en) {
		t.Fatalf("the session does not run after the start returned: %+v %v", en, err)
	}
	if h := e.console.Hellos(); len(h) != 1 || h[0]["session"] != session.DerivedRemoteID(en.Conversation.Log) {
		t.Fatalf("hellos: %v (conversation %s)", h, en.Conversation.Log)
	}
	e.wait("the model got hello", func() bool {
		for _, s := range e.model.seen() {
			if strings.Contains(s, "hello") {
				return true
			}
		}
		return false
	})
	e.wait("kyro ps says idle", func() bool {
		for _, p := range e.psJSON(false) {
			if p.ID == id && p.State == bg.StateIdle && p.Mode == "bypass" {
				return true
			}
		}
		return false
	})
	if out, _ := e.runKyro(e.proj, "ps"); !strings.Contains(out, id) || !strings.Contains(out, url) {
		t.Fatalf("kyro ps:\n%s", out)
	}
	e.wait("kyro logs has the reply", func() bool {
		out, _ := e.runKyro(e.proj, "logs", id)
		return strings.Contains(out, "message   from the terminal: hello") && strings.Contains(out, "reply     Hi from the fake model.")
	})
	stopAt := time.Now()
	out, code = e.runKyro(e.proj, "stop", id)
	if code != 0 || !strings.Contains(out, "Stopped "+id) || !strings.Contains(out, "said bye to the console; the conversation is saved. kyro --rc --resume "+id+" goes on in the same chat.") {
		t.Fatalf("kyro stop: %d\n%s", code, out)
	}
	if time.Since(stopAt) > 8*time.Second {
		t.Fatalf("stop took %s", time.Since(stopAt))
	}
	if bg.Alive(en.PID, en.Created) {
		t.Fatal("the process still runs")
	}
	if !strings.Contains(e.frames(), `"type":"bye"`) {
		t.Fatal("the console got no bye")
	}
	if _, err := bg.Read(id); err == nil {
		t.Fatal("the entry stays")
	}
	ended, err := bg.ReadEnded(id)
	if err != nil || !strings.Contains(strings.ToLower(ended.Why), "stopped by kyro stop") {
		t.Fatalf("ended.json: %+v %v", ended, err)
	}
	if out, _ := e.runKyro(e.proj, "stop", id); !strings.Contains(out, id+" had already ended: Stopped by kyro stop") {
		t.Fatalf("stopped again:\n%s", out)
	}
}

// TestRestartLandsInTheSameChat: after a stop, kyro --rc in the same
// folder goes on with the same conversation under the same remote id, and
// sends the history; --new is another chat.
func TestRestartLandsInTheSameChat(t *testing.T) {
	e := newKyroEnv(t)
	out, code := e.runKyro(e.proj, "--rc", "--trust", "remember the word teapot")
	if code != 0 {
		t.Fatalf("first start: %d\n%s", code, out)
	}
	id := started(t, out)
	e.wait("the first turn", func() bool { en, _ := bg.Read(id); return en.State == bg.StateIdle && en.Conversation.Turns == 1 })
	first := fmt.Sprint(e.console.Hellos()[0]["session"])
	if out, code := e.runKyro(e.proj, "stop", id); code != 0 {
		t.Fatalf("stop: %s", out)
	}
	out, code = e.runKyro(e.proj, "--rc")
	if code != 0 || !strings.Contains(out, "Continuing “remember the word teapot” (1 turn) in the same chat as before") || started(t, out) != id {
		t.Fatalf("restart: %d\n%s", code, out)
	}
	h := e.console.Hellos()
	if len(h) != 2 || fmt.Sprint(h[1]["session"]) != first {
		t.Fatalf("hellos: %v", h)
	}
	e.wait("the history in a snapshot", func() bool {
		for _, f := range e.console.All() {
			if f["type"] == "snapshot" {
				b, _ := json.Marshal(f)
				if strings.Contains(string(b), `"history"`) && strings.Contains(string(b), "remember the word teapot") {
					return true
				}
			}
		}
		return false
	})
	// --timeout 0 waits as long as the session takes, never by force, and a
	// session that stops is no failure.
	if out, code := e.runKyro(e.proj, "stop", id, "--timeout", "0"); code != 0 || !strings.Contains(out, "Stopped "+id) {
		t.Fatalf("stop --timeout 0: %d\n%s", code, out)
	}
	out, code = e.runKyro(e.proj, "--rc", "--new")
	if code != 0 {
		t.Fatalf("--new: %d\n%s", code, out)
	}
	h = e.console.Hellos()
	if len(h) != 3 || fmt.Sprint(h[2]["session"]) == first {
		t.Fatalf("--new reused the chat: %v", h)
	}
}

// TestTwoStartsOneSession: two kyro --rc at once on one conversation run
// one session; the other start says it already runs, and the console sees
// one hello and no replaced connection.
func TestTwoStartsOneSession(t *testing.T) {
	e := newKyroEnv(t)
	out, code := e.runKyro(e.proj, "--rc", "--trust", "start here")
	if code != 0 {
		t.Fatalf("first: %s", out)
	}
	id := started(t, out)
	e.wait("idle", func() bool { en, _ := bg.Read(id); return en.State == bg.StateIdle })
	e.runKyro(e.proj, "stop", id)
	hellos := len(e.console.Hellos())
	var wg sync.WaitGroup
	outs := make([]string, 2)
	codes := make([]int, 2)
	for i := range outs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outs[i], codes[i] = e.runKyro(e.proj, "--rc")
		}(i)
	}
	wg.Wait()
	running, already := 0, 0
	for i := range outs {
		switch {
		case codes[i] == 0 && strings.Contains(outs[i], "Already running"):
			already++
		case codes[i] == 0 && strings.Contains(outs[i], "Kyro Code runs in the background"):
			running++
		}
	}
	if running != 1 || already != 1 {
		t.Fatalf("two starts:\n%d %s\n%d %s", codes[0], outs[0], codes[1], outs[1])
	}
	time.Sleep(500 * time.Millisecond)
	if got := len(e.console.Hellos()) - hellos; got != 1 {
		t.Fatalf("%d hellos", got)
	}
	if strings.Contains(e.frames(), "4002") {
		t.Fatal("a connection was replaced")
	}
	n := 0
	for _, en := range bg.Entries() {
		if liveCode(en) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d sessions run", n)
	}
}

// TestForegroundSession: kyro --rc --fg runs the session in this terminal:
// the address once connected, what it does on stderr, listed by kyro ps as
// in the foreground, and kyro stop ends it with bye and exit 0.
func TestForegroundSession(t *testing.T) {
	e := newKyroEnv(t)
	cmd := exec.Command(e.bin, "--rc", "--fg", "--trust", "say hi")
	cmd.Dir = e.proj
	cmd.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir, "NO_COLOR=1")
	var stdout, stderr syncBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer cmd.Process.Kill()
	var en bg.Entry
	e.wait("connected in the foreground", func() bool {
		for _, s := range bg.Entries() {
			if s.PID == cmd.Process.Pid && s.Foreground && s.Remote != nil && s.Remote.URL != "" {
				en = s
				return true
			}
		}
		return false
	})
	e.wait("the address printed", func() bool {
		return strings.Contains(stdout.String(), e.console.Base()+"/remote/"+remotetest.RemoteID) && strings.Contains(stdout.String(), "Session "+en.ID)
	})
	e.wait("the reply on stderr", func() bool { return strings.Contains(stderr.String(), "reply     Hello from the fake model.") })
	if out, code := e.runKyro(e.proj, "stop", en.ID); code != 0 {
		t.Fatalf("stop: %s", out)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v\n%s", err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it did not end")
	}
	if !strings.Contains(e.frames(), `"type":"bye"`) || !strings.Contains(stderr.String(), "ended     saved") {
		t.Fatalf("no bye, or no end line:\n%s", stderr.String())
	}
}

// TestRefusesAConversationOpenElsewhere: kyro --rpc -c holds the newest
// conversation; kyro --rc --continue is refused, naming its PID.
func TestRefusesAConversationOpenElsewhere(t *testing.T) {
	e := newKyroEnv(t)
	if out, code := e.runKyro(e.proj, "--trust", "-p", "say hi"); code != 0 {
		t.Fatalf("-p: %s", out)
	}
	rpc := exec.Command(e.bin, "--rpc", "-c")
	rpc.Dir = e.proj
	rpc.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir)
	in, _ := rpc.StdinPipe()
	var rpcOut bytes.Buffer
	rpc.Stdout = &rpcOut
	if err := rpc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		rpc.Wait()
	}()
	e.wait("the rpc session registered", func() bool {
		for _, p := range bg.ProcEntries() {
			if p.PID == rpc.Process.Pid {
				return true
			}
		}
		return false
	})
	out, code := e.runKyro(e.proj, "--rc", "--continue")
	want := fmt.Sprintf("“say hi” is open in Kyro Code in another window (PID %d, since ", rpc.Process.Pid)
	if code != 1 || !strings.Contains(out, want) || !strings.Contains(out, "--new starts a fresh conversation") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if len(e.console.Hellos()) != 0 {
		t.Fatal("a hello was sent")
	}
}

// TestPageEndEndsIt: End on the page ends a background session, and kyro
// ps lists it as ended with the console's words.
func TestPageEndEndsIt(t *testing.T) {
	e := newKyroEnv(t)
	out, code := e.runKyro(e.proj, "--rc", "--trust")
	if code != 0 {
		t.Fatalf("start: %s", out)
	}
	id := started(t, out)
	en, _ := bg.Read(id)
	e.console.CloseWith(4000, "")
	e.wait("ended", func() bool { return !bg.Alive(en.PID, en.Created) })
	out, _ = e.runKyro(e.proj, "ps")
	if !strings.Contains(out, "Ended in the last day") || !strings.Contains(out, id) || !strings.Contains(out, "Remote control was ended on the console.") {
		t.Fatalf("kyro ps:\n%s", out)
	}
}

// TestConsoleRefusesBeforeReady: a console that refuses remote control
// (two-step sign-in off) gives exit 1 with its words; nothing is left.
func TestConsoleRefusesBeforeReady(t *testing.T) {
	e := newKyroEnv(t)
	e.console.Refuse = &remotetest.Refusal{Status: 403, Code: "two_step_required", Message: "two-step"}
	out, code := e.runKyro(e.proj, "--rc", "--trust")
	if code != 1 || !strings.Contains(out, "Turn on two-step sign-in on the console (Profile › Security) to use remote control.") || !strings.Contains(out, "Nothing is left running.") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	time.Sleep(300 * time.Millisecond)
	for _, en := range bg.Entries() {
		if liveCode(en) {
			t.Fatalf("left running: %+v", en)
		}
	}
}

// engineLike starts a copy of another program named like the Kyro engine
// in folder dir (inside the tests' scope), running for two minutes.
func engineLike(t *testing.T, dir string) *exec.Cmd {
	t.Helper()
	src, args, env := standIn()
	dst := filepath.Join(dir, "kyro"+exe())
	os.MkdirAll(dir, 0o755)
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(dst, args...)
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill() // the test ends what it started itself
		cmd.Wait()
	})
	return cmd
}

// TestKillLeavesTheEngineAlone: kyro --kill ends the Kyro Code processes
// (a background session with bye, an --rpc holder) and never a program
// named like Kyro Code that is not it (the engine's kyro.exe, a test
// stage's), which it lists as left alone.
func TestKillLeavesTheEngineAlone(t *testing.T) {
	e := newKyroEnv(t)
	base := filepath.Join(procDir, t.Name())
	engine := engineLike(t, filepath.Join(base, "Kyro Engine", "engine", "bin"))
	stage := engineLike(t, filepath.Join(base, "basalt-baseline", "stage"))
	out, code := e.runKyro(e.proj, "--rc", "--trust")
	if code != 0 {
		t.Fatalf("start: %s", out)
	}
	id := started(t, out)
	other := t.TempDir()
	e.runKyro(other, "--trust", "-p", "hi")
	rpc := exec.Command(e.bin, "--rpc", "-c")
	rpc.Dir = other
	rpc.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir)
	in, _ := rpc.StdinPipe()
	if err := rpc.Start(); err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	rpcDone := make(chan struct{})
	go func() { rpc.Wait(); close(rpcDone) }()
	e.wait("the rpc session registered", func() bool {
		for _, p := range bg.ProcEntries() {
			if p.PID == rpc.Process.Pid {
				return true
			}
		}
		return false
	})
	out, code = e.runKyro(e.proj, "--kill", "--timeout", "5")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, want := range []string{"Stopping 2 Kyro Code processes", id, "said bye to the console, saved", fmt.Sprintf("PID %d", rpc.Process.Pid),
		"Left alone: " + engine.Path + fmt.Sprintf(" (PID %d): not Kyro Code.", engine.Process.Pid),
		"Left alone: " + stage.Path + fmt.Sprintf(" (PID %d): not Kyro Code.", stage.Process.Pid)} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	select {
	case <-rpcDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the rpc session still runs")
	}
	if !strings.Contains(e.frames(), `"type":"bye"`) {
		t.Fatal("no bye from the background session")
	}
	for _, c := range []*exec.Cmd{engine, stage} {
		created, err := bg.CreatedOf(c.Process.Pid)
		if err != nil || !bg.Alive(c.Process.Pid, created) {
			t.Fatalf("%s was ended", c.Path)
		}
	}
}

// findProc is the process that runs the program file at path, with its
// creation time (0 when none does).
func findProc(path string) (int, string) {
	table, _ := bg.Processes()
	for _, p := range table {
		if p.Image != "" && samePathName(p.Image, path) {
			return p.PID, p.Created
		}
	}
	return 0, ""
}

// TestKillLeavesWhatASessionStarted: a background session whose command
// runs an engine-like program (a copy of another program named kyro in
// Kyro Engine/engine/bin) is asked to stop by kyro --kill: it lets go of
// the command, says bye and ends, and the program runs on, named as left
// running. Before, the session ended the command's whole tree (taskkill /T
// /F, or SIGTERM then SIGKILL to its group) on its way out.
func TestKillLeavesWhatASessionStarted(t *testing.T) {
	e := newKyroEnv(t)
	engine := filepath.Join(procDir, t.Name(), "Kyro Engine", "engine", "bin", "kyro"+exe())
	src, args, env := standIn()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(engine), 0o755)
	if err := os.WriteFile(engine, b, 0o755); err != nil {
		t.Fatal(err)
	}
	command := strings.TrimSpace(fmt.Sprintf("%s %q %s", strings.Join(env, " "), filepath.ToSlash(engine), strings.Join(args, " "))) + " > /dev/null 2>&1"
	e.model.reply = func(last string, n int) []string {
		if strings.Contains(last, "start the engine") {
			return shellCall("c1", command)
		}
		return nil
	}
	out, code := e.runKyro(e.proj, "--rc", "--trust", "--bypass", "start the engine")
	if code != 0 {
		t.Fatalf("start: %d\n%s", code, out)
	}
	id := started(t, out)
	en, _ := bg.Read(id)
	var pid int
	var created string
	e.wait("the engine-like program runs", func() bool { pid, created = findProc(engine); return pid != 0 })
	t.Cleanup(func() {
		// The test ends what its session's tool started, itself.
		if p, c := findProc(engine); p == pid && c == created {
			if pr, err := os.FindProcess(pid); err == nil {
				pr.Kill()
			}
		}
	})
	e.wait("working", func() bool { got, _ := bg.Read(id); return got.State == bg.StateWorking })
	out, code = e.runKyro(e.proj, "--kill", "--timeout", "8")
	if code != 0 {
		logs, _ := e.runKyro(e.proj, "logs", id)
		t.Fatalf("kyro --kill: %d\n%s\nkyro logs:\n%s", code, out, logs)
	}
	for _, want := range []string{id, "said bye to the console, saved", "Left running:", fmt.Sprintf("(PID %d)", pid)} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ended by force") {
		t.Errorf("the session was ended by force:\n%s", out)
	}
	if bg.Alive(en.PID, en.Created) {
		t.Fatal("the session still runs")
	}
	time.Sleep(time.Second)
	if !bg.Alive(pid, created) {
		t.Fatalf("the program the session started was ended:\n%s", out)
	}
}

// TestEndingCommandsTakeNoWords: kyro kill the dev server, kyro --kill now
// and kyro stop all the servers are refused with how to quote them, and
// end nothing: the background session started first still runs.
func TestEndingCommandsTakeNoWords(t *testing.T) {
	e := newKyroEnv(t)
	out, code := e.runKyro(e.proj, "--rc", "--trust")
	if code != 0 {
		t.Fatalf("start: %s", out)
	}
	id := started(t, out)
	en, _ := bg.Read(id)
	refused := func(what, out string, code int, want string) {
		t.Helper()
		if code == 0 || !strings.Contains(out, want) {
			t.Errorf("kyro %s: exit %d\n%s", what, code, out)
		}
	}
	out, code = e.runKyro(e.proj, "kill", "the", "dev", "server")
	refused("kill the dev server", out, code, `kyro --kill takes no words (only --timeout <s>): "the dev server". To give Kyro Code a first message, put it in quotes: kyro "kill the dev server"`)
	out, code = e.runKyro(e.proj, "--kill", "now")
	refused("--kill now", out, code, `kyro --kill takes no words (only --timeout <s>): "now"`)
	out, code = e.runKyro(e.proj, "-C", e.proj, "--kill", "now")
	refused("-C <dir> --kill now", out, code, `kyro --kill takes no words (only --timeout <s>): "now"`)
	out, code = e.runKyro(e.proj, "--kill", "--timeout", "-1")
	refused("--kill --timeout -1", out, code, "--timeout takes seconds, 0 or more")
	out, code = e.runKyro(e.proj, "stop", "all", "the", "servers")
	refused("stop all the servers", out, code, `kyro stop takes one session id, or all: "all the servers"`)
	out, code = e.runKyro(e.proj, "stop", id, "--timeout", "-2")
	refused("stop <id> --timeout -2", out, code, "--timeout takes seconds, 0 or more")
	if !bg.Alive(en.PID, en.Created) {
		t.Fatal("a refused command ended the background session")
	}
}

// TestKillFromInsideKyro: kyro --kill run by a tool of a Kyro Code leaves
// that Kyro Code alone, and says so.
func TestKillFromInsideKyro(t *testing.T) {
	e := newKyroEnv(t)
	e.runKyro(e.proj, "--trust", "-p", "warm up") // trusts the folder
	e.model.mu.Lock()
	e.model.got = nil
	e.model.reply = func(last string, n int) []string {
		if n == 1 {
			return shellCall("c1", fmt.Sprintf("%q --kill --timeout 2", filepath.ToSlash(e.bin)))
		}
		return nil
	}
	e.model.mu.Unlock()
	rpc := exec.Command(e.bin, "--rpc", "--mode", "bypass")
	rpc.Dir = e.proj
	rpc.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir)
	in, _ := rpc.StdinPipe()
	var outBuf syncBuffer
	rpc.Stdout = &outBuf
	if err := rpc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		rpc.Wait()
	}()
	fmt.Fprintln(in, `{"type": "prompt", "text": "end the others"}`)
	e.wait("the tool's result", func() bool {
		for _, s := range e.model.seen() {
			if strings.Contains(s, "Left alone: the Kyro Code that ran this command") {
				return true
			}
		}
		return false
	})
	created, _ := bg.CreatedOf(rpc.Process.Pid)
	if !bg.Alive(rpc.Process.Pid, created) {
		t.Fatal("the Kyro Code that ran kyro --kill was ended")
	}
}

// syncBuffer is a buffer written by one goroutine and read by another.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestKillTestsAreScoped: every test that runs kyro --kill or kyro stop
// all does it through runKyro, which keeps it to the tests' own processes.
func TestKillTestsAreScoped(t *testing.T) {
	files, _ := filepath.Glob("*_test.go")
	kill := regexp.MustCompile(`"--kill"|"kill"|"stop",\s*"all"`)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for i, line := range strings.Split(string(b), "\n") {
			if !kill.MatchString(line) || strings.Contains(line, "regexp.MustCompile") {
				continue
			}
			if strings.Contains(line, "runKyro(") || strings.Contains(line, "parseFlags(") || strings.Contains(line, "range []string{") {
				continue
			}
			t.Errorf("%s:%d runs kyro --kill or stop all without runKyro: %s", f, i+1, strings.TrimSpace(line))
		}
	}
	b, _ := os.ReadFile("rcproc_test.go")
	if !strings.Contains(string(b), `"KYRO_KILL_SCOPE="+procDir`) {
		t.Fatal("runKyro does not set KYRO_KILL_SCOPE")
	}
}
