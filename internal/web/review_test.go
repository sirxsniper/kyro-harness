package web

import (
	"strings"
	"testing"
	"time"
)

// SearXNG reads a bang, a language or a timeout anywhere in the query; none
// of them may reach it, so the pinned engines always hold.
func TestSearxngSyntaxTakenOff(t *testing.T) {
	for in, want := range map[string]string{
		"!mwmbl proxmox backup":                "mwmbl proxmox backup",
		"x !general y !!g :fr <3 ?z":           "x general y g fr 3 z",
		"!! ?":                                 "search",
		`c++ vs c# site:x.org -car "a b"`:      `c++ vs c# site:x.org -car "a b"`,
		`std::vector a\b`:                      `std::vector a\b`,
		"\\!bang":                              "bang",
		"what is <html> in a page":             "what is html> in a page",
		"  leading   spaces !also  collapsed ": "leading spaces also collapsed",
	} {
		if got := plainQuery(in); got != want {
			t.Errorf("plainQuery(%q) = %q, want %q", in, got, want)
		}
	}
	fs := &fakeSearxng{}
	c := New(Options{ExaURL: "http://127.0.0.1:1", SearxngURL: serve(t, fs)})
	if _, via, err := c.SearchSource(tctx(t), "!general proxmox :de backup", 5); err != nil || via != "searxng" {
		t.Fatalf("%s %v", via, err)
	}
	if q := fs.last(); q["q"] != "general proxmox de backup" || q["engines"] != "yahoo,mwmbl" {
		t.Fatalf("sent %v", q)
	}
}

// Words are read with accents folded, a filler word is a third of a hit,
// -term compares stems, and "news" is not "new".
func TestWordsFoldAndFillerWords(t *testing.T) {
	if got := strings.Join(words("Rețetă sarmale, Köln crêpes Straße"), " "); got != "reteta sarmale koln crepes strasse" {
		t.Fatalf("words: %q", got)
	}
	q := parseQuery("rețetă sarmale")
	if q.relevant(hit{searchResult: searchResult{Title: "Rețele de socializare", URL: "https://x.example/"}}, false) {
		t.Fatal(`"re" alone passed the gate`)
	}
	if !q.relevant(hit{searchResult: searchResult{Title: "Sarmale tradiționale. Reteta", URL: "https://x.example/"}}, false) {
		t.Fatal("the recipe did not pass")
	}
	q = parseQuery("how to set up wireguard on proxmox")
	for title, want := range map[string]bool{
		"Set up Stripe Tax": false, "Set up WireGuard on Ubuntu": false, "WireGuard on Proxmox LXC": true,
	} {
		if got := q.relevant(hit{searchResult: searchResult{Title: title, URL: "https://x.example/"}}, false); got != want {
			t.Errorf("%q: relevant %v, want %v", title, got, want)
		}
	}
	q = parseQuery("jaguar top speed -car -dealer.example")
	for u, title := range map[string]string{"https://x.example/": "Jaguar Cars, SUVs", "https://dealer.example/j": "Jaguar top speed"} {
		if q.allowed(hit{searchResult: searchResult{Title: title, URL: u}}) {
			t.Errorf("%s %q allowed", u, title)
		}
	}
	if !q.allowed(hit{searchResult: searchResult{Title: "Jaguar top speed in the wild", URL: "https://zoo.example/"}}) {
		t.Error("the wild jaguar left out")
	}
	if stem("news") != "news" || stem("speed") != stem("speeds") || stem("notes") != "note" {
		t.Errorf("stems: %s %s %s %s", stem("news"), stem("speed"), stem("speeds"), stem("notes"))
	}
}

// An empty answer from the console is no answer: the SearXNG set up here,
// then the user's own Exa, are asked, and the note says why.
func TestAnEmptyConsoleAnswerGoesOn(t *testing.T) {
	empty := &fakeConsole{results: 0}
	fs := &fakeSearxng{}
	c := New(Options{ExaURL: "http://127.0.0.1:1", ConsoleURL: serve(t, empty) + "/v1", SearxngURL: serve(t, fs)})
	out, via, err := c.SearchSource(tctx(t), "golang context timeout", 5)
	if err != nil || via != "searxng" || !strings.HasPrefix(out, "Note: the Kyro console found nothing; answered by SearXNG.\n\n1. ") {
		t.Fatalf("%s %v\n%s", via, err, out)
	}
	fe := &fakeExa{searchText: exaSearchText}
	gave := &fakeConsole{results: 0, fallback: "SearXNG found nothing relevant"}
	c = New(Options{ExaURL: serve(t, fe), ConsoleURL: serve(t, gave) + "/v1"})
	out, via, err = c.SearchSource(tctx(t), "go release notes", 3)
	if err != nil || via != "exa" || !strings.HasPrefix(out, "Note: the Kyro console found nothing (SearXNG found nothing relevant); answered by Exa.\n\n") {
		t.Fatalf("%s %v\n%s", via, err, out)
	}
}

// A cached answer the console got from Exa as its fallback still says so
// to the model.
func TestACachedExaFallbackKeepsItsNote(t *testing.T) {
	fc := &fakeConsole{results: 2, provider: "exa", fallback: "SearXNG could not be reached"}
	c := New(Options{ExaURL: "http://127.0.0.1:1", ConsoleURL: serve(t, fc) + "/v1"})
	want := "Note: on the Kyro console, SearXNG could not be reached; answered by Exa.\n\n1. Console result 0"
	for i := 0; i < 2; i++ {
		out, via, err := c.SearchSource(tctx(t), "proxmox backup server", 5)
		if err != nil || !strings.HasPrefix(out, want) {
			t.Fatalf("round %d: %s %v\n%s", i, via, err, out)
		}
		if i == 1 && via != "cache: console:exa:fallback" {
			t.Fatalf("not from the cache: %s", via)
		}
	}
	if fc.calls() != 1 {
		t.Fatalf("console asked %d times", fc.calls())
	}
	// an entry put without a note has none
	var sc searchCache
	now := time.Now()
	sc.put("k", []searchResult{{Title: "a", URL: "https://a.example/"}}, "searxng", 20, time.Hour, now)
	if e, ok := sc.get("k", 1, now); !ok || e.note != "" {
		t.Fatalf("%+v %v", e, ok)
	}
}
