package tui

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestSearchTheConversationAndPromptMarks(t *testing.T) {
	m := memoryModel(t)
	if !strings.HasPrefix(renderUser("hello", 80), "\x1b]133;A\x07") {
		t.Fatal("each message starts with a prompt mark")
	}
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: "the retry loop hangs"},
		{Role: "assistant", Content: "The retry loop in client.go never sleeps."},
		{Role: "user", Content: "thanks"},
	})
	m.cmdSearch("retry loop")
	if m.pick == nil || len(m.pick.items) != 2 || !strings.HasPrefix(m.pick.items[0].Label, "Kyro: The retry loop") {
		t.Fatalf("%+v", m.pick)
	}
	m.pick = nil
	m.cmdSearch("kubernetes")
	if m.pick != nil {
		t.Fatal("nothing found: no list")
	}
}
