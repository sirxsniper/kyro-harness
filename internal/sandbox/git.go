package sandbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// gitFolders is the git folder the project's own git writes to, and what no
// command writes there: the hooks and settings git obeys. The project may be
// a folder inside a repository, a worktree or a submodule. A .git file that
// points at another folder is not taken at its word: it counts only when
// that folder points back.
func gitFolders(root, home string) (dir string, never []string) {
	for d := root; d != ""; d = filepath.Dir(d) {
		link := filepath.Join(d, ".git")
		fi, err := os.Lstat(link)
		switch {
		case err != nil:
			if up := filepath.Dir(d); up != d && !holds(up, home) { // the home folder's own repository is not the project's
				continue
			}
			return "", nil
		case fi.IsDir():
			return link, gitObeys(link)
		case fi.Mode()&os.ModeSymlink != 0:
			if real := realPath(link); real != root && holds(root, real) {
				return real, gitObeys(real)
			}
			return "", nil
		case !fi.Mode().IsRegular():
			return "", nil
		}
		if dir = gitLinkTarget(d, link); dir == "" {
			return "", []string{link}
		}
		return dir, append(gitObeys(dir), link)
	}
	return "", nil
}

// gitLinkTarget is the git folder the file link (d/.git) names: a
// worktree's shared one or a submodule's ("" when it does not check out).
func gitLinkTarget(d, link string) string {
	b, err := os.ReadFile(link)
	if err != nil {
		return ""
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return ""
	}
	own := resolveIn(d, strings.TrimSpace(name))
	if filepath.Base(filepath.Dir(own)) == "worktrees" {
		back, err := os.ReadFile(filepath.Join(own, "gitdir"))
		if err != nil || resolveIn(own, strings.TrimSpace(string(back))) != realPath(link) {
			return ""
		}
		return filepath.Dir(filepath.Dir(own))
	}
	for up := filepath.Dir(d); !onlyRoot(up); up = filepath.Dir(up) {
		if mods := filepath.Join(up, ".git", "modules"); own != mods && holds(mods, own) {
			return own
		}
	}
	return ""
}

// resolveIn is the real path of name, taken from dir.
func resolveIn(dir, name string) string {
	name = filepath.FromSlash(name)
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	return realPath(name)
}

// gitObeys are the parts of the git folder dir that make git run or do
// something: its hooks and settings, its submodules', and the files that
// name the folder these are read from.
func gitObeys(dir string) []string {
	hooks := filepath.Join(dir, "hooks")
	if !guardsMissing {
		os.Mkdir(hooks, 0o755) // only a folder that is there can be held, and an empty one changes nothing for git
	}
	out := []string{hooks, filepath.Join(dir, "config"), filepath.Join(dir, "config.worktree"), filepath.Join(dir, "commondir")}
	inDir := os.DirFS(dir)
	add := func(name string) { out = append(out, filepath.Join(dir, filepath.FromSlash(name))) }
	for _, pat := range []string{"worktrees/*/commondir", "worktrees/*/config.worktree"} {
		more, _ := fs.Glob(inDir, pat)
		for _, name := range more {
			add(name)
		}
	}
	// A submodule's folder is named after its path, so it can lie deeper.
	fs.WalkDir(inDir, "modules", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return fs.SkipDir
		case d.IsDir() && d.Name() == "hooks":
			add(name)
			return fs.SkipDir
		case d.IsDir() && (d.Name() == "objects" || d.Name() == "refs" || d.Name() == "logs"):
			return fs.SkipDir
		case d.Name() == "config" || d.Name() == "config.worktree":
			add(name)
		}
		return nil
	})
	return out
}
