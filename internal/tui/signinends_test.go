package tui

import (
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// quickMsgs runs cmd and every command batched or sequenced in it, and
// gives the messages of those that end within a moment (a timer's do not).
func quickMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(300 * time.Millisecond):
		return nil
	}
	if rv := reflect.ValueOf(msg); rv.IsValid() && rv.Kind() == reflect.Slice && rv.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
		var out []tea.Msg
		for i := 0; i < rv.Len(); i++ {
			out = append(out, quickMsgs(rv.Index(i).Interface().(tea.Cmd))...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// signedInAt keeps a sign-in to the tiny console as server's.
func signedInAt(t *testing.T, c *tinyConsole, server string) {
	t.Helper()
	u := c.srv.URL
	_, err := signin.Save(server, &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke", MeURL: u + "/v1/me",
		Access: "kyro_at_0000000000000000000000000000000000000000077", AccessUntil: time.Now().Add(time.Hour),
		Refresh: "kyro_rt_0000000000000000000000000000000000000000077", RefreshUntil: time.Now().Add(60 * 24 * time.Hour), SignedIn: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
}

// Moving a Kyro console to another port or scheme on the same host drops
// its sign-in, and the console is told: its tokens are never sent to the
// new address, so keeping them would only say it is signed in.
func TestMovedConsoleDropsItsSignIn(t *testing.T) {
	m, _ := connectModel(t)
	c := newTinyConsole(t, 0)
	base := c.srv.URL + "/v1"
	u, _ := url.Parse(c.srv.URL)
	port, _ := strconv.Atoi(u.Port())
	moved := "http://" + u.Hostname() + ":" + strconv.Itoa(port+1) + "/v1"
	s := m.o.Settings
	s.Providers = []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: base, Preset: "kyro"}}
	signedInAt(t, c, "kyro")
	m.configServers()
	m.pick.onPick(m.pick.items[0])
	for _, it := range m.pick.items {
		if it.Value == "addr" {
			m.pick.onPick(it)
			break
		}
	}
	if m.input == nil || !strings.HasPrefix(m.input.label, "Address for kyro") {
		t.Fatalf("no address asked: %+v", m.input)
	}
	runConnect(m, m.input.onSubmit(moved))
	p, _ := s.Provider("kyro")
	if p.BaseURL != moved || signin.SignedIn("kyro") {
		t.Fatalf("moved to %s, still signed in %v", p.BaseURL, signin.SignedIn("kyro"))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.revoked) != 1 || c.revoked[0] != "kyro_rt_0000000000000000000000000000000000000000077" {
		t.Fatalf("revoked: %v", c.revoked)
	}
}

// A key or a sign-in that replaces the other while a turn runs leaves the
// turn its connection, and connects the model again once the turn ends, so
// the turns after it use what the server uses now.
func TestReconnectOnceTheTurnEnds(t *testing.T) {
	m, _ := connectModel(t)
	m.a.SetModel(agent.Model{Provider: "kyro", Client: provider.New("http://127.0.0.1:9/v1", ""), Info: provider.ModelInfo{ID: "nova"}})
	m.running, m.agentTurn, m.turnID = true, true, 7
	if cmd := m.reconnect("kyro"); cmd != nil {
		t.Fatal("connected again during the turn")
	}
	_, cmd := m.Update(turnDoneMsg{id: 7})
	for _, msg := range quickMsgs(cmd) {
		if c, ok := msg.(connectedMsg); ok && c.m.Provider == "kyro" && c.m.Info.ID == "nova" {
			return
		}
	}
	t.Fatal("not connected again once the turn ended")
}

// A new sign-in Kyro does not keep is signed out at the console: when the
// console does not list its models, and when Esc closes "Name this server".
func TestSignInNotKeptIsSignedOut(t *testing.T) {
	for _, esc := range []bool{false, true} {
		m, _ := connectModel(t)
		m.Update(teaSize(110, 40))
		quietSignIn(t)
		c := newTinyConsole(t, 0)
		if !esc {
			c.modelsFail = 400
		}
		kyro, _ := provider.PresetByID("kyro")
		m.kyroWays(kyro, c.srv.URL+"/v1")
		cmd := m.pick.onPick(m.pick.items[0])
		var wait tea.Cmd
		for _, cc := range cmd().(tea.BatchMsg) {
			if fm, ok := cc().(funcMsg); ok {
				wait = fm(m)
			}
		}
		runConnect(m, wait)
		if esc {
			if m.input == nil || !strings.Contains(m.input.label, "Name this server") {
				t.Fatalf("not asked for a name: %+v", m.input)
			}
			runConnect(m, m.keyInput(tea.KeyMsg{Type: tea.KeyEsc}))
		}
		c.mu.Lock()
		revoked := append([]string(nil), c.revoked...)
		c.mu.Unlock()
		if len(revoked) != 1 || !strings.HasPrefix(revoked[0], "kyro_rt_") || signin.SignedIn("kyro") {
			t.Errorf("esc %v: revoked %v", esc, revoked)
		}
	}
}
