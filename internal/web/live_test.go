package web

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive runs one real search and one real fetch against Exa's hosted
// server. It only runs with KYRO_LIVE=1, since it uses the network and the
// free rate limit.
func TestLive(t *testing.T) {
	if os.Getenv("KYRO_LIVE") != "1" {
		t.Skip("set KYRO_LIVE=1 to run against Exa")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c := New(Options{ExaKey: os.Getenv("KYRO_EXA_KEY")})

	tools, err := c.exa().ListTools(ctx)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	for _, tl := range tools {
		t.Logf("tool %s schema properties: %v required: %v", tl.Name, tl.InputSchema["properties"], tl.InputSchema["required"])
	}

	raw, err := c.searchRaw(ctx, "official Go programming language release notes", 3)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	t.Logf("raw search answer: %d characters, %d results parsed; start:\n%s", len(raw), len(parseSearch(raw)), cutRunes(raw, 400))
	if i := strings.Index(raw, "\nTitle: "); i > 0 {
		t.Logf("text before the second result: %q", raw[max(0, i-40):i+8])
	}
	out := formatSearch(raw, 3)
	t.Logf("formatted search (%d characters):\n%s", runeLen(out), out)
	if !strings.HasPrefix(out, "1. ") || !strings.Contains(out, "http") {
		t.Fatalf("unexpected search output:\n%s", out)
	}

	text, source, err := c.Fetch(ctx, "https://go.dev/doc/", 3000)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	t.Logf("fetch source=%s, %d characters; start:\n%s", source, runeLen(text), cutRunes(text, 500))
	if strings.TrimSpace(text) == "" {
		t.Fatal("empty fetch")
	}

	state, ping, err := c.Status(ctx)
	t.Logf("status: %q ping=%v err=%v", state, ping, err)
}
