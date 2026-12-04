package agent

import "github.com/sirxsniper/kyro-harness/internal/provider"

// A server may offer switches for a model in its /models list (Kyro's
// console: filters and ultracode). The user's choice for each is kept per
// server (Config.Options) and sent with every request of the conversation
// and its helpers, but only to a model that offers the switch now; a bench
// run has no Options and gets the models' defaults.

// controlsOf is what m's server last listed of m's switches.
func controlsOf(m Model) map[string]provider.Control {
	if row, ok := m.Client.Listed(m.Info.ID); ok {
		return row.Controls
	}
	return m.Info.Controls
}

// toggles is what a request to m sends of the user's choices: each toggle
// m offers that the user changed for its server, by its field. A toggle that
// works only with thinking on (Ultracode) is left out while the level sent
// to m turns thinking off.
func (a *Agent) toggles(m Model) map[string]bool {
	if a.cfg.Options == nil {
		return nil
	}
	set := a.cfg.Options(m.Provider)
	if len(set) == 0 {
		return nil
	}
	controls := controlsOf(m)
	thinkingOff := provider.ThinkingOff(effortFor(a.Effort(), m.Info))
	var out map[string]bool
	for name, v := range set {
		c, ok := controls[name]
		if !ok || !c.Available || c.Type != provider.ControlToggle || c.NeedsThinking && thinkingOff {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[c.Field] = v
	}
	return out
}

// Toggle is a toggle the main model offers now, with its value on this
// session's server: the user's choice, else the model's default. ok is
// false when the model does not offer it.
func (a *Agent) Toggle(name string) (c provider.Control, on, ok bool) {
	if a == nil {
		return provider.Control{}, false, false
	}
	m := a.Model()
	if m.Client == nil {
		return provider.Control{}, false, false
	}
	c, ok = controlsOf(m)[name]
	if !ok || !c.Available || c.Type != provider.ControlToggle {
		return provider.Control{}, false, false
	}
	on = c.DefaultOn()
	if a.cfg.Options != nil {
		if v, set := a.cfg.Options(m.Provider)[name]; set {
			on = v
		}
	}
	return c, on, true
}
