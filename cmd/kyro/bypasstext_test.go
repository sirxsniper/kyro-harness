package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// What kyro setup says of Bypass under the mode question is whole in 80
// columns, the question's margin of two included.
func TestSetupBypassDetailFits80Columns(t *testing.T) {
	lines := strings.Split(bypassDetail, "\n")
	for _, l := range lines {
		if n := 2 + utf8.RuneCountInString(l); n > 80 {
			t.Errorf("%d columns: %q", n, l)
		}
	}
	if got := strings.Join(lines, " "); got != "Bypass runs tools and commands without asking; its questions and plans still come to you. It is for this session only: shift+tab or kyro --mode bypass." {
		t.Fatalf("detail: %q", got)
	}
}

// The --mode line of kyro help is whole in 80 columns.
func TestModeUsageFits80Columns(t *testing.T) {
	out, _ := captured(t, usage)
	found := false
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "  kyro --mode ") {
			found = true
			if n := utf8.RuneCountInString(l); n > 80 || !strings.HasSuffix(l, "(bypass: commands and edits run unasked)") {
				t.Errorf("%d columns: %q", n, l)
			}
		}
	}
	if !found {
		t.Fatal("no --mode line")
	}
}

// An RPC ask event carries everything the screen shows of the question:
// its header, the choices with what each means, the recommended one, the
// last choice that takes the user's own words, and the document to read.
func TestRPCAskCarriesTheWholeQuestion(t *testing.T) {
	for _, c := range []struct {
		q    tools.Question
		want string
	}{
		{tools.Question{Text: "Approve this plan?", Header: "Plan", Show: "# Tags", Options: []string{"Build it with a workflow", "Build it now", "Keep it for later"},
			Details: []string{"build, review", "no workflow"}, Recommended: 1, Other: "Change it", OtherDetail: "say what to change"},
			`{"choices":["Build it with a workflow","Build it now","Keep it for later"],"details":["build, review","no workflow",""],"header":"Plan","other":"Change it","other_detail":"say what to change","question":"Approve this plan?","recommended":1,"show":"# Tags"}`},
		{tools.Question{Text: "Which database?", Options: []string{"SQLite", "Postgres"}, Recommended: -1},
			`{"choices":["SQLite","Postgres"],"details":["",""],"header":"","other":"Something else","other_detail":"type your own answer","question":"Which database?","recommended":-1}`},
		{tools.Question{Text: "What name and email should this commit use?", Header: "Commit author", Recommended: 0},
			`{"choices":null,"details":[],"header":"Commit author","other":"","other_detail":"","question":"What name and email should this commit use?","recommended":-1}`},
	} {
		r, w := io.Pipe()
		u := newJSONUI(w, true)
		got := make(chan string, 1)
		go func() {
			ans, _ := u.Ask(context.Background(), c.q)
			got <- ans
		}()
		sc := bufio.NewScanner(r)
		if !sc.Scan() {
			t.Fatal("no event")
		}
		var ev map[string]any
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatal(err)
		}
		id, _ := ev["id"].(string)
		if ev["type"] != "ask" || id == "" {
			t.Fatalf("event: %v", ev)
		}
		delete(ev, "type")
		delete(ev, "id")
		if b, _ := json.Marshal(ev); string(b) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.q.Text, b, c.want)
		}
		u.answer(id, "ok")
		if a := <-got; a != "ok" {
			t.Fatalf("answer: %q", a)
		}
	}
}

// The README's Bypass row agrees with the lines under it: Kyro's own files
// and sign-ins are asked about in Bypass too, and its questions and plans
// still come to the user; docs/permissions.md tells the rest.
func TestReadmeBypassRow(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	row := ""
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "| **Bypass** |") {
			row = l
		}
	}
	want := "| **Bypass** | Runs tools and commands unasked; its questions and plans still come to you: no permission prompts, except for Kyro's own files and sign-ins (below). See [docs/permissions.md](docs/permissions.md). Shift+Tab cycles"
	if !strings.HasPrefix(row, want) {
		t.Errorf("the Bypass row is not %q: %s", want, row)
	}
}

// Choosing Bypass (Shift+Tab, /mode, --mode) leaves the default as the
// saved Ask or Auto, in memory and on file; choosing Ask or Auto saves it.
func TestBypassIsNeverTheDefault(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, _ := config.Load()
	s.Mode = "auto"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	saveMode(s, permission.Full)
	if s.Mode != "auto" {
		t.Fatalf("in memory: %q", s.Mode)
	}
	if again, _ := config.Load(); again.Mode != "auto" {
		t.Fatalf("on file: %q", again.Mode)
	}
	saveMode(s, permission.Ask)
	if again, _ := config.Load(); s.Mode != "ask" || again.Mode != "ask" {
		t.Fatalf("Ask is saved: %q, %q", s.Mode, again.Mode)
	}
}

// A tool's start and end events carry its danger flags, a list even when
// there are none, and whether it ran unasked in Bypass.
func TestRPCToolEventsCarryTheirFlags(t *testing.T) {
	var b strings.Builder
	u := newJSONUI(&lockedWriter{w: &b}, true)
	u.Event(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "rm -rf build && git push", Flags: []string{"delete", "leave"}, Unasked: true})
	u.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "rm -rf build && git push", Display: "exit 0", Flags: []string{"delete", "leave"}, Unasked: true})
	u.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "main.go", Display: "12 lines"})
	u.Event(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "kill 4182", Display: "exit 0", Flags: []string{"stop"}, Sub: "builder"})
	var got []string
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		var ev map[string]any
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			t.Fatal(err)
		}
		f, _ := json.Marshal(ev["flags"])
		got = append(got, fmt.Sprintf("%v %s %v %v", ev["type"], f, ev["unasked"], ev["agent"]))
	}
	want := []string{`tool_start ["delete","leave"] true <nil>`, `tool_end ["delete","leave"] true <nil>`, `tool_end [] false <nil>`, `tool_end ["stop"] false builder`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// lockedWriter is a writer for the JSON events, safe across goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
