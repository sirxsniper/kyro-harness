package tui

import (
	"bufio"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth/mcpauthtest"
)

// signInModel is a screen with one server, "docs", that wants a sign-in.
// What was opened is in pages; the browser does what browse says.
func signInModel(t *testing.T) (m *model, f *mcpauthtest.Fake, keys *mcpauthtest.Keys, browse *func(string) error) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	keys, f = &mcpauthtest.Keys{}, mcpauthtest.New(t)
	old := mcpauth.Keys
	mcpauth.Keys = mcpauth.KeyStore{Get: keys.Get, Set: keys.Set, Delete: keys.Delete}
	t.Cleanup(func() { mcpauth.Keys = old })
	quietSignIn(t)
	browse = new(func(string) error)
	openSignInPage = func(p string) error { return (*browse)(p) }
	*browse = func(string) error { t.Error("Kyro opened a browser nobody asked for"); return nil }
	m = memoryModel(t)
	m.Update(teaSize(120, 40))
	m.o.Settings = &config.Settings{}
	m.o.Ext = ext.New(t.TempDir(), "", "sh")
	t.Cleanup(m.o.Ext.MCP.Close)
	m.o.Ext.MCP.Start(map[string]config.MCPServer{"docs": {URL: f.URL}}, "user")
	runInOrder(m, m.extWatch())
	return m, f, keys, browse
}

func TestMCPSignInAndOutFromTheScreen(t *testing.T) {
	m, f, keys, browse := signInModel(t)
	if out := screenText(m); !strings.Contains(out, "it needs you to sign in") {
		t.Fatalf("not said:\n%s", out)
	}
	m.slash("/mcp docs")
	if m.pick == nil || m.pick.items[0].Label != "Sign in" || slices.Contains(labels(m.pick), "Sign out") {
		t.Fatalf("offered %+v", m.pick)
	}
	var page string
	*browse = func(p string) error { page = p; return f.Browse(p) }
	pickLabel(t, m, "Sign in")
	st, _ := m.mcpServer("docs")
	if page == "" || st.State != ext.StateConnected || !st.SignedIn || m.pick != nil {
		t.Fatalf("page %q, %+v, box %+v", page, st, m.pick)
	}
	out := screenText(m)
	if !strings.Contains(out, "Signed in to the MCP server docs.") || !strings.Contains(out, "is connected: 1 tool, signed in") {
		t.Fatalf("not said:\n%s", out)
	}
	for _, name := range keys.Names() {
		if v := keys.Get(name); strings.Contains(out, v) {
			t.Fatal("the screen shows the sign-in")
		}
	}

	*browse = func(string) error { t.Error("a sign-out opened a browser"); return nil }
	m.slash("/mcp docs")
	if l := labels(m.pick); slices.Contains(l, "Sign in") {
		t.Errorf("signed in, and offered %v", l)
	}
	pickLabel(t, m, "Sign out")
	if st, _ = m.mcpServer("docs"); len(keys.Names()) != 0 || st.State != ext.StateFailed || !st.NeedsSignIn {
		t.Fatalf("left %v, %+v", keys.Names(), st)
	}
	runInOrder(m, m.slash("/mcp logout docs"))
	if out := screenText(m); !strings.Contains(out, "You are not signed in to the MCP server docs.") {
		t.Errorf("not said:\n%s", out)
	}
}

// With no browser here the box shows the address, and takes the one the
// browser came back to; a wrong one leaves the sign-in going.
func TestMCPSignInPasted(t *testing.T) {
	m, f, _, browse := signInModel(t)
	*browse = func(string) error { return errors.New("no display") }
	at, err := m.o.Ext.MCP.SignInServer("docs")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := mcpauth.Begin(context.Background(), at)
	if err != nil {
		t.Fatal(err)
	}
	cmd, got := m.mcpWaitSignIn("docs", flow), make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	if m.pick == nil || m.pick.items[m.pick.sel].Label != "Copy the address" || !strings.Contains(strings.Join(strings.Fields(m.pick.title), ""), "code_challenge_method=S256") {
		t.Fatalf("the box: %+v", m.pick)
	}
	var copied string
	oldCopy := copyText
	copyText = func(s string) string { copied = s; return "terminal" }
	t.Cleanup(func() { copyText = oldCopy })
	pickLabel(t, m, "Copy the address")
	if copied != flow.AuthURL || m.pick == nil {
		t.Fatalf("copied %q", copied)
	}
	paste := func(s string) {
		pickLabel(t, m, "Paste the address it came back to")
		if m.input == nil || !m.input.mask {
			t.Fatalf("the field: %+v", m.input)
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true})
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	paste(flow.Return + "?code=x&state=y")
	if m.pick == nil || !strings.Contains(m.pick.title, "that address is not from this sign-in") {
		t.Fatalf("after a wrong one: %+v", m.pick)
	}
	back, err := f.Answer(flow.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	paste(back)
	msg := <-got
	runInOrder(m, func() tea.Msg { return msg })
	if st, _ := m.mcpServer("docs"); st.State != ext.StateConnected || m.pick != nil {
		t.Fatalf("%+v, box %+v", st, m.pick)
	}
}

func TestMCPSignInStopped(t *testing.T) {
	m, _, keys, browse := signInModel(t)
	*browse = func(string) error { return nil }
	at, _ := m.o.Ext.MCP.SignInServer("docs")
	flow, err := mcpauth.Begin(context.Background(), at)
	if err != nil {
		t.Fatal(err)
	}
	var last func(time.Time) tea.Msg
	signInTick = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd { last = fn; return nil }
	cmd := m.mcpWaitSignIn("docs", flow)
	m.keyPicker(tea.KeyMsg{Type: tea.KeyEsc})
	runInOrder(m, func() tea.Msg { return last(time.Now()) })
	runInOrder(m, cmd)
	if out := screenText(m); !strings.Contains(out, "Sign-in stopped. Nothing was saved.") || len(keys.Names()) != 0 {
		t.Fatalf("kept %v\n%s", keys.Names(), out)
	}
}

// A page elsewhere never makes this computer open a browser.
func TestMCPSignInOnlyInTheTerminal(t *testing.T) {
	m, _, _, _ := signInModel(t)
	res := &rcResult{}
	m.rc.cmd.res = res
	runInOrder(m, m.cmdMCP("login docs"))
	m.rc.cmd.res = nil
	if !res.refused || !strings.Contains(res.message, "only done in the terminal") {
		t.Errorf("%+v", res)
	}
	m.slash("/mcp docs")
	for _, it := range m.pick.items {
		if only := pickTerminalOnly(it) != ""; only != (it.Label == "Sign in") {
			t.Errorf("%s: only in the terminal: %v", it.Label, only)
		}
	}
}

// The field of kyro mcp login: a wrong address is said and the wait goes
// on, the right one ends it, and Esc stops it.
func TestMCPSignInInTheTerminal(t *testing.T) {
	m, f, _, _ := signInModel(t)
	at, _ := m.o.Ext.MCP.SignInServer("docs")
	begin := func() *mcpSignInModel {
		flow, err := mcpauth.Begin(context.Background(), at)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		t.Cleanup(cancel)
		return &mcpSignInModel{f: flow, ctx: ctx, cancel: cancel, width: 90}
	}
	w := begin()
	enter := func(s string) {
		w.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true})
		w.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	enter("hello")
	if v := w.View(); !strings.Contains(v, "paste the whole address") || !strings.Contains(v, "Waiting for you to sign in") {
		t.Fatalf("after a wrong one:\n%s", v)
	}
	back, err := f.Answer(w.f.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	enter(back)
	if w.Update(mcpSignInDoneMsg{w.f.Wait(w.ctx)}); w.err != nil || !w.over || w.View() != "" || !mcpauth.SignedIn(at) {
		t.Fatalf("%+v", w)
	}
	w = begin()
	w.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if err := w.f.Wait(w.ctx); !w.stopped || !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped %v, %v", w.stopped, err)
	}
}

// With no terminal, as in a script, the address is read as a line.
func TestMCPSignInWithoutATerminal(t *testing.T) {
	m, f, _, browse := signInModel(t)
	at, _ := m.o.Ext.MCP.SignInServer("docs")
	flow, err := mcpauth.Begin(context.Background(), at)
	if err != nil {
		t.Fatal(err)
	}
	back, err := f.Answer(flow.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	*browse = func(string) error { return io.ErrClosedPipe }
	old := stdin
	stdin = bufio.NewReader(strings.NewReader("nonsense\n" + back))
	t.Cleanup(func() { stdin = old })
	if err := WaitMCPSignIn(flow); err != nil || !mcpauth.SignedIn(at) {
		t.Fatal(err)
	}
}

// Removing a model server clears old keys out of keys.json, and leaves the
// sign-ins to MCP servers there.
func TestRemoveServerKeepsMCPSignIns(t *testing.T) {
	m, _ := removeModel(t, "exa", "kyro", "old-one", "mcp:docs", "mcp:docs:2")
	cmd := pickRemove(t, m, "kyro")
	if cmd != nil {
		runConnect(m, cmd)
	}
	if m.pick != nil {
		pickLabel(t, m, m.pick.items[0].Label)
	}
	if config.KeyStored("old-one") || !config.KeyStored("mcp:docs") || !config.KeyStored("mcp:docs:2") {
		t.Fatalf("left %v", config.FileKeyNames())
	}
}
