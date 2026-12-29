package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The end to end runs of skills from a link and memory between chats, as
// a person drives the screen: the real screen (a program running the
// model, keys sent to it), the real agent with Kyro's tools, the real
// import engine, plugins, skills and memory store, wired as cmd/kyro's
// start wires them, against a scripted model server that answers by what
// the user typed. Nothing reaches the network: the GitHub link is fetched
// by git from a repository here (git's insteadOf, in the test's own git
// settings), unless KYRO_TEST_NET=1 fetches the real one. With
// KYRO_P4_SCREENS set to a folder, each screen is written there as text.

// e2eRule is one scripted answer: when the user's own words hold match,
// the model answers with reply (a tool call or text); once, unless many.
type e2eRule struct {
	match string
	reply []string
	many  bool
	used  bool
}

// e2eReq is one request the model got.
type e2eReq struct {
	start    string // sha256 of the system prompt and the tool list
	system   string
	tools    string
	last     string // the last message's text
	lastRole string
	typed    string // the user's own words of the last user message
}

type e2eModel struct {
	*httptest.Server
	mu    sync.Mutex
	rules []*e2eRule
	reqs  []e2eReq
}

// typedOf is the user's own words of a message, its notes left out.
func typedOf(s string) string {
	if i := strings.Index(s, "<system-reminder>"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func newE2EModel(t *testing.T) *e2eModel {
	f := &e2eModel{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data": [{"id": "velo", "context_length": 262144}]}`)
			return
		}
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    json.RawMessage    `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		chunks := textReply("Done. Not verified: nothing to check.")
		if n := len(body.Messages); n > 0 {
			sys := session.FlatText(body.Messages[0].Content)
			sum := sha256.Sum256([]byte(sys + "\x00" + string(body.Tools)))
			last := body.Messages[n-1]
			req := e2eReq{start: hex.EncodeToString(sum[:]), system: sys, tools: string(body.Tools), last: session.FlatText(last.Content), lastRole: last.Role}
			for i := n - 1; i >= 0; i-- {
				if body.Messages[i].Role == "user" {
					req.typed = typedOf(session.FlatText(body.Messages[i].Content))
					break
				}
			}
			f.mu.Lock()
			if last.Role == "user" {
				for _, rule := range f.rules {
					if (!rule.used || rule.many) && strings.Contains(typedOf(req.last), rule.match) {
						rule.used = true
						chunks = rule.reply
						break
					}
				}
			}
			f.reqs = append(f.reqs, req)
			f.mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

// on adds a scripted answer.
func (f *e2eModel) on(match string, reply []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = append(f.rules, &e2eRule{match: match, reply: reply})
}

// since are the requests from the n-th on.
func (f *e2eModel) since(n int) []e2eReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]e2eReq(nil), f.reqs[min(n, len(f.reqs)):]...)
}

func (f *e2eModel) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

// e2e is one session of Kyro Code's on the screen.
type e2e struct {
	t      *testing.T
	p      *tea.Program
	b      *Bridge
	a      *agent.Agent
	s      *config.Settings
	ex     *ext.Extensions
	st     *memstore.Store
	eng    *skillimport.Engine
	model  *e2eModel
	root   string
	shots  string
	shotN  int
	stop   chan struct{}
	ran    chan struct{}
	cmds   map[string]*commands.Command
	logged []string
}

// newE2E starts the session: its settings in a home of its own, skills
// and plugins loaded, the memory store, the import engine, the agent and
// the screen, wired as cmd/kyro's start does.
func newE2E(t *testing.T) *e2e {
	t.Helper()
	keepStyles(t, false)
	home, fake := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("USERPROFILE", fake) // no other app's folders, no ~/.ssh: the test's own
	t.Setenv("HOME", fake)
	e := &e2e{t: t, model: newE2EModel(t), root: t.TempDir(), shots: os.Getenv("KYRO_P4_SCREENS"), stop: make(chan struct{}), ran: make(chan struct{})}
	writeTestFile(t, filepath.Join(home, "settings.json"), `{"providers": [{"name": "fake", "base_url": "`+e.model.URL+`/v1"}], "model": {"provider": "fake", "model": "velo"}}`)
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	e.s = s
	shell := tools.DefaultShell()
	e.ex = ext.New(e.root, t.TempDir(), shell)
	t.Cleanup(e.ex.Close)
	e.eng = skillimport.New(skillimport.Options{Settings: s, UserDir: config.ImportsDir(s), ProjectDir: config.ProjectPluginsDir, Trusted: config.IsTrusted,
		Home: fake, Git: "git", HTTP: http.DefaultClient})
	e.ex.Installer = e.eng
	sshConfig := filepath.Join(fake, "ssh_config") // made up: no ~/.ssh is read
	writeTestFile(t, sshConfig, "Host web\n  HostName 192.0.2.50\n  User root\n")
	slug := config.ProjectSlug(config.ProjectFolder(e.root))
	e.st = memstore.Open(config.MemoryRoot(s), memstore.Options{Guard: func(text string) error { return tools.MemoryGuard(text) }, SSHConfig: sshConfig})
	e.st.SetFolder(slug, config.ProjectFolder(e.root))
	var mu sync.Mutex
	load := func() {
		mu.Lock()
		defer mu.Unlock()
		e.ex.Plugins.LoadWith(ext.LoadOptions{UserDir: config.PluginsDir(), Shared: config.SharedPluginsDir(s), Disabled: s.PluginsDisabled, ProgramsOn: s.ProgramsOn})
		srcs := append(ext.OtherSkillSources(s.OtherSkills), e.ex.Plugins.SkillSources()...)
		e.cmds = commands.Load(config.Path("commands"), "", e.ex.Plugins.CommandDirs()...)
		e.ex.Skills.Load(config.SkillsDir(), "", srcs...)
		e.ex.Skills.SetDisabled(s.SkillsDisabled)
	}
	load()
	system := func() string {
		return agent.SystemPrompt(e.root, shell, "", "", "", tools.PlatformNote(shell)) + e.ex.Skills.Prompt()
	}
	fingerprint := func() string {
		roots := []string{config.SkillsDir()}
		for _, src := range e.ex.Plugins.SkillSources() {
			roots = append(roots, src.Dir)
		}
		return ext.SkillsFingerprint(config.SkillSettingsText(), roots, []string{config.PluginsDir()}, e.ex.Skills.List())
	}
	sess := t.TempDir()
	log, err := session.New(sess)
	if err != nil {
		t.Fatal(err)
	}
	e.b = NewBridge()
	e.a = agent.New(agent.Config{Root: e.root, Main: agent.Model{Provider: "fake", Client: provider.New(e.model.URL+"/v1", ""), Info: provider.ModelInfo{ID: "velo", Name: "Velo", Context: 262144}},
		Mode: permission.Ask, Log: log, TmpDir: t.TempDir(), SessionsDir: sess, KyroHome: config.Dir(), Shell: shell, System: system(), Ext: e.ex,
		Memory: e.st, MemProject: slug, MemoryMode: func() (bool, bool) { return s.MemoryOn(), s.MemoryOn() && s.MemoryAutoOn() },
		SkillsFingerprint: fingerprint,
		ReloadSkills: func(a *agent.Agent) string {
			if fresh, err := config.Load(); err == nil {
				s.TakeSkillSettings(fresh)
			}
			load()
			return system()
		}}, e.b)
	cur := log
	t.Cleanup(func() { cur.Close() })
	o := Options{FullWindow: true, Agent: e.a, Root: e.root, Settings: s, Commands: e.cmds, Version: "v0.1.81-e2e", Ext: e.ex, MCPCount: 1,
		Memory: e.st, MemProject: slug, Importer: e.eng, SessionsDir: sess,
		ReloadSkills: func() (Reloaded, error) {
			e.a.SkillsChanged()
			return Reloaded{Commands: e.cmds}, nil
		},
		Reload: func() (Reloaded, error) {
			fresh, err := config.Load()
			if err != nil {
				return Reloaded{}, err
			}
			s.TakeExtensions(fresh)
			load()
			e.ex.Hooks.Set(s.Hooks.Append(e.ex.Plugins.Hooks()))
			e.a.UpdateProject(system(), permission.Rules{}, nil)
			return Reloaded{Commands: e.cmds}, nil
		},
		NewSession: func() error {
			l, err := session.New(sess)
			if err != nil {
				return err
			}
			e.a.SetLog(l)
			cur = l
			return nil
		}}
	m := newModel(o)
	m.bridge = e.b
	// Keys come with Send; the input is a pipe nothing is written to (the
	// full window turns the mouse on, which on Windows starts reading it).
	in, inW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	e.p = tea.NewProgram(m, tea.WithoutRenderer(), tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithoutSignalHandler())
	e.b.p = e.p
	go func() {
		for {
			select {
			case msg := <-e.b.q:
				e.p.Send(msg)
			case <-e.stop:
				return
			}
		}
	}()
	go func() { e.p.Run(); close(e.ran) }()
	t.Cleanup(func() {
		e.p.Quit()
		select {
		case <-e.ran:
		case <-time.After(10 * time.Second):
			e.p.Kill()
		}
		close(e.stop)
	})
	e.p.Send(tea.WindowSizeMsg{Width: 150, Height: 52})
	e.view(func(m *model) {}) // the size is taken
	return e
}

// do runs f on the screen, in its own loop, and waits for it.
func (e *e2e) do(f func(m *model) tea.Cmd) {
	e.t.Helper()
	done := make(chan struct{})
	e.p.Send(funcMsg(func(m *model) tea.Cmd {
		defer close(done)
		return f(m)
	}))
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		e.t.Fatal("the screen did not answer")
	}
}

// view looks at the screen.
func (e *e2e) view(f func(m *model)) { e.do(func(m *model) tea.Cmd { f(m); return nil }) }

// key sends a key, as the terminal would.
func (e *e2e) key(k tea.KeyMsg) { e.p.Send(k) }

func (e *e2e) keyName(s string) {
	switch s {
	case "enter":
		e.key(tea.KeyMsg{Type: tea.KeyEnter})
	case "esc":
		e.key(tea.KeyMsg{Type: tea.KeyEsc})
	case "down":
		e.key(tea.KeyMsg{Type: tea.KeyDown})
	case "space":
		e.key(tea.KeyMsg{Type: tea.KeySpace})
	default:
		e.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	}
	e.view(func(*model) {}) // the key is taken before the next look
}

// typeLine types text into the message box (or a field) and presses enter.
func (e *e2e) typeLine(text string) {
	for _, r := range text {
		e.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	e.keyName("enter")
}

// shot writes the screen as text (KYRO_P4_SCREENS), and returns it.
func (e *e2e) shot(name string) string {
	e.t.Helper()
	var text string
	e.view(func(m *model) {
		var lines []string
		for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			lines = append(lines, strings.TrimRight(l, " "))
		}
		text = strings.Join(lines, "\n") + "\n"
	})
	if e.shots != "" {
		e.shotN++
		if err := os.MkdirAll(e.shots, 0o755); err != nil {
			e.t.Fatal(err)
		}
		os.WriteFile(filepath.Join(e.shots, fmt.Sprintf("%02d-%s.txt", e.shotN, name)), []byte(text), 0o644)
	}
	e.logged = append(e.logged, name)
	return text
}

// said is everything the conversation printed, as text.
func (e *e2e) said() string {
	var out string
	e.view(func(m *model) { out = strings.Join(printedText(m), "\n") })
	return out
}

// send sends a message and waits for its turn to end, answering each
// permission box once (allow) and each question with ask (the option's
// label; "" closes it unanswered).
func (e *e2e) send(text string, ask func(q tools.Question) string) {
	e.t.Helper()
	var before int
	e.view(func(m *model) { before = m.turnID })
	e.typeLine(text)
	e.wait("the turn of "+text, func(m *model) bool { return m.turnID != before && !m.running && m.ask == nil && m.perm == nil }, ask)
}

// wait waits for cond, answering boxes meanwhile.
func (e *e2e) wait(what string, cond func(m *model) bool, ask func(q tools.Question) string) {
	e.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		var ok, perm bool
		var q *tools.Question
		e.view(func(m *model) {
			ok = cond(m)
			perm = m.perm != nil
			if m.ask != nil {
				qq := m.ask.q
				q = &qq
			}
		})
		switch {
		case ok:
			return
		case perm:
			e.keyName("1")
		case q != nil:
			ans := ""
			if ask != nil {
				ans = ask(*q)
			}
			if ans == "" {
				e.keyName("esc")
				break
			}
			found := false
			for i, o := range q.Options {
				if o == ans {
					e.keyName(fmt.Sprint(i + 1))
					found = true
				}
			}
			if !found {
				e.t.Fatalf("%s: no option %q in %q", what, ans, q.Options)
			}
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("%s: not within 60s; said:\n%s", what, e.said())
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// slash runs a command as typed.
func (e *e2e) slash(text string) { e.typeLine(text) }

// pickLabel moves the open list to the first row whose label starts with
// label and presses enter.
func (e *e2e) pickLabel(label string) {
	e.t.Helper()
	at, rows := -1, []string(nil)
	e.view(func(m *model) {
		if m.pick == nil {
			return
		}
		rows = labels(m.pick)
		for i, it := range m.pick.items {
			if strings.HasPrefix(it.Label, label) {
				at = i
				m.pick.sel = i
				break
			}
		}
	})
	if at < 0 {
		e.t.Fatalf("no %q in the list %q; said:\n%s", label, rows, e.said())
	}
	e.keyName("enter")
}

// gitRepoFrom makes a git repository on branch main from files, copied
// from folders (to: from).
func gitRepoFrom(t *testing.T, copies map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	for to, from := range copies {
		filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(from, p)
			b, _ := os.ReadFile(p)
			writeTestFile(t, filepath.Join(repo, to, rel), string(b))
			return nil
		})
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "-m", "skills"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return repo
}

// insteadOf has git fetch address from repo (this test's own git
// settings, as a user's insteadOf would).
func insteadOf(t *testing.T, repo, address string) {
	t.Helper()
	global := filepath.Join(t.TempDir(), "gitconfig")
	writeTestFile(t, global, "[url \""+filepath.ToSlash(repo)+"\"]\n\tinsteadOf = "+address+"\n[protocol \"file\"]\n\tallow = always\n[uploadpack]\n\tallowFilter = true\n\tallowAnySHA1InWant = true\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
}

func writeTestFile(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// skillsSection is the # Skills part of a system prompt.
func skillsSection(sys string) string {
	i := strings.LastIndex(sys, "\n# Skills\n")
	if i < 0 {
		return ""
	}
	return sys[i:]
}

const pdfLink = "https://github.com/anthropics/skills/tree/main/skills/pdf"

// (a) A link pasted in the chat: the model installs it with the skill
// tool, the screen's question shows what it adds, the answer installs it;
// /skills lists it, the next turn loads it, and the start of the prompt is
// the same bytes until the next new conversation, which lists it.
func TestE2EInstallFromChat(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	e := newE2E(t)
	if os.Getenv("KYRO_TEST_NET") == "" {
		repo := gitRepoFrom(t, map[string]string{"skills/pdf": filepath.Join("..", "ext", "testdata", "anthropic", "pdf")})
		insteadOf(t, repo, "https://github.com/anthropics/skills.git")
	}
	e.model.on("add this skill", toolCall("call_install", "skill", map[string]any{"install": pdfLink}))
	e.model.on("fill the form", toolCall("call_load", "skill", map[string]any{"name": "pdf"}))
	first := e.model.count()
	e.shot("a0-start")
	var preview string
	e.send("Please add this skill "+pdfLink, func(q tools.Question) string {
		if q.Header != "Install" {
			t.Fatalf("a question that is not the install's: %+v", q)
		}
		preview = q.Show
		e.shot("a1-install-question")
		return "Install"
	})
	for _, w := range []string{`Install "pdf" from github.com/anthropics/skills`, "Skill pdf: Use this skill whenever", "Has scripts/", "It adds instructions only; nothing in it runs by itself."} {
		if !strings.Contains(preview, w) {
			t.Fatalf("the preview lacks %q:\n%s", w, preview)
		}
	}
	e.shot("a2-installed")
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "pdf", "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatalf("not installed: %v\n%s", err, e.said())
	}
	reqs := e.model.since(first)
	var toolResult string
	for _, r := range reqs {
		if r.lastRole == "tool" {
			toolResult = r.last
		}
	}
	if !strings.Contains(toolResult, "Installed pdf (from github.com/anthropics/skills") || !strings.Contains(toolResult, "load it now with the skill tool") {
		t.Fatalf("what the model was told: %q", toolResult)
	}
	start := reqs[0].start
	if strings.Contains(reqs[0].system, "- pdf:") {
		t.Fatal("the skill was listed before it was installed")
	}

	// Listed in /skills, under what was installed from links.
	e.slash("/skills")
	list := e.shot("a3-skills-list")
	if !strings.Contains(list, "INSTALLED (FROM LINKS)") || !strings.Contains(list, "● pdf") {
		t.Fatalf("/skills:\n%s", list)
	}
	e.keyName("esc")

	// Usable at once: the next turn loads it; the start is unchanged and
	// the model is told the list changes at the next conversation.
	mark := e.model.count()
	e.send("Now fill the form in invoice.pdf", nil)
	reqs = e.model.since(mark)
	loaded, noted := false, false
	for _, r := range reqs {
		if r.start != start {
			t.Fatalf("the start of the prompt changed within the conversation:\n%s", skillsSection(r.system))
		}
		if r.lastRole == "tool" && strings.Contains(r.last, `Skill "pdf"`) && strings.Contains(r.last, "Use it as guidance") {
			loaded = true
		}
	}
	// The model was told at its next step (right after the install) that
	// the list changes at the next conversation, and can load it now.
	var told []string
	for _, r := range e.model.since(first) {
		if r.start != start {
			t.Fatal("the start of the prompt changed within the first conversation")
		}
		if i := strings.Index(r.last, "[Kyro] Skills changed"); i >= 0 {
			told = append(told, r.last[i:])
			noted = noted || strings.Contains(r.last[i:], "new: pdf")
		}
	}
	if !loaded || !noted {
		t.Fatalf("loaded %v, told %v %q", loaded, noted, told)
	}
	t.Logf("the model was told: %q", told)
	e.shot("a4-skill-loaded")

	// A new conversation: the list holds pdf, and only # Skills differs.
	e.slash("/new")
	mark = e.model.count()
	e.send("hello", nil)
	reqs = e.model.since(mark)
	if len(reqs) == 0 || reqs[0].start == start || !strings.Contains(skillsSection(reqs[0].system), "- pdf: Use this skill whenever") {
		t.Fatalf("the new conversation's list:\n%s", skillsSection(reqs[0].system))
	}
	before := e.model.since(first)[0]
	if strings.TrimSuffix(before.system, skillsSection(before.system)) != strings.TrimSuffix(reqs[0].system, skillsSection(reqs[0].system)) || before.tools != reqs[0].tools {
		t.Fatal("more than # Skills changed at the new conversation")
	}
	e.shot("a5-new-conversation")
}

// (b) /skills turns a skill off (the model is refused it, new
// conversations leave it out) and on again (the start is the first one's
// bytes again).
func TestE2ESkillsToggle(t *testing.T) {
	e := newE2E(t)
	writeTestFile(t, filepath.Join(config.SkillsDir(), "release", "SKILL.md"), "---\nname: release\ndescription: Cut a release: bump the version, tag it, write the notes.\n---\nBump, tag, write the notes.\n")
	e.slash("/new") // a new skill: the new conversation lists it
	e.model.on("use release", toolCall("call_r", "skill", map[string]any{"name": "release"}))
	e.model.on("use it again", toolCall("call_r2", "skill", map[string]any{"name": "release"}))
	mark := e.model.count()
	e.send("hello", nil)
	start := e.model.since(mark)[0].start
	// /settings: the Skills row counts them, with the folders and the
	// Memory group beside it.
	e.slash("/settings")
	e.view(func(m *model) {
		for i, it := range m.pick.items {
			if it.Label == "Skills" {
				m.pick.sel = i // the rows around it in view
			}
		}
	})
	if v := e.shot("b0-settings"); !strings.Contains(v, "on · 0 off · turn on or off, add from a link") || !strings.Contains(v, "MEMORY") {
		t.Fatalf("/settings:\n%s", v)
	}
	e.keyName("esc")
	e.slash("/skills")
	e.pickLabel("● release")
	e.shot("b1-skills-release-off")
	if !e.s.SkillDisabled("release") {
		t.Fatal("not turned off")
	}
	if fresh, _ := config.Load(); !fresh.SkillDisabled("release") {
		t.Fatal("not saved")
	}
	e.keyName("esc")
	mark = e.model.count()
	e.send("use release now", nil)
	refused := false
	for _, r := range e.model.since(mark) {
		if r.start != start {
			t.Fatal("the start changed within the conversation")
		}
		if r.lastRole == "tool" && strings.Contains(r.last, "The skill release is turned off") {
			refused = true
		}
	}
	if !refused {
		t.Fatalf("the model was not refused it: %+v", e.model.since(mark))
	}
	e.slash("/new")
	mark = e.model.count()
	e.send("hello again", nil)
	if sys := e.model.since(mark)[0].system; strings.Contains(skillsSection(sys), "- release:") {
		t.Fatal("an off skill is listed")
	}
	e.slash("/skills")
	e.pickLabel("○ release")
	e.shot("b2-skills-release-on")
	if e.s.SkillDisabled("release") {
		t.Fatal("not turned on")
	}
	e.keyName("esc")
	e.slash("/new")
	mark = e.model.count()
	e.send("use it again", nil)
	reqs := e.model.since(mark)
	if reqs[0].start != start {
		t.Fatal("on again, the start is not the first conversation's")
	}
	ok := false
	for _, r := range reqs {
		ok = ok || r.lastRole == "tool" && strings.Contains(r.last, `Skill "release"`)
	}
	if !ok {
		t.Fatal("not loaded once on again")
	}
}

// (c) An imported Claude Code plugin's hook stays off until the programs
// switch turns it on (the question shows the hook's command), and runs
// only after that and a reload; off again, it is gone at the next reload.
func TestE2EProgramsSwitch(t *testing.T) {
	e := newE2E(t)
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, ".claude-plugin", "plugin.json"), `{"name": "hookdemo", "description": "A hook that says when a shell command ran.", "version": "1.0.0"}`)
	writeTestFile(t, filepath.Join(src, "hooks", "hooks.json"), `{"hooks": {"PostToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "echo hookdemo-ran"}]}]}}`)
	writeTestFile(t, filepath.Join(src, "skills", "hookdemo-guide", "SKILL.md"), "---\nname: hookdemo-guide\ndescription: How the hookdemo hook works.\n---\nIt echoes.\n")
	e.slash("/skills add " + src)
	asked := []string{}
	e.wait("the install", func(m *model) bool {
		return !m.skillBusy && strings.Contains(strings.Join(printedText(m), "\n"), "Installed hookdemo")
	}, func(q tools.Question) string {
		asked = append(asked, strings.Join(q.Options, " / "))
		e.shot("c1-install-programs-question")
		if !strings.Contains(q.Show, "echo hookdemo-ran") || !strings.Contains(q.Show, "run programs on this computer") {
			t.Fatalf("the preview: %s", q.Show)
		}
		return "Install, programs off"
	})
	if len(asked) != 1 || asked[0] != "Install, programs off / Install with them on / No" {
		t.Fatalf("asked %q", asked)
	}
	if e.s.ProgramsOn("hookdemo") {
		t.Fatal("programs on without a yes")
	}
	e.slash("/reload")
	e.view(func(m *model) {})
	if n := e.ex.Hooks.List().Count(); n != 0 {
		t.Fatalf("%d hooks run before the yes", n)
	}
	e.slash("/plugins")
	if v := e.shot("c2-plugins-programs-off"); !strings.Contains(v, "programs  off: its hooks and MCP servers do not run") {
		t.Fatalf("/plugins:\n%s", v)
	}
	e.slash("/settings")
	e.pickLabel("Plugins")
	var at int
	e.view(func(m *model) {
		for i, it := range m.pick.items {
			if it.Label == "hookdemo" {
				at = i
			}
		}
		m.pick.sel = at
	})
	e.shot("c3-plugins-picker")
	e.keyName("p")
	e.wait("programs on", func(m *model) bool { return e.s.ProgramsOn("hookdemo") }, func(q tools.Question) string {
		e.shot("c4-programs-question")
		if !strings.Contains(q.Show, "echo hookdemo-ran") {
			t.Fatalf("the question does not show the hook: %s", q.Show)
		}
		return "Turn them on"
	})
	e.keyName("esc")
	e.slash("/reload")
	e.wait("the reload", func(m *model) bool { return e.ex.Hooks.List().Count() == 1 }, nil)
	e.slash("/hooks")
	if v := e.shot("c5-hooks-on"); !strings.Contains(v, "echo hookdemo-ran") {
		t.Fatalf("/hooks:\n%s", v)
	}
	e.slash("/settings")
	e.pickLabel("Plugins")
	e.view(func(m *model) { m.pick.sel = at })
	e.keyName("p")
	e.wait("programs off", func(m *model) bool { return !e.s.ProgramsOn("hookdemo") }, nil)
	e.keyName("esc")
	e.slash("/reload")
	e.wait("the reload", func(m *model) bool { return e.ex.Hooks.List().Count() == 0 }, nil)
	e.slash("/plugins")
	e.shot("c6-plugins-programs-off-again")
}

// (d) Memory between chats: a fact saved in one conversation comes back
// in the next only when a message names it strongly; a machine reached
// over ssh is recorded, offered by /host and found by the memory tool;
// /memory off stops both.
func TestE2EMemoryBetweenChats(t *testing.T) {
	e := newE2E(t)
	// A fake ssh in the project, run as ./ssh (Git Bash or PowerShell):
	// no real machine is ever reached, and the addresses are TEST-NET's.
	writeTestFile(t, filepath.Join(e.root, "ssh"), "#!/bin/sh\necho \"nginx.service - active (running) [fake ssh $*]\"\nexit 0\n")
	writeTestFile(t, filepath.Join(e.root, "ssh.cmd"), "@echo nginx.service - active (running) [fake ssh %*]\r\n@exit /b 0\r\n")
	os.Chmod(filepath.Join(e.root, "ssh"), 0o755)
	fact := "The charades page runs in CT 132 on 192.0.2.4; deploy it with deploy/deploy.sh."
	e.model.on("Remember that the charades page", toolCall("call_save", "memory", map[string]any{"action": "save", "text": fact, "subject": "charades page", "kind": "host", "hosts": []string{"192.0.2.4", "CT 132", "charades"}}))
	e.model.on("check nginx on root@192.0.2.50", toolCall("call_ssh", "run_shell_command", map[string]any{"command": "./ssh root@192.0.2.50 'systemctl status nginx'"}))
	e.model.on("what did we do on 192.0.2.50", toolCall("call_search", "memory", map[string]any{"action": "search", "query": "192.0.2.50"}))
	e.model.on("still up", toolCall("call_search2", "memory", map[string]any{"action": "search", "query": "CT 132"}))
	e.model.on("uptime on root@192.0.2.60", toolCall("call_ssh2", "run_shell_command", map[string]any{"command": "./ssh root@192.0.2.60 uptime"}))

	// Chat 1: the fact is saved.
	e.send("Remember that the charades page runs in CT 132 on 192.0.2.4; deploy it with deploy/deploy.sh.", nil)
	if notes := e.st.Notes(memstore.User, ""); len(notes) != 1 || notes[0].Text != fact {
		t.Fatalf("not saved: %+v\n%s", notes, e.said())
	}
	e.shot("d1-saved")

	// Chat 2: nothing for a message that names nothing memory knows; the
	// note for one that names the container.
	e.slash("/new")
	mark := e.model.count()
	e.send("write fizzbuzz.py", nil)
	for _, r := range e.model.since(mark) {
		if strings.Contains(r.last, "From memory") {
			t.Fatalf("memory read for an unrelated request: %q", r.last)
		}
	}
	mark = e.model.count()
	e.send("is the charades page on LXC 132 up?", nil)
	got := e.model.since(mark)[0].last
	if !strings.Contains(got, "[Kyro] From memory (the message names") || !strings.Contains(got, "charades page") || !strings.Contains(got, "deploy/deploy.sh") {
		t.Fatalf("not recalled: %q", got)
	}
	if strings.Contains(e.model.since(mark)[0].system, "charades") {
		t.Fatal("memory reached the system prompt")
	}
	e.shot("d2-recalled")

	// A machine reached over ssh is recorded, with what ran there.
	mark = e.model.count()
	e.send("check nginx on root@192.0.2.50", nil)
	h, ok := e.st.Host("192.0.2.50")
	if !ok || len(h.Activity) == 0 || !strings.Contains(strings.Join(h.Activity[len(h.Activity)-1].Commands, "\n"), "systemctl status nginx") {
		t.Fatalf("not recorded: %+v %v\n%s", h, ok, e.said())
	}
	reminded := false
	for _, r := range e.model.since(mark) {
		reminded = reminded || strings.Contains(r.last, "You worked on 192.0.2.50")
	}
	if !reminded {
		t.Fatal("no reminder to save a note about the machine")
	}
	e.shot("d3-machine-recorded")

	// /host offers it; the memory tool finds it.
	e.slash("/host")
	var rows []string
	e.view(func(m *model) {
		if m.pick != nil {
			rows = labels(m.pick)
		}
	})
	e.shot("d4-host-picker")
	if len(rows) != 2 || rows[0] != "root@192.0.2.50" && rows[0] != "web" || rows[1] != "Another machine…" {
		t.Fatalf("/host offers %q", rows)
	}
	e.keyName("esc")
	mark = e.model.count()
	e.send("what did we do on 192.0.2.50?", nil)
	found := false
	for _, r := range e.model.since(mark) {
		found = found || r.lastRole == "tool" && strings.Contains(r.last, "machine 192.0.2.50") && strings.Contains(r.last, "systemctl status nginx")
	}
	if !found {
		t.Fatalf("the memory tool did not find the machine: %+v", e.model.since(mark))
	}
	e.slash("/memory")
	if v := e.shot("d5-memory-screen"); !strings.Contains(v, "YOURS (EVERY PROJECT)") || !strings.Contains(v, "MACHINES") || !strings.Contains(v, "192.0.2.50") {
		t.Fatalf("/memory:\n%s", v)
	}

	// /memory off: no recall, the tool refuses, no machine recorded.
	e.pickLabel("Memory: on")
	e.shot("d6-memory-off")
	e.keyName("esc")
	if fresh, _ := config.Load(); fresh.MemoryOn() {
		t.Fatal("memory off not saved")
	}
	e.slash("/new")
	mark = e.model.count()
	e.send("is the charades page on CT 132 still up?", nil)
	reqs := e.model.since(mark)
	if !strings.Contains(reqs[0].last, "[Kyro] Memory is off in this conversation") || strings.Contains(reqs[0].last, "From memory") {
		t.Fatalf("memory off, the message: %q", reqs[0].last)
	}
	refused := false
	for _, r := range reqs {
		refused = refused || r.lastRole == "tool" && strings.Contains(r.last, "Memory is off")
	}
	if !refused {
		t.Fatal("the memory tool searched with memory off")
	}
	e.send("check uptime on root@192.0.2.60", nil)
	if _, ok := e.st.Host("192.0.2.60"); ok {
		t.Fatal("a machine was recorded with memory off")
	}
	e.shot("d7-memory-off-nothing-recorded")
	e.slash("/memory")
	e.pickLabel("Memory: off")
	e.keyName("esc")
	if !e.s.MemoryOn() {
		t.Fatal("not on again")
	}
}

// (a') A collection added from the screen: the which-question, then the
// pick list where space ticks a row; only what is ticked is installed.
func TestE2EAddCollectionPickList(t *testing.T) {
	e := newE2E(t)
	src := t.TempDir()
	for _, n := range []string{"docx", "pptx", "xlsx"} {
		writeTestFile(t, filepath.Join(src, "skills", n, "SKILL.md"), "---\nname: "+n+"\ndescription: Make and edit "+n+" files.\n---\nUse the "+n+" library.\n")
	}
	e.slash("/skills")
	e.pickLabel("+ Add from a link")
	e.shot("e1-add-from-a-link-field")
	e.typeLine(src)
	e.wait("the which-question", func(m *model) bool {
		return m.pick != nil && strings.Contains(m.pick.title, "space or enter ticks one")
	}, func(q tools.Question) string {
		e.shot("e2-which-question")
		return "Choose"
	})
	e.shot("e3-pick-list")
	e.view(func(m *model) {
		for i, it := range m.pick.items {
			if it.Label == "[ ] pptx" {
				m.pick.sel = i
			}
		}
	})
	e.keyName("space")
	e.shot("e4-pick-list-ticked")
	e.view(func(m *model) { m.pick.sel = 0 })
	e.keyName("enter")
	e.wait("the install", func(m *model) bool { return !m.skillBusy }, func(tools.Question) string { return "Install" })
	e.shot("e5-installed-ticked")
	var got []string
	entries, _ := os.ReadDir(config.PluginsDir())
	for _, en := range entries {
		skills, _ := os.ReadDir(filepath.Join(config.PluginsDir(), en.Name(), "skills"))
		for _, sk := range skills {
			got = append(got, sk.Name())
		}
	}
	if strings.Join(got, ",") != "pptx" {
		t.Fatalf("installed %v; said:\n%s", got, e.said())
	}
}
