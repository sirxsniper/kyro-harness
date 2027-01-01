package ui

import "strings"

// The PATH of a Mac app started from the Finder (loginpath_darwin.go): the
// parts that are plain text, here so every system's tests run them.

// pathBetween is the PATH the login shell printed between two lines of
// mark ("" if it printed none): what a profile or rc file prints before
// (a greeting, a tool's notice) is not the PATH.
func pathBetween(out, mark string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != mark {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == mark {
				if j == i+2 {
					p := strings.TrimSpace(lines[i+1])
					if strings.HasPrefix(p, "/") {
						return p
					}
				}
				return ""
			}
		}
		return ""
	}
	return ""
}

// mergePath is the PATH the app and its sessions get: the login shell's
// when there is one, else the usual folders of the Mac's developer tools
// that are there (Homebrew's, ~/.local/bin ...) before the app's own; then
// what is left of the app's own. No folder twice, none empty.
func mergePath(login, current string, usual []string, there func(string) bool) string {
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" || seen[d] {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	if login != "" {
		for _, d := range strings.Split(login, ":") {
			add(d)
		}
	} else {
		for _, d := range usual {
			if there(d) {
				add(d)
			}
		}
	}
	for _, d := range strings.Split(current, ":") {
		add(d)
	}
	return strings.Join(out, ":")
}

// macPathUsual are the folders a Mac's developer tools are usually in,
// which a terminal's PATH has and launchd's has not.
func macPathUsual(home string) []string {
	dirs := []string{"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/local/sbin"}
	if home != "" {
		dirs = append(dirs, home+"/.local/bin", home+"/go/bin", home+"/.cargo/bin")
	}
	return dirs
}
