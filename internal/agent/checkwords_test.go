package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A check given with what it proves before it is refused before the
// permission check: no one is asked about a line that is no command, and
// the model is told to send the command alone.
func TestWordedCheckIsRefusedBeforeAnyQuestion(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("verify", map[string]string{"checks": "[\"the site compiles with no errors \u2014 ./node_modules/.bin/astro build\"]"}),
		"Not verified: I will send the command alone next time.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	if err := a.Run(context.Background(), "check the site builds"); err != nil {
		t.Fatal(err)
	}
	if len(ui.asked) != 0 {
		t.Fatalf("the user was asked: %+v", ui.asked)
	}
	if len(seen) < 2 {
		t.Fatalf("%d requests", len(seen))
	}
	told := ""
	for _, m := range seen[1] {
		if m.Role == "tool" || m.Role == "user" {
			told += fmt.Sprint(m.Content) + "\n"
		}
	}
	if !strings.Contains(told, "Give each check as the command alone, without what it proves: the site compiles with no errors \u2014 ./node_modules/.bin/astro build") {
		t.Fatalf("the model was told:\n%s", told)
	}
	refused := false
	for _, e := range ui.events {
		if e.Kind == EvToolEnd && e.Tool == "verify" && e.IsError && e.Display == "a check given with words" {
			refused = true
		}
	}
	if !refused {
		t.Fatal("the screen shows the call refused")
	}
}

// The judge is a role only Kyro starts: no agent of the user's takes its
// name.
func TestJudgeIsNotAnAgentOfTheUsers(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "judge.md", "---\nname: judge\ndescription: Judges things\n---\nJudge it.\n")
	list, problems := LoadAgents(dir)
	if len(list) != 0 || len(problems) != 1 || !strings.Contains(problems[0], "built-in") {
		t.Fatalf("%+v %v", list, problems)
	}
}
