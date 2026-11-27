package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// CopyName is what try_checks' where says for a fresh copy of the project.
const CopyName = "copy"

// depFolders are the dependency folders a copy of the project leads back to
// with a link when it has none of its own: installing them again for every
// copy would take minutes.
var depFolders = []string{"node_modules", ".venv", "venv", "vendor"}

// projectCopy makes a fresh copy of the project as it is now, in a new
// folder $KYRO_TMP/copy-<n>. In a git repository it holds every tracked
// file, wherever it is, and the untracked ones git does not ignore outside
// the folders search tools skip, so build output and caches stay out;
// elsewhere, or where git lists nothing of the project (a project inside
// a repository that ignores it), every file but those folders.
// __pycache__ is never copied: bytecode compiled from other sources could
// run in place of a change.
// Links are kept only where they lead inside the copy. The project's check
// scripts are copied in as they are, and its dependency folders are
// reached through links.
func projectCopy(ctx context.Context, env *Env) (string, error) {
	scratch := ScratchDir(env)
	dir, err := newCopyDir(scratch)
	if err != nil {
		return "", fmt.Errorf("could not make a copy of the project: %v", err)
	}
	fail := func(err error) (string, error) {
		os.RemoveAll(dir)
		return "", fmt.Errorf("could not make a copy of the project: %v", err)
	}
	// Nothing under the scratch folder is copied, should it be inside the
	// project: a copy would take in the copies before it.
	skip := func(p string) bool { return p == scratch || within(scratch, p) }
	var links []tarLink
	if tracked, untracked, ok := gitFiles(ctx, env.Root); ok && len(tracked)+len(untracked) > 0 {
		files := make([]gitFile, 0, len(tracked)+len(untracked))
		for _, rel := range tracked {
			files = append(files, gitFile{rel, true})
		}
		for _, rel := range untracked {
			files = append(files, gitFile{rel, false})
		}
		for _, f := range files {
			if ctx.Err() != nil {
				return fail(ctx.Err())
			}
			rel := f.rel
			from := filepath.Join(env.Root, filepath.FromSlash(rel))
			if bytecodeOnTheWay(rel) || (!f.tracked && skippedOnTheWay(rel)) || skip(from) {
				continue
			}
			fi, err := os.Lstat(from)
			if err != nil {
				continue // listed by git, removed from the folder since
			}
			to := filepath.Join(dir, filepath.FromSlash(rel))
			switch {
			case fi.Mode().IsRegular():
				if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
					return fail(err)
				}
				if err := copyFileMode(from, to, fi.Mode().Perm()); err != nil {
					return fail(err)
				}
			case fi.Mode()&fs.ModeSymlink != 0:
				if t, err := os.Readlink(from); err == nil && !rootedPath(t) {
					links = append(links, tarLink{to, t})
				}
			case fi.IsDir(): // a submodule
				l, err := copyWalk(ctx, from, to, skip)
				if err != nil {
					return fail(err)
				}
				links = append(links, l...)
			}
		}
	} else {
		l, err := copyWalk(ctx, env.Root, dir, skip)
		if err != nil {
			return fail(err)
		}
		links = l
	}
	makeLinksInside(dir, links)
	if err := copyChecks(env.Root, dir); err != nil {
		return fail(err)
	}
	for _, name := range depFolders {
		from := filepath.Join(env.Root, name)
		if _, err := os.Lstat(from); err != nil {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			continue
		}
		os.Symlink(from, filepath.Join(dir, name))
	}
	return dir, nil
}

// newCopyDir makes a new, empty folder copy-<n> under scratch, the first
// number free.
func newCopyDir(scratch string) (string, error) {
	for n := 1; n < 100000; n++ {
		d := filepath.Join(scratch, fmt.Sprintf("%s-%d", CopyName, n))
		err := os.Mkdir(d, 0o755)
		if err == nil {
			return d, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many copies in the scratch folder")
}

// gitFile is a file git lists, and whether it is tracked.
type gitFile struct {
	rel     string
	tracked bool
}

// gitFiles lists the files of the git repository root is in, below root:
// the tracked ones, and the untracked ones git does not ignore. ok is false
// outside a repository, or where git cannot say.
func gitFiles(ctx context.Context, root string) (tracked, untracked []string, ok bool) {
	gctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	list := func(args ...string) ([]string, bool) {
		out, err := exec.CommandContext(gctx, "git", append([]string{"-C", root, "ls-files", "-z"}, args...)...).Output()
		if err != nil {
			return nil, false
		}
		var files []string
		seen := map[string]bool{} // a file with a merge conflict is listed once per stage
		for _, f := range bytes.Split(out, []byte{0}) {
			if s := string(f); s != "" && !seen[s] {
				seen[s] = true
				files = append(files, s)
			}
		}
		return files, true
	}
	if tracked, ok = list("-c"); !ok {
		return nil, nil, false
	}
	if untracked, ok = list("-o", "--exclude-standard"); !ok {
		return nil, nil, false
	}
	return tracked, untracked, true
}

// skippedOnTheWay reports whether a path relative to the project passes
// through a folder search tools never walk into (__pycache__, .venv…).
func skippedOnTheWay(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, p := range parts[:len(parts)-1] {
		if SkipDirs[p] {
			return true
		}
	}
	return false
}

// bytecodeOnTheWay reports whether a path relative to the project passes
// through a __pycache__ folder.
func bytecodeOnTheWay(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, p := range parts[:len(parts)-1] {
		if p == "__pycache__" {
			return true
		}
	}
	return false
}

// copyWalk copies the folder from into to, leaving out the folders search
// tools skip and anything skip names. Regular files keep their modes;
// links are returned to be made once every file is in place.
func copyWalk(ctx context.Context, from, to string, skip func(string) bool) ([]tarLink, error) {
	var links []tarLink
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a folder that cannot be read is left out
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			if p != from && (SkipDirs[d.Name()] || skip(p)) {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			return copyFileMode(p, target, fi.Mode().Perm())
		case d.Type()&fs.ModeSymlink != 0:
			if t, err := os.Readlink(p); err == nil && !rootedPath(t) {
				links = append(links, tarLink{target, t})
			}
		}
		return nil
	})
	return links, err
}

// copyTree copies a copy of the project made by projectCopy to a new
// folder, links and all, as they are: the links that lead to the project's
// dependency folders lead there from the new copy too.
func copyTree(ctx context.Context, from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			fi, err := d.Info()
			if err != nil {
				return err
			}
			return copyFileMode(p, target, fi.Mode().Perm())
		case d.Type()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(t, target)
		}
		return nil
	})
}
