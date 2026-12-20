package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Loading a model on the console from /model. A server whose model list
// says which model is loaded loads another in place of it when a request
// names it, so a request never does (see provider/loaded.go). Choosing a
// model that is not loaded in /model asks first, in a box that says what it
// costs; yes asks the console to load it, its progress on the working line,
// and once it is loaded Kyro uses it and reads the list again. Esc stops
// waiting. Only the console's owner may load models: anyone else is told
// so, in the console's words, as is a load it refuses.

// modelLoad is a load under way.
type modelLoad struct {
	id   int
	c    ModelChoice
	line string // the console's latest progress, for the working line
}

// confirmLoad asks whether to load c, which its server says is not loaded,
// in place of the one that is.
func (m *model) confirmLoad(c ModelChoice, choices []ModelChoice) tea.Cmd {
	var loaded []string
	for _, o := range choices {
		if o.Provider == c.Provider && o.Info.LoadReported && o.Info.Loaded {
			loaded = append(loaded, o.Info.Shown())
		}
	}
	name := c.Info.Shown()
	title := "Load " + name + " on the console? It takes about a minute"
	switch len(loaded) {
	case 0:
		title += "."
	case 1:
		title += ", and " + loaded[0] + " stops."
	default:
		title += ", and " + strings.Join(loaded, ", ") + " stop."
	}
	m.pick = &picker{title: title, items: []pickItem{
		{Label: "Yes, load " + name, Value: true},
		{Label: "No", Value: false},
	}, onPick: func(it pickItem) tea.Cmd {
		if !it.Value.(bool) {
			return m.afterSettingsPick(nil)
		}
		m.fromSettings = false // the load runs in the conversation
		return m.startLoad(c)
	}}
	return nil
}

// startLoad asks the console to load c, in the background.
func (m *model) startLoad(c ModelChoice) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	if m.o.LoadModel == nil {
		return m.say(notLoadedLine(c, nil), "warn")
	}
	m.running = true
	m.stopping = false
	m.started = time.Now()
	m.turnStart = time.Now()
	m.turnID++
	id := m.turnID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.loading = &modelLoad{id: id, c: c, line: "Loading " + c.Info.Shown() + " on the console"}
	load, b := m.o.LoadModel, m.bridge
	post := func(msg tea.Msg) bool {
		if b == nil {
			return false
		}
		b.send(msg)
		return true
	}
	return tea.Batch(m.startTick(), func() tea.Msg {
		err := load(ctx, c, func(text string) {
			post(funcMsg(func(m *model) tea.Cmd {
				if l := m.loading; l != nil && l.id == id {
					l.line = text
				}
				return nil
			}))
		})
		done := funcMsg(func(m *model) tea.Cmd { return m.loadDone(id, err) })
		if b == nil {
			return done
		}
		b.q <- done // behind the progress the load sent
		return nil
	})
}

// loadDone uses the model once the console has loaded it, or says in one
// line why it did not.
func (m *model) loadDone(id int, err error) tea.Cmd {
	l := m.loading
	if l == nil || l.id != id {
		return nil // stopped waiting already
	}
	m.loading = nil
	m.endRun()
	m.lastActive = time.Now()
	if err != nil {
		var le *provider.LoadError
		line := err.Error()
		if !errors.As(err, &le) {
			line = "Could not load " + l.c.Info.Shown() + ": " + line
		}
		return tea.Batch(m.say(line, "warn"), m.afterLoad())
	}
	name := l.c.Info.Shown()
	mm, uerr := m.o.UseModel(l.c) // reads the list again, which now shows it loaded
	if uerr != nil {
		return tea.Batch(m.say(name+" is loaded on the console, but Kyro cannot use it: "+uerr.Error(), "error"), m.afterLoad())
	}
	m.a.SetModel(mm)
	m.stats = m.a.Stats()
	m.statusAt = time.Time{}
	return tea.Sequence(m.say(name+" is loaded on the console.", "ok"),
		tea.Batch(m.say("Model: "+m.modelSaid(ModelChoice{Provider: l.c.Provider, Info: mm.Info, Console: l.c.Console, Member: l.c.Member}, nil), "ok"), m.weekRefresh(true), m.afterLoad(), m.rcModelsRefresh()))
}

// stopLoad is Esc while the console loads: Kyro stops waiting.
func (m *model) stopLoad() tea.Cmd {
	l := m.loading
	m.loading = nil
	if m.cancel != nil {
		m.cancel()
	}
	m.endRun()
	m.lastActive = time.Now()
	return tea.Batch(m.say("Stopped waiting for "+l.c.Info.Shown()+". The console may still load it; /model shows which model is loaded.", "warn"), m.afterLoad())
}

// afterLoad starts what was sent while the console loaded, or waits for the
// next message.
func (m *model) afterLoad() tea.Cmd {
	if next := m.takeQueued(); next != "" {
		return m.startTurn(next)
	}
	return m.armIdle()
}
