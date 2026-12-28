package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// kyro login [<server>] signs in to a Kyro console with the user's Kyro
// account, and kyro logout [<server>] signs out of it; neither opens the
// full screen. With no server named, they work on the one Kyro console set
// up; kyro login with none set up asks for the console's address and adds
// it.

// kyroServers are the servers set up on the Kyro console preset.
func kyroServers(s *config.Settings) []config.Provider {
	var out []config.Provider
	for _, p := range s.Providers {
		if p.Preset == kyroPreset {
			out = append(out, p)
		}
	}
	return out
}

func names(ps []config.Provider) string {
	var n []string
	for _, p := range ps {
		n = append(n, p.Name)
	}
	return strings.Join(n, ", ")
}

// loginServer is the server kyro login signs in to: the one named, else the
// one Kyro console; found is false when none is set up and one is to be
// added.
func loginServer(s *config.Settings, args []string) (p config.Provider, found bool, err error) {
	if len(args) > 0 {
		name := strings.TrimSpace(args[0])
		p, ok := s.Provider(name)
		switch {
		case !ok:
			return p, false, fmt.Errorf("no server named %q; kyro login with no name signs in to your Kyro console", name)
		case p.Preset != kyroPreset:
			return p, false, fmt.Errorf("%s is not a Kyro console: kyro login signs in to a Kyro console only", name)
		}
		return p, true, nil
	}
	switch list := kyroServers(s); len(list) {
	case 0:
		return config.Provider{}, false, nil
	case 1:
		return list[0], true, nil
	default:
		return config.Provider{}, false, fmt.Errorf("there are several Kyro consoles: name one, as in kyro login %s (%s)", list[0].Name, names(list))
	}
}

// freeName is name, or name with a number after it when a server has it.
func freeName(s *config.Settings, name string) string {
	if _, taken := s.Provider(name); !taken {
		return name
	}
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s-%d", name, i)
		if _, taken := s.Provider(n); !taken {
			return n
		}
	}
}

// signInTerminal signs in to the Kyro console at base from the terminal
// (tui.WaitSignIn). The sign-in is held in memory until the caller keeps
// it as a server's.
func signInTerminal(base string) (*signin.Session, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	d, err := signin.Begin(ctx, base, tui.DeviceName())
	cancel()
	if err != nil {
		return nil, err
	}
	st, err := tui.WaitSignIn(d)
	if err != nil {
		return nil, err
	}
	return signin.Hold(st), nil
}

// discard signs out a new sign-in Kyro does not keep, so the console does
// not list a device that is never used.
func discard(held *signin.Session) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	held.SignOut(ctx)
}

// signedInModels reads who is signed in and the console's models with a
// sign-in, as a server's client would.
func signedInModels(held *signin.Session, base string) ([]provider.ModelInfo, signin.Account, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	c := provider.New(base, "")
	c.HTTP.Transport = held.Wrap(c.HTTP.Transport, base)
	models, err := c.Models(ctx)
	who, _ := held.Me(ctx, c.HTTP)
	return models, who, err
}

// loginModel chooses the model after a sign-in to server, whose list is
// models, when the saved one is not usable (none, or on a server that is
// gone): the model the console has loaded now, never another, which the
// first message would load. It gives the line that says what was chosen
// ("" when the saved model stays). The settings are saved by the caller.
func loginModel(s *config.Settings, server string, models []provider.ModelInfo) string {
	if config.UsableModel(s) {
		return ""
	}
	m, ok := provider.RunningModel(models)
	if !ok {
		return "No model is loaded on the console now. Kyro asks which to use when it starts."
	}
	s.Model = config.ModelRef{Provider: server, Model: m.ID}
	if m.LoadReported {
		return "Model: " + m.Shown() + ", loaded on the console."
	}
	return "Model: " + m.Shown() + "."
}

func runLogin(args []string) error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	p, found, err := loginServer(s, args)
	if err != nil {
		return err
	}
	if !found {
		typed, err := tui.Input("Address of your Kyro console (as its Connect page shows it)", "")
		if err != nil {
			return err
		}
		base := provider.NormaliseAddress(typed, 0)
		if u, e := url.Parse(base); base == "" || e != nil || u.Host == "" {
			return errors.New("that does not look like an address, for example https://kyro.example.com/v1")
		}
		p = config.Provider{Name: freeName(s, kyroPreset), Kind: provider.KindOpenAI, BaseURL: base, Preset: kyroPreset}
	}
	tui.Say("title", "Sign in to your Kyro console at "+signin.Console(p.BaseURL))
	held, err := signInTerminal(p.BaseURL)
	if errors.Is(err, tui.ErrCancelled) {
		tui.Say("dim", "Sign-in stopped. Nothing was saved.")
		return tui.ErrCancelled
	}
	if err != nil {
		return err
	}
	models, who, err := signedInModels(held, p.BaseURL)
	if err != nil {
		discard(held)
		return fmt.Errorf("signed in, but %s did not list its models: %w", p.BaseURL, err)
	}
	if _, err := held.Keep(p.Name); err != nil {
		discard(held)
		return fmt.Errorf("could not keep the sign-in: %w", err)
	}
	replaced := p.KeyName != "" || p.KeyEnv != ""
	if p.KeyName != "" {
		config.DeleteKey(p.KeyName)
	}
	p.KeyName, p.KeyEnv = "", ""
	s.UpsertProvider(p)
	modelLine := loginModel(s, p.Name, models)
	if err := s.Save(); err != nil {
		return err
	}
	tui.Say("ok", fmt.Sprintf("Signed in as %s on %s · %d model%s.", who, p.Name, len(models), map[bool]string{true: "", false: "s"}[len(models) == 1]))
	if replaced {
		tui.Say("dim", "The sign-in replaces the API key "+p.Name+" had.")
	}
	if modelLine != "" {
		tui.Say("dim", modelLine)
	}
	tui.Say("dim", "The sign-in is kept in "+signin.Path(p.Name)+config.OnlyYou(signin.Path(p.Name))+". kyro logout ends it.")
	if line := cloudSignedIn(s); line != "" {
		tui.Say("ok", line)
	}
	return nil
}

// cloudOnLine is what a sign-in says when Kyro Cloud is on for the account.
const cloudOnLine = "Kyro Cloud is on for this account: Sparky is in /model, and Kyro can make pictures and songs."

// cloudSignedIn asks the console about Kyro Cloud after a sign-in (and
// keeps its answer for the next start): the line to say when it is on.
func cloudSignedIn(s *config.Settings) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if c := cloudService(ctx, s, ""); c.st.On || c.st.Code == "tools_off" {
		return cloudOnLine
	}
	return ""
}

func runLogout(args []string) error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	name := ""
	if len(args) > 0 {
		name = strings.TrimSpace(args[0])
		if _, ok := s.Provider(name); !ok && !signin.SignedIn(name) {
			return fmt.Errorf("no server named %q", name)
		}
	} else {
		var in []config.Provider
		for _, p := range kyroServers(s) {
			if signin.SignedIn(p.Name) {
				in = append(in, p)
			}
		}
		switch len(in) {
		case 0:
			tui.Say("dim", "No Kyro console is signed in on this computer.")
			return nil
		case 1:
			name = in[0].Name
		default:
			return fmt.Errorf("several Kyro consoles are signed in: name one, as in kyro logout %s (%s)", in[0].Name, names(in))
		}
	}
	if !signin.SignedIn(name) {
		tui.Say("dim", name+" is not signed in on this computer.")
		return nil
	}
	// Background sessions on this console say bye while the sign-in still
	// works.
	if line := stopBackground(name, "kyro logout"); line != "" {
		tui.Say("dim", line)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	defer forgetCloud(name) // what Kyro Cloud said for that sign-in
	if err := signin.For(name).SignOut(ctx); err != nil {
		var de *signin.DeleteError
		if errors.As(err, &de) {
			tui.Say("warn", "Signed out of "+name+" on the console. "+err.Error())
			return nil
		}
		tui.Say("warn", "Signed out of "+name+" on this computer; the console could not be told ("+err.Error()+"). Sign the device out on the console too.")
		return nil
	}
	tui.Say("ok", "Signed out of "+name+". kyro login signs in again.")
	return nil
}

// stopBackground asks the background sessions to stop and waits for them:
// those on server's console, or all with server "". It says what it ended
// ("" for none).
func stopBackground(server, by string) string {
	sessions, _ := bg.Clean()
	var targets []bg.Target
	var ids []string
	for _, e := range sessions {
		if server != "" && (e.Remote == nil || e.Remote.Server != server) {
			continue
		}
		if t, err := provedTarget(e); err == nil {
			targets = append(targets, t)
			ids = append(ids, e.ID)
		}
	}
	if len(targets) == 0 {
		return ""
	}
	res := bg.Stop(targets, bg.StopOptions{Timeout: 10 * time.Second, By: by})
	var left []bg.Proc
	for _, r := range res {
		left = append(left, r.Children...)
	}
	what := "Signing out ends"
	if server == "" {
		what = "Removing Kyro Code ends"
	}
	it := "it says"
	if len(ids) > 1 {
		it = "they say"
	}
	said := fmt.Sprintf("%s %s (%s); %s bye to the console first.", what, plural(len(ids), "background session"), strings.Join(ids, ", "), it)
	if len(left) > 0 {
		said += " " + childrenLine("they", left)
	}
	return said
}
