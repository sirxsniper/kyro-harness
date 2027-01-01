package main

import (
	"net/http"
	"os"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// webOptions is where the agent's web search goes, in order: the Kyro
// console Kyro is signed in to (or set up with a key), whose free,
// SearXNG-first search works off the local network too; then the SearXNG
// that KYRO_SEARXNG_URL or the settings' searxng_url name; then Exa, with
// the user's key when one is set, else its free keyless access. No Exa key
// is needed for search to work.
func webOptions(s *config.Settings) web.Options {
	o := web.Options{ExaKey: config.GetKey(s.ExaKeyName, "EXA_API_KEY")}
	o.SearxngURL = strings.TrimSpace(os.Getenv("KYRO_SEARXNG_URL"))
	if o.SearxngURL == "" && s != nil {
		o.SearxngURL = strings.TrimSpace(s.SearxngURL)
	}
	if p, ok := webConsole(s); ok {
		c := clientFor(p, s)
		o.ConsoleURL, o.ConsoleKey = p.BaseURL, c.APIKey
		o.ConsoleHTTP = &http.Client{Transport: c.HTTP.Transport}
	}
	return o
}

// webConsole is the Kyro console searches go through: the first one signed
// in with a Kyro account, else the first set up with a key that is there.
func webConsole(s *config.Settings) (config.Provider, bool) {
	if s == nil {
		return config.Provider{}, false
	}
	var keyed []config.Provider
	for _, p := range s.Providers {
		if p.Preset != kyroPreset || p.Kind == provider.KindAnthropic {
			continue
		}
		if usesSignIn(p) {
			if signin.SignedIn(p.Name) {
				return p, true
			}
			continue
		}
		if k, _ := p.Key(); k != "" {
			keyed = append(keyed, p)
		}
	}
	if len(keyed) > 0 {
		return keyed[0], true
	}
	return config.Provider{}, false
}
