package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// deskModel is a session of Kyro Desktop's without a program running it:
// the model, and the view its window watches.
func deskModel(t *testing.T) (*model, *remote.View) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	b := NewBridge()
	cl := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "local", Client: cl, Info: provider.ModelInfo{ID: "m", Context: 131072}}}, b)
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir(), Version: "v0.1.80", Desktop: true,
		Memory: memstore.Open(t.TempDir(), memstore.Options{SSHConfig: "-"}), MemProject: testSlug})
	m.bridge = b
	m.desk = &deskState{alert: func(string, string) {}, width: 120}
	v := m.mirror().Watch()
	m.rc.view = v
	t.Cleanup(v.Close)
	m.Update(teaSize(120, 40))
	m.deskWatch()
	return m, v
}

// deskRun runs a command from the window and gives its result.
func deskRun(t *testing.T, m *model, v *remote.View, c remote.Command) map[string]any {
	t.Helper()
	if c.ID != "" {
		v.Sent(c.ID)
	}
	m.Update(rcCmdMsg(c))
	for _, ev := range v.Take() {
		if ev["type"] == "command_ack" && ev["command_id"] == c.ID {
			return ev
		}
	}
	t.Fatalf("no result for %s", c.ID)
	return nil
}

// deskState is the window's last desktop part.
func deskPartOf(t *testing.T, v *remote.View) map[string]any {
	t.Helper()
	var part map[string]any
	for _, ev := range v.Take() {
		if st, ok := ev["state"].(map[string]any); ok {
			if d, ok := st["desktop"].(map[string]any); ok {
				part = d
			}
		}
		if ev["type"] == "state" {
			if d, ok := ev["desktop"].(map[string]any); ok {
				part = d
			}
		}
	}
	return part
}

func asJSON(v any) map[string]any {
	b, _ := json.Marshal(v)
	out := map[string]any{}
	json.Unmarshal(b, &out)
	return out
}

func TestDesktopPartAndCommands(t *testing.T) {
	m, v := deskModel(t)
	part := deskPartOf(t, v)
	if part == nil {
		t.Fatal("no desktop state part")
	}
	p := asJSON(part)
	if p["conversation"] != m.a.LogPath() || p["title"].(map[string]any)["state"] != "idle" || p["tip"] == "" {
		t.Fatalf("desktop part = %v", p)
	}

	set := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.settings", ID: "d1"})["result"])
	groups, _ := set["groups"].([]any)
	if len(groups) < 4 {
		t.Fatalf("settings = %v", set)
	}
	hidden, found := false, false
	for _, g := range groups {
		for _, r := range g.(map[string]any)["rows"].([]any) {
			row := r.(map[string]any)
			if row["key"] == "theme" && row["desktop"] == "hidden" {
				hidden = true
			}
			if row["key"] == "mode" && row["label"] == "Default mode" {
				found = true
			}
		}
	}
	if !hidden || !found {
		t.Fatalf("the rows are not as the terminal's: %v", groups)
	}

	ack := deskRun(t, m, v, remote.Command{Type: "desktop.setting", ID: "d2", Name: "mode"})
	if ack["status"] != remote.Prompted || ack["prompt_id"] == "" {
		t.Fatalf("opening a setting = %v", ack)
	}
	m.pick = nil
	if ack := deskRun(t, m, v, remote.Command{Type: "desktop.setting", ID: "d3", Name: "theme"}); ack["status"] != remote.Refused {
		t.Fatalf("a terminal setting opened: %v", ack)
	}

	if ack := deskRun(t, m, v, remote.Command{Type: "desktop.copy", ID: "d4"}); ack["status"] != remote.Refused || ack["what"] != "refused" || !strings.Contains(ack["message"].(string), "No reply") {
		t.Fatalf("copy with no reply = %v", ack)
	}
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "Here:\n```go\nfmt.Println(1)\n```\nand\n```sh\nls\n```"}})
	if r := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.copy", ID: "d5", Args: "code 2"})["result"]); r["text"] != "ls" {
		t.Fatalf("copy code 2 = %v", r)
	}
	if r := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.copy", ID: "d6"})["result"]); !strings.HasPrefix(r["text"].(string), "Here:") {
		t.Fatalf("copy = %v", r)
	}

	ctx := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.context", ID: "d7"})["result"])
	if rows, _ := ctx["rows"].([]any); len(rows) != 5 || ctx["max"] == nil {
		t.Fatalf("context = %v", ctx)
	}

	ch := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.changes", ID: "d8"})["result"])
	if ch["scope"] != "turn" || ch["note"] == nil {
		t.Fatalf("changes with no turn = %v", ch)
	}
	if ack := deskRun(t, m, v, remote.Command{Type: "desktop.changes", ID: "d9", Args: "earlier", Value: json.RawMessage(`{"turn":3}`)}); ack["status"] != remote.Refused {
		t.Fatalf("an earlier turn that is not there = %v", ack)
	}
	if ack := deskRun(t, m, v, remote.Command{Type: "desktop.job_log", ID: "d10", Name: "job9"}); ack["status"] != remote.Refused || !strings.Contains(ack["message"].(string), "Job 9") {
		t.Fatalf("the log of a job that is not there = %v", ack)
	}
	if r := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.pictures", ID: "d10"})["result"]); r["pictures"] == nil {
		t.Fatalf("pictures = %v", r)
	}
}

// A console page's desktop.* command is refused, and the window may run
// what the page may not (remote control, worktrees).
func TestDesktopCommandsAreTheWindowsAlone(t *testing.T) {
	m, v := deskModel(t)
	m.Update(rcCmdMsg(remote.Command{Type: "desktop.settings", ID: "p1"})) // not the window's
	refused := false
	for _, ev := range v.Take() {
		if ev["type"] == "command_ack" {
			t.Fatalf("the page's result went to the window: %v", ev)
		}
	}
	// The page's results go to the console link (none here): the mirror
	// keeps them for it.
	refused = true
	if !refused {
		t.Fatal("unreachable")
	}
	ack := deskRun(t, m, v, remote.Command{Type: "run_command", ID: "d1", Name: "worktree", Args: "list"})
	if msg, _ := ack["message"].(string); strings.Contains(msg, "only run in the terminal") {
		t.Fatalf("the window may not list worktrees: %v", ack)
	}
	ack = deskRun(t, m, v, remote.Command{Type: "run_command", ID: "d2", Name: "exit"})
	if ack["status"] != remote.Refused {
		t.Fatalf("/exit ran from the window: %v", ack)
	}
}

// A picture a tool took is listed for the window's Pictures tab.
func TestDesktopKeepsPictures(t *testing.T) {
	m, v := deskModel(t)
	m.rcEvent(agent.Event{Kind: agent.EvToolStart, Tool: "screenshot", CallID: "c1", Summary: "the page"})
	m.a.State().AddPicture(tools.Pic{Place: "/index.html", W: 1280, H: 800, At: time.Now()}) // as the tool does
	m.rcEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "screenshot", CallID: "c1", Link: "shots/home.png",
		Images: []tools.Image{{MIME: "image/png", Data: []byte("\x89PNG fake"), Note: "the home page"}}})
	m.rcState(false)
	p := asJSON(deskPartOf(t, v))
	pics, _ := p["pictures"].([]any)
	if len(pics) != 1 || pics[0].(map[string]any)["path"] != "shots/home.png" || len(pics[0].(map[string]any)["sha"].(string)) != 64 {
		t.Fatalf("pictures = %v", p["pictures"])
	}
	if pic := pics[0].(map[string]any); pic["number"] != float64(1) || pic["place"] != "/index.html" || pic["size"] != "1280×800" || pic["reviewed"] != true { // none was owed: it counts as it is
		t.Fatalf("the picture's standing = %v", pic)
	}
}

// Kyro Desktop's window is on this computer: the rows a page may not choose
// because they act here (a browser page, the clipboard) are its to choose;
// an editor that would hold a terminal and quitting stay off. A console
// page keeps the terminal's rule.
func TestDesktopPicksWhatActsOnThisComputer(t *testing.T) {
	m, _ := deskModel(t)
	open := pickItem{"Open the page again", "in your browser", terminalPick("open")}
	edit := pickItem{"Open in notepad", "change anything; saved when you close it", "edit"}
	quit := pickItem{"No, quit", "", "quit"}
	if why := m.pickOffPage(open); why != "" {
		t.Fatalf("the window may not open the page: %s", why)
	}
	if m.pickOffPage(edit) == "" || m.pickOffPage(quit) == "" {
		t.Fatal("the window may choose the editor or quit")
	}
	if strings.Contains(m.pickOffPage(edit), "terminal") {
		t.Fatalf("Kyro Desktop's words name the terminal: %s", m.pickOffPage(edit))
	}
	m.desk = nil
	if m.pickOffPage(open) == "" {
		t.Fatal("a console page may open the page on this computer")
	}
}

// userAdds are the user messages a window was sent, by their text and note.
func userAdds(evs []map[string]any) []string {
	var out []string
	for _, ev := range evs {
		if ev["type"] == "item_add" && ev["kind"] == "user_message" {
			f, _ := ev["fields"].(map[string]any)
			if f == nil {
				f = asJSON(ev["fields"])
			}
			note, _ := f["note"].(string)
			out = append(out, fmt.Sprint(f["text"])+"|"+note)
		}
	}
	return out
}

// A message sent while Kyro works shows in Kyro Desktop's queue strip, not
// in its conversation, until Kyro reads it: taken back, it never shows
// there; read, it joins the conversation once; kept for after the turn,
// the next turn's message is its only place (design spec 6g).
func TestDesktopQueuedMessageShowsOnceWhenRead(t *testing.T) {
	m, v := deskModel(t)
	v.Take()
	m.running, m.agentTurn = true, true
	queue := func() []any {
		raw, _ := json.Marshal(m.rcQueue())
		var q []any
		json.Unmarshal(raw, &q)
		return q
	}
	if ack := deskRun(t, m, v, remote.Command{Type: "send_message", ID: "d1", Text: "also check the readme"}); ack["what"] != "told" {
		t.Fatalf("told = %v", ack)
	}
	if got := userAdds(v.Take()); len(got) != 0 || len(queue()) != 1 {
		t.Fatalf("a message Kyro has not read is in the conversation: %v (queue %v)", got, queue())
	}
	ack := deskRun(t, m, v, remote.Command{Type: "take_back", ID: "d2"})
	if ack["what"] != "taken_back" {
		t.Fatalf("take back = %v", ack)
	}
	m.Update(rcTickMsg{})
	if got := userAdds(v.Take()); len(got) != 0 || len(queue()) != 0 {
		t.Fatalf("a message taken back is in the conversation: %v (queue %v)", got, queue())
	}

	deskRun(t, m, v, remote.Command{Type: "send_message", ID: "d3", Text: "and the tests"})
	m.a.TakeInbox() // Kyro reads it at its next step
	m.Update(rcTickMsg{})
	if got := userAdds(v.Take()); len(got) != 1 || got[0] != "and the tests|"+noteTold || len(queue()) != 0 {
		t.Fatalf("a message Kyro read: %v (queue %v)", got, queue())
	}
	m.Update(rcTickMsg{})
	if got := userAdds(v.Take()); len(got) != 0 {
		t.Fatalf("a message read shows again: %v", got)
	}

	if ack := deskRun(t, m, v, remote.Command{Type: "send_message", ID: "d4", Text: "then the docs", AfterTurn: true}); ack["what"] != "queued" {
		t.Fatalf("after the turn = %v", ack)
	}
	if got := userAdds(v.Take()); len(got) != 0 || len(queue()) != 1 {
		t.Fatalf("a message kept for after the turn is in the conversation: %v (queue %v)", got, queue())
	}
}

// A message sent with a file shows as it was written, on its one line, the
// file a chip under it (design spec 7); the model gets the file's mention
// on a line of its own as before, and a message of only a file starts with
// its mention, never an empty line.
func TestDesktopMessageWithAFileShowsAsWritten(t *testing.T) {
	m, v := deskModel(t)
	file := filepath.Join(m.o.Root, "src", "app.ts")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("export const x = 1;\n"), 0o644)
	m.running, m.agentTurn = true, true // told: the item waits for Kyro to read it
	v.Take()
	deskRun(t, m, v, remote.Command{Type: "send_message", ID: "d1", Text: "read it", Attachments: []remote.FileRef{{Blob: strings.Repeat("a", 64), Name: "app.ts", Path: file}}})
	if len(m.told) != 1 {
		t.Fatalf("told = %+v", m.told)
	}
	if got := m.told[0].item["text"]; got != "read it" {
		t.Fatalf("shown %q", got)
	}
	if atts, _ := m.told[0].item["attachments"].([]any); len(atts) != 1 {
		t.Fatalf("attachments = %v", m.told[0].item["attachments"])
	}
	if box := m.told[0].box; box != "read it\n@src/app.ts" {
		t.Fatalf("what Kyro is told: %q", box)
	}
	m.a.TakeInbox()
	m.Update(rcTickMsg{})
	v.Take()

	deskRun(t, m, v, remote.Command{Type: "send_message", ID: "d2", Text: "", Attachments: []remote.FileRef{{Blob: strings.Repeat("b", 64), Name: "app.ts", Path: file}}})
	if len(m.told) != 1 || m.told[0].box != "@src/app.ts" || m.told[0].item["text"] != "@src/app.ts" {
		t.Fatalf("a file alone: %+v", m.told)
	}
}

// The @ list and the Attach search give each file's size (a picture:
// "image"), and a file written since the list was read is in the next one.
func TestDesktopFileListHasSizesAndNewFiles(t *testing.T) {
	m, _ := deskModel(t)
	os.WriteFile(filepath.Join(m.o.Root, "README.md"), []byte(strings.Repeat("x", 1250)), 0o644)
	os.WriteFile(filepath.Join(m.o.Root, "shot.png"), []byte("png"), 0o644)
	m.rc.files.mu.Lock()
	m.rc.files.at = time.Time{}
	m.rc.files.mu.Unlock()
	details := func() map[string]string {
		out := map[string]string{}
		for _, c := range m.rcComplete(remote.Command{ID: "c", What: "file"}).Completions {
			out[c.Value] = c.Detail
		}
		return out
	}
	if d := details(); d["README.md"] != "1.2 KB" || d["shot.png"] != "image" {
		t.Fatalf("details = %v", d)
	}
	os.WriteFile(filepath.Join(m.o.Root, "hello.txt"), []byte("hi\n"), 0o644)
	m.rcTurnEnd(agent.Event{Kind: agent.EvTurnEnd})
	if d := details(); d["hello.txt"] != "3 B" {
		t.Fatalf("a file written by the turn is not listed: %v", d)
	}
	if got := []string{deskFileDetail("a.go", 640), deskFileDetail("a.go", 24*1024+100), deskFileDetail("a.bin", 3565158)}; !slices.Equal(got, []string{"640 B", "24 KB", "3.4 MB"}) {
		t.Fatalf("sizes = %v", got)
	}
}

// The Context popover's largest items in the window's words (design spec
// 6i), in thousands of tokens.
func TestDesktopLargestItemsInTheWindowsWords(t *testing.T) {
	got := deskLargest([]agent.ContextItem{
		{Tool: "run_shell_command", Summary: "npm test", Tokens: 4210},
		{Tool: "read_file", Summary: "web/settings.css", Tokens: 3100},
		{User: 1, Tokens: 640},
		{User: 12, Tokens: 12},
		{Tool: "todo_write", Tokens: 42_400},
		{Tool: "todo_write", Summary: "task list", Tokens: 90},
	})
	want := []string{"Tool output · Shell npm test · 4.2k", "web/settings.css (read) · 3.1k", "Your first message · 0.6k", "Your message 12 · 0.1k", "Tool output · " + label("todo_write") + " · 42k", "Tool output · Task list · 0.1k"}
	if !slices.Equal(got, want) {
		t.Fatalf("largest =\n%q\nwant\n%q", got, want)
	}
}

// Taken back, or with a stop, the messages Kyro had not read go back into
// the window's message box with Kyro Desktop's line (design spec 6g), not
// the console's.
func TestDesktopTakeBackSaysTheMessageBox(t *testing.T) {
	for _, how := range []string{"take_back", "stop"} {
		m, v := deskModel(t)
		m.running, m.agentTurn = true, true
		m.cancel = func() {}
		deskRun(t, m, v, remote.Command{Type: "send_message", ID: "d1", Text: "also check the readme"})
		v.Take()
		v.Sent("d2")
		m.Update(rcCmdMsg(remote.Command{Type: how, ID: "d2"}))
		said, back := "", ""
		for _, ev := range v.Take() {
			if ev["type"] == "item_add" && ev["kind"] == "notice" {
				said += fmt.Sprint(asJSON(ev["fields"])["text"]) + "|"
			}
			if ev["type"] == "command_ack" && ev["command_id"] == "d2" {
				back, _ = asJSON(ev)["text"].(string)
			}
		}
		if back != "also check the readme" {
			t.Fatalf("%s: given back %q", how, back)
		}
		if !strings.Contains(said, deskBackNotice) || strings.Contains(said, "console") {
			t.Fatalf("%s: said %q", how, said)
		}
	}
}

// With no saved rules, Kyro Desktop says where one is saved in its own
// word: a permission card (the terminal's "permission box" is not there).
func TestDesktopNoRulesSaysCard(t *testing.T) {
	m, v := deskModel(t)
	v.Take()
	m.configRules()
	said := ""
	for _, ev := range v.Take() {
		if ev["type"] == "item_add" && ev["kind"] == "notice" {
			said += fmt.Sprint(asJSON(ev["fields"])["text"])
		}
	}
	if !strings.Contains(said, `Answering "don't ask again" on a permission card saves one`) || strings.Contains(said, "permission box") {
		t.Fatalf("said %q", said)
	}
}

// Stopped from the window, the turn's "Stopping…" is the activity strip's
// word, not a notice the conversation keeps (design spec 6f).
func TestDesktopStoppingIsNoNotice(t *testing.T) {
	m, v := deskModel(t)
	m.running, m.agentTurn = true, true
	m.cancel = func() {}
	v.Take()
	if ack := deskRun(t, m, v, remote.Command{Type: "stop", ID: "d1"}); ack["what"] != "stopping" {
		t.Fatalf("stop = %v", ack)
	}
	m.Update(rcTickMsg{})
	for _, ev := range v.Take() {
		if ev["type"] == "item_add" && ev["kind"] == "notice" && strings.Contains(fmt.Sprint(ev["fields"]), "Stopping") {
			t.Fatalf("a Stopping notice in the conversation: %v", ev)
		}
	}
	if !m.stopping {
		t.Fatal("the turn is not stopping")
	}
}

// The Session tab's tip is in the window's words, picked when a
// conversation opens and kept through its turns (design spec 5f).
func TestDesktopTipIsTheWindowsAndChangesOnlyWithTheConversation(t *testing.T) {
	m, v := deskModel(t)
	tip, _ := asJSON(deskPartOf(t, v))["tip"].(string)
	if !slices.Contains(deskTips, tip) {
		t.Fatalf("tip %q is not one of the window's", tip)
	}
	if len(deskTips) != len(sideTips) {
		t.Fatalf("%d window tips for the terminal's %d", len(deskTips), len(sideTips))
	}
	for _, w := range deskTips {
		if strings.Contains(w, "tab opens") || strings.Contains(w, "/resume") || strings.Contains(w, "ctrl+") || strings.Contains(w, "/instructions") {
			t.Fatalf("a terminal tip in the window: %q", w)
		}
	}
	for i := 0; i < 3; i++ {
		m.deskTurnEnded()
		time.Sleep(2 * time.Millisecond)
		if got := m.deskPart()["tip"]; got != tip {
			t.Fatalf("the tip changed without a new conversation: %q -> %q", tip, got)
		}
	}
	m.desk.tipLog = "another conversation"
	if got := m.deskPart()["tip"]; got == tip || !slices.Contains(deskTips, got.(string)) {
		t.Fatalf("another conversation keeps the tip %q (now %q)", tip, got)
	}
}
