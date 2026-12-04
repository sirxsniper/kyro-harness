package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// /context and the sidebar both say the plan the card gives: the mode,
// "guaranteed" where the card says so, and for a shared pool the budget.
// The sidebar puts it on rows of its own width, a part never split.
func TestThePlanShowsInContextAndTheSidebar(t *testing.T) {
	card := `"parallel":{"chats":4,"context_per_chat":1048576,"pool":{"shared":false,"tokens":4194304}},"meta":{"n_ctx":1048576,"context_guaranteed":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"object":"list","data":[{"id":"m","object":"model","loaded":true,"context_length":1048576,%s}]}`, card)
	}))
	defer srv.Close()
	c := provider.New(srv.URL+"/v1", "")
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "console", Client: c, Info: ms[0]}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(140, 40))
	if view := ansi.Strip(m.contextView()); !strings.Contains(view, "Server 4 chats at once · own 1.0M each, guaranteed") {
		t.Fatalf("the plan line in /context:\n%s", view)
	}
	side := ansi.Strip(strings.Join(m.sideSession(36), "\n"))
	if !strings.Contains(side, "Server   4 chats at once\n         own 1.0M each, guaranteed") {
		t.Fatalf("the plan in the sidebar:\n%s", side)
	}

	card = `"parallel":{"chats":2,"context_per_chat":524288,"pool":{"shared":true}}`
	c.Models(context.Background())
	side = ansi.Strip(strings.Join(m.sideSession(46), "\n"))
	if !strings.Contains(side, "Server   2 at once · shared pool\n         budget 512k (one chat's window)") {
		t.Fatalf("a shared pool's budget in the sidebar:\n%s", side)
	}
	for _, row := range sidePlanRows("2 at once · shared pool · budget 512k (one chat's window)", 20) {
		if row != "2 at once" && row != "shared pool" && row != "budget 512k (one chat's window)" {
			t.Fatalf("a part split or joined past the width: %q", row)
		}
	}
}
