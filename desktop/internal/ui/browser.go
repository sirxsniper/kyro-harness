package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// findBrowser is the browser a session's screenshots use when prefs.browser
// names none: what the engine's tools.FindBrowser finds, in its order (its
// KYRO_BROWSER first, then Chrome, then Edge), from the environment the
// window gives the cores (env; nil: the process's own). The window does not
// link the engine's tools, so the few paths are looked at here.
func findBrowser(env []string) string {
	get := func(k string) string {
		if env == nil {
			return os.Getenv(k)
		}
		for i := len(env) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(env[i], k+"="); ok {
				return v
			}
		}
		return ""
	}
	if p := get("KYRO_BROWSER"); p != "" {
		return p
	}
	var cands []string
	switch runtime.GOOS {
	case "windows":
		pf, pf86 := get("ProgramFiles"), get("ProgramFiles(x86)")
		cands = []string{
			filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
		}
	case "darwin":
		cands = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	default:
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge"} {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
	}
	for _, c := range cands {
		if filepath.IsAbs(c) {
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
	}
	return ""
}
