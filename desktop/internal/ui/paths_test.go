package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// The portable build with a throwaway home (a test's): the home stays the
// throwaway one, the app is still the portable one, and its updater stays
// off, even with a test's release feed (only an installed app has one).
func TestPortableKeepsAThrowawayHome(t *testing.T) {
	was := product.Get()
	t.Cleanup(func() { product.Set(was) })
	oldForce := ForcePortable
	ForcePortable = true
	t.Cleanup(func() { ForcePortable = oldForce })
	home := t.TempDir()
	t.Setenv("KYRO_DESKTOP_HOME", home)
	t.Setenv("KYRO_DESKTOP_CORE", filepath.Join(home, "core.exe"))
	t.Setenv("KYRO_DESKTOP_UPDATE_FEED", "http://127.0.0.1:9/releases")

	p := NewPaths()
	if !p.Portable || !p.Isolated || p.Home != home {
		t.Fatalf("portable %v, isolated %v, home %s (want %s)", p.Portable, p.Isolated, p.Home, home)
	}
	if got := os.Getenv("KYRO_DESKTOP_HOME"); got != home {
		t.Fatalf("the home was moved to %s", got)
	}
	u := newUpdater(&Desktop{Paths: p})
	if !u.off || u.info.State != "off" || u.feed != "" {
		t.Fatalf("the portable app's updater: off %v, state %q, feed %q", u.off, u.info.State, u.feed)
	}
}
