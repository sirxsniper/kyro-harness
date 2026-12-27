package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// Prefs are the window's own settings (Home\desktop\prefs.json): its place
// and size, the theme. The engine's settings are the engine's
// (settings.json, changed through /settings like in the terminal).
type Prefs struct {
	mu   sync.Mutex
	path string
	v    api.Prefs
	save *time.Timer
}

// LoadPrefs reads prefs.json; a missing or broken file gives the defaults.
func LoadPrefs(dir string) *Prefs {
	p := &Prefs{path: filepath.Join(dir, "prefs.json"), v: api.DefaultPrefs()}
	if b, err := os.ReadFile(p.path); err == nil {
		v := api.DefaultPrefs()
		if json.Unmarshal(b, &v) == nil {
			p.v = v
		}
	}
	p.v.Normalise()
	return p
}

// Get is a copy of the prefs.
func (p *Prefs) Get() api.Prefs {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.v
}

// Change applies f and saves soon after (changes in a burst, a window being
// dragged, are written once).
func (p *Prefs) Change(f func(v *api.Prefs)) api.Prefs {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(&p.v)
	p.v.Normalise()
	if p.save != nil {
		p.save.Stop()
	}
	p.save = time.AfterFunc(400*time.Millisecond, p.Flush)
	return p.v
}

// Flush writes the prefs now.
func (p *Prefs) Flush() {
	p.mu.Lock()
	b, err := json.MarshalIndent(p.v, "", "  ")
	p.mu.Unlock()
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(p.path), 0o700)
	tmp := p.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		if os.Rename(tmp, p.path) != nil {
			os.Remove(tmp)
		}
	}
}
