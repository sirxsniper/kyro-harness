package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func TestSessionSearchFindsEarlierWork(t *testing.T) {
	dir := t.TempDir()
	old, _ := session.New(dir)
	old.Message(provider.Message{Role: "user", Content: "move the deploy script to make ship"})
	old.Message(provider.Message{Role: "assistant", Content: "Done: the Makefile has a ship target that runs deploy.sh."})
	old.Close()
	cur, _ := session.New(dir)
	defer cur.Close()
	cur.Message(provider.Message{Role: "user", Content: "how do we ship again? make ship"})
	env := &Env{Root: t.TempDir(), State: NewState(), SessionsDir: dir, SessionPath: cur.Path}
	res := SessionSearch{}.Run(context.Background(), env, map[string]any{"query": "ship Makefile"})
	if res.IsError || !strings.Contains(res.Content, "1 session match") || !strings.Contains(res.Content, "the Makefile has a ship target") {
		t.Fatalf("%v %q", res.IsError, res.Content)
	}
	if strings.Contains(res.Content, "how do we ship again") {
		t.Fatal("this session is in the context already: not searched")
	}
	res = SessionSearch{}.Run(context.Background(), env, map[string]any{"query": "kubernetes"})
	if !strings.Contains(res.Content, "No earlier session") {
		t.Fatalf("%q", res.Content)
	}
}
