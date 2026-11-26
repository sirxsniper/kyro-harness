package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// The loop guard watches the words of one reply. These are work, and must
// never be stopped: the same command in step after step, many edits with the
// same content in one reply, a file of repeated lines written as a text
// call, and reasoning that names the same command again and again.

func nativeCall(i int, name string, args map[string]any) string {
	b, _ := json.Marshal(args)
	a, _ := json.Marshal(string(b))
	return fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":%d,"id":"c%d","type":"function","function":{"name":%q,"arguments":%s}}]}}]}`, i, i, name, a)
}

func noLoop(t *testing.T, ui *recUI) {
	t.Helper()
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "repeating") {
			t.Fatalf("work was taken for a loop: %s", e.Text)
		}
	}
}

func TestSameSearchStepAfterStepIsNoLoop(t *testing.T) {
	var bodies []map[string]any
	var replies [][]string
	for i := 0; i < 8; i++ {
		replies = append(replies, []string{
			`{"choices":[{"delta":{"reasoning_content":"I will search for the function again to be sure it is there.\n"}}]}`,
			nativeCall(0, "grep_search", map[string]any{"pattern": "def restore"}),
		})
	}
	srv := scripted(t, replies, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	os.WriteFile(filepath.Join(root, "store.py"), []byte("def restore():\n    pass\n"), 0o644)
	if err := a.Run(context.Background(), "find restore"); err != nil {
		t.Fatal(err)
	}
	searches := 0
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && e.Tool == "grep_search" && !e.IsError {
			searches++
		}
	}
	if searches != 8 || len(bodies) < 9 {
		t.Fatalf("every search ran: %d searches, %d requests", searches, len(bodies))
	}
	noLoop(t, ui)
}

func TestManyEditsWithTheSameContentAreNoLoop(t *testing.T) {
	var bodies []map[string]any
	rows := strings.Repeat("row,1,2,3\n", 600) // 6000 bytes of the same line
	reply := []string{`{"choices":[{"delta":{"content":"Writing the fixtures.\n"}}]}`}
	for i := 0; i < 15; i++ {
		reply = append(reply, nativeCall(i, "write_file", map[string]any{"file_path": fmt.Sprintf("fixtures/f%02d.csv", i), "content": rows}))
	}
	// The same file of repeated lines, written as a text call, as servers
	// that do not read tool calls send them.
	text := "<tool_call>\n<function=write_file>\n<parameter=file_path>\nfixtures/text.csv\n</parameter>\n<parameter=content>\n" + rows + "</parameter>\n</function>\n</tool_call>"
	var textReply []string
	for i := 0; i < len(text); i += 200 {
		b, _ := json.Marshal(text[i:min(i+200, len(text))])
		textReply = append(textReply, `{"choices":[{"delta":{"content":`+string(b)+`}}]}`)
	}
	srv := scripted(t, [][]string{reply, textReply}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "write the fixtures"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		if b, _ := os.ReadFile(filepath.Join(root, fmt.Sprintf("fixtures/f%02d.csv", i))); string(b) != rows {
			t.Fatalf("file %d not written whole", i)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "fixtures/text.csv")); strings.TrimSpace(string(b)) != strings.TrimSpace(rows) {
		t.Fatal("the text call's file not written whole")
	}
	noLoop(t, ui)
}

func TestReasoningThatRepeatsACommandIsNoLoop(t *testing.T) {
	var bodies []map[string]any
	var think strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&think, "- notes/part%02d.py: run `python3 -m unittest -q` after the edit, then grep for def restore again.\n", i)
	}
	b, _ := json.Marshal(think.String())
	srv := scripted(t, [][]string{{`{"choices":[{"delta":{"reasoning_content":` + string(b) + `}}]}`, `{"choices":[{"delta":{"content":"Done."},"finish_reason":"stop"}]}`}}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "plan the edits")
	noLoop(t, ui)
	if len(bodies) != 1 {
		t.Fatalf("one reply, never stopped: %d requests", len(bodies))
	}
}

func TestCallFilterKeepsOnlyWords(t *testing.T) {
	var f callFilter
	got := f.feed("Let me write it. <tool") + f.feed("_call>\n<function=write_file>\nrows rows rows") + f.feed(" rows</tool_") + f.feed("call> Done, written.")
	if got != "Let me write it.  Done, written." {
		t.Fatalf("%q", got)
	}
}

// A tool call whose arguments never end (the model writing the same row past
// any real file) is a loop too: stopped far past what a file holds.
func TestEndlessToolArgumentsAreStopped(t *testing.T) {
	var bodies []map[string]any
	reply := []string{`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c0","type":"function","function":{"name":"write_file","arguments":"{\"file_path\":\"fixtures/big.csv\",\"content\":\""}}]}}]}`}
	piece := strings.Repeat(`row,1,2,3\n`, 100) // 1.1 KB of the escaped row
	for i := 0; i < 400; i++ {                  // about 440 KB, never closed
		b, _ := json.Marshal(piece)
		reply = append(reply, `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":`+string(b)+`}}]}}]}`)
	}
	srv := scripted(t, [][]string{reply}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "write it")
	if _, err := os.Stat(filepath.Join(root, "fixtures/big.csv")); err == nil {
		t.Fatal("the endless call must not run")
	}
	said := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "kept repeating itself") {
			said = true
		}
	}
	if !said || len(bodies) != 2 {
		t.Fatalf("stopped and told: said %v, %d requests", said, len(bodies))
	}
}

func TestALargeFileOfRepeatedRowsIsWritten(t *testing.T) {
	var bodies []map[string]any
	rows := strings.Repeat("row,1,2,3\n", 10000) // 100 KB, written on purpose
	reply := []string{`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c0","type":"function","function":{"name":"write_file","arguments":"{\"file_path\":\"fixtures/large.csv\",\"content\":\""}}]}}]}`}
	esc, _ := json.Marshal(rows)
	body := string(esc[1 : len(esc)-1])
	for i := 0; i < len(body); i += 1000 {
		b, _ := json.Marshal(body[i:min(i+1000, len(body))])
		reply = append(reply, `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":`+string(b)+`}}]}}]}`)
	}
	reply = append(reply, `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"}"}}]}}]}`)
	srv := scripted(t, [][]string{reply}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.Run(context.Background(), "write the large fixture")
	if b, _ := os.ReadFile(filepath.Join(root, "fixtures/large.csv")); string(b) != rows {
		t.Fatalf("the 100 KB file is written whole: %d bytes", len(b))
	}
	noLoop(t, ui)
}
