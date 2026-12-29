package session

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestTypedText(t *testing.T) {
	cases := []struct {
		in   any
		want string
		ok   bool
	}{
		{"fix the bug", "fix the bug", true},
		{"[Kyro] The user stopped you here.", "", false},
		{"[/review] Review the changes", "", false},
		{"[Attached file: a.go]\n```go\npackage a\n```\n\nexplain @a.go", "explain @a.go", true},
		{"[Attached file: a.md, the first 200 KB of 1.0 MB; read_file reads the rest]\n````markdown\n```\ncode\n```\n````\n\n[Attached file: b.txt]\n```\n\n```\n\nboth @a.md @b.txt", "both @a.md @b.txt", true},
		{"[Attached image: s.png, as seen by v]\n```\na red button\n```\n\nwhy red?", "why red?", true},
		{[]provider.Part{{Type: "text", Text: "[Attached image: s.png]\n"}, {Type: "image_url", ImageURL: &provider.ImageURL{URL: "data:"}}, {Type: "text", Text: "look"}}, "look", true},
		{[]any{map[string]any{"type": "text", "text": "[Attached image: s.png]\n"}, map[string]any{"type": "image_url"}, map[string]any{"type": "text", "text": "look"}}, "look", true},
		{"[Attached file: a.go]\n```go\nno end", "", false},
	}
	for i, c := range cases {
		got, ok := TypedText(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("case %d: got %q %v, want %q %v", i, got, ok, c.want, c.ok)
		}
	}
}

func TestCompactedSessionStaysInTheList(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "Fix the failing test"})
	l.Message(provider.Message{Role: "assistant", Content: "Fixed."})
	l.Message(provider.Message{Role: "user", Content: "Thanks"})
	// a compaction leaves only the summary and a note, nothing typed
	l.Reset([]provider.Message{
		{Role: "user", Content: "[Summary of the earlier conversation]\nGoal: fix the test"},
		{Role: "user", Content: "[Kyro] The user undid the file changes of the last turn."},
		{Role: "user", Content: "Thanks"}, // kept word for word
	})
	l.Close()
	list := List(dir)
	if len(list) != 1 || list[0].Title != "Fix the failing test" || list[0].Turns != 2 {
		t.Fatalf("List = %+v, want the session titled by its first message with 2 turns", list)
	}
	msgs, _ := Load(list[0].Path)
	if len(msgs) != 3 {
		t.Fatalf("Load gives %d messages, want the 3 the compaction kept", len(msgs))
	}
}

// A rewind takes its messages out of the count, a compaction does not:
// the list says the turns the conversation has, as its timeline shows them.
func TestRewoundTurnsLeaveTheCount(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"first", "second", "third"} {
		l.Message(provider.Message{Role: "user", Content: s})
		l.Message(provider.Message{Role: "assistant", Content: "Done: " + s})
	}
	// a compaction folds the first two into its summary
	summary := provider.Message{Role: "user", Content: "[Summary of the earlier conversation]\nfirst and second done"}
	l.Reset([]provider.Message{summary, {Role: "user", Content: "third"}, {Role: "assistant", Content: "Done: third"}})
	l.Message(provider.Message{Role: "user", Content: "fourth"})
	l.Message(provider.Message{Role: "assistant", Content: "Done: fourth"})
	l.Close()
	if info, _ := Read(l.Path); info.Turns != 4 {
		t.Fatalf("Turns = %d after a compaction, want 4", info.Turns)
	}
	// /rewind to before "fourth": the conversation keeps the summary and "third"
	l2, err := Append(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	l2.Reset([]provider.Message{summary, {Role: "user", Content: "third"}, {Role: "assistant", Content: "Done: third"}})
	l2.Close()
	if info, _ := Read(l.Path); info.Turns != 3 || info.Title != "first" {
		t.Fatalf("after the rewind: Turns = %d, Title %q; want 3, first", info.Turns, info.Title)
	}
}

// The list says how many files a session's edit and write calls changed.
func TestReadCountsTheFilesChanged(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	call := func(name, args string) provider.ToolCall {
		return provider.ToolCall{ID: name, Type: "function", Function: provider.FuncCall{Name: name, Arguments: args}}
	}
	l.Message(provider.Message{Role: "user", Content: "fix it"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{
		call("edit", `{"file_path":"web/a.css","old_string":"x","new_string":"y"}`),
		call("write_file", `{"file_path":"web/b.js","content":"z"}`),
		call("edit", `{"file_path":"web/a.css","old_string":"y","new_string":"w"}`),
		call("read_file", `{"file_path":"README.md"}`),
	}})
	l.Close()
	if info, _ := Read(l.Path); info.Files != 2 {
		t.Fatalf("Files = %d, want the 2 changed (a read is no change)", info.Files)
	}
}

// kd-014: the owner's turn changed 33 files, 15 of them by edit and
// write calls and the rest by the scripts it ran; the sessions row said 15
// files. A turn's own count, from its snapshots, makes the count at least
// that; a rewind that leaves the turn out takes it away again.
func TestReadCountsTheFilesATurnsCommandsChanged(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string) provider.Message {
		return provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: path, Type: "function",
			Function: provider.FuncCall{Name: "write_file", Arguments: `{"file_path":"` + path + `","content":"x"}`}}}}
	}
	l.Message(provider.Message{Role: "user", Content: "first"})
	l.Message(write("a.txt"))
	l.Event("files", map[string]any{"op": "end", "files": 1})
	l.Message(provider.Message{Role: "user", Content: "build the site"})
	l.Message(write("index.html"))
	l.Message(write("site.css"))
	l.Event("files", map[string]any{"op": "end", "snap": "s", "tree": "t", "files": 33})
	l.Close()
	if info, _ := Read(l.Path); info.Files != 33 || info.Turns != 2 {
		t.Fatalf("Files = %d, Turns = %d; want 33, 2", info.Files, info.Turns)
	}
	l2, err := Append(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	l2.Reset([]provider.Message{{Role: "user", Content: "first"}, write("a.txt")}) // /rewind to before the site
	l2.Close()
	if info, _ := Read(l.Path); info.Files != 1 || info.Turns != 1 {
		t.Fatalf("after the rewind: Files = %d, Turns = %d; want 1, 1", info.Files, info.Turns)
	}
}

// Files are counted as turns are: a compaction keeps the files of the
// turns in its summary, a rewind takes away the files only the turns it
// left out changed.
func TestRewoundTurnsLeaveTheFilesCount(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string) provider.Message {
		return provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: path, Type: "function",
			Function: provider.FuncCall{Name: "write_file", Arguments: `{"file_path":"` + path + `","content":"x"}`}}}}
	}
	l.Message(provider.Message{Role: "user", Content: "alpha"})
	l.Message(write("alpha.txt"))
	l.Message(provider.Message{Role: "user", Content: "beta"})
	l.Message(write("beta.txt"))
	// a compaction folds alpha into its summary: alpha.txt still counts
	summary := provider.Message{Role: "user", Content: "[Summary of the earlier conversation]\nalpha done"}
	l.Reset([]provider.Message{summary, {Role: "user", Content: "beta"}, write("beta.txt")})
	l.Message(provider.Message{Role: "user", Content: "gamma"})
	l.Message(write("gamma.txt"))
	l.Close()
	if info, _ := Read(l.Path); info.Files != 3 || info.Turns != 3 {
		t.Fatalf("after the compaction: Files = %d, Turns = %d; want 3, 3", info.Files, info.Turns)
	}
	// /rewind to before gamma: gamma.txt leaves the count
	l2, err := Append(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	l2.Reset([]provider.Message{summary, {Role: "user", Content: "beta"}, write("beta.txt")})
	l2.Close()
	if info, _ := Read(l.Path); info.Files != 2 || info.Turns != 2 {
		t.Fatalf("after the rewind: Files = %d, Turns = %d; want 2, 2", info.Files, info.Turns)
	}
}

// When each typed message was sent is the first time the log wrote it: a
// compaction writing it again later does not move it.
func TestSentTimesKeepTheFirstWrite(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	l.Message(provider.Message{Role: "user", Content: "Fix the failing test"})
	l.Message(provider.Message{Role: "assistant", Content: "Fixed."})
	time.Sleep(20 * time.Millisecond)
	l.Message(provider.Message{Role: "user", Content: "Thanks"})
	sentThanks := time.Now()
	time.Sleep(20 * time.Millisecond)
	l.Reset([]provider.Message{
		{Role: "user", Content: "[Summary of the earlier conversation]\nGoal: fix the test"},
		{Role: "user", Content: "Thanks"},
	})
	l.Close()
	got := SentTimes(l.Path)
	if len(got) != 2 {
		t.Fatalf("SentTimes = %v, want the 2 typed messages", got)
	}
	if fix := got["Fix the failing test"]; fix.Before(before.Add(-time.Second)) || fix.After(got["Thanks"]) {
		t.Fatalf("first message sent at %v, second at %v", fix, got["Thanks"])
	}
	if th := got["Thanks"]; th.After(sentThanks) {
		t.Fatalf("Thanks sent at %v: the compaction's copy (after %v) was taken", th, sentThanks)
	}
}

// A session's name and fork mark come from its own records, never from the
// same words inside a tool's arguments.
func TestSessionNameIgnoresToolArguments(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "list the deployments"})
	l.Event("name", map[string]any{"name": "k8s work"})
	l.Event("permission", map[string]any{"tool": "k8s__get", "args": map[string]any{"kind": "name"}, "allow": true})
	l.Event("tool", map[string]any{"tool": "gh__list", "args": map[string]any{"kind": "fork"}})
	l.Message(provider.Message{Role: "assistant", Content: `I sent {"kind":"name"} as you asked.`})
	l.Close()
	list := List(dir)
	if len(list) != 1 || !list[0].Named || list[0].Title != "k8s work" {
		t.Fatalf("the session's name is lost: %+v", list)
	}

	// A real fork record still marks a fork.
	dir = t.TempDir()
	l, _ = New(dir)
	l.Message(provider.Message{Role: "user", Content: "try the other way"})
	l.Event("fork", map[string]any{"messages": 3})
	l.Close()
	if list := List(dir); len(list) != 1 || list[0].Title != "try the other way (fork)" {
		t.Fatalf("fork: %+v", list)
	}
}

// A long title is cut on a character, never inside one.
func TestTitleCutsWholeCharacters(t *testing.T) {
	got := firstLine(strings.Repeat("a", 59) + "é and more")
	if !utf8.ValidString(got) || got != strings.Repeat("a", 59)+"é…" {
		t.Fatalf("title = %q", got)
	}
	if got := firstLine(strings.Repeat("é", 70)); got != strings.Repeat("é", 60)+"…" {
		t.Fatalf("title = %q", got)
	}
	if got := firstLine("short\nsecond line"); got != "short" {
		t.Fatalf("title = %q", got)
	}
}

// A session reopened after Kyro was stopped while tools ran gets a result
// for every tool call that has none, right after the results it has.
func TestLoadClosesUnfinishedToolCalls(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	call := func(id, name string) provider.ToolCall {
		return provider.ToolCall{ID: id, Type: "function", Function: provider.FuncCall{Name: name, Arguments: "{}"}}
	}
	l.Message(provider.Message{Role: "user", Content: "run the tests"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{call("c1", "read_file"), call("c2", "run_shell_command")}})
	l.Message(provider.Message{Role: "tool", ToolCallID: "c1", Name: "read_file", Content: "package a"})
	// Kyro stopped here; the user reopened the session and typed on.
	l.Message(provider.Message{Role: "user", Content: "go on"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{call("c3", "glob")}})
	l.Close()
	msgs, err := Load(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range msgs {
		got = append(got, m.Role+":"+m.ToolCallID)
	}
	want := "user: assistant: tool:c1 tool:c2 user: assistant: tool:c3"
	if strings.Join(got, " ") != want {
		t.Fatalf("messages: %s\nwant:     %s", strings.Join(got, " "), want)
	}
	if msgs[3].Content != NotRun || msgs[3].Name != "run_shell_command" || msgs[6].Content != NotRun {
		t.Fatalf("added results: %+v %+v", msgs[3], msgs[6])
	}
	// A finished conversation is read as it was written.
	dir = t.TempDir()
	l, _ = New(dir)
	l.Message(provider.Message{Role: "user", Content: "look"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{call("c1", "glob")}})
	l.Message(provider.Message{Role: "tool", ToolCallID: "c1", Content: "a.go"})
	l.Message(provider.Message{Role: "assistant", Content: "Found a.go."})
	l.Close()
	if msgs, _ := Load(l.Path); len(msgs) != 4 {
		t.Fatalf("a finished conversation changed: %+v", msgs)
	}
}

// A note added to the last message after it was written is read back with
// it, on its text or as a part of its own after its parts.
func TestAmendIsReadBack(t *testing.T) {
	l, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	note := "\n\n" + NoteOpen + "\nThe user wrote while you were working:\n«also add a README»\n" + NoteClose
	l.Message(provider.Message{Role: "user", Content: "create hello.txt"})
	l.Message(provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Function: provider.FuncCall{Name: "write_file", Arguments: "{}"}}}})
	l.Message(provider.Message{Role: "tool", ToolCallID: "c1", Name: "write_file", Content: "Created hello.txt (1 line)."})
	l.Amend(note)
	l.Event("user_during_turn", map[string]any{"messages": 1}) // other records between change nothing
	l.Amend(note)
	l.Close()
	msgs, err := Load(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 || msgs[2].Content != "Created hello.txt (1 line)."+note+note {
		t.Fatalf("read back: %#v", msgs)
	}
	if msgs[0].Content != "create hello.txt" {
		t.Errorf("another message changed: %#v", msgs[0])
	}
}

// Pictures are written as "[image]", unless the log keeps them: then the
// message reads back with its parts as they were, notes added after it
// included.
func TestKeptPicturesAreReadBack(t *testing.T) {
	png := "data:image/png;base64,iVBORw0KGgo="
	m := provider.Message{Role: "user", Content: []provider.Part{
		{Type: "text", Text: "[Attached image: shot.png]\n"}, {Type: "image_url", ImageURL: &provider.ImageURL{URL: png}}, {Type: "text", Text: "like this"},
	}}
	l, _ := New(t.TempDir())
	l.Message(m)
	l.Close()
	msgs, _ := Load(l.Path)
	if len(msgs) != 1 || msgs[0].Content != "[Attached image: shot.png]\n[image]like this" {
		t.Fatalf("a log that does not keep pictures: %#v", msgs)
	}

	l, _ = New(t.TempDir())
	l.KeepImages(true)
	l.Message(m)
	l.Amend("\n\n" + NoteOpen + "\nnote\n" + NoteClose)
	l.Close()
	msgs, _ = Load(l.Path)
	parts, ok := msgs[0].Content.([]provider.Part)
	if !ok || len(parts) != 4 || parts[1].ImageURL == nil || parts[1].ImageURL.URL != png || parts[0].Text != "[Attached image: shot.png]\n" ||
		parts[2].Text != "like this" || parts[3].Text != "\n\n"+NoteOpen+"\nnote\n"+NoteClose {
		t.Fatalf("kept pictures read back: %#v", msgs[0].Content)
	}
	if s, ok := TypedText(msgs[0].Content); !ok || s != "like this" {
		t.Errorf("typed text of a message with a kept picture: %q %v", s, ok)
	}
}
