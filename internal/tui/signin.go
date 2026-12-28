package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// A server on the Kyro console preset is connected one of two ways: by
// signing in with the user's Kyro account (recommended) or with an API
// key. Signing in shows a code and an address in a box, opens the page in
// the browser when Kyro can, and waits with a spinner until the code is
// confirmed on the console; Esc stops it.

// The two ways, as every list that offers them names them.
const (
	signInLabel = "Sign in with your Kyro account (recommended)"
	useKeyLabel = "Use an API key"
)

// kyroPreset is the Kyro console's preset id.
const kyroPreset = "kyro"

// openSignInPage opens the sign-in page in the browser.
var openSignInPage = bench.Open

// beginSignIn asks a console for a sign-in code.
var beginSignIn = signin.Begin

// signInTick turns the waiting box's spinner.
var signInTick = tea.Tick

// DeviceName names this computer to a Kyro console when it signs in:
// "<host>, <system>", as "Daniel-PC, Windows 11" (Kyro Desktop's: "Daniel-PC,
// Kyro Desktop on Windows 11", so the console tells the two apart).
func DeviceName() string {
	// The name Kyro Desktop's Settings gives this computer (This device's
	// name), passed to its sessions; Kyro Code never sets it.
	if n := strings.TrimSpace(os.Getenv("KYRO_DEVICE_NAME")); n != "" {
		return n
	}
	host, _ := os.Hostname()
	if i := strings.IndexByte(host, '.'); i > 0 {
		host = host[:i]
	}
	if host == "" {
		host = "this computer"
	}
	osName, _ := hwNames()
	if !product.Terminal() {
		return host + ", " + product.Name() + " on " + osName
	}
	return host + ", " + osName
}

// kyroWays asks how to connect to the Kyro console at base, a server not
// set up yet: signing in with the Kyro account, or with an API key.
func (m *model) kyroWays(p provider.Preset, base string) tea.Cmd {
	m.pick = &picker{title: "How do you want to connect to " + drawableLine(base) + "?", labelMax: 46, items: []pickItem{
		{signInLabel, "confirm a code in your browser", "signin"},
		{useKeyLabel, "a key from the console's Connect page", "key"},
	}, onPick: func(it pickItem) tea.Cmd {
		if it.Value == "key" {
			return m.askKeyFor(p, base)
		}
		return m.signIn(p, base, "")
	}}
	return nil
}

// kyroActions are what Servers and keys offers for a server on the Kyro
// console preset: both ways to connect, and signing out when signed in.
func kyroActions(p config.Provider) []pickItem {
	signDetail, keyDetail := "confirm a code in your browser", "a key from the console's Connect page"
	if signin.SignedIn(p.Name) {
		signDetail = "signed in now; a new sign-in replaces it"
		keyDetail = "it replaces the sign-in"
	} else if k, _ := p.Key(); k != "" {
		signDetail = "it replaces the key " + config.Mask(k)
		keyDetail = "key " + config.Mask(k) + " now; set another"
	}
	items := []pickItem{{"Test the connection", "", "test"}, {signInLabel, signDetail, "signin"}, {useKeyLabel, keyDetail, "usekey"}}
	if signin.SignedIn(p.Name) {
		items = append(items, pickItem{"Sign out", "this computer's sign-in ends, on the console too", "signout"})
	}
	return append(items, pickItem{"Change the address", "", "addr"}, pickItem{"Remove this server", "", "remove"})
}

// kyroAction does what was picked for a server on the Kyro console preset.
func (m *model) kyroAction(act string, p config.Provider) tea.Cmd {
	pre, _ := provider.PresetByID(p.Preset)
	switch act {
	case "signin":
		return m.signIn(pre, p.BaseURL, p.Name)
	case "usekey":
		return m.useKey(p)
	case "signout":
		return m.signOut(p.Name)
	}
	return nil
}

// useKey asks for an API key for a Kyro console already set up. It
// replaces the server's sign-in, which the console is told of.
func (m *model) useKey(p config.Provider) tea.Cmd {
	s := m.o.Settings
	m.input = &inputState{label: "API key for " + p.Name, hint: "A key from the console's Connect page. Stored in " + config.KeyStore() + ", never in a settings file.", mask: true, onSubmit: func(v string) tea.Cmd {
		if v == "" {
			return m.say(p.Name+" needs an API key, or sign in with your Kyro account.", "warn")
		}
		if err := config.SetKey(p.Name, v); err != nil {
			return m.say("Could not store the key: "+err.Error(), "error")
		}
		p.KeyName, p.KeyEnv = p.Name, ""
		s.UpsertProvider(p)
		said := "Key saved for " + p.Name + "."
		cmds := []tea.Cmd{m.save()}
		tell, err := signin.Drop(p.Name)
		if tell != nil {
			said += " It replaces the Kyro sign-in " + p.Name + " had."
			cmds = append(cmds, tellConsole(tell))
		}
		if err != nil {
			said += " " + err.Error()
		}
		return tea.Batch(append(cmds, m.say(said, "ok"), m.reconnect(p.Name))...)
	}}
	return nil
}

// signOut ends a server's sign-in: here at once, and at the console.
func (m *model) signOut(server string) tea.Cmd {
	s := signin.For(server)
	link := m.rcSignedOut(server)      // remote control ends first: it needs the sign-in to say bye
	cut := link != nil && m.o.Headless // a session without a screen loses its only way in
	return func() tea.Msg {
		if link != nil {
			link.Stop("off")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := s.SignOut(ctx)
		return funcMsg(func(m *model) tea.Cmd {
			var end tea.Cmd
			if cut {
				end = m.hlCutOff(server, "Signed out of", link)
			}
			var de *signin.DeleteError
			if errors.As(err, &de) {
				return tea.Sequence(m.say("Signed out of "+server+" on the console. "+err.Error(), "warn"), end)
			}
			if err != nil {
				return tea.Sequence(m.say("Signed out of "+server+" on this computer; the console could not be told ("+err.Error()+"). Sign the device out on the console too.", "warn"), end)
			}
			return tea.Sequence(m.say("Signed out of "+server+". Sign in again, or use an API key, under /settings → Servers and keys.", "ok"), end, m.cloudRefresh(false))
		})
	}
}

// discardSignIn signs out a new sign-in Kyro does not keep, in the
// background, so the console does not list a device that is never used.
func discardSignIn(held *signin.Session) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		held.SignOut(ctx)
		return nil
	}
}

// tellConsole revokes a sign-in Kyro no longer uses, in the background.
func tellConsole(tell func(context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tell(ctx)
		return nil
	}
}

// offerSignIn opens both ways to connect for a Kyro console that has
// neither a key nor a sign-in that works (/connect): one whose sign-in has
// ended, or that the console refused.
func (m *model) offerSignIn() tea.Cmd {
	return func() tea.Msg {
		return funcMsg(func(m *model) tea.Cmd {
			if m.pick != nil || m.input != nil || m.o.Settings == nil {
				return nil
			}
			for _, p := range m.o.Settings.Providers {
				if p.Preset != kyroPreset || signin.SignedIn(p.Name) && !signin.For(p.Name).Refused() {
					continue
				}
				if k, held := p.Key(); k != "" || held != "" {
					continue
				}
				pre, _ := provider.PresetByID(kyroPreset)
				why := " has no key and is not signed in."
				if signin.SignedIn(p.Name) {
					why = "'s sign-in was refused."
				}
				m.pick = &picker{title: drawableLine(p.Name) + why + " How do you want to connect?", labelMax: 46, items: []pickItem{
					{signInLabel, "confirm a code in your browser", "signin"},
					{useKeyLabel, "a key from the console's Connect page", "key"},
				}, onPick: func(it pickItem) tea.Cmd {
					if it.Value == "key" {
						return m.useKey(p)
					}
					return m.signIn(pre, p.BaseURL, p.Name)
				}}
				return nil
			}
			return nil
		})
	}
}

// signIn signs in to the Kyro console at base. server is the server's name
// when it is set up already ("" for a new one, named once signed in).
func (m *model) signIn(p provider.Preset, base, server string) tea.Cmd {
	console := signin.Console(base)
	return tea.Batch(m.say("Asking "+console+" for a sign-in code…", "info"), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		d, err := beginSignIn(ctx, base, DeviceName())
		cancel()
		return funcMsg(func(m *model) tea.Cmd {
			if err != nil {
				return tea.Batch(m.say(err.Error(), "error"), m.waysAgain(p, base, server))
			}
			return m.waitSignIn(d, p, base, server)
		})
	})
}

// waysAgain offers both ways again after a sign-in for a new server came
// to nothing, so an API key can still be used.
func (m *model) waysAgain(p provider.Preset, base, server string) tea.Cmd {
	if server != "" {
		return nil
	}
	return func() tea.Msg { return funcMsg(func(m *model) tea.Cmd { return m.kyroWays(p, base) }) }
}

// waitSignIn shows the code and the address in a box and waits for the
// user to confirm it. The box is a picker whose spinner turns while it is
// open: closing it (Esc) stops the wait.
func (m *model) waitSignIn(d *signin.Device, p provider.Preset, base, server string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	opened := openSignInPage(d.Page()) == nil
	frame, done := 0, false
	box := &picker{labelMax: 30, items: []pickItem{
		{"Open the page again", "in your browser", "open"},
		{"Stop", "stop waiting; nothing is saved", "stop"},
	}}
	box.title = m.signInTitle(d, opened, frame)
	box.onPick = func(it pickItem) tea.Cmd {
		if it.Value == "open" {
			m.pick = box
			if err := openSignInPage(d.Page()); err != nil {
				return m.say("Could not open the browser ("+err.Error()+"): open "+d.Page()+" yourself.", "warn")
			}
			return nil
		}
		cancel()
		return nil
	}
	m.pick = box
	var tick func() tea.Cmd
	tick = func() tea.Cmd {
		return signInTick(120*time.Millisecond, func(time.Time) tea.Msg {
			return funcMsg(func(m *model) tea.Cmd {
				if done {
					return nil
				}
				if m.pick != box { // closed: Esc stops the wait
					cancel()
					return nil
				}
				frame++
				box.title = m.signInTitle(d, opened, frame)
				return tick()
			})
		})
	}
	wait := func() tea.Msg {
		st, err := d.Wait(ctx)
		return funcMsg(func(m *model) tea.Cmd {
			done = true
			cancel()
			if m.pick == box {
				m.pick = nil
			}
			switch {
			case errors.Is(err, context.Canceled):
				return m.say("Sign-in stopped. Nothing was saved.", "info")
			case err != nil:
				return tea.Batch(m.say(err.Error(), "error"), m.waysAgain(p, base, server))
			}
			return m.signedIn(signin.Hold(st), p, base, server)
		})
	}
	return tea.Batch(tick(), wait)
}

// signInTitle is the box's text: the code and the address, what to do
// there, and the spinner.
func (m *model) signInTitle(d *signin.Device, opened bool, frame int) string {
	w := max(m.width-4, 36) - 4
	how := "Open the address in a browser, sign in to the console and enter the code."
	if opened {
		how = "The page is open in your browser: check the code matches, then confirm it."
	}
	left := time.Until(d.Expires).Round(time.Minute)
	wait := spinnerFrames[frame%len(spinnerFrames)] + " Waiting for you to confirm"
	if left >= time.Minute {
		wait += sDim.Render(fmt.Sprintf(" · the code works for %d min", int(left.Minutes())))
	}
	return "Sign in to your Kyro console\n\n" + codeBox(d, w) + "\n\n" + sDim.Render(how) + "\n\n" + sAccent.Render(wait)
}

// codeBox is the code and the address in a box, with the address that
// fills the code in when the console gives one, as wide as they need
// within width.
func codeBox(d *signin.Device, width int) string {
	rows := []string{
		sDim.Render("Code     ") + sAccent.Bold(true).Render(drawableLine(d.UserCode)),
		sDim.Render("Address  ") + drawableLine(d.URI),
	}
	if d.URIComplete != "" && d.URIComplete != d.URI {
		rows = append(rows, sDim.Render("Direct   ")+drawableLine(d.URIComplete))
	}
	inner := 0
	for _, r := range rows {
		inner = max(inner, lipgloss.Width(r))
	}
	return boxLook{border: cAccent, width: min(inner+4, max(width-2, 20)), padX: 2}.draw(strings.Join(rows, "\n"))
}

// signedIn reads who is signed in and the console's models with the new
// sign-in. A new server is then named and saved, as one with a key is; one
// set up already keeps the sign-in in place of its key.
func (m *model) signedIn(held *signin.Session, p provider.Preset, base, server string) tea.Cmd {
	kind := provider.KindFor(p.ID, base)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		c := provider.NewKind(kind, base, "")
		c.HTTP.Transport = held.Wrap(c.HTTP.Transport, base)
		models, err := c.Models(ctx)
		who, werr := held.Me(ctx, c.HTTP)
		return funcMsg(func(m *model) tea.Cmd {
			line := "Signed in as " + who.String()
			if werr != nil {
				line = "Signed in"
			}
			if err != nil {
				return tea.Batch(m.say(line+", but "+base+" did not list its models: "+err.Error(), "error"), discardSignIn(held))
			}
			if server != "" {
				return m.keepSignIn(held, server, line, models)
			}
			if len(models) == 0 {
				return tea.Batch(m.say(line+", but the console lists no models.", "warn"), discardSignIn(held))
			}
			name := p.ID
			m.input = &inputState{label: fmt.Sprintf("%s, %d model%s. Name this server", line, len(models), map[bool]string{true: "", false: "s"}[len(models) == 1]), text: name, onSubmit: func(n string) tea.Cmd {
				n = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(n), " ", "-"))
				if n == "" {
					n = name
				}
				if _, err := held.Keep(n); err != nil {
					return tea.Batch(m.say("Could not keep the sign-in: "+err.Error(), "error"), discardSignIn(held))
				}
				if old, ok := m.o.Settings.Provider(n); ok && old.KeyName != "" {
					config.DeleteKey(old.KeyName) // the sign-in replaces the key the name had
				}
				return tea.Batch(m.say(line+" on "+n+". The sign-in is kept in "+signin.Path(n)+config.OnlyYou(signin.Path(n))+".", "ok"), m.saveServer(base, "", n, models, p.ID, kind, ""),
					m.cloudRefresh(true)) // Kyro Cloud, with this sign-in
			}, onCancel: func() tea.Cmd { return discardSignIn(held) }}
			return nil
		})
	}
}

// keepSignIn saves a new sign-in as a server's set up already, in place of
// its key, and reconnects its model when it is the one in use. A session
// with no model connects the model saved for this server (a sign-in never
// swaps it for another, and never loads one: savedModel); with none saved
// that can be used, it takes the one the console runs now (signedInModel).
func (m *model) keepSignIn(held *signin.Session, server, line string, list []provider.ModelInfo) tea.Cmd {
	models := len(list)
	s := m.o.Settings
	p, ok := s.Provider(server)
	if !ok {
		return tea.Batch(m.say("No server named "+server+".", "warn"), discardSignIn(held))
	}
	if _, err := held.Keep(server); err != nil {
		return tea.Batch(m.say("Could not keep the sign-in: "+err.Error(), "error"), discardSignIn(held))
	}
	said := fmt.Sprintf("%s on %s · %d model%s.", line, server, models, map[bool]string{true: "", false: "s"}[models == 1])
	if p.KeyName != "" || p.KeyEnv != "" {
		said += " The sign-in replaces the API key it had."
		if p.KeyName != "" {
			config.DeleteKey(p.KeyName)
		}
		p.KeyName, p.KeyEnv = "", ""
		s.UpsertProvider(p)
	}
	asked := m.cloudRefresh(true) // Kyro Cloud, with this sign-in
	if !m.a.HasModel() {
		if !config.UsableModel(s) {
			return tea.Batch(m.save(), m.say(said, "ok"), m.signedInModel(server, list), asked)
		}
		if s.Model.Provider == server {
			return tea.Batch(m.save(), m.say(said, "ok"), m.savedModel(server, list), asked)
		}
	}
	return tea.Batch(m.save(), m.say(said, "ok"), m.reconnect(server), asked)
}

// savedModel connects the model the settings keep for server, with its row
// of those the server listed after a sign-in, as it is: one the console has
// not loaded stays unloaded until it is asked for. A model the server no
// longer lists is tried as a start would (Reconnect), which says why it
// cannot be used.
func (m *model) savedModel(server string, list []provider.ModelInfo) tea.Cmd {
	ref := m.o.Settings.Model
	for _, mi := range list {
		if mi.ID == ref.Model && m.o.UseModel != nil {
			use := m.o.UseModel
			return func() tea.Msg {
				mm, err := use(ModelChoice{Provider: server, Info: mi})
				return connectedMsg{m: mm, err: err}
			}
		}
	}
	if m.o.Reconnect == nil {
		return nil
	}
	re := m.o.Reconnect
	return func() tea.Msg {
		mm, err := re()
		return connectedMsg{m: mm, err: err}
	}
}

// signedInModel gives a session with no model the model the console at
// server runs now, of those it listed after a sign-in
// (provider.RunningModel); with none running it opens the picker that
// chooses one. A sign-in never loads a model.
func (m *model) signedInModel(server string, list []provider.ModelInfo) tea.Cmd {
	mi, ok := provider.RunningModel(list)
	if !ok || m.o.UseModel == nil {
		return m.chooseToStart()
	}
	use := m.o.UseModel
	return func() tea.Msg {
		mm, err := use(ModelChoice{Provider: server, Info: mi})
		return connectedMsg{m: mm, err: err}
	}
}

// reconnect connects the model in use again when it is on server, so its
// requests carry what the server uses now (a new sign-in, or a key in its
// place). A turn under way keeps its connection until it ends, and the
// model is connected again then.
func (m *model) reconnect(server string) tea.Cmd {
	if m.o.UseModel == nil || !m.a.HasModel() || m.a.Model().Provider != server {
		return nil
	}
	if m.running {
		m.reconnectAfter = server
		return nil
	}
	use, info := m.o.UseModel, m.a.Model().Info
	return func() tea.Msg {
		mm, err := use(ModelChoice{Provider: server, Info: info})
		return connectedMsg{m: mm, err: err}
	}
}

// WaitSignIn is the sign-in from the terminal, without the full screen
// (kyro login, kyro setup): the code and the address in a box, the page
// opened in the browser when Kyro can, and a spinner until the code is
// confirmed; Esc or ctrl+c stops it (ErrCancelled). Nothing is saved.
func WaitSignIn(d *signin.Device) (*signin.Stored, error) {
	prepareTerminal()
	width := 80
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		width = w
	}
	opened := openSignInPage(d.Page()) == nil
	fmt.Println(lipgloss.NewStyle().PaddingLeft(2).Render(codeBox(d, min(width-4, 100))))
	if opened {
		fmt.Println("  " + sDim.Render("The page is open in your browser: check the code matches, then confirm it."))
	} else {
		fmt.Println("  " + sDim.Render("Open the address in a browser, sign in to the console and enter the code."))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Println("  Waiting for you to confirm on the console…")
		return d.Wait(ctx)
	}
	w := &signInWaitModel{d: d, ctx: ctx, cancel: cancel}
	if _, err := tea.NewProgram(w).Run(); err != nil {
		return nil, err
	}
	if w.stopped {
		return nil, ErrCancelled
	}
	return w.st, w.err
}

// signInWaitModel is the terminal's spinner while a sign-in waits.
type signInWaitModel struct {
	d       *signin.Device
	ctx     context.Context
	cancel  context.CancelFunc
	frame   int
	st      *signin.Stored
	err     error
	stopped bool
	over    bool
}

type signInTickMsg struct{}

type signInDoneMsg struct {
	st  *signin.Stored
	err error
}

func (w *signInWaitModel) tick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return signInTickMsg{} })
}

func (w *signInWaitModel) Init() tea.Cmd {
	return tea.Batch(w.tick(), func() tea.Msg {
		st, err := w.d.Wait(w.ctx)
		return signInDoneMsg{st, err}
	})
}

func (w *signInWaitModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case signInTickMsg:
		w.frame++
		return w, w.tick()
	case signInDoneMsg:
		w.st, w.err, w.over = msg.st, msg.err, true
		return w, tea.Quit
	case tea.KeyMsg:
		switch msg.String() {
		case "esc", "ctrl+c", "q":
			w.stopped, w.over = true, true
			w.cancel()
			return w, tea.Quit
		}
	}
	return w, nil
}

func (w *signInWaitModel) View() string {
	if w.over {
		return ""
	}
	return "  " + sAccent.Render(spinnerFrames[w.frame%len(spinnerFrames)]+" Waiting for you to confirm on the console") + sDim.Render(" · esc to stop") + "\n"
}
