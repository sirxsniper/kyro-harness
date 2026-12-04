package tools

import (
	"strings"
	"testing"
)

// Hide writes every key, token and password as [hidden] and keeps none of
// them; ordinary words stay.
func TestHideWritesSecretsAsHidden(t *testing.T) {
	in := "token ghp_abcdefghijklmnopqrstuvwxyz0123456789, password: Hunter2!go, and the password field stays"
	got := Hide(in)
	if strings.Contains(got, "ghp_") || strings.Contains(got, "Hunter2") || strings.Count(got, Hidden) != 2 {
		t.Fatalf("Hide gave %q", got)
	}
	if !strings.HasSuffix(got, "and the password field stays") {
		t.Fatalf("ordinary words changed: %q", got)
	}
	if Hide("nothing secret here") != "nothing secret here" {
		t.Fatal("text with no secret changed")
	}
}
