package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// sentStart is one request's start as the server reads it: the system
// message and the tool list, byte for byte, and the user's last message.
type sentStart struct {
	system, tools, last string
}

// hash is the start's sha256: what a server's stored prefix is keyed on.
func (s sentStart) hash() string {
	h := sha256.Sum256([]byte(s.system + "\x00" + s.tools))
	return hex.EncodeToString(h[:])
}

// fakeStarts is a model server that answers "Done." and records each
// request's start.
func fakeStarts(t *testing.T) (*httptest.Server, func() []sentStart) {
	var mu sync.Mutex
	var got []sentStart
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    json.RawMessage    `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		s := sentStart{tools: string(body.Tools)}
		if len(body.Messages) > 0 && body.Messages[0].Role == "system" {
			s.system = fmt.Sprint(body.Messages[0].Content)
		}
		if n := len(body.Messages); n > 0 {
			s.last = fmt.Sprint(body.Messages[n-1].Content)
		}
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"}}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":5}}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv, func() []sentStart {
		mu.Lock()
		defer mu.Unlock()
		return append([]sentStart(nil), got...)
	}
}

// skillsProcess is one Kyro process as cmd/kyro sets it up: its settings
// and skills, the system prompt they make, and the agent that reloads them
// when their fingerprint changes.
type skillsProcess struct {
	t        *testing.T
	root     string
	settings *config.Settings
	ex       *ext.Extensions
	store    *memory.Store
	memOn    bool
}

// newSkillsProcess starts a process on the project root, with the skills in
// the user's skills folder of $KYRO_HOME.
func newSkillsProcess(t *testing.T, root string) *skillsProcess {
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := &skillsProcess{t: t, root: root, settings: s, ex: ext.New(root, "", "/bin/sh"), memOn: true}
	p.store = memory.Open(config.MemoryRoot(s), memory.Options{Guard: func(text string) error { return tools.MemoryGuard(text) }})
	p.load()
	return p
}

// load loads the skills as main.go's reload does.
func (p *skillsProcess) load() {
	p.ex.Skills.Load(config.SkillsDir(), "")
	p.ex.Skills.SetDisabled(p.settings.SkillsDisabled)
}

func (p *skillsProcess) system() string {
	return SystemPrompt(p.root, "/bin/bash", "", "", "", "") + p.ex.Skills.Prompt()
}

func (p *skillsProcess) fingerprint() string {
	return ext.SkillsFingerprint(config.SkillSettingsText(), []string{config.SkillsDir()}, []string{config.PluginsDir()}, p.ex.Skills.List())
}

// agent is the process's agent on the server at url.
func (p *skillsProcess) agent(url string) *Agent {
	c := provider.New(url, "")
	return New(Config{
		Root: p.root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: p.system(), TmpDir: p.t.TempDir(), MemDir: p.t.TempDir(), Ext: p.ex,
		Memory: p.store, MemProject: config.ProjectSlug(p.root), MemoryMode: func() (bool, bool) { return p.memOn, p.memOn },
		SkillsFingerprint: p.fingerprint,
		ReloadSkills: func(a *Agent) string {
			if fresh, err := config.Load(); err == nil {
				p.settings.TakeSkillSettings(fresh)
			}
			p.load()
			return p.system()
		},
	}, &recUI{})
}

func writeSkill(t *testing.T, dir, name, desc string) {
	t.Helper()
	writeAt(t, filepath.Join(dir, name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+desc+"\n---\nThe "+name+" way.\n")
}

func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// onlySkillsDiffer reports whether two system prompts differ only in their
// # Skills part.
func onlySkillsDiffer(a, b string) bool {
	sa, sb := map[string]string{}, map[string]string{}
	for _, s := range sections(a) {
		sa[s.head] = s.text
	}
	for _, s := range sections(b) {
		sb[s.head] = s.text
	}
	if len(sa) != len(sb) {
		return false
	}
	differ := false
	for h, t := range sa {
		if sb[h] != t {
			if h != skillsHead {
				return false
			}
			differ = true
		}
	}
	return differ
}

// The start of every request (the system prompt and the tool list) is the
// same bytes from chat to chat in one project: memory saved, changed or
// switched off and on, a machine recorded, midnight passing, /new, a new
// process, a hook of an imported plugin that prints the time. Only a skill
// turned off or on changes it (its # Skills part alone), at the next new
// conversation, also when another process turned it.
func TestPromptStartStableAcrossChats(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("HOME", home) // ~/.ssh/config is the test's: none
	t.Setenv("USERPROFILE", home)
	root := t.TempDir()
	writeSkill(t, config.SkillsDir(), "alpha", "Does A.")
	writeSkill(t, config.SkillsDir(), "beta", "Does B. Use when: asked for B")
	srv, starts := fakeStarts(t)
	p := newSkillsProcess(t, root)
	a := p.agent(srv.URL)
	clock := &clockAt{at: time.Date(2026, 12, 28, 23, 55, 0, 0, time.Local)}
	a.now = clock.now
	chat := func(ag *Agent, text, hookSays string) sentStart {
		t.Helper()
		if hookSays != "" {
			ag.mu.Lock()
			ag.hookStartNote = hookSays // as an imported plugin's session_start hook gives it
			ag.mu.Unlock()
		}
		before := len(starts())
		if err := ag.Run(context.Background(), text); err != nil {
			t.Fatal(err)
		}
		got := starts()
		if len(got) == before {
			t.Fatal("no request")
		}
		return got[before]
	}
	hookTime := func() string {
		return "[Kyro] The plugin clock's session start says: it is " + clock.now().Format(time.RFC3339)
	}

	c1 := chat(a, "write fizzbuzz.py", hookTime())
	if !strings.Contains(c1.tools, `"name":"skill"`) || !strings.Contains(c1.system, "- beta: Does B.") {
		t.Fatalf("chat 1's start: %.300s / %.300s", c1.system, c1.tools)
	}
	if !strings.Contains(c1.last, "it is 2026-12-28T23:55") || strings.Contains(c1.system, "it is 2026") {
		t.Fatalf("an imported hook's words ride on the first message, never the system prompt: %q", c1.last)
	}
	if strings.Contains(c1.system, "December") || !strings.Contains(c1.last, "[Kyro] Today is Monday 28 December 2026.") {
		t.Fatalf("the date is on the first message, not in the prompt: %q", c1.last)
	}

	// Within the conversation and after it, what changes by itself does not
	// reach the start: memory and its switches, a machine, the clock.
	saved, err := p.store.Save(memory.Note{Scope: memory.User, Kind: "host", Subject: "ct132 charades", Text: "The page runs in CT 132 (192.0.2.50).", Hosts: []string{"192.0.2.50", "ct132"}})
	if err != nil {
		t.Fatal(err)
	}
	edited := "The charades page runs in CT 132 (192.0.2.50); deploy with deploy.sh."
	if _, _, err := p.store.Update(memory.User, "", saved.Note.ID, memory.Patch{Text: &edited}); err != nil {
		t.Fatal(err)
	}
	// The model's own save, through the memory tool as a turn runs it.
	if r := (tools.MemoryTool{}).Run(context.Background(), a.env, map[string]any{"action": "save", "kind": "decision", "text": "fizzbuzz.py prints Fizz for multiples of 3."}); r.IsError {
		t.Fatal(r.Content)
	}
	if err := p.store.Record([]memory.HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.4", CT: "132"}}, memory.Activity{At: clock.now(), Commands: []string{"pct exec 132 -- uptime"}, OK: true}); err != nil {
		t.Fatal(err)
	}
	if u, pr, h := p.store.Count(config.ProjectSlug(root)); u != 1 || pr != 1 || h != 1 {
		t.Fatalf("memory holds %d yours, %d this project's, %d machines", u, pr, h)
	}
	p.memOn = false
	p.memOn = true
	clock.set(time.Date(2026, 12, 29, 0, 10, 0, 0, time.Local))
	a.Reset() // /new
	// The hooks ran once in this process: chat 2 gets their words again,
	// and is a start again for them (Claude Code's SessionStart at /clear),
	// whose new run may print the time anew.
	if why := a.takeHookStartAgain(); why != "clear" {
		t.Fatalf("a new conversation is a start again for the imported hooks: %q", why)
	}
	c2 := chat(a, "write fizzbuzz.py", "")
	if c2.hash() != c1.hash() {
		t.Fatalf("chat 2's start differs from chat 1's:\n%s\n%s", c1.system, c2.system)
	}
	if !strings.Contains(c2.last, "it is 2026-12-28T23:55") || !strings.Contains(c2.last, "Today is Tuesday 29 December 2026.") {
		t.Fatalf("chat 2's first message: %q", c2.last)
	}
	if strings.Contains(c2.last, "From memory") {
		t.Fatalf("a request that names nothing memory knows reads none of it: %q", c2.last)
	}
	a.Reset()
	if c := chat(a, "write fizzbuzz.py", hookTime()); c.hash() != c1.hash() || !strings.Contains(c.last, "it is 2026-12-29T00:10") || strings.Contains(c.last, "23:55") {
		t.Fatalf("the hooks' new words take the kept ones' place: %q", c.last)
	}

	// A conversation with memory off, and one that names what memory knows:
	// the same start, what memory says on the first message.
	p.memOn = false
	a.Reset()
	off := chat(a, "look at the page on CT 132", "")
	if off.hash() != c1.hash() || !strings.Contains(off.last, "[Kyro] Memory is off in this conversation") || strings.Contains(off.last, "From memory") {
		t.Fatalf("memory off: %q", off.last)
	}
	p.memOn = true
	a.Reset()
	named := chat(a, "look at the page on CT 132", "")
	if named.hash() != c1.hash() || !strings.Contains(named.last, "[Kyro] From memory (the message names CT 132)") || !strings.Contains(named.last, "deploy with deploy.sh") || strings.Contains(named.system, "deploy.sh") {
		t.Fatalf("recall rides on the message: %q", named.last)
	}
	// Saved between chats, a note the next conversation finds; the start
	// stays.
	p.store.Save(memory.Note{Kind: "host", Subject: "blockwood game", Text: "The blockwood game is on CT 133 (192.0.2.51).", Hosts: []string{"ct133"}})
	a.Reset()
	if c := chat(a, "is the blockwood game up?", ""); c.hash() != c1.hash() || !strings.Contains(c.last, "The blockwood game is on CT 133") {
		t.Fatalf("a note saved between chats: %q", c.last)
	}

	// A new process (or Kyro Desktop's new core) on the same project.
	q := newSkillsProcess(t, root)
	b := q.agent(srv.URL)
	if c3 := chat(b, "write fizzbuzz.py", ""); c3.hash() != c1.hash() {
		t.Fatalf("chat 3 (a new process) differs:\n%s\n%s", c1.system, c3.system)
	}

	// A skill turned off in this process: the next conversation lists it no
	// more, and only the # Skills part changed.
	p.settings.SetSkillEnabled("beta", false)
	if err := p.settings.Save(); err != nil {
		t.Fatal(err)
	}
	p.ex.Skills.Changed()
	a.Reset()
	c4 := chat(a, "write fizzbuzz.py", "")
	if c4.hash() == c1.hash() || strings.Contains(c4.system, "beta") || !onlySkillsDiffer(c1.system, c4.system) || c4.tools != c1.tools {
		t.Fatalf("a skill off changes the # Skills part alone:\n%s\n%s", c1.system, c4.system)
	}
	p.settings.SetSkillEnabled("beta", true)
	if err := p.settings.Save(); err != nil {
		t.Fatal(err)
	}
	p.ex.Skills.Changed()
	a.Reset()
	if c5 := chat(a, "write fizzbuzz.py", ""); c5.hash() != c1.hash() {
		t.Fatalf("on again, the start is chat 1's:\n%s\n%s", c1.system, c5.system)
	}

	// Another process writes skills_disabled and nothing else: the /new
	// before it keeps the start, the one after lists the change.
	a.Reset()
	if c6 := chat(a, "write fizzbuzz.py", ""); c6.hash() != c1.hash() {
		t.Fatal("nothing changed, the start did")
	}
	other, _ := config.Load()
	other.SetSkillEnabled("alpha", false)
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	a.Reset()
	c7 := chat(a, "write fizzbuzz.py", "")
	if c7.hash() == c1.hash() || strings.Contains(c7.system, "- alpha:") || !onlySkillsDiffer(c1.system, c7.system) {
		t.Fatalf("another process's change reaches the next new conversation:\n%s", c7.system)
	}
}

// Another process turns a skill off: the next turn of a running
// conversation says so in a short note (its prompt kept), the next new
// conversation lists it no more; folders and settings untouched give the
// same fingerprint.
func TestFingerprintSeesOtherProcess(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	writeSkill(t, config.SkillsDir(), "alpha", "Does A.")
	writeSkill(t, config.SkillsDir(), "beta", "Does B.")
	srv, starts := fakeStarts(t)
	p := newSkillsProcess(t, root)
	if p.fingerprint() != p.fingerprint() {
		t.Fatal("untouched, the same fingerprint")
	}
	a := p.agent(srv.URL)
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	other, _ := config.Load()
	other.SetSkillEnabled("beta", false)
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "and now?"); err != nil {
		t.Fatal(err)
	}
	got := starts()
	if got[1].system != got[0].system {
		t.Fatal("the running conversation keeps its prompt")
	}
	if !strings.Contains(got[1].last, "[Kyro] Skills changed: now off: beta. They are in your list from the next conversation; load any by name now.") || strings.Contains(got[1].last, "# Skills") {
		t.Fatalf("the short note: %q", got[1].last)
	}
	if err := a.Run(context.Background(), "third"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(starts()[2].last, "Skills changed") {
		t.Fatal("told once")
	}
	a.Reset()
	if err := a.Run(context.Background(), "new chat"); err != nil {
		t.Fatal(err)
	}
	last := starts()[3]
	if strings.Contains(last.system, "- beta:") || !strings.Contains(last.system, "- alpha: Does A.") {
		t.Fatalf("the new conversation's list:\n%s", last.system)
	}
	// A skill written into the folder by hand is in the next new
	// conversation's list too, said to be new.
	writeSkill(t, config.SkillsDir(), "gamma", "Does G.")
	if err := a.Run(context.Background(), "more"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(starts()[4].last, "Skills changed: new: gamma.") {
		t.Fatalf("a new skill: %q", starts()[4].last)
	}
}

// What imported plugins' session_start hooks printed goes on the
// conversation's first message once, never into the system prompt.
func TestImportedStartNoteOnFirstMessage(t *testing.T) {
	srv, starts := fakeStarts(t)
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.mu.Lock()
	a.hookStartNote = "[Kyro] The plugin hookify's session start says: hooks ready."
	a.mu.Unlock()
	for _, m := range []string{"one", "two"} {
		if err := a.Run(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	got := starts()
	if !strings.Contains(got[0].last, "hooks ready.") || strings.Contains(got[0].system, "hooks ready") || strings.Contains(got[1].last, "hooks ready") {
		t.Fatalf("first %q, then %q, system %q", got[0].last, got[1].last, got[0].system)
	}
	a.mu.Lock()
	left := a.hookStartNote
	a.mu.Unlock()
	if left != "" {
		t.Fatal("taken once")
	}
	// A conversation that starts again gets them again on its next
	// message, once: a new one, one reopened, a compaction's summary in
	// place of the message that held them.
	for i, start := range []func(){
		func() { a.Reset() },
		func() { a.LoadMessages(a.Messages()) },
		func() {
			if err := a.Compact(context.Background(), ""); err != nil {
				t.Fatal(err)
			}
		},
	} {
		start()
		for j, m := range []string{"again", "and again"} {
			if err := a.Run(context.Background(), m); err != nil {
				t.Fatal(err)
			}
			got := starts()
			if said := strings.Contains(got[len(got)-1].last, "hooks ready."); said != (j == 0) || strings.Contains(got[len(got)-1].system, "hooks ready") {
				t.Fatalf("start %d, message %d: %q", i, j, got[len(got)-1].last)
			}
		}
	}
	// Before the hooks' first run nothing is to be run again; a subagent's
	// conversation gets none of it.
	if why := a.takeHookStartAgain(); why != "" {
		t.Fatalf("the hooks never ran here: %q", why)
	}
}

// Names from the tools imported skills were written for (Claude Code's,
// pi's) and Kyro's old save_memory call the tool here that does the same,
// only when that tool is here.
func TestToolAliasesForImports(t *testing.T) {
	here := map[string]bool{"ask_user": true, "glob": true, "edit": true, "run_shell_command": true, "skill": true, "screenshot": true, "browser": true}
	has := func(n string) bool { return here[n] }
	for from, to := range map[string]string{
		"AskUserQuestion": "ask_user", "ask_user_question": "ask_user", "ls": "glob", "list_dir": "glob", "NotebookEdit": "edit",
		"PowerShell": "run_shell_command", "Skill": "skill", "browser_screenshot": "screenshot", "browser_eval": "browser", "browser_console": "browser",
	} {
		if got, ok := toolAlias(from, has); !ok || got != to {
			t.Errorf("%s -> %q %v, want %s", from, got, ok, to)
		}
	}
	for _, n := range []string{"save_memory", "memory_search", "remember"} {
		if _, ok := toolAlias(n, has); ok {
			t.Errorf("%s maps to a memory tool that is not here", n)
		}
		here["memory"] = true
		if got, ok := toolAlias(n, has); !ok || got != "memory" {
			t.Errorf("%s -> %q %v", n, got, ok)
		}
		delete(here, "memory")
	}
}

// The user's own words hold a link in any of its forms; a link only the
// model has seen (a page, a search) is not one of them.
func TestUserSaid(t *testing.T) {
	srv, _ := fakeStarts(t)
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if a.userSaid("https://github.com/anthropics/skills") {
		t.Fatal("nothing said yet")
	}
	if err := a.Run(context.Background(), "add this skill https://github.com/Anthropics/skills/tree/main/skills/pdf/ please"); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "and run: npx skills add badlogic/pi-skills --skill brave-search"); err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]bool{
		"https://github.com/anthropics/skills/tree/main/skills/pdf": true,
		"https://github.com/anthropics/skills.git":                  true,
		"anthropics/skills":                          true,
		"github.com/anthropics/skills/":              true,
		"https://github.com/badlogic/pi-skills":      true,
		"badlogic/pi-skills":                         true,
		"https://github.com/anthropics/skills-extra": false,
		"https://github.com/badlogic/pi-skills-evil": false,
		"thropics/skills":                            false,
		"https://example.com/anthropics/skills":      false,
		"":                                           false,
	} {
		if got := a.userSaid(src); got != want {
			t.Errorf("userSaid(%q) = %v, want %v", src, got, want)
		}
	}
	if a.env.UserSaid == nil || !a.env.UserSaid("anthropics/skills") || a.env.Bypass == nil || !a.env.Bypass() {
		t.Fatal("the tools get them")
	}

	// Only where a name starts, never inside another address or path; a
	// bare word is never a source the user gave.
	b, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	for _, m := range []string{
		"move it from https://gitlab.com/acme/tools please",
		"make the pdf export work, the docs folder explains it",
		"or: git clone git@github.com:acme/agent-kit.git",
		`and npm:@scope/helper, frontend-design@claude-plugins-official, the kit in C:\Users\me\kits\pdf-kit and ./skills/lint`,
	} {
		if err := b.Run(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	for src, want := range map[string]bool{
		"https://github.com/acme/tools":     false,
		"acme/tools":                        false,
		"https://gitlab.com/acme/tools":     true,
		"pdf":                               false,
		"docs":                              false,
		"lint":                              false,
		"https://github.com/acme/agent-kit": true,
		"acme/agent-kit":                    true,
		"npm:@scope/helper":                 true,
		"scope/helper":                      false,
		"frontend-design@claude-plugins-official": true,
		"C:/Users/me/kits/pdf-kit":                true,
		`c:\users\me\kits\pdf-kit\`:               true,
		"kits/pdf-kit":                            false,
		"me/kits":                                 false,
		"./skills/lint":                           true,
		"skills/lint":                             true,
		"https://github.com/skills/lint":          false,
	} {
		if got := b.userSaid(src); got != want {
			t.Errorf("userSaid(%q) = %v, want %v", src, got, want)
		}
	}
}

// The tool list the agent sends (tools.All() with the skill tool and
// mcp_search) stays within its budget: at most 400 tokens (1,400
// characters, at Kyro's 3.5 a token) over v0.1.80's.
func TestToolListBudget(t *testing.T) {
	const old = 16638 // v0.1.80 (fb57a49): 24 tools, ~4,753 tokens
	list := append(tools.All(), ext.SkillTool{}, mcpSearch{})
	b, err := json.Marshal(tools.NewRegistry(list...).Defs(nil))
	if err != nil {
		t.Fatal(err)
	}
	n := len(b)
	t.Logf("tool list: %d -> %d characters, ~%d -> ~%d tokens (%+d)", old, n, old*10/35, n*10/35, n*10/35-old*10/35)
	if n > old+1400 {
		t.Fatalf("the tool list grew by %d characters (~%d tokens), over the budget of 1,400 (~400 tokens)", n-old, (n-old)*10/35)
	}
}
