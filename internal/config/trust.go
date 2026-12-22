package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Folder trust: Kyro only works in folders the user has trusted. Until then
// it loads none of the folder's instruction files (KYRO.md, AGENTS.md or
// CLAUDE.md), rules, hooks or commands.

func trustPath() string { return Path("trusted.json") }

func loadTrust() map[string]string {
	m := map[string]string{}
	if b, err := readShared(trustPath()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// caseless is whether a path names the same file whatever its case, as on
// Windows; a variable so tests can try it on any system.
var caseless = runtime.GOOS == "windows"

// pathKey is a folder path to compare by: cleaned and, where case does not
// matter (Windows), in lower case, so C:\Code\app and c:\code\app match.
func pathKey(p string) string {
	p = filepath.Clean(p)
	if caseless {
		p = strings.ToLower(p)
	}
	return p
}

// IsTrusted reports whether root, or a folder above it, is trusted. A
// worktree Kyro made is trusted while the project folder it stands for is;
// no other worktree shares its project's trust.
func IsTrusted(root string) bool {
	if trustedPath(root) {
		return true
	}
	w, sub, ok := WorktreeAt(root)
	return ok && trustedPath(w.Origin(sub))
}

func trustedPath(root string) bool {
	keys := map[string]bool{}
	for k := range loadTrust() {
		keys[pathKey(k)] = true
	}
	p := filepath.Clean(root)
	for {
		if keys[pathKey(p)] {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// dropPath removes every entry for the folder p, in whatever case.
func dropPath(m map[string]string, p string) {
	key := pathKey(p)
	for k := range m {
		if pathKey(k) == key {
			delete(m, k)
		}
	}
}

// Trust records root as trusted.
func Trust(root string) error {
	m := loadTrust()
	dropPath(m, root)
	m[filepath.Clean(root)] = time.Now().Format(time.RFC3339)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return writeAtomic(trustPath(), append(b, '\n'), 0o600)
}

// Untrust removes root.
func Untrust(root string) error {
	m := loadTrust()
	dropPath(m, root)
	b, _ := json.MarshalIndent(m, "", "  ")
	return writeAtomic(trustPath(), append(b, '\n'), 0o600)
}

// TrustedFolders lists trusted folders.
func TrustedFolders() []string {
	var out []string
	for k := range loadTrust() {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RiskyRoot explains why a folder is a poor place to work, or "" if fine.
func RiskyRoot(root string) string {
	root = filepath.Clean(root)
	if root == "/" || root == filepath.VolumeName(root)+`\` {
		return "This is the top of the disk. Kyro could work on every file on this computer."
	}
	if h, err := os.UserHomeDir(); err == nil && pathKey(h) == pathKey(root) {
		return "This is your home folder. Kyro could work on everything in it."
	}
	return ""
}
