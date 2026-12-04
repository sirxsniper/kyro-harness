package tools

import (
	"strings"
	"testing"
)

// A project check that already fails on the last commit is the user's to
// decide on: the build hints say to ask, since a project check cannot be
// left out of verify.
func TestBuildHintsAskAboutChecksFailingOnTheLastCommit(t *testing.T) {
	tail := " If a project check fails on the last commit too (try_checks where head), ask the user (ask_user) whether to fix it in this work: a project check cannot be left out of verify."
	for name, h := range map[string]string{"build": phaseHint["build"], "delegated build": delegatedHint["build"]} {
		if !strings.HasSuffix(h, tail) {
			t.Fatalf("%s: %s", name, h)
		}
	}
}

// A change the user asks for while a step agent works is passed to it,
// not by stopping it and starting it again.
func TestHandOffPassesChangesToTheRunningAgent(t *testing.T) {
	want := "a change the user asks for goes to it (jobs tell with its number and the change: it reads it at its next step; stop and restart it only when its work so far is of no use) or to the fix step."
	if !strings.Contains(handOff, want) || strings.Contains(handOff, "stop it with jobs stop and start it again") {
		t.Fatalf("%s", handOff)
	}
	for _, p := range []string{"build", "review", "critique", "fix"} {
		if !strings.Contains(delegatedHint[p], want) {
			t.Fatalf("%s: %s", p, delegatedHint[p])
		}
	}
}

// No hint, description or schema text of the workflow has a long dash.
func TestWorkflowTextsHaveNoLongDashes(t *testing.T) {
	texts := []string{WorkflowTool{}.Description(), handOff, noCheckLine}
	for _, m := range []map[string]string{phaseHint, delegatedHint, soloHint} {
		for _, h := range m {
			texts = append(texts, h)
		}
	}
	for _, p := range (WorkflowTool{}).Schema()["properties"].(map[string]any) {
		if d, ok := p.(map[string]any)["description"].(string); ok {
			texts = append(texts, d)
		}
	}
	for _, s := range texts {
		if strings.ContainsAny(s, "—–") {
			t.Errorf("a long dash in: %s", s)
		}
	}
}

// Once a plan is approved, the model decides from it: ask_user says to check
// the request, the plan and the code first, and build and fix say to ask
// only if the work cannot go on.
func TestApprovedPlanDecidesBeforeAsking(t *testing.T) {
	d := AskUser{}.Description()
	if !strings.Contains(d, " First check the request, plan and code: once a plan is approved, decide from it and ask only when the work cannot go on without the user.") ||
		!strings.HasSuffix(d, " In Bypass you decide in their place, unless their latest message asks to be asked: give decision and why with the question, and Kyro shows them to the user.") {
		t.Fatalf("ask_user: %s", d)
	}
	for name, h := range map[string]string{"build": phaseHint["build"], "delegated build": delegatedHint["build"], "fix": phaseHint["fix"], "delegated fix": delegatedHint["fix"]} {
		if strings.Count(h, "Decide from the approved plan; ask only if the work cannot go on.") != 1 || strings.Contains(h, "  ") {
			t.Errorf("%s: %s", name, h)
		}
	}
}
