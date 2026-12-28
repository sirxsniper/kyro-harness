package tools

import (
	"context"
	"strings"
	"testing"
)

type insTool string

func (n insTool) Name() string                                               { return string(n) }
func (n insTool) Description() string                                        { return "" }
func (n insTool) Schema() map[string]any                                     { return map[string]any{"type": "object"} }
func (n insTool) Run(ctx context.Context, env *Env, a map[string]any) Result { return Result{} }

func insOrder(r *Registry) string {
	var names []string
	for _, t := range r.All() {
		names = append(names, t.Name())
	}
	return strings.Join(names, " ")
}

// Tools taken out and put back after the one they followed are where they
// were; one already there is replaced in its place.
func TestRegistryInsert(t *testing.T) {
	r := NewRegistry(insTool("a"), insTool("b"), insTool("x"), insTool("y"), insTool("c"))
	r.Remove("x", "y")
	r.Add(insTool("mcp"))
	r.Insert("b", insTool("x"), insTool("y"))
	if got := insOrder(r); got != "a b x y c mcp" {
		t.Fatalf("got %s", got)
	}
	r.Insert("b", insTool("y"), insTool("x")) // both there: replaced in place
	if got := insOrder(r); got != "a b x y c mcp" {
		t.Fatalf("replaced: %s", got)
	}
	r.Insert("gone", insTool("z"))
	if got := insOrder(r); got != "a b x y c mcp z" {
		t.Fatalf("no anchor: %s", got)
	}
	if _, ok := r.Get("z"); !ok {
		t.Fatal("z not found")
	}
}
