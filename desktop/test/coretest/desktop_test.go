package coretest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fm "github.com/sirxsniper/kyro-harness/desktop/test/fakemodel"
)

// The core is Kyro Desktop's, never Kyro Code's: its User-Agent, the
// model's first line and its home folder.
func TestTheCoreIsKyroDesktop(t *testing.T) {
	sc := oneModel()
	s, srv, h := ready(t, sc, HomeOptions{}, StartOptions{})
	if got := s.Hello().Home; !strings.EqualFold(strings.TrimRight(got, `\/`), strings.TrimRight(h.Dir, `\/`)) {
		t.Fatalf("hello home %q, want %q", got, h.Dir)
	}
	s.Idle()
	s.Turn("hello")
	c := srv.Chats()
	last := c[len(c)-1]
	if !strings.HasPrefix(last.UserAgent, "kyro-desktop/") {
		t.Errorf("User-Agent %q", last.UserAgent)
	}
	first, _, _ := strings.Cut(last.System, "\n")
	if strings.Contains(first, "terminal") || !strings.Contains(first, "Kyro Desktop") {
		t.Errorf("the model's first line: %q", first)
	}
	for _, it := range s.Items() {
		b, _ := json.Marshal(it.Fields)
		if strings.Contains(string(b), "Kyro Code") {
			t.Errorf("an item says Kyro Code: %s %s", it.Kind, b)
		}
	}
	var cmds []map[string]any
	s.State("commands", &cmds)
	for _, cmd := range cmds {
		if d, _ := cmd["description"].(string); strings.Contains(d, "Kyro Code") {
			t.Errorf("/%v says Kyro Code: %q", cmd["name"], d)
		}
	}
}

func TestDesktopCommands(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "write", Times: 1, Match: fm.Match{User: "^write"}, Reply: []fm.Step{
			{Text: "Writing it."},
			{Tool: "write_file", Args: raw(`{"file_path":"notes.txt","content":"one\ntwo\nthree\n"}`)},
		}},
		fm.Turn{Name: "done", Match: fm.Match{Tool: "write_file"}, Reply: []fm.Step{{Text: "Wrote notes.txt.\n\n```go\nfmt.Println(1)\n```"}}},
	)
	s, _, _ := ready(t, sc, HomeOptions{Git: true, Files: map[string]string{"README.md": "# Project\n"}}, StartOptions{Args: []string{"--mode", "auto"}})
	s.Idle()
	s.Turn("write a file")
	s.Idle()

	// The changes of the turn, file by file, in the numbered form.
	a := s.Send(map[string]any{"type": "desktop.changes", "args": "turn"})
	if a.Status != "accepted" || len(a.Result) == 0 {
		t.Fatalf("desktop.changes: %+v %s", a, a.Raw)
	}
	var ch struct {
		Files []struct {
			Path, Diff, DiffFormat string
			Added                  int
		} `json:"files"`
	}
	json.Unmarshal(a.Result, &ch)
	found := false
	for _, f := range ch.Files {
		if strings.HasSuffix(f.Path, "notes.txt") && f.Added == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("desktop.changes files: %s", a.Result)
	}

	// The last reply and its code, for the clipboard.
	var cp struct{ Text string }
	a = s.Send(map[string]any{"type": "desktop.copy", "args": ""})
	json.Unmarshal(a.Result, &cp)
	if !strings.Contains(cp.Text, "Wrote notes.txt.") {
		t.Fatalf("desktop.copy: %s", a.Raw)
	}
	a = s.Send(map[string]any{"type": "desktop.copy", "args": "code"})
	json.Unmarshal(a.Result, &cp)
	if strings.TrimSpace(cp.Text) != "fmt.Println(1)" {
		t.Fatalf("desktop.copy code: %s", a.Raw)
	}

	// The settings rows; a row opens its own picker; a terminal row is refused.
	a = s.Send(map[string]any{"type": "desktop.settings"})
	var set struct {
		Groups []struct {
			Name string
			Rows []struct{ Key, Label, Value, Desktop string }
		}
	}
	json.Unmarshal(a.Result, &set)
	if len(set.Groups) < 3 {
		t.Fatalf("desktop.settings: %s", a.Raw)
	}
	open, hidden := "", ""
	for _, g := range set.Groups {
		for _, r := range g.Rows {
			switch {
			case r.Desktop == "hidden" && hidden == "":
				hidden = r.Key
			case r.Desktop == "" && open == "" && r.Key == "mode":
				open = r.Key
			}
		}
	}
	if open == "" {
		for _, g := range set.Groups {
			for _, r := range g.Rows {
				if r.Desktop == "" && open == "" {
					open = r.Key
				}
			}
		}
	}
	a = s.Send(map[string]any{"type": "desktop.setting", "name": open})
	if a.Status != "prompt" || a.PromptID == "" {
		t.Fatalf("desktop.setting %s: %s", open, a.Raw)
	}
	p := s.Prompt()
	s.Answer(p, "", map[string]any{"dismiss": true})
	if hidden != "" {
		if a = s.Send(map[string]any{"type": "desktop.setting", "name": hidden}); a.Status != "refused" {
			t.Fatalf("a hidden row %s opened: %s", hidden, a.Raw)
		}
	}

	// What fills the context.
	a = s.Send(map[string]any{"type": "desktop.context"})
	var cx struct {
		Rows      []struct{ Key, Label string }
		Used, Max int
	}
	json.Unmarshal(a.Result, &cx)
	if len(cx.Rows) == 0 || cx.Max != 131072 || cx.Used <= 0 {
		t.Fatalf("desktop.context: %s", a.Raw)
	}

	// The desktop part: the changed file, the title, the conversation.
	var part struct {
		Conversation string
		Changed      []struct{ Path string }
		Title        struct{ State string }
		Git          struct{ Branch string }
	}
	s.Wait("the desktop part", 0, func(s *Session) bool {
		raw := s.state["desktop"]
		return raw != nil && json.Unmarshal(raw, &part) == nil && len(part.Changed) > 0
	})
	if !strings.HasSuffix(part.Changed[0].Path, "notes.txt") || part.Conversation == "" || part.Title.State == "" {
		t.Fatalf("desktop part %+v", part)
	}
	a = s.Send(map[string]any{"type": "desktop.state"})
	if a.Status != "accepted" || len(a.Result) == 0 {
		t.Fatalf("desktop.state: %s", a.Raw)
	}
}

// Settings' Add a rule: a command's start saved for the project as a rule,
// in the shared file, and the running checker denies the command at once;
// a rule the checker cannot read is refused with why.
func TestDesktopRule(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "push", Match: fm.Match{User: "^push"}, Reply: []fm.Step{{Tool: "run_shell_command", Args: raw(`{"command":"git push origin main"}`)}}},
		fm.Turn{Name: "after", Match: fm.Match{Tool: "run_shell_command"}, Reply: []fm.Step{{Text: "Result: {{tool_result}}"}}},
	)
	s, srv, h := ready(t, sc, HomeOptions{Git: true}, StartOptions{Args: []string{"--mode", "auto"}})
	s.Idle()
	a := s.Send(map[string]any{"type": "desktop.rule", "args": "git push", "name": "project", "value": map[string]any{"effect": "deny"}})
	if a.Status != "accepted" {
		t.Fatalf("desktop.rule: %s", a.Raw)
	}
	var got struct {
		Rules         []string
		Effect, Scope string
	}
	json.Unmarshal(a.Result, &got)
	if len(got.Rules) != 1 || got.Rules[0] != "run_shell_command(git push*)" || got.Effect != "deny" || got.Scope != "project" {
		t.Fatalf("desktop.rule result: %s", a.Raw)
	}
	if b, err := os.ReadFile(filepath.Join(h.Project, ".kyro", "settings.json")); err != nil || !strings.Contains(string(b), "git push*") {
		t.Fatalf(".kyro/settings.json: %s %v", b, err)
	}
	// the checker has it now: the push is refused, never run
	s.Turn("push it")
	s.Idle()
	denied := false
	for _, r := range srv.Chats() {
		for _, res := range r.ToolResults {
			if strings.HasPrefix(res, "Blocked:") {
				denied = true
			}
		}
	}
	if !denied {
		t.Fatalf("the push was not refused by the new rule: %+v", srv.Chats())
	}
	if a = s.Send(map[string]any{"type": "desktop.rule", "args": "edit(", "name": "yours", "value": map[string]any{"effect": "allow"}}); a.Status != "refused" {
		t.Fatalf("a broken rule was taken: %s", a.Raw)
	}
}

// A session the window does not show sends at most 2 frames a second; a
// shown one up to 30.
func TestAnUnseenSessionSendsFewFrames(t *testing.T) {
	sc := oneModel(fm.Turn{Name: "talk", Match: fm.Match{User: "^talk"}, Reply: []fm.Step{{Long: 1200, TPS: 400}}})
	s, _, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	rate := func(focused bool) float64 {
		s.Focus(focused)
		time.Sleep(300 * time.Millisecond)
		f0, _, _ := s.Counts()
		t0 := time.Now()
		s.Turn("talk")
		f1, _, _ := s.Counts()
		return float64(f1-f0) / time.Since(t0).Seconds()
	}
	unseen := rate(false)
	seen := rate(true)
	t.Logf("frames a second: unseen %.1f, seen %.1f", unseen, seen)
	if unseen > 3 {
		t.Errorf("an unseen session sent %.1f frames a second", unseen)
	}
	if seen < 8 || seen > 31 {
		t.Errorf("a seen session sent %.1f frames a second", seen)
	}
}
