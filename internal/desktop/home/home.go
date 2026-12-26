// Package home is what Kyro Desktop's window reads of the engine's home
// folder without linking the engine (the window stays small and starts
// fast; the session cores link it): where a project's saved conversations
// are, and whether a folder is trusted. Each function gives exactly what
// the engine's own does (internal/config: ProjectSlug, the trusted list);
// the tests check them against it.
package home

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// caseless: paths name the same file whatever their case (Windows).
var caseless = runtime.GOOS == "windows"

func pathKey(p string) string {
	p = filepath.Clean(p)
	if caseless {
		p = strings.ToLower(p)
	}
	return p
}

var reSlug = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// Slug is the folder name the engine keeps a project's data under
// (config.ProjectSlug).
func Slug(root string) string {
	if caseless {
		root = pathKey(root)
	}
	h := sha256.Sum256([]byte(root))
	base := strings.Trim(reSlug.ReplaceAllString(filepath.Base(root), "-"), "-")
	if base == "" {
		base = "root"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	return base + "-" + hex.EncodeToString(h[:4])
}

// SessionsDir is where the engine whose home is dir keeps a project's
// saved conversations.
func SessionsDir(dir, root string) string { return filepath.Join(dir, "sessions", Slug(root)) }

// Trusted reports whether root, or a folder above it, is in the trusted
// list of the engine whose home is dir (a worktree Kyro made shares its
// project's trust in the engine; here it counts as its own folder).
func Trusted(dir, root string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "trusted.json"))
	if err != nil {
		return false
	}
	m := map[string]string{}
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	keys := map[string]bool{}
	for k := range m {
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
