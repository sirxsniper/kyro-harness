package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The summary carries exact lists of the files read and changed, written
// from the calls themselves: a call that failed or listed a folder is not
// in them, and a file changed is listed as changed only.
func TestCompactionListsTheFilesReadAndChanged(t *testing.T) {
	srv := fakeBodies([]string{
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("write_file", map[string]string{"file_path": "b.txt", "content": "new"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		call("edit", map[string]string{"file_path": "c.txt", "old_string": "absent", "new_string": "y"}), // fails
		call("read_file", map[string]string{"file_path": "gone.txt"}),                                    // fails
		call("read_file", map[string]string{"file_path": "src"}),
		"Finished.",
	}, "The summary.", new([]map[string]json.RawMessage))
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("b\n"), 0o644)
	os.WriteFile(filepath.Join(root, "c.txt"), []byte("x\n"), 0o644)
	os.Mkdir(filepath.Join(root, "src"), 0o755)
	if err := a.Run(t.Context(), "do the work"); err != nil {
		t.Fatal(err)
	}
	if err := a.Compact(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprint(a.Messages()[0].Content)
	want := "\n\n" + changedHead + "\nb.txt\n\n" + readHead + "\na.txt\nc.txt"
	if !strings.Contains(head, want) {
		t.Fatalf("summary head: %q", head)
	}
	if strings.Contains(head, "gone.txt") || strings.Contains(head, "\nsrc") || strings.Count(head, "c.txt") != 1 {
		t.Fatalf("a failed call or a folder is listed: %q", head)
	}
	if n := len(a.fileCalls); n != 0 {
		t.Fatalf("%d calls summarised are still kept", n)
	}
}

// A later summary carries the lists of the one it replaces, and calls from
// before Kyro was started again count unless they never ran.
func TestCompactionCarriesTheListsOn(t *testing.T) {
	srv := fakeBodies(nil, "The second summary.", new([]map[string]json.RawMessage))
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "d.txt"), []byte("d\n"), 0o644)
	prev := summaryHead + "The first summary." + "\n\n" + changedHead + "\n(3 earlier not listed)\nb.txt\n\n" + readHead + "\na.txt\nd.txt\n\n[The task list now]\n[ ] a step"
	tc := func(id, name, path string) provider.ToolCall {
		return provider.ToolCall{ID: id, Type: "function", Function: provider.FuncCall{Name: name, Arguments: `{"file_path":"` + path + `"}`}}
	}
	a.LoadMessages([]provider.Message{
		{Role: "user", Content: prev},
		{Role: "assistant", ToolCalls: []provider.ToolCall{tc("c1", "edit", "a.txt")}},
		{Role: "tool", ToolCallID: "c1", Name: "edit", Content: "Edited a.txt."},
		{Role: "assistant", ToolCalls: []provider.ToolCall{tc("c2", "read_file", filepath.Join(root, "d.txt")), tc("c3", "write_file", "e.txt")}},
		{Role: "tool", ToolCallID: "c2", Name: "read_file", Content: "1\td"},
		{Role: "tool", ToolCallID: "c3", Name: "write_file", Content: "Not run: the user stopped you."},
		{Role: "user", Content: "go on"},
		{Role: "assistant", Content: "ok"},
	})
	if err := a.Compact(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprint(a.Messages()[0].Content)
	want := "\n\n" + changedHead + "\n(3 earlier not listed)\nb.txt\na.txt\n\n" + readHead + "\nd.txt"
	if !strings.Contains(head, want) {
		t.Fatalf("summary head: %q", head)
	}
	if strings.Contains(head, "e.txt") || strings.Count(head, changedHead) != 1 {
		t.Fatalf("a call that never ran is listed, or the lists are doubled: %q", head)
	}
}

func TestFileListKeepsTheLatest(t *testing.T) {
	var files []string
	for i := range listedFiles + 10 {
		files = append(files, fmt.Sprintf("f%03d.go", i))
	}
	s := fileList(readHead, files, 2)
	got, more := listIn(s, readHead)
	if more != 12 || len(got) != listedFiles || got[0] != "f010.go" || got[len(got)-1] != files[len(files)-1] {
		t.Fatalf("read back %d files, %d more, first %q", len(got), more, got[0])
	}
	if fileList(readHead, nil, 5) != "" {
		t.Fatal("an empty list is written")
	}
}

// A turn compacted more than once inside itself carries its request word
// for word, without the lists of the summary before: each list is written
// once, however many summaries the turn has.
func TestCompactionsInsideOneTurnListEachFileOnce(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeSized(t, []string{
		call("read_file", map[string]string{"file_path": "a.txt"}),
		call("read_file", map[string]string{"file_path": "b.txt"}),
		call("read_file", map[string]string{"file_path": "c.txt"}),
		call("read_file", map[string]string{"file_path": "d.txt"}),
		"The tables are read.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Auto, &recUI{}, true)
	a.SetContextLimit(9000)
	for _, f := range []string{"a", "b", "c", "d"} {
		line := strings.Repeat(f+"-row ", 12) + "\n"
		os.WriteFile(filepath.Join(root, f+".txt"), []byte("MARKER-"+f+"\n"+strings.Repeat(line, 110)), 0o644)
	}
	prompt := "Read a.txt, b.txt, c.txt and d.txt and tell me what the tables hold."
	if err := a.Run(t.Context(), prompt); err != nil {
		t.Fatal(err)
	}
	heads := 0
	for _, msgs := range seen {
		head := fmt.Sprint(msgs[1].Content)
		if !strings.HasPrefix(head, summaryHead) || !strings.Contains(head, requestHead) {
			continue
		}
		heads++
		if !strings.Contains(head, requestHead+prompt+"\n\n"+readHead+"\n") || strings.Count(head, readHead) != 1 || strings.Count(head, changedHead) > 0 {
			t.Fatalf("summary %d: %q", heads, head)
		}
	}
	if heads < 2 {
		t.Fatalf("the turn must be compacted inside itself more than once here: %d", heads)
	}
}

// A file tool called by a familiar name (read, str_replace, create_file)
// runs as the tool it means, and its file is listed like any other, also
// when the call is from before Kyro was started again.
func TestCompactionListsCallsByFamiliarNames(t *testing.T) {
	srv := fakeBodies([]string{
		call("read", map[string]string{"file_path": "a.txt"}),
		call("str_replace", map[string]string{"path": "a.txt", "old_str": "a", "new_str": "z"}),
		call("create_file", map[string]string{"file_path": "n.txt", "content": "new"}),
		call("cat", map[string]string{"file": "b.txt"}),
		"Finished.",
	}, "The summary.", new([]map[string]json.RawMessage))
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("b\n"), 0o644)
	if err := a.Run(t.Context(), "do the work"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "z\n" {
		t.Fatalf("a.txt = %q", b)
	}
	msgs := a.Messages()
	if err := a.Compact(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprint(a.Messages()[0].Content)
	want := "\n\n" + changedHead + "\na.txt\nn.txt\n\n" + readHead + "\nb.txt"
	if !strings.Contains(head, want) {
		t.Fatalf("summary head: %q", head)
	}

	// The same calls, read back after a restart: nothing is known of them
	// but that they ran.
	b, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	b.cfg.Root = root
	b.LoadMessages(msgs)
	if err := b.Compact(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if head := fmt.Sprint(b.Messages()[0].Content); !strings.Contains(head, want) {
		t.Fatalf("summary head after a restart: %q", head)
	}
}
