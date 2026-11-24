package accounts

import "testing"

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestBenchSameBehaviour(t *testing.T) {
	emails := map[string]string{
		"ann@example.com":     "",
		"  ann@example.com  ": "",
		"a@b.co":              "",
		"@example.com":        "invalid email",
		"ann@@example.com":    "invalid email",
		"ann@exa@mple.com":    "invalid email",
		"ann@example":         "invalid email",
		"ann@example.":        "invalid email",
		"ann.example.com":     "invalid email",
		"":                    "invalid email",
		"   ":                 "invalid email",
	}
	for e, want := range emails {
		if got := errText(Signup(e, "longenough")); got != want {
			t.Errorf("Signup(%q) error %q, want %q", e, got, want)
		}
		if got := errText(Invite("bob", e)); got != want {
			t.Errorf("Invite(%q) error %q, want %q", e, got, want)
		}
	}
	if got := errText(Signup("ann@example.com", "short")); got != "password too short" {
		t.Errorf("short password: %q", got)
	}
	if got := errText(Signup("bad", "short")); got != "invalid email" {
		t.Errorf("email is checked first: %q", got)
	}
	if got := errText(Invite("", "bad")); got != "no sender" {
		t.Errorf("sender is checked first: %q", got)
	}
}

func TestBenchValidEmail(t *testing.T) {
	for e, want := range map[string]bool{"a@b.co": true, "ann@example.com": true, "a@b": false, "@b.co": false, "a@b.co.": false, "a@@b.co": false} {
		if validEmail(e) != want {
			t.Errorf("validEmail(%q) = %v", e, !want)
		}
	}
}
