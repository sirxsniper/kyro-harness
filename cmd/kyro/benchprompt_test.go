package main

import (
	"regexp"
	"strings"
	"testing"
)

// kyro bench speed sends a session's system prompt: the same bytes every
// time, with no date in it.
func TestBenchPromptsBuild(t *testing.T) {
	p := speedSystem()
	if p != speedSystem() || regexp.MustCompile(`[A-Z][a-z]+day \d{1,2} [A-Z][a-z]+ \d{4}`).MatchString(p) || !strings.Contains(p, "\n# Memory\n") {
		t.Fatalf("bench speed's prompt:\n%.600s", p)
	}
}
