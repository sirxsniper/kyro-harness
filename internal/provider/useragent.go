package provider

import (
	"runtime"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// userAgent is the User-Agent of every request Kyro's own client sends (the
// Anthropic SDK sends its own). Kyro's console labels requests by it. It
// names the app the engine runs in (product): made again when the app is
// set, which Kyro Desktop's session core does first thing.
var userAgent = UserAgent(version.Version, runtime.GOOS)

func init() {
	product.OnSet(func() { userAgent = UserAgent(version.Version, runtime.GOOS) })
}

// otherApps are words a console reads as another app's requests: a
// User-Agent holding any of them, in any case, is labelled as that app.
var otherApps = []string{"claude-cli", "claude-code", "opencode", "codex"}

// UserAgent is "kyro-harness/<version> (<system>)" (Kyro Desktop's:
// "kyro-desktop/<version> (<system>)") for a build version and
// a GOOS: the version without its leading v, the system by its usual name
// (macOS, Windows, Linux). It never holds another app's name: a version
// that would add one is left out.
func UserAgent(ver, goos string) string {
	sys := systemName(goos)
	v := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '+', r == '_':
			return r
		}
		return -1
	}, strings.TrimPrefix(strings.TrimSpace(ver), "v"))
	if v == "" {
		v = "dev"
	}
	word := product.Get().Agent
	if word == "" {
		word = "kyro-harness"
	}
	for _, ua := range []string{word + "/" + v + " (" + sys + ")", word + " (" + sys + ")"} {
		if !namesOtherApp(ua) {
			return ua
		}
	}
	return word
}

// namesOtherApp reports a User-Agent a console would label as another app.
func namesOtherApp(ua string) bool {
	ua = strings.ToLower(ua)
	for _, w := range otherApps {
		if strings.Contains(ua, w) {
			return true
		}
	}
	return false
}

// systemNames are the usual names of the systems Go builds for.
var systemNames = map[string]string{
	"darwin": "macOS", "windows": "Windows", "linux": "Linux", "android": "Android", "ios": "iOS",
	"freebsd": "FreeBSD", "openbsd": "OpenBSD", "netbsd": "NetBSD", "dragonfly": "DragonFly BSD",
	"illumos": "illumos", "solaris": "Solaris", "aix": "AIX", "plan9": "Plan 9", "hurd": "GNU Hurd",
	"zos": "z/OS", "js": "JavaScript", "wasip1": "WASI",
}

// systemName is a GOOS by its usual name; one Kyro does not know keeps its
// own, letters and digits only.
func systemName(goos string) string {
	if n, ok := systemNames[goos]; ok {
		return n
	}
	n := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, goos)
	if n == "" {
		return "unknown"
	}
	return n
}
