package remote_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
)

const wait = 5 * time.Second

// run starts a link to c over a mirror, and collects its commands and
// statuses.
type run struct {
	l        *remote.Link
	m        *remote.Mirror
	tok      *remotetest.Tokens
	mu       sync.Mutex
	cmds     []remote.Command
	statuses []remote.Status
	uploads  string // where the page's other files go
}

func start(t *testing.T, c *remotetest.Console, m *remote.Mirror, tok *remotetest.Tokens) *run {
	t.Helper()
	r := &run{m: m, tok: tok, uploads: filepath.Join(t.TempDir(), ".kyro", "uploads")}
	r.l = remote.Start(remote.Config{Base: c.Base() + "/v1", Hello: remote.Hello{Session: "kyro-test-session-1", Title: "Fix the retry", Folder: "/src/app", Host: "Test-PC", Version: "0.1.66", App: "Kyro Desktop"},
		Tokens: tok, UserAgent: "KyroHarness/test", Mirror: m, Dir: t.TempDir(), Uploads: r.uploads,
		Deliver: func(cmd remote.Command) {
			r.mu.Lock()
			r.cmds = append(r.cmds, cmd)
			r.mu.Unlock()
		},
		Complete: func(cmd remote.Command) remote.Ack {
			return remote.Ack{Status: remote.Accepted, Completions: []remote.Completion{{Value: "src/auth/retry.ts"}}}
		},
		OnStatus: func(s remote.Status) {
			r.mu.Lock()
			r.statuses = append(r.statuses, s)
			r.mu.Unlock()
		}})
	t.Cleanup(func() { r.l.Stop("quit") })
	return r
}

func (r *run) commands() []remote.Command {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]remote.Command(nil), r.cmds...)
}

// waitStatus waits until the link's status passes cond.
func (r *run) waitStatus(t *testing.T, what string, cond func(s remote.Status) bool) remote.Status {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if s := r.l.Status(); cond(s) {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s: status is %+v", what, r.l.Status())
	return remote.Status{}
}

func tokens(list ...string) *remotetest.Tokens { return &remotetest.Tokens{List: list} }

// The link says hello with the session's details and the access token and
// no Origin, offers kyro-remote.v1 and no compression, starts with a
// snapshot of everything the mirror holds and its state, then sends each
// change as its event, and the console's copy ends up equal to the mirror.
func TestLinkSnapshotThenEvents(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	u := m.Add("u", "user_message", "", remote.Fields{"text": "Why does login retry forever?", "from": "terminal", "turn": 1})
	m.Put("t.call_1", "tool_call", "", remote.Fields{"name": "read_file", "label": "Read", "status": "done", "result": "export async function retry() {}"})
	m.SetState("status", map[string]any{"state": "idle", "model": "Kyro", "mode": "ask"})
	r := start(t, c, m, tokens("kyro_at_one"))
	snap := c.Next("snapshot", wait)
	if snap["reason"] != "start" || len(snap["items"].([]any)) != 2 || snap["state"] == nil {
		t.Fatalf("the first snapshot: %v", snap)
	}
	h := c.Handshakes()[0]
	if h.Get("Authorization") != "Bearer kyro_at_one" || h.Get("Origin") != "" || h.Get("Sec-WebSocket-Protocol") != remote.Subprotocol ||
		h.Get("Sec-WebSocket-Extensions") != "" || h.Get("User-Agent") != "KyroHarness/test" {
		t.Fatalf("handshake headers: %v", h)
	}
	hello := c.Hellos()[0]
	if hello["session"] != "kyro-test-session-1" || hello["title"] != "Fix the retry" || hello["kyro_version"] != "0.1.66" || hello["app"] != "Kyro Desktop" || hello["resume_from"].(float64) != 0 {
		t.Fatalf("hello: %v", hello)
	}
	s := r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	if s.URL != c.Base()+"/remote/"+remotetest.RemoteID || s.Device != "Test-PC, Linux" {
		t.Fatalf("status: %+v", s)
	}
	a := m.Add("a", "assistant_message", "", remote.Fields{"text": "Let me look", "done": false})
	m.Append(a, "", " at the retry loop.")
	m.Update(a, remote.Fields{"done": true})
	m.Update(u, remote.Fields{"note": "· after this turn"})
	m.Remove("t.call_1")
	m.SetState("status", map[string]any{"state": "working", "model": "Kyro", "mode": "auto"})
	c.Wait("the console's copy", wait, func(c *remotetest.Console) bool {
		it := c.Item(a)
		return it != nil && it["fields"].(map[string]any)["text"] == "Let me look at the retry loop." && it["fields"].(map[string]any)["done"] == true &&
			c.Item("t.call_1") == nil && c.Item(u)["fields"].(map[string]any)["note"] == "· after this turn"
	})
	c.Wait("the state", wait, func(c *remotetest.Console) bool { return c.State("status") != nil })
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if st, _ := c.StatePart("status").(map[string]any); st["state"] == "working" && st["mode"] == "auto" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, _ := c.StatePart("status").(map[string]any); st["state"] != "working" {
		t.Fatalf("state: %v", st)
	}
	// seqs rise by one
	var last float64
	for _, f := range c.All() {
		if seq, ok := f["seq"].(float64); ok {
			if last != 0 && seq != last+1 {
				t.Fatalf("seq %v after %v", seq, last)
			}
			last = seq
		}
	}
}

// Text streamed into one item in quick pieces goes as few appends, each
// gathering what came in 100 ms, and arrives whole and in order.
func TestAppendsGatherAndArriveWhole(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	a := m.Add("a", "assistant_message", "", remote.Fields{"text": "", "done": false})
	var want strings.Builder
	for i := 0; i < 200; i++ {
		piece := fmt.Sprintf("word%d ", i)
		want.WriteString(piece)
		m.Append(a, "", piece)
		if i%20 == 0 {
			time.Sleep(15 * time.Millisecond)
		}
	}
	c.Wait("the whole text", wait, func(c *remotetest.Console) bool {
		it := c.Item(a)
		return it != nil && it["fields"].(map[string]any)["text"] == want.String()
	})
	appends := 0
	for _, f := range c.All() {
		if f["type"] == "item_append" {
			appends++
		}
	}
	if appends > 10 {
		t.Fatalf("%d appends for 200 pieces in about 150 ms", appends)
	}
}

// A command runs once: sent again with the same id (after a reconnect), it
// is not delivered again. Its result goes as command_ack. A completion is
// answered on the link at once.
func TestCommandsRunOnceAndAreAnswered(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	c.Command("run_command", "cmd-1", map[string]any{"name": "compact", "args": "keep the plan"})
	c.Command("run_command", "cmd-1", map[string]any{"name": "compact", "args": "keep the plan"})
	c.Command("set_control", "cmd-2", map[string]any{"name": "mode", "value": "auto"})
	deadline := time.Now().Add(wait)
	for len(r.commands()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	cmds := r.commands()
	if len(cmds) != 2 || cmds[0].Type != "run_command" || cmds[0].Name != "compact" || cmds[0].Args != "keep the plan" || cmds[1].Name != "mode" || string(cmds[1].Value) != `"auto"` {
		t.Fatalf("commands delivered: %+v", cmds)
	}
	m.Ack(remote.Ack{CommandID: "cmd-1", Status: remote.Accepted, What: "ran", Lines: []remote.Line{{Level: "info", Text: "Compacting…"}}})
	ack := c.Next("command_ack", wait)
	if ack["command_id"] != "cmd-1" || ack["status"] != "accepted" || ack["what"] != "ran" {
		t.Fatalf("ack: %v", ack)
	}
	c.Command("complete", "cmd-3", map[string]any{"what": "file", "query": "src/au"})
	ack = c.Next("command_ack", wait)
	if ack["command_id"] != "cmd-3" || ack["completions"] == nil {
		t.Fatalf("completion: %v", ack)
	}
}

// A dropped connection is made again; the events the console did not ack
// are sent again in order after its resume_from, and nothing is lost.
func TestReconnectSendsAgainWhatWasNotAcked(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	a := m.Add("a", "assistant_message", "", remote.Fields{"text": "one", "done": false})
	c.Wait("the first item", wait, func(c *remotetest.Console) bool { return c.Item(a) != nil })
	c.HoldAcks(true)
	m.Append(a, "", " two")
	m.Add("n", "notice", "", remote.Fields{"text": "Checks failing", "level": "warn"})
	time.Sleep(300 * time.Millisecond)
	stored := c.Seq()
	c.HoldAcks(false)
	// The console lost what came after stored: it says so in ready.
	c.ResumeFrom = &stored
	c.Drop()
	r.waitStatus(t, "connected again", func(s remote.Status) bool { return s.State == remote.Connected && len(c.Hellos()) == 2 })
	m.Append(a, "", " three")
	c.Wait("the item whole", wait, func(c *remotetest.Console) bool {
		it := c.Item(a)
		return it != nil && it["fields"].(map[string]any)["text"] == "one two three" && c.Item("n1") != nil
	})
	if h := c.Hellos()[1]; h["resume_from"].(float64) < 1 {
		t.Fatalf("the second hello's resume_from: %v", h)
	}
}

// A console that holds more than this process sent (the session reopened
// in a new process) gets a snapshot with a seq past its own.
func TestNewProcessStartsPastTheConsolesSeq(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	from, need := int64(57), false
	c.ResumeFrom, c.NeedSnapshot = &from, &need
	m := remote.NewMirror()
	m.Add("u", "user_message", "", remote.Fields{"text": "hello"})
	start(t, c, m, tokens("kyro_at_one"))
	snap := c.Next("snapshot", wait)
	if snap["seq"].(float64) != 58 {
		t.Fatalf("snapshot seq %v, want 58", snap["seq"])
	}
	c.Wait("stored", wait, func(c *remotetest.Console) bool { return len(c.IDs()) == 1 })
}

// An API key is refused with device_required: remote control ends with the
// words that say to sign in with the Kyro account, and it is not tried again.
func TestAPIKeyIsRefusedWithTheSignInWords(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_sk_key"))
	s := r.waitStatus(t, "ended", func(s remote.Status) bool { return s.State == remote.Ended })
	if s.EndedBy != "refused" || s.Why != remote.NeedsSignIn || !strings.Contains(s.Why, "kyro login") {
		t.Fatalf("status: %+v", s)
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(c.Handshakes()); n != 1 {
		t.Fatalf("%d handshakes after a refusal that no new try mends", n)
	}
}

// An access token the console calls invalid is renewed once and the
// connection made at once with the new one.
func TestInvalidTokenIsRenewed(t *testing.T) {
	c := remotetest.New(t, "kyro_at_new")
	tok := tokens("kyro_at_old", "kyro_at_new")
	r := start(t, c, remote.NewMirror(), tok)
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	if tok.Renews != 1 {
		t.Fatalf("%d renewals", tok.Renews)
	}
	hs := c.Handshakes()
	if len(hs) != 2 || hs[1].Get("Authorization") != "Bearer kyro_at_new" {
		t.Fatalf("handshakes: %d", len(hs))
	}
}

// A sign-in that ended (signed out, never made) ends remote control at
// once with its words.
func TestNoSignInEndsIt(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	tok := tokens("x")
	tok.Err, tok.Fatals = errors.New("Not signed in to this Kyro console"), true
	r := start(t, c, remote.NewMirror(), tok)
	s := r.waitStatus(t, "ended", func(s remote.Status) bool { return s.State == remote.Ended })
	if s.EndedBy != "signed_out" || !strings.Contains(s.Why, "Not signed in") || len(c.Handshakes()) != 0 {
		t.Fatalf("status: %+v", s)
	}
}

// The console's close codes: End on the page (4000) and a sign-out (4403)
// end remote control with their reasons; a token that ended (4401) is
// renewed and the connection made again at once; a restart (1001) is
// followed by a new connection.
func TestCloseCodes(t *testing.T) {
	for _, tc := range []struct {
		code    int
		reason  string
		endedBy string
	}{{4000, "Ended on the console", "console"}, {4403, "The device was signed out", "signed_out"}, {4002, "replaced", "replaced"}, {4429, "too many", "too_many"}, {4001, "idle", "idle"}} {
		c := remotetest.New(t, "kyro_at_one")
		r := start(t, c, remote.NewMirror(), tokens("kyro_at_one"))
		r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
		c.CloseWith(tc.code, tc.reason)
		s := r.waitStatus(t, fmt.Sprint(tc.code), func(s remote.Status) bool { return s.State == remote.Ended })
		if s.EndedBy != tc.endedBy {
			t.Fatalf("%d ended by %q: %+v", tc.code, s.EndedBy, s)
		}
		if tc.code == 4403 && !strings.Contains(s.Why, "signed out") {
			t.Fatalf("4403 says why: %q", s.Why)
		}
	}
	for _, code := range []int{4401, 1001, 1011} {
		c := remotetest.New(t, "kyro_at_one")
		c.Tokens["kyro_at_two"] = true
		tok := tokens("kyro_at_one", "kyro_at_two")
		r := start(t, c, remote.NewMirror(), tok)
		r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
		began := time.Now()
		c.CloseWith(code, "again")
		r.waitStatus(t, fmt.Sprint(code, " connected again"), func(s remote.Status) bool { return len(c.Hellos()) == 2 && s.State == remote.Connected })
		if code == 4401 && time.Since(began) > 700*time.Millisecond {
			t.Fatalf("4401 waited %s before connecting again", time.Since(began))
		}
	}
}

// Stopping sends bye, and the console's close ends the link.
func TestStopSaysBye(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	m.Add("n", "notice", "", remote.Fields{"text": "last words"})
	began := time.Now()
	r.l.Stop("off")
	if time.Since(began) > 2500*time.Millisecond {
		t.Fatalf("stopping took %s", time.Since(began))
	}
	var bye map[string]any
	for _, f := range c.All() {
		if f["type"] == "bye" {
			bye = f
		}
	}
	if bye == nil || bye["why"] != "off" {
		t.Fatalf("no bye: %v", c.All())
	}
	if c.ItemNow("n1") == nil {
		t.Fatal("what was queued before the stop went first")
	}
	if s := r.l.Status(); s.State != remote.Ended || s.EndedBy != "off" {
		t.Fatalf("status: %+v", s)
	}
}

// A resync from the console is answered with a snapshot.
func TestResyncGetsASnapshot(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	m.Add("u", "user_message", "", remote.Fields{"text": "hi"})
	start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	c.Send(map[string]any{"type": "resync"})
	snap := c.Next("snapshot", wait)
	if snap["reason"] != "resync" {
		t.Fatalf("reason %v", snap["reason"])
	}
}

// A picture is uploaded before the event that refers to it, with Expect:
// 100-continue; after a console restart that kept no files it is uploaded
// again before the snapshot.
func TestFilesGoBeforeTheirEvents(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	pic := remote.NewBlob(bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 1000), "shot.png", "image/png")
	pic.Alt = "The login page"
	m.Put("t.call_9", "tool_call", "", remote.Fields{"name": "screenshot", "status": "done", "images": []any{pic}})
	add := c.Next("item_add", wait)
	if _, ok := c.Blob(pic.SHA()); !ok {
		t.Fatal("the picture was not uploaded before the item that shows it")
	}
	ref := add["fields"].(map[string]any)["images"].([]any)[0].(map[string]any)
	if ref["blob"] != pic.SHA() || ref["name"] != "shot.png" || ref["alt"] != "The login page" {
		t.Fatalf("reference: %v", ref)
	}
	kept := false
	c.BlobsKept = &kept
	c.Drop()
	r.waitStatus(t, "connected again", func(s remote.Status) bool { return len(c.Hellos()) == 2 && s.State == remote.Connected })
	deadline := time.Now().Add(wait)
	for len(c.Puts()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(c.Puts()) != 2 {
		t.Fatalf("uploads: %d, want the picture again after a console that kept no files", len(c.Puts()))
	}
}

// A long tool result goes as a text file with a preview; a text short
// enough stays text.
func TestLongResultIsAFile(t *testing.T) {
	long := strings.Repeat("line of output\n", 30000)
	if v, ok := remote.Text(long, "result.txt").(*remote.Blob); !ok || !strings.HasPrefix(v.Preview, "line of output") || v.Lines != 30001 {
		t.Fatalf("a %d-byte text is not a file: %T", len(long), remote.Text(long, "result.txt"))
	}
	if v, ok := remote.Text("short", "x.txt").(string); !ok || v != "short" {
		t.Fatal("a short text stays text")
	}
}

// A message's attachments are downloaded before it is delivered: from the
// console only, checked against their SHA-256.
func TestAttachmentsAreDownloadedFirst(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	r := start(t, c, remote.NewMirror(), tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	good := c.PageUpload("shot.png", "image/png", []byte("PNG picture bytes"))
	bad := good
	bad.URL = "https://example.com/elsewhere"
	// The console names itself by its public address: only the path is
	// taken, at the address Kyro reaches it at.
	public := c.PageUpload("public.png", "image/png", []byte("PNG at the public name"))
	public.URL = "https://kyro.example.org" + strings.TrimPrefix(public.URL, c.Base())
	paste := c.PageUpload("pasted text 1", "text/plain", []byte("a long log\nof lines"))
	c.Command("send_message", "msg-1", map[string]any{"text": "Fix it like this [pasted text 1]", "attachments": []any{good, bad, public}, "pastes": []any{paste}})
	deadline := time.Now().Add(wait)
	for len(r.commands()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cmds := r.commands()
	if len(cmds) != 1 {
		t.Fatal("the message was not delivered")
	}
	at := cmds[0].Attachments
	if at[0].Path == "" || at[0].Err != nil || at[1].Err == nil || at[2].Path == "" || cmds[0].Pastes[0].Path == "" {
		t.Fatalf("attachments: %+v", at)
	}
	b, _ := os.ReadFile(at[0].Path)
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != good.Blob {
		t.Fatal("the saved file is not the uploaded one")
	}
}

// A page's picture and pasted text that Kyro downloaded are not uploaded
// again while the console holds them, and are uploaded again with the item
// that shows them once a console restart lost them, so the page still shows
// them after the restart.
func TestPageFilesAreSentAgainWhenTheConsoleLostThem(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	pic := c.PageUpload("shot.png", "image/png", []byte("PNG picture bytes"))
	paste := c.PageUpload("pasted text 1", "text/plain; charset=utf-8", []byte("a long log\nof lines"))
	c.Command("send_message", "msg-1", map[string]any{"text": "Look [pasted text 1]", "attachments": []any{pic}, "pastes": []any{paste}})
	deadline := time.Now().Add(wait)
	for len(r.commands()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cmds := r.commands()
	if len(cmds) != 1 || len(cmds[0].Attachments[0].Data) == 0 || len(cmds[0].Pastes[0].Data) == 0 {
		t.Fatalf("the message and its files: %+v", cmds)
	}
	att, ok := remote.Upload(cmds[0].Attachments[0], 0).(*remote.Blob)
	if !ok || att.SHA() != pic.Blob {
		t.Fatalf("the picture is not Kyro's own file: %T", remote.Upload(cmds[0].Attachments[0], 0))
	}
	m.Put("u.1", "user_message", "", remote.Fields{"text": "Look", "from": "remote", "attachments": []any{att},
		"pastes": []any{remote.Upload(cmds[0].Pastes[0], 2)}})
	add := c.Next("item_add", wait)
	if refs := add["fields"].(map[string]any)["attachments"].([]any); refs[0].(map[string]any)["blob"] != pic.Blob {
		t.Fatalf("attachments: %v", refs)
	}
	if n := len(c.Puts()); n != 0 {
		t.Fatalf("%d uploads of files the console holds", n)
	}
	kept := false
	c.BlobsKept = &kept
	c.Drop()
	r.waitStatus(t, "connected again", func(s remote.Status) bool { return len(c.Hellos()) == 2 && s.State == remote.Connected })
	deadline = time.Now().Add(wait)
	for len(c.Puts()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	puts := strings.Join(c.Puts(), " ")
	if !strings.Contains(puts, pic.Blob) || !strings.Contains(puts, paste.Blob) {
		t.Fatalf("uploads after the restart: %q, want the picture and the pasted text", puts)
	}
	// A file Kyro could not keep stays a reference to the console's copy.
	if _, ok := remote.Upload(remote.FileRef{Blob: pic.Blob, Name: "x"}, 0).(remote.Ref); !ok {
		t.Fatal("a file without its bytes is a reference")
	}
	if _, ok := remote.Upload(remote.FileRef{Blob: pic.Blob, Name: "x", Data: []byte("other")}, 0).(remote.Ref); !ok {
		t.Fatal("bytes that are not the file's are not sent as it")
	}
}

// The access token is sent in an auth frame on the open socket before it
// ends, and the console's auth_ok moves the next refresh on.
func TestTokenIsRefreshedOnTheSocket(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	c.Tokens["kyro_at_two"] = true
	c.AuthExpires = time.Now().Add(292 * time.Second)
	tok := tokens("kyro_at_one", "kyro_at_two")
	start(t, c, remote.NewMirror(), tok)
	c.Next("snapshot", wait)
	tok.Next()
	f := c.Next("auth", wait)
	if f["token"] != "kyro_at_two" || f["seq"] != nil {
		t.Fatalf("auth frame: %v", f)
	}
}

// Items form a tree: a parent that would make a loop, or one not held, is
// dropped (the item is top-level); removing an item removes what is under
// it, and a rewind keeps an earlier item's children.
func TestMirrorTree(t *testing.T) {
	m := remote.NewMirror()
	m.Put("run1", "agent", "", remote.Fields{"role": "reviewer"})
	m.Put("c1", "tool_call", "run1", remote.Fields{"name": "read_file"})
	m.Put("u1", "user_message", "", remote.Fields{"text": "go"})
	m.Put("c2", "tool_call", "run1", remote.Fields{"name": "edit"})
	m.Put("run1", "agent", "c1", remote.Fields{"role": "reviewer"}) // its own child: a loop
	m.Put("x", "notice", "missing", remote.Fields{"text": "hi"})
	items := m.Items()
	for _, it := range items {
		if it.ID == "run1" && it.Parent != "" || it.ID == "x" && it.Parent != "" {
			t.Fatalf("bad parent kept: %+v", it)
		}
	}
	if !m.Truncate("u1") || m.Has("u1") || m.Has("x") || !m.Has("c2") {
		t.Fatalf("a rewind from u1: %v", m.Items())
	}
	m.Remove("run1")
	if m.Has("c1") || m.Has("c2") {
		t.Fatal("removing an agent removes its steps")
	}
}

// A field name or a nested name the console refuses, an object holding its
// own "blob", a number past 2^53 and text with colours are made sendable.
func TestWire(t *testing.T) {
	in := map[string]any{"command": "\x1b[31mnpm\x1b[0m test\r\n", "file-path": "x", "n": int64(1) << 60}
	got := remote.Wire(in, 3)
	s, ok := got.(string)
	if !ok || !strings.Contains(s, "file-path") {
		t.Fatalf("an object with a name the console refuses goes as its JSON text: %#v", got)
	}
	in2 := map[string]any{"command": "\x1b[31mnpm\x1b[0m test\r\nok", "n": int64(1) << 60, "x": map[string]any{"blob": "mine"}}
	w := remote.Wire(in2, 3).(map[string]any)
	if w["command"] != "npm test\nok" || w["n"] != "1152921504606846976" {
		t.Fatalf("wire: %#v", w)
	}
	if _, ok := w["x"].(string); !ok {
		t.Fatalf("an object holding blob of its own: %#v", w["x"])
	}
	if remote.ValidID("__proto__") || remote.ValidID("") || !remote.ValidID("call_8f2c:1") || remote.ValidKind("Tool") {
		t.Fatal("id and kind checks")
	}
}

// Remote control turned on again while the last link still ends (its bye,
// or its wait to try again) keeps the new link's queue: the old link's end
// takes nothing from it, so the new link goes on sending.
func TestANewLinkKeepsItsQueueWhileTheLastOneEnds(t *testing.T) {
	m := remote.NewMirror()
	gone := remotetest.New(t, "kyro_at_one")
	gone.Srv.Close() // the first link cannot reach its console: it waits to try again
	old := start(t, gone, m, tokens("kyro_at_one"))
	old.waitStatus(t, "waiting to try again", func(s remote.Status) bool { return s.State == remote.Retrying })
	c := remotetest.New(t, "kyro_at_one")
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	old.l.Stop("off")
	<-old.l.Done()
	id := m.Add("n", "notice", "", remote.Fields{"text": "after the old link ended"})
	c.Wait("the item added after the old link ended", wait, func(c *remotetest.Console) bool { return c.Item(id) != nil })
}

// A call whose input holds more than one socket message (write_file of a
// big page) goes with its input as a file, uploaded first, as an event and
// in a snapshot: the socket is never closed for a message too big. Its <
// and > go as themselves, so the page's HTML does not grow on the way.
func TestBigInputGoesAsAFile(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	page := strings.Repeat("<p>a line of the page &amp; more</p>\n", 40000) // 1.5 MB
	m.Put("t.call_big", "tool_call", "", remote.Fields{"name": "write_file", "label": "Write", "status": "running",
		"input": map[string]any{"file_path": "page.html", "content": page}})
	var sha string
	c.Wait("the call", wait, func(c *remotetest.Console) bool {
		it := c.Item("t.call_big")
		if it == nil {
			return false
		}
		in, _ := it["fields"].(map[string]any)["input"].(map[string]any)
		sha, _ = in["blob"].(string)
		return true
	})
	b, held := c.Blob(sha)
	if !held || !strings.Contains(string(b), `"file_path": "page.html"`) || !strings.Contains(string(b), "<p>a line of the page &amp; more</p>") {
		t.Fatalf("the input's file (%q) was not uploaded before the call, or not as written (%d bytes)", sha, len(b))
	}
	// A short call keeps its input as it is.
	m.Put("t.call_small", "tool_call", "", remote.Fields{"name": "run_shell_command", "status": "running",
		"input": map[string]any{"command": "ls && echo <done>"}})
	c.Wait("the short call", wait, func(c *remotetest.Console) bool { return c.Item("t.call_small") != nil })
	// The same item in a snapshot (a resync) goes the same way.
	c.Send(map[string]any{"type": "resync"})
	c.Next("snapshot", wait)
	c.Wait("the call after the snapshot", wait, func(c *remotetest.Console) bool { return c.Item("t.call_big") != nil })
	if n := len(c.Hellos()); n != 1 {
		t.Fatalf("%d connections: a message too big closed the socket", n)
	}
	for _, f := range c.All() {
		if f["id"] == "t.call_small" {
			if in := f["fields"].(map[string]any)["input"].(map[string]any); in["command"] != "ls && echo <done>" {
				t.Fatalf("a short input: %v", in)
			}
		}
	}
}

// A file the console could not take at once (busy) is sent again with the
// same sign-in: only a 401 renews it, as a renewal refreshes the sign-in.
func TestBusyFileIsSentAgainWithoutARefresh(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	tok := tokens("kyro_at_one", "kyro_at_two")
	start(t, c, m, tok)
	c.Next("snapshot", wait)
	c.FailFiles(1)
	pic := remote.NewBlob(bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 500), "shot.png", "image/png")
	m.Put("t.call_7", "tool_call", "", remote.Fields{"name": "screenshot", "status": "done", "images": []any{pic}})
	c.Next("item_add", wait)
	if _, ok := c.Blob(pic.SHA()); !ok {
		t.Fatal("the picture was not uploaded again after the console was busy")
	}
	if n := tok.RenewCount(); n != 0 {
		t.Fatalf("%d refreshes of the sign-in for a busy console", n)
	}
}

// While the console is away and Kyro works on, the events waiting give way
// to a snapshot past a few thousand, so the queue never grows without end;
// the console gets everything whole.
func TestALongWaitEndsInASnapshot(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	c.Refuse = &remotetest.Refusal{Status: 503, Code: "busy", RetryAfter: 2}
	c.Drop()
	r.waitStatus(t, "away", func(s remote.Status) bool { return s.State == remote.Retrying })
	var last string
	for i := 0; i < 6000; i++ {
		last = m.Add("n", "notice", "", remote.Fields{"text": fmt.Sprint("step ", i)})
	}
	f := c.Next("snapshot", 3*wait)
	if f["reason"] != "resync" {
		t.Fatalf("snapshot after the wait: %v", f["reason"])
	}
	c.Wait("every item", wait, func(c *remotetest.Console) bool { return c.Item(last) != nil && c.Item("n1") != nil })
}

// A result queued with a change that starts the transcript again (/new or
// /resume run from a page) still goes, after the snapshot: the command is
// confirmed.
func TestResultsGoWithASnapshot(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	m := remote.NewMirror()
	r := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	r.waitStatus(t, "connected", func(s remote.Status) bool { return s.State == remote.Connected })
	want := map[string]bool{}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("cmd-new-%d", i)
		want[id] = true
		m.Reset("new", remote.Item{ID: fmt.Sprintf("w%d", i), Kind: "welcome", Fields: remote.Fields{"mode": "ask"}})
		m.Ack(remote.Ack{CommandID: id, Status: remote.Accepted, What: "ran"})
		time.Sleep(30 * time.Millisecond)
	}
	deadline := time.Now().Add(wait)
	for len(want) > 0 && time.Now().Before(deadline) {
		for _, f := range c.All() {
			if f["type"] == "command_ack" {
				delete(want, fmt.Sprint(f["command_id"]))
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(want) > 0 {
		t.Fatalf("%d results never sent: %v", len(want), want)
	}
}

// A command is run once in a session, also when the console sends it again
// to the next link (remote control turned off and on again before its
// result reached the console), and a result the first link had not sent
// goes with the next one.
func TestACommandRunsOnceOverLinks(t *testing.T) {
	m := remote.NewMirror()
	c := remotetest.New(t, "kyro_at_one")
	first := start(t, c, m, tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	c.Command("send_message", "cmd-once-1", map[string]any{"text": "Run the tests"})
	deadline := time.Now().Add(wait)
	for len(first.commands()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	first.l.Stop("off")
	m.Ack(remote.Ack{CommandID: "cmd-once-1", Status: remote.Accepted, What: "started"}) // the result, after that link ended
	c2 := remotetest.New(t, "kyro_at_one")
	next := start(t, c2, m, tokens("kyro_at_one"))
	c2.Next("snapshot", wait)
	c2.Command("send_message", "cmd-once-1", map[string]any{"text": "Run the tests"})
	ack := c2.Next("command_ack", wait)
	if ack["command_id"] != "cmd-once-1" {
		t.Fatalf("result: %v", ack)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(first.commands()) + len(next.commands()); n != 1 {
		t.Fatalf("the command ran %d times", n)
	}
}
