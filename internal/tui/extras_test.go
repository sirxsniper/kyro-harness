package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAttachSomeLines(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	os.WriteFile(filepath.Join(root, "a.go"), []byte(b.String()), 0o644)
	in, atts, warns := buildInput(root, "why does @a.go#20-22 loop?")
	if len(atts) != 1 || len(warns) != 0 {
		t.Fatalf("atts %v warns %v", atts, warns)
	}
	if !strings.Contains(in.Prompt, "[Attached file: a.go, lines 20 to 22 of 50]") || !strings.Contains(in.Prompt, "line 20\nline 21\nline 22\n") || strings.Contains(in.Prompt, "line 23") || strings.Contains(in.Prompt, "line 19\n") {
		t.Fatalf("%q", in.Prompt)
	}
	in, _, _ = buildInput(root, "and @a.go#L7")
	if !strings.Contains(in.Prompt, "line 7 of 50]") || strings.Contains(in.Prompt, "line 8") {
		t.Fatalf("one line: %q", in.Prompt)
	}
	_, _, warns = buildInput(root, "@a.go#90-95")
	if len(warns) != 1 || !strings.Contains(warns[0], "has 50 lines") {
		t.Fatalf("past the end: %v", warns)
	}
}

func TestPrivateShellIsNotToldToKyro(t *testing.T) {
	m := memoryModel(t)
	before := len(m.a.Messages())
	m.Update(shellDoneMsg{id: m.turnID, command: "cat secrets.txt", private: true})
	if len(m.a.Messages()) != before {
		t.Fatal("!! keeps the output from Kyro")
	}
	m.Update(shellDoneMsg{id: m.turnID, command: "git status"})
	msgs := m.a.Messages()
	if len(msgs) == before || !strings.Contains(fmt.Sprint(msgs[len(msgs)-1].Content), "git status") {
		t.Fatal("! tells Kyro")
	}
}

func TestEditorTextComesBack(t *testing.T) {
	m := memoryModel(t)
	f, _ := os.CreateTemp(t.TempDir(), "msg-*.md")
	f.WriteString("a long message\nwritten in the editor\n")
	f.Close()
	m.Update(editorDoneMsg{path: f.Name()})
	if m.ta.Value() != "a long message\nwritten in the editor" {
		t.Fatalf("%q", m.ta.Value())
	}
	if _, err := os.Stat(f.Name()); err == nil {
		t.Fatal("the temporary file is removed")
	}
	_ = tea.KeyMsg{}
}
