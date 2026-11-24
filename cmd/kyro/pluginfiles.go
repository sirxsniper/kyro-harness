package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// Fetching, copying and comparing plugin folders for kyro plugin.

const (
	recordFile     = ".kyro-source.json" // where an installed plugin came from
	maxPluginFiles = 5000
	maxPluginBytes = 100 << 20
)

// pluginRecord says where an installed plugin came from, so it can be
// updated from there.
type pluginRecord struct {
	Kind   string `json:"kind"`             // "git" or "folder"
	Source string `json:"source"`           // the git address or the folder
	Commit string `json:"commit,omitempty"` // for git: the commit installed
	Added  string `json:"added,omitempty"`
}

func readRecord(dir string) (pluginRecord, bool) {
	var r pluginRecord
	b, err := os.ReadFile(filepath.Join(dir, recordFile))
	if err != nil || json.Unmarshal(b, &r) != nil || r.Source == "" {
		return pluginRecord{}, false
	}
	return r, true
}

func writeRecord(dir string, r pluginRecord) error {
	if r.Added == "" {
		r.Added = time.Now().Format(time.RFC3339)
	}
	b, _ := json.MarshalIndent(r, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, recordFile), append(b, '\n'), 0o644); err != nil {
		return err
	}
	// In a git clone the record stays out of git status.
	if fi, err := os.Stat(filepath.Join(dir, ".git")); err == nil && fi.IsDir() {
		exclude := filepath.Join(dir, ".git", "info", "exclude")
		old, _ := os.ReadFile(exclude)
		if !strings.Contains(string(old), recordFile) {
			os.MkdirAll(filepath.Dir(exclude), 0o755)
			f, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
					f.WriteString("\n")
				}
				f.WriteString(recordFile + "\n")
				f.Close()
			}
		}
	}
	return nil
}

var reSCP = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:`)

// pluginSource tells a git address from a local folder.
func pluginSource(src string) (kind, location string, err error) {
	if strings.Contains(src, "://") || reSCP.MatchString(src) {
		return "git", src, nil
	}
	if fi, err := os.Stat(src); err == nil {
		abs, _ := filepath.Abs(src)
		if !fi.IsDir() {
			return "", "", fmt.Errorf("%s is a file: give the plugin's folder or a git address", src)
		}
		if isBareRepo(abs) {
			return "git", abs, nil
		}
		return "folder", abs, nil
	}
	if strings.HasSuffix(src, ".git") {
		return "git", src, nil
	}
	return "", "", fmt.Errorf("%s is neither a folder nor a git address", src)
}

func isBareRepo(dir string) bool {
	_, e1 := os.Stat(filepath.Join(dir, "HEAD"))
	_, e2 := os.Stat(filepath.Join(dir, "objects"))
	_, e3 := os.Stat(filepath.Join(dir, ext.PluginManifest))
	return e1 == nil && e2 == nil && e3 != nil
}

// git runs git in dir and returns its output.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("git is not installed, and a plugin from a git address needs it")
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		lines := strings.Split(msg, "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		return "", fmt.Errorf("git %s failed: %s", args[0], strings.Join(lines, " "))
	}
	return out.String(), nil
}

// gitClone makes a shallow clone of url in dir (which may exist, empty).
func gitClone(url, dir string) error {
	_, err := git(filepath.Dir(dir), "clone", "--depth", "1", "--quiet", "--", url, dir)
	return err
}

// copyTree copies a plugin folder: regular files keep their modes, .git and
// the install record are left out, and so are links (counted in skipped).
func copyTree(src, dst string) (skipped int, err error) {
	files, size := 0, int64(0)
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if rel == "." {
			return nil
		}
		if d.Name() == ".git" || rel == recordFile {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case !info.Mode().IsRegular():
			skipped++
			return nil
		}
		files++
		size += info.Size()
		if files > maxPluginFiles || size > maxPluginBytes {
			return fmt.Errorf("%s is too big for a plugin (more than %d files or %d MB)", src, maxPluginFiles, maxPluginBytes>>20)
		}
		return copyFile(path, target, info.Mode().Perm())
	})
	return skipped, err
}

func copyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// fileChange is one file that differs between two versions of a plugin.
type fileChange struct {
	Kind string // "added", "changed" or "removed"
	Path string // relative, with forward slashes
}

// treeHashes maps each regular file of a plugin folder (.git and the record
// left out) to a hash of its content and whether it may be run.
func treeHashes(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		if d.Name() == ".git" && d.IsDir() {
			return filepath.SkipDir
		}
		if d.IsDir() || rel == recordFile || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return nil
		}
		out[filepath.ToSlash(rel)] = hex.EncodeToString(h.Sum(nil)) + fmt.Sprint(info.Mode().Perm()&0o111 != 0)
		return nil
	})
	return out
}

// diffTrees lists the files that differ between two plugin folders.
func diffTrees(oldDir, newDir string) []fileChange {
	a, b := treeHashes(oldDir), treeHashes(newDir)
	var out []fileChange
	for p, h := range b {
		if old, ok := a[p]; !ok {
			out = append(out, fileChange{"added", p})
		} else if old != h {
			out = append(out, fileChange{"changed", p})
		}
	}
	for p := range a {
		if _, ok := b[p]; !ok {
			out = append(out, fileChange{"removed", p})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// gitChanges reads `git diff --name-status` between two commits.
func gitChanges(dir, from, to string) ([]fileChange, error) {
	out, err := git(dir, "diff", "--name-status", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	var list []fileChange
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		st, path, ok := strings.Cut(l, "\t")
		if !ok {
			continue
		}
		kind := "changed"
		switch st {
		case "A":
			kind = "added"
		case "D":
			kind = "removed"
		}
		list = append(list, fileChange{kind, path})
	}
	return list, nil
}

// mayRun reports whether a changed file could be a program a hook or MCP
// server runs: anything but Markdown, plugin.json (whose hooks and servers
// are compared on their own) and themes.
func mayRun(path string) bool {
	path = strings.ToLower(path)
	switch {
	case path == ext.PluginManifest, strings.HasSuffix(path, ".md"):
		return false
	case strings.HasPrefix(path, "themes/") && strings.HasSuffix(path, ".json"):
		return false
	case path == "license" || strings.HasPrefix(path, "license."):
		return false
	}
	return true
}

// moveInto replaces dest with the folder at stage, keeping the old one
// until the new one is in place.
func moveInto(stage, dest string) error {
	old := filepath.Join(filepath.Dir(dest), ".old-"+filepath.Base(dest)+fmt.Sprintf("-%d", time.Now().UnixNano()))
	if err := os.Rename(dest, old); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		os.Rename(old, dest)
		return err
	}
	os.Chmod(dest, 0o755)
	return os.RemoveAll(old)
}
