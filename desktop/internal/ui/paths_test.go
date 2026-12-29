package ui

import (
	"os"
	"path/filepath"
	"strings"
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

// A test's user folder ($KYRO_DESKTOP_TOOL_PROFILE) is taken only with a
// throwaway home, and only the core's program that answers Settings gets it
// (USERPROFILE and HOME, last, so they win): a session core keeps the real
// one (Chromium's debugging port needs it), and so does the real app,
// whatever is set.
func TestToolProfileOnlyForTheToolWithAThrowawayHome(t *testing.T) {
	was := product.Get()
	t.Cleanup(func() { product.Set(was) })
	home, profile := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_DESKTOP_CORE", filepath.Join(home, "core.exe"))
	t.Setenv("KYRO_DESKTOP_TOOL_PROFILE", profile)
	last := func(env []string, key string) string {
		v := ""
		for _, kv := range env {
			if k, val, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, key) {
				v = val
			}
		}
		return v
	}
	real := os.Getenv("USERPROFILE")

	t.Setenv("KYRO_DESKTOP_HOME", home)
	p := NewPaths()
	d := &Desktop{Paths: p, prefs: LoadPrefs(p.Own)}
	tool := d.toolEnv()
	if p.ToolProfile != profile || last(tool, "USERPROFILE") != profile || last(tool, "HOME") != profile {
		t.Fatalf("the tool: profile %q, USERPROFILE %q, HOME %q", p.ToolProfile, last(tool, "USERPROFILE"), last(tool, "HOME"))
	}
	if got := last(d.coreEnv(), "USERPROFILE"); got != real {
		t.Fatalf("a session core's USERPROFILE is %q, not the real %q", got, real)
	}

	os.Unsetenv("KYRO_DESKTOP_HOME")
	if p := NewPaths(); p.ToolProfile != "" {
		t.Fatalf("the real app took a profile: %q", p.ToolProfile)
	}
	t.Setenv("KYRO_DESKTOP_HOME", home)
	t.Setenv("KYRO_DESKTOP_TOOL_PROFILE", "relative/folder")
	if p := NewPaths(); p.ToolProfile != "" {
		t.Fatalf("a relative profile was taken: %q", p.ToolProfile)
	}
}
