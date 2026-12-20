package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// fakeModel is an OpenAI-compatible model server that answers each chat
// request with the next scripted reply (the data lines of its stream); a
// request whose last message holds blockOn waits until it is cancelled. It
// counts requests and keeps the last message of each.
type fakeModel struct {
	*httptest.Server
	mu      sync.Mutex
	replies [][]string
	n       int
	got     []string
	blockOn string
}

func newFakeModel(t *testing.T, replies ...[]string) *fakeModel {
	f := &fakeModel{replies: replies}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data": [{"id": "velo", "context_length": 262144}]}`)
			return
		}
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		i := f.n
		if len(body.Messages) > 0 {
			f.n++ // a request with no conversation (a warm-up) takes no scripted reply
		} else {
			i = len(f.replies)
		}
		last := ""
		if len(body.Messages) > 0 {
			last = session.FlatText(body.Messages[len(body.Messages)-1].Content)
			f.got = append(f.got, last)
		}
		chunks := []string{`{"choices":[{"delta":{"content":"Done."},"finish_reason":"stop"}]}`}
		if i < len(f.replies) {
			chunks = f.replies[i]
		}
		block := f.blockOn != "" && strings.Contains(last, f.blockOn)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if block {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeModel) requests() (int, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n, append([]string(nil), f.got...)
}

func toolCall(id, name string, args map[string]any) []string {
	a, _ := json.Marshal(args)
	b, _ := json.Marshal(string(a))
	return []string{fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}]}}]}`, id, name, b), `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`}
}

func textReply(s string) []string {
	b, _ := json.Marshal(s)
	return []string{fmt.Sprintf(`{"choices":[{"delta":{"content":%s},"finish_reason":"stop"}]}`, b)}
}

// hlRun is a session without a screen running in this process against the
// fake console and the fake model.
type hlRun struct {
	t     *testing.T
	c     *remotetest.Console
	model *fakeModel
	b     *Bridge
	root  string
	log   string
	id    string
	done  chan Ended
	fin   chan struct{} // closed once RunHeadless returned
	reg   *bg.Reg
}

// freshStyles: the test set the terminal's state itself (keepStyles).
var freshStyles bool

// keepStyles saves the colours and the terminal's answers a session
// without a screen settles, and gives them back after the test; with
// fresh, the terminal's state is as before any question (so a question
// asked would show).
func keepStyles(t *testing.T, fresh bool) {
	prepareTerminal()
	p, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	termMu.Lock()
	why := coloursAre
	termMu.Unlock()
	if fresh {
		bgOnce = sync.Once{}
	}
	t.Cleanup(func() {
		bgOnce.Do(func() {})
		termMu.Lock()
		coloursAre = why
		termMu.Unlock()
		lipgloss.SetColorProfile(p)
		lipgloss.SetHasDarkBackground(dark)
		buildStyles()
	})
}

func startHeadless(t *testing.T, mode permission.Mode, first string, replies ...[]string) *hlRun {
	t.Helper()
	if !freshStyles {
		keepStyles(t, false)
	}
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	c := remotetest.New(t, rcToken)
	fm := newFakeModel(t, replies...)
	root := t.TempDir()
	sess := t.TempDir()
	log, err := session.New(sess)
	if err != nil {
		t.Fatal(err)
	}
	b := NewBridge()
	cl := provider.New(fm.URL+"/v1", "")
	a := agent.New(agent.Config{Root: root, Main: agent.Model{Provider: "fake", Client: cl, Info: provider.ModelInfo{ID: "velo", Name: "Velo", Context: 262144}},
		Mode: mode, Log: log, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "test", Wakes: true, Shell: tools.DefaultShell()}, b)
	s := &config.Settings{Providers: []config.Provider{
		{Name: "kyro", Kind: "openai", BaseURL: c.Base() + "/v1", Preset: kyroPreset},
		{Name: "fake", Kind: "openai", BaseURL: fm.URL + "/v1"},
	}}
	u := c.Base()
	if _, err := signin.Save("kyro", &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke",
		Access: rcToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_000000000000000000000000000000000000000000r1",
		RefreshUntil: time.Now().Add(24 * time.Hour), SignedIn: time.Now()}); err != nil {
		t.Fatal(err)
	}
	id := "abc123"
	reg, err := bg.Register(bg.Entry{ID: id, Kind: bg.KindRemote, Folder: root, State: bg.StateStarting}, "v0.1.69-test")
	if err != nil {
		t.Fatal(err)
	}
	r := &hlRun{t: t, c: c, model: fm, b: b, root: root, log: log.Path, id: id, done: make(chan Ended, 1), fin: make(chan struct{}), reg: reg}
	o := Options{Agent: a, Root: root, Settings: s, MemDir: t.TempDir(), Version: "v0.1.69-test", SessionsDir: sess, FirstMessage: first, Registry: reg,
		NewSession: func() error {
			l, err := session.New(sess)
			if err != nil {
				return err
			}
			a.SetLog(l)
			return nil
		}}
	go func() {
		end, _ := RunHeadless(b, o, Headless{RunID: id, Dir: bg.RunFolder(id), Machine: "Test-PC"})
		log.Close()
		r.done <- end
		close(r.fin)
	}()
	t.Cleanup(func() {
		select {
		case <-r.fin:
		default:
			b.send(hlStopMsg{by: "the test", force: true})
			select {
			case <-r.fin:
			case <-time.After(10 * time.Second):
			}
		}
	})
	return r
}

// wait waits up to 15 seconds for cond.
func (r *hlRun) wait(what string, cond func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e, _ := bg.Read(r.id)
			b, _ := os.ReadFile(filepath.Join(bg.RunFolder(r.id), "session.log"))
			r.t.Fatalf("%s: not within 15s (entry %+v)\nsession.log:\n%s", what, e, b)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// entry is the session's registry entry now.
func (r *hlRun) entry() bg.Entry {
	e, _ := bg.Read(r.id)
	return e
}

// item finds the first item of kind the console holds, by its id.
func (r *hlRun) item(kind string) (string, map[string]any) {
	for _, id := range r.c.IDsNow() {
		if it := r.c.ItemNow(id); it != nil && it["kind"] == kind {
			return id, it
		}
	}
	return "", nil
}

func (r *hlRun) sessionLog() string {
	b, _ := os.ReadFile(filepath.Join(bg.RunFolder(r.id), "session.log"))
	return string(b)
}

// stopped asks the session to stop and waits for it to end.
func (r *hlRun) stopped(by string) Ended {
	r.t.Helper()
	r.b.send(hlStopMsg{by: by})
	select {
	case end := <-r.done:
		return end
	case <-time.After(5 * time.Second):
		r.t.Fatal("the session did not end within 5 s of the stop request")
	}
	return Ended{}
}

// A whole turn without a screen, driven from the page: a message, a
// permission box answered there, a question answered there, the mode
// changed there; the registry says working, waiting and idle as it goes,
// and session.log has each step.
func TestHeadlessTurnAndPrompts(t *testing.T) {
	r := startHeadless(t, permission.Ask, "",
		toolCall("call_1", "write_file", map[string]any{"file_path": "notes.txt", "content": "capped at 5"}),
		toolCall("call_2", "ask_user", map[string]any{"question": "Which file should I fix first?", "header": "Order", "options": []map[string]any{{"label": "auth.go"}, {"label": "retry.go"}}}),
		textReply("The retry loop had no cap. I capped it at 5."),
	)
	r.wait("connected", func() bool { e := r.entry(); return e.Remote != nil && e.Remote.State == remote.Connected })
	if h := r.c.Hellos(); len(h) != 1 || !strings.HasPrefix(fmt.Sprint(h[0]["session"]), "kyro-") {
		t.Fatalf("hellos: %v", h)
	}
	r.wait("idle", func() bool { return r.entry().State == bg.StateIdle })
	r.wait("the page told it runs in the background", func() bool {
		return strings.Contains(stripJSON(r.c.All()), "This Kyro Code runs in the background on Test-PC")
	})
	r.c.Command("send_message", "m1", map[string]any{"text": "fix the tests"})
	var pid string
	r.wait("the permission box on the page", func() bool { pid, _ = r.item("permission"); return pid != "" })
	r.wait("waiting in the registry", func() bool {
		e := r.entry()
		return e.State == bg.StateWaiting && strings.Contains(e.Waiting, "notes.txt")
	})
	r.c.Command("answer", "a1", map[string]any{"request_id": pid, "option_id": "once"})
	var qid string
	var q map[string]any
	r.wait("the question on the page", func() bool { qid, q = r.item("question"); return qid != "" })
	opts := q["fields"].(map[string]any)["options"].([]any)
	r.c.Command("answer", "a2", map[string]any{"request_id": qid, "option_id": opts[1].(map[string]any)["id"]})
	r.wait("the reply", func() bool {
		_, got := r.model.requests()
		return len(got) >= 3 && strings.Contains(r.sessionLog(), "The retry loop had no cap")
	})
	if _, got := r.model.requests(); !strings.Contains(got[0], "fix the tests") || !strings.Contains(got[2], "retry.go") {
		t.Fatalf("what the model got: %q", got)
	}
	r.c.Command("set_control", "c1", map[string]any{"name": "mode", "value": "auto"})
	r.wait("auto in the registry, idle", func() bool { e := r.entry(); return e.Mode == "auto" && e.State == bg.StateIdle })
	log := r.sessionLog()
	for _, want := range []string{"started   " + r.root, "remote    connected: ", "message   from the page: fix the tests",
		"waiting   for an answer on the page: Change this file?", "answer    ", "tool      ▸ write_file", "reply     The retry loop had no cap",
		"turn      done"} {
		if !strings.Contains(log, want) {
			t.Errorf("session.log lacks %q:\n%s", want, log)
		}
	}
	end := r.stopped("kyro stop (PID 1)")
	if end.By != "stop" || end.Exit != 0 || !strings.Contains(end.Why, "Stopped by kyro stop") {
		t.Fatalf("end: %+v", end)
	}
	if !strings.Contains(stripJSON(r.c.All()), `"type":"bye"`) {
		t.Fatal("no bye to the console")
	}
	if _, err := bg.Read(r.id); err == nil {
		t.Fatal("the entry stays after the end")
	}
	en, err := bg.ReadEnded(r.id)
	if err != nil || en.By != "stop" || !strings.Contains(strings.ToLower(en.Why), "stopped by kyro stop") || en.Conversation == "" {
		t.Fatalf("ended.json: %+v %v", en, err)
	}
}

// A session without a screen never asks the terminal anything: the
// terminal's readers fail the test if called; a whole turn, a permission
// box, a question and a stop run without them.
func TestHeadlessAsksNoTerminal(t *testing.T) {
	keepStyles(t, true)
	freshStyles = true
	t.Cleanup(func() { freshStyles = false })
	wasDark, wasSync := askDark, askSync
	t.Cleanup(func() { askDark, askSync = wasDark, wasSync })
	askDark = func(time.Duration) (bool, []byte) {
		t.Error("the terminal was asked for its background")
		return true, nil
	}
	askSync = func(time.Duration) []byte { t.Error("the terminal was asked about synchronised output"); return nil }
	r := startHeadless(t, permission.Ask, "fix the tests",
		toolCall("call_1", "write_file", map[string]any{"file_path": "notes.txt", "content": "hi"}),
		toolCall("call_2", "ask_user", map[string]any{"question": "Which first?", "options": []map[string]any{{"label": "a"}, {"label": "b"}}}),
		textReply("Done here."),
	)
	var pid string
	r.wait("the permission box", func() bool { pid, _ = r.item("permission"); return pid != "" })
	r.c.Command("answer", "a1", map[string]any{"request_id": pid, "option_id": "once"})
	var qid string
	r.wait("the question", func() bool { qid, _ = r.item("question"); return qid != "" })
	r.c.Command("answer", "a2", map[string]any{"request_id": qid, "option_id": "o0"})
	r.wait("the reply", func() bool { return strings.Contains(r.sessionLog(), "Done here.") })
	if !strings.Contains(r.sessionLog(), "message   from the terminal: fix the tests") {
		t.Fatalf("the first message: %s", r.sessionLog())
	}
	r.stopped("the test")
}

// A stop request during a turn stops the turn as Esc does, tells the
// page, says bye, and ends within 3 seconds.
func TestHeadlessStopRequest(t *testing.T) {
	r := startHeadless(t, permission.Full, "")
	r.model.mu.Lock()
	r.model.blockOn = "work for a long time"
	r.model.mu.Unlock()
	r.wait("connected", func() bool { e := r.entry(); return e.Remote != nil && e.Remote.State == remote.Connected })
	r.c.Command("send_message", "m1", map[string]any{"text": "work for a long time"})
	r.wait("working", func() bool { return r.entry().State == bg.StateWorking })
	start := time.Now()
	end := r.stopped("kyro --kill (PID 7)")
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("took %s", took)
	}
	all := stripJSON(r.c.All())
	if !strings.Contains(all, "Stopped by kyro --kill (PID 7) on Test-PC.") || !strings.Contains(all, `"type":"bye"`) {
		t.Fatalf("the page was not told, or no bye: %s", all)
	}
	if end.By != "stop" {
		t.Fatalf("end: %+v", end)
	}
	if log := r.sessionLog(); !strings.Contains(log, "stop      asked by kyro --kill (PID 7)") || !strings.Contains(log, "ended     saved: kyro --rc --resume abc123 goes on in the same chat") {
		t.Fatalf("session.log:\n%s", log)
	}
}

// End on the page, 24 hours without activity and a sign-out each end a
// session without a screen, with the link's own words.
func TestHeadlessEndsWithTheLink(t *testing.T) {
	for _, tc := range []struct {
		code int
		why  string
		by   string
	}{
		{4000, "Remote control was ended on the console.", "console"},
		{4001, "Remote control ended after 24 hours without activity.", "idle"},
		{4403, "Remote control ended: the device was signed out.", "signed_out"},
	} {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			r := startHeadless(t, permission.Ask, "")
			r.wait("connected", func() bool { e := r.entry(); return e.Remote != nil && e.Remote.State == remote.Connected })
			r.c.CloseWith(tc.code, "")
			var end Ended
			select {
			case end = <-r.done:
			case <-time.After(10 * time.Second):
				t.Fatal("it did not end")
			}
			if end.Why != tc.why || end.By != tc.by || end.Exit != 0 {
				t.Fatalf("end: %+v", end)
			}
			en, _ := bg.ReadEnded(r.id)
			if en.Why != tc.why {
				t.Fatalf("ended.json: %+v", en)
			}
		})
	}
}

// The remote id follows the conversation open when remote control turns
// on: /new with remote control off, then on, is a new chat (v0.1.68 kept
// the first conversation's id); /new while on keeps the chat and records
// it in the new conversation's log; that log reopened goes back to it.
func TestRemoteIDFollowsTheConversation(t *testing.T) {
	c := remotetest.New(t, rcToken)
	m, b := rcModel(t, c)
	sess := t.TempDir()
	first, _ := session.New(sess)
	m.a.SetLog(first)
	t.Cleanup(func() { m.a.SetLog(nil) })
	m.o.NewSession = func() error {
		l, err := session.New(sess)
		if err != nil {
			return err
		}
		m.a.SetLog(l)
		return nil
	}
	m.slash("/remote-control")
	pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
	idA := fmt.Sprint(c.Hellos()[0]["session"])
	if idA != session.DerivedRemoteID(first.Path) {
		t.Fatalf("first id %s, want %s", idA, session.DerivedRemoteID(first.Path))
	}
	if got, _, ok := session.LastRemote(first.Path); !ok || got != idA {
		t.Fatalf("the first log's remote record: %q %v", got, ok)
	}
	quickMsgs(m.cmdRemote("off"))
	m.newConversation()
	second := m.a.LogPath()
	m.slash("/remote-control")
	pump(t, m, b, "connected again", func() bool { return len(c.Hellos()) == 2 && m.rc.status.State == remote.Connected })
	idB := fmt.Sprint(c.Hellos()[1]["session"])
	if idB == idA || idB != session.DerivedRemoteID(second) {
		t.Fatalf("after /new with remote control off: %s (first %s)", idB, idA)
	}
	// /new while on: the same chat, recorded in the new log.
	m.newConversation()
	third := m.a.LogPath()
	if third == second {
		t.Fatal("no new log")
	}
	if got, _, ok := session.LastRemote(third); !ok || got != idB {
		t.Fatalf("the new conversation's record: %q %v, want %s", got, ok, idB)
	}
	if len(c.Hellos()) != 2 {
		t.Fatal("a /new while on sent another hello")
	}
	quickMsgs(m.cmdRemote("off"))
	// That log reopened: its recorded id.
	l, err := session.Append(third)
	if err == nil {
		m.a.SetLog(l)
	}
	if got := m.rcSessionID(); got != idB {
		t.Fatalf("reopened: %s, want %s", got, idB)
	}
	if last, ok := bg.ReadLast(m.o.Root); !ok || last.Session != idB {
		t.Fatalf("the folder's last remote conversation: %+v", last)
	}
}

// TestHoldRemoteLock is not a test: run by TestRemoteIDLocked as another
// process that holds a remote id's lock until its stdin closes.
func TestHoldRemoteLock(t *testing.T) {
	id := os.Getenv("KYRO_TEST_HOLD_REMOTE")
	if id == "" {
		t.Skip("helper process only")
	}
	os.Setenv("KYRO_HOME", os.Getenv("KYRO_TEST_HOLD_HOME"))
	l, ok, _ := bg.LockRemote(id)
	if !ok {
		t.Fatal("not free")
	}
	os.Stdout.WriteString("held\n")
	bufio.NewReader(os.Stdin).ReadString('\n')
	bg.UnlockRemote(l)
}

// Another process holds the conversation's remote id: /remote-control is
// refused with words that say so, and no hello goes to the console.
func TestRemoteIDLocked(t *testing.T) {
	c := remotetest.New(t, rcToken)
	m, _ := rcModel(t, c)
	l, _ := session.New(t.TempDir())
	m.a.SetLog(l)
	t.Cleanup(l.Close)
	id := session.DerivedRemoteID(l.Path)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldRemoteLock$")
	cmd.Env = append(os.Environ(), "KYRO_TEST_HOLD_REMOTE="+id, "KYRO_TEST_HOLD_HOME="+os.Getenv("KYRO_HOME"))
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		cmd.Wait()
	}()
	if line, _ := bufio.NewReader(out).ReadString('\n'); !strings.Contains(line, "held") {
		t.Fatalf("helper: %q", line)
	}
	m.slash("/remote-control")
	if m.rcOn() {
		t.Fatal("turned on while another process holds the id")
	}
	if got := printedPlain(m); !strings.Contains(got, "This conversation's chat is in use by another Kyro Code") {
		t.Fatalf("words: %q", got)
	}
	time.Sleep(200 * time.Millisecond)
	if len(c.Hellos()) != 0 {
		t.Fatal("a hello was sent")
	}
}

// session.log has one plain line for each thing the page got, written
// from the mirror's items as they complete; a long reply is cut.
func TestSessionLogLines(t *testing.T) {
	dir := t.TempDir()
	hl := &headless{logged: map[string]bool{}, log: openSessionLog(dir, nil)}
	mr := remote.NewMirror()
	mr.Observe(hl.observe)
	mr.Add("u", "user_message", "", remote.Fields{"text": "fix the tests", "from": "remote"})
	a := mr.Add("a", "assistant_message", "", remote.Fields{"text": "", "done": false})
	mr.Append(a, "text", "The retry loop ")
	mr.Append(a, "text", "had no cap.")
	mr.Update(a, remote.Fields{"done": true})
	mr.Put("t.c1", "tool_call", "", remote.Fields{"name": "run_shell_command", "summary": "npm test", "status": "running"})
	mr.Update("t.c1", remote.Fields{"status": "error", "display": "exit 1"})
	p := mr.Add("p", "permission", "", remote.Fields{"title": "Run this command?", "summary": "git push"})
	mr.Update(p, remote.Fields{"resolved": map[string]any{"by": "remote", "label": "Yes"}})
	long := strings.Repeat("word ", 1000)
	b := mr.Add("a", "assistant_message", "", remote.Fields{"text": long, "done": true})
	mr.Update(b, remote.Fields{"done": true}) // logged once
	mr.Add("e", "turn_end", "", remote.Fields{"outcome": "done", "duration_ms": 39000})
	hl.log.close()
	raw, _ := os.ReadFile(filepath.Join(dir, "session.log"))
	got := string(raw)
	for _, want := range []string{
		"message   from the page: fix the tests",
		"reply     The retry loop had no cap.",
		"tool      ▸ run_shell_command npm test · exit 1 · error",
		"waiting   for an answer on the page: Run this command? “git push”",
		"answer    Yes, from the page",
		"... (the rest is in the conversation)",
		"turn      done · 39s",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "(the rest is in the conversation)") != 1 {
		t.Errorf("the long reply logged more than once:\n%s", got)
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if !strings.HasPrefix(lines[0], time.Now().Format("2006-01-02")+" ") || strings.HasPrefix(lines[1], time.Now().Format("2006")) {
		t.Errorf("the day goes on the first line only:\n%s", got)
	}
	for _, l := range lines {
		if len([]rune(l)) > 2200 {
			t.Errorf("a line of %d characters", len([]rune(l)))
		}
	}
}
