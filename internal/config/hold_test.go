package config

import (
	"os"
	"testing"
)

// A held version turns Updates off only for one that knows no hold, and
// gives back what it was, unless it was chosen anew since.
func TestHoldVersion(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	updates := func(set ...string) string {
		t.Helper()
		s, err := Load()
		if err == nil && len(set) > 0 {
			s.Updates = set[0]
			err = s.Save()
		}
		if err != nil {
			t.Fatal(err)
		}
		return s.Updates
	}
	hold := func(v string, off bool, want string) {
		t.Helper()
		if err := HoldVersion(v, off); err != nil || HeldVersion() != v || updates() != want {
			t.Fatalf("%v; held %q, Updates %q, want %q", err, HeldVersion(), updates(), want)
		}
	}
	end := func(want string) {
		t.Helper()
		if err := EndHold(); err != nil || HeldVersion() != "" || updates() != want {
			t.Fatalf("%v; held %q, Updates %q, want %q", err, HeldVersion(), updates(), want)
		}
	}

	// Before the first set-up no settings are made.
	if err := HoldVersion("v0.1.72", true); err != nil || HeldVersion() != "v0.1.72" || Exists() {
		t.Fatalf("no settings yet: %v, held %q, settings %v", err, HeldVersion(), Exists())
	}
	if err := EndHold(); err != nil || HeldVersion() != "" || Exists() {
		t.Fatalf("no settings yet, ended: %v, held %q, settings %v", err, HeldVersion(), Exists())
	}

	updates("auto")
	hold("v0.1.80", false, "auto")
	end("auto")
	hold("v0.1.72", true, "off")
	hold("v0.1.80", false, "off") // from one to the next: what it was is still known
	hold("v0.1.72", true, "off")
	end("auto")
	end("auto") // nothing held: nothing to do

	hold("v0.1.72", true, "off")
	updates("notify") // chosen meanwhile
	end("notify")
	updates("off")
	hold("v0.1.72", true, "off")
	end("off")

	os.WriteFile(holdFile(), []byte("{cut"), 0o600)
	if v := HeldVersion(); v != "" {
		t.Fatalf("a broken file holds %q", v)
	}
	end("off")
}
