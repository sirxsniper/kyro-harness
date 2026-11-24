package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestWeekOnTheStatusBar(t *testing.T) {
	reset := time.Now().Add(50 * time.Hour).UTC().Truncate(time.Second)
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/usage" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()
	c := provider.New(srv.URL+"/v1", "k")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "kyro", Context: 524288}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 30))
	when := agent.ResetText(reset)
	for _, c := range []struct {
		pct, state, want string
		red              bool
	}{
		{"42", "open", "Kyro 42% · resets " + when, false},
		{"91", "open", "Kyro 91% · resets " + when, true},
		{"100", "last_turn", "Kyro 100% · last turn", true},
		{"100", "closed", "Kyro limit reached · resets " + when, true},
		{"null", "open", "", false},
	} {
		body = fmt.Sprintf(`{"object":"usage","week":{"limited":true,"used_percent":%s,"resets_at":%q,"state":%q}}`, c.pct, reset.Format(time.RFC3339), c.state)
		if err := a.RefreshWeek(context.Background(), true); err != nil {
			t.Fatal(err)
		}
		got := m.weekText()
		if ansi.Strip(got) != c.want {
			t.Errorf("%s %s: %q, want %q", c.pct, c.state, ansi.Strip(got), c.want)
		}
		if c.want != "" && !strings.Contains(ansi.Strip(m.statusBar()), c.want) {
			t.Errorf("%s %s: not on the status bar", c.pct, c.state)
		}
		_ = c.red
	}
	body = `{"object":"usage","week":{"limited":false,"used_percent":null}}`
	a.RefreshWeek(context.Background(), true)
	if m.weekText() != "" {
		t.Fatal("no weekly limit: nothing on the bar")
	}
}

func TestWeekNoticeIsCalm(t *testing.T) {
	line := ansi.Strip(renderNotice(agent.Event{Kind: agent.EvNotice, Level: "limit", Text: "Weekly limit reached · resets Mon 09:00"}, 100))
	if !strings.Contains(line, "◷ Weekly limit reached · resets Mon 09:00") {
		t.Fatalf("%q", line)
	}
}
