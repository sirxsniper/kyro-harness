package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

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
	if got := strings.Join(lines, " "); got != "Bypass runs commands and changes files without asking, but still asks you to decide. It is for one session at a time: shift+tab or kyro --mode bypass." {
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
// are asked about in Bypass too, and every decision put to the user is
// listed.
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
	for _, want := range []string{
		"Runs commands and changes files without asking: no permission prompts, except before a change to Kyro's own files (below).",
		"the model's questions, approving a plan and what comes next, a goal's criteria, a change to a workflow's checks, replacing a goal, stopping a workflow you did not ask to stop, and who to commit as.",
	} {
		if !strings.Contains(row, want) {
			t.Errorf("the Bypass row lacks %q: %s", want, row)
		}
	}
}
