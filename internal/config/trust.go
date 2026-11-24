package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Folder trust: Kyro only works in folders the user has trusted. Until then
// it loads none of the folder's KYRO.md, rules, hooks or commands.

func trustPath() string { return Path("trusted.json") }

func loadTrust() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(trustPath()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// IsTrusted reports whether root, or a folder above it, is trusted.
func IsTrusted(root string) bool {
	m := loadTrust()
	p := filepath.Clean(root)
	for {
		if _, ok := m[p]; ok {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// Trust records root as trusted.
func Trust(root string) error {
	m := loadTrust()
	m[filepath.Clean(root)] = time.Now().Format(time.RFC3339)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(trustPath(), append(b, '\n'), 0o600)
}

// Untrust removes root.
func Untrust(root string) error {
	m := loadTrust()
	delete(m, filepath.Clean(root))
	b, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(trustPath(), append(b, '\n'), 0o600)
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
	if h, err := os.UserHomeDir(); err == nil && filepath.Clean(h) == root {
		return "This is your home folder. Kyro could work on everything in it."
	}
	return ""
}
