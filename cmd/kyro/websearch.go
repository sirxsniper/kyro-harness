package main

import (
	"net/http"
	"os"
	"strings"
	"sync"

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
//
// The console and the SearXNG are not fixed at start: the web client asks
// webRoute before a search, again once a minute has passed, so a sign-in
// made while Kyro runs (kyro login in another terminal, Kyro Desktop's
// sign-in step) is used without a restart, a console signed out of is
// dropped, and a SearXNG address set in Settings applies.
func webOptions(s *config.Settings) web.Options {
	o := web.Options{Route: webRoute(s)}
	if s != nil {
		o.ExaKey = config.GetKey(s.ExaKeyName, "EXA_API_KEY")
	} else {
		o.ExaKey = config.GetKey("", "EXA_API_KEY")
	}
	return o
}

// webRoute reads where searches go from the settings as they are saved now
// (what another terminal or Kyro Desktop changed included); when they
// cannot be read, the last route read stands, first the one from s. Each
// console keeps one HTTP client, so its connections and sign-in renewals
// are not made again each minute.
func webRoute(s *config.Settings) func() web.Route {
	var mu sync.Mutex
	clients := map[string]*http.Client{}
	build := func(s *config.Settings) web.Route {
		r := web.Route{SearxngURL: searxngURL(s)}
		if p, ok := webConsole(s); ok {
			key, _ := p.Key()
			id := strings.Join([]string{p.Name, p.BaseURL, key, map[bool]string{true: "signin", false: "key"}[usesSignIn(p)]}, "\x00")
			hc := clients[id]
			if hc == nil {
				c := clientFor(p, s)
				hc = &http.Client{Transport: c.HTTP.Transport}
				clients[id] = hc
			}
			r.ConsoleURL, r.ConsoleKey, r.ConsoleHTTP = p.BaseURL, key, hc
		}
		return r
	}
	last := build(s)
	return func() web.Route {
		mu.Lock()
		defer mu.Unlock()
		if fresh, err := config.Load(); err == nil {
			last = build(fresh)
		}
		return last
	}
}

// searxngURL is the SearXNG searches go to: KYRO_SEARXNG_URL, else the
// settings' searxng_url; "" for none.
func searxngURL(s *config.Settings) string {
	if u := strings.TrimSpace(os.Getenv("KYRO_SEARXNG_URL")); u != "" {
		return u
	}
	if s != nil {
		return strings.TrimSpace(s.SearxngURL)
	}
	return ""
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
