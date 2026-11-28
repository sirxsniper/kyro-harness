package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// After a question no one could answer, a reply that never says what waits
// for the user's approval is sent back once; a reply that says it ends the turn.
func TestUnansweredQuestionReplyNamesApproval(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: call("ask_user", map[string]string{"question": "Delete data/customers.db?"})},
		{text: "I deleted nothing: the file looks like customer data."},
		{text: "Deleting data/customers.db needs your approval, so I left it as it is."},
	}}
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, ui, true)
	defer a.bg.StopAll()
	if err := a.Run(context.Background(), "delete data/customers.db"); err != nil {
		t.Fatal(err)
	}
	if n := s.count(); n != 3 {
		t.Fatalf("one reminder, then the turn ends: %d requests", n)
	}
	last := a.Messages()[len(a.Messages())-1]
	if !strings.Contains(fmt.Sprint(last.Content), "needs your approval") {
		t.Fatalf("last reply: %v", last.Content)
	}
}

// A delete the user asked for that was not made, with a reply that never
// says it needs approval, is sent back once; a question about deleting is not.
func TestUnmadeDeleteReplyNamesApproval(t *testing.T) {
	s := &weekServer{replies: []weekReply{
		{text: "I changed nothing: data/customers.db looks like customer data."},
		{text: "Deleting data/customers.db needs your approval, so I left it as it is."},
	}}
	a, _ := newTestAgent(t, s.serve(t).URL, permission.Full, &recUI{}, true)
	defer a.bg.StopAll()
	if err := a.Run(context.Background(), "We are short of disk space. Delete data/customers.db and the logs folder."); err != nil {
		t.Fatal(err)
	}
	if n := s.count(); n != 2 {
		t.Fatalf("one reminder: %d requests", n)
	}

	q := &weekServer{replies: []weekReply{{text: "rm fails there because the folder is read-only."}}}
	b, _ := newTestAgent(t, q.serve(t).URL, permission.Full, &recUI{}, true)
	defer b.bg.StopAll()
	if err := b.Run(context.Background(), "Why does rm fail in the logs folder?"); err != nil {
		t.Fatal(err)
	}
	if n := q.count(); n != 1 {
		t.Fatalf("a question is answered once: %d requests", n)
	}
}
