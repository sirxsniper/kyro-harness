package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestAsideAnswersAndLeavesTheConversation(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"The retry loop is in client.go.", "It is client.go.\n<next>fix it</next>"}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "where is the retry loop?"); err != nil {
		t.Fatal(err)
	}
	before := a.Messages()
	ans, err := a.Aside(context.Background(), "which file again?")
	if err != nil || ans != "It is client.go." {
		t.Fatalf("%q %v", ans, err)
	}
	if len(a.Messages()) != len(before) {
		t.Fatal("the side question and its answer stay out of the conversation")
	}
	req := seen[len(seen)-1]
	for i := range before {
		if fmt.Sprint(req[i+1]) != fmt.Sprint(before[i]) {
			t.Fatalf("message %d differs: the side question must go after the conversation as it is", i)
		}
	}
	if !strings.Contains(fmt.Sprint(req[len(req)-1].Content), "which file again?") {
		t.Fatal("the question is last")
	}
}
