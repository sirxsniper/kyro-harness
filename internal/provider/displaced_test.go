package provider

import (
	"context"
	"testing"
)

// A conversation is displaced once another one called the server since its
// own last call, until it calls again.
func TestDisplacedAfterAnotherConversation(t *testing.T) {
	g := newGate(t)
	c := &Client{BaseURL: t.Name()}
	if c.Displaced("main") {
		t.Fatal("nothing has run yet")
	}
	rel, _ := g.acquire(context.Background(), "main", "main", true, nil)
	rel(4000, 0)
	g.done("main")
	if c.Displaced("main") {
		t.Fatal("its own call keeps its cache")
	}
	rel, _ = g.acquire(context.Background(), "builder-1", "builder", false, nil)
	rel(6000, 2500)
	g.done("builder-1")
	if !c.Displaced("main") || c.Displaced("builder-1") {
		t.Fatalf("after the builder: main %v, builder %v", c.Displaced("main"), c.Displaced("builder-1"))
	}
	rel, _ = g.acquire(context.Background(), "main", "main", true, nil)
	rel(4200, 2500)
	if c.Displaced("main") {
		t.Fatal("its call since has its cache again")
	}
}

// A server seen keeping several caches displaces no one.
func TestNotDisplacedOnAServerKeepingSeveralCaches(t *testing.T) {
	g := newGate(t)
	c := &Client{BaseURL: t.Name()}
	for _, step := range []struct {
		conv           string
		prompt, cached int
	}{{"A", 8000, 0}, {"B", 6000, 0}, {"A", 8200, 7900}, {"B", 6100, 5900}} {
		rel, _ := g.acquire(context.Background(), step.conv, step.conv, true, nil)
		rel(step.prompt, step.cached)
		g.done(step.conv)
	}
	if !c.SideBySide() {
		t.Fatal("the server keeps several caches")
	}
	if c.Displaced("A") {
		t.Fatal("A keeps its cache while B runs")
	}
}
