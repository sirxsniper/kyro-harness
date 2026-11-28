package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// A critic told once, at its 20th tool call, to finish and report.
func TestCriticCallBudgetNote(t *testing.T) {
	var replies []weekReply
	for i := 0; i < 22; i++ {
		replies = append(replies, weekReply{text: call("read_file", map[string]string{"file_path": "a.txt"})})
	}
	replies = append(replies, weekReply{text: "No findings."})
	s := &weekServer{replies: replies}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Full, &recUI{}, true)
	defer a.bg.StopAll()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := a.child("critic", &recUI{})
	if err := c.Run(context.Background(), "try to break a.txt"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range c.Messages() {
		if strings.Contains(fmt.Sprint(m.Content), "the budget for a critic") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("told once: %d", n)
	}
}
