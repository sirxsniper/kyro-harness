package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

func TestClaimsNoTools(t *testing.T) {
	yes := []string{
		"I can only fix code I've actually read, and I don't have any file-reading or editing tools in this conversation, just our messages.",
		"Reporting a potential bug, but I can't access the files in the user's project: this is a text-only conversation without tool access.",
		"I do not have tools to open stats.py here.",
		"I cannot access your repository from here.",
	}
	no := []string{
		"I fixed median in stats.py; the tests pass.",
		"The project does not have a test runner, so I ran the file directly.",
		"I can't run the tests because pytest is not installed.",
		"Tools such as grep found two callers.",
	}
	for _, s := range yes {
		if !claimsNoTools(s, "") {
			t.Errorf("should be a no-tools claim: %q", s)
		}
	}
	for _, s := range no {
		if claimsNoTools(s, "") {
			t.Errorf("not a no-tools claim: %q", s)
		}
	}
}

// A first reply that says it has no tools gets one note and the turn goes on.
func TestNoToolsClaimIsAnsweredOnce(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: "I don't have any file-reading or editing tools in this conversation, just our messages."},
		{text: call("write_file", map[string]string{"file_path": "a.txt", "content": "a"})},
		{text: "Done."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	defer a.bg.StopAll()
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(); n != 3 {
		t.Fatalf("the turn goes on after the note: %d requests", n)
	}
	found := 0
	for _, m := range a.Messages() {
		if m.Role == "user" && strings.HasPrefix(fmt.Sprint(m.Content), "[Kyro] You do have tools") {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("one note: %d", found)
	}
}
