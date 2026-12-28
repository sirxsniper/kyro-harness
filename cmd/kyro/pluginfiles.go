package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
)

// Fetching, copying and comparing plugin folders for kyro plugin: thin
// wrappers over the import engine's (internal/skillimport/files.go).

const (
	recordFile     = skillimport.RecordFile // where an installed plugin came from
	maxPluginFiles = 5000
	maxPluginBytes = 100 << 20
)

// pluginRecord says where an installed plugin came from, so it can be
// updated from there: the import engine's record.
type pluginRecord = skillimport.Record

func readRecord(dir string) (pluginRecord, bool) { return skillimport.ReadRecord(dir) }

func writeRecord(dir string, r pluginRecord) error { return skillimport.WriteRecord(dir, r) }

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
	return skillimport.CopyTree(src, dst, maxPluginFiles, maxPluginBytes)
}

func copyFile(from, to string, perm fs.FileMode) error { return skillimport.CopyFile(from, to, perm) }

// fileChange is one file that differs between two versions of a plugin.
type fileChange = skillimport.FileChange

// treeHashes maps each regular file of a plugin folder to a hash of its
// content and whether it may be run.
func treeHashes(dir string) map[string]string { return skillimport.TreeHashes(dir) }

// diffTrees lists the files that differ between two plugin folders.
func diffTrees(oldDir, newDir string) []fileChange { return skillimport.DiffTrees(oldDir, newDir) }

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
		list = append(list, fileChange{Kind: kind, Path: path})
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
func moveInto(stage, dest string) error { return skillimport.MoveInto(stage, dest) }

// fetchRecord fetches the folder a plugin's record names (its ref and its
// folder inside the repository, as kyro plugin add took them) into a new
// folder beside dir; the caller removes it.
func fetchRecord(rec pluginRecord, dir string) (stage, commit string, err error) {
	e := skillimport.New(skillimport.Options{UserDir: filepath.Dir(dir)})
	return e.FetchInto(context.Background(), rec, filepath.Dir(dir))
}
