package bench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// copyMaxFiles is the most files a copy of the project takes.
const copyMaxFiles = 200_000

// CopyProject copies the project's working tree into dir, the files as
// they are, changed or not, ignored or not, without .git. Files and
// folders keep their modification times, so a build that goes by them
// (make, cargo) sees in the copy what it sees in the project. A link
// keeps leading where it led, so one into the project leads into the
// copy, and nothing in the copy leads back into the project: a run there
// leaves the project as it was. A link to a folder that holds the project
// is left out, as the project could be reached through it.
func CopyProject(ctx context.Context, project, dir string) error {
	if project == "" {
		return errors.New("there is no project folder")
	}
	given, err := filepath.Abs(project)
	if err != nil {
		return err
	}
	src := given
	if real, err := filepath.EvalSymlinks(src); err == nil {
		src = real
	}
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", project)
	}
	if home, err := os.UserHomeDir(); err == nil && samePath(home, src) || filepath.Dir(src) == src {
		return errors.New("the project is your home folder or the top of the disk, too big to copy")
	}
	dst, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(dst); err == nil {
		dst = real
	}
	if within(src, dst) || within(given, dst) {
		return errors.New("the run folder is inside the project")
	}
	roots := []string{src}
	if given != src {
		roots = append(roots, given)
	}
	n := 0
	// The folders' times are set once the walk ends, as putting a file in
	// a folder changes its time.
	type folder struct {
		path string
		mod  time.Time
	}
	var folders []folder
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a folder that cannot be read is left out
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Name() == ".git" && p != src {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil // a worktree's or submodule's pointer to its repository
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		switch {
		case d.IsDir():
			if p != src { // the top is the run's own folder
				folders = append(folders, folder{target, info.ModTime()})
			}
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return nil
			}
			if to, ok := copiedLink(roots, dst, p, link); ok {
				os.Symlink(to, target) // where links cannot be made, it is left out
			}
			return nil
		case info.Mode().IsRegular():
			if n++; n > copyMaxFiles {
				return fmt.Errorf("it has more than %d files", copyMaxFiles)
			}
			return copyFile(p, target, info.Mode().Perm(), info.ModTime())
		}
		return nil // sockets, devices and pipes stay out
	})
	if err != nil {
		return err
	}
	// The deepest first: the walk lists a folder before what it holds.
	for i := len(folders) - 1; i >= 0; i-- {
		os.Chtimes(folders[i].path, folders[i].mod, folders[i].mod)
	}
	return nil
}

// copiedLink is where a link at p, which reads link, leads in the copy
// dst of the project, known by the paths in roots (the real one first,
// then the one it was given by, when a folder above it is a link): a link
// into the project leads to the same place in the copy, relative or
// absolute as it was; one out of it to the same place as before, by its
// absolute path. ok is false for a link to a folder that holds the
// project, which the copy leaves out.
func copiedLink(roots []string, dst, p, link string) (string, bool) {
	abs := link
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(filepath.Dir(p), link)
	}
	abs = filepath.Clean(abs)
	real := resolved(abs)
	for _, at := range []string{abs, real} {
		for _, root := range roots {
			if !within(root, at) {
				continue
			}
			rel, _ := filepath.Rel(root, at)
			to := filepath.Join(dst, rel)
			if filepath.IsAbs(link) {
				return to, true
			}
			// Worked out afresh, as the link may have left the project and
			// come back in by its folder's name (../proj/x).
			from, _ := filepath.Rel(roots[0], filepath.Dir(p))
			if r, err := filepath.Rel(filepath.Join(dst, from), to); err == nil {
				return r, true
			}
			return to, true
		}
	}
	for _, at := range []string{abs, real} {
		for _, root := range roots {
			if within(at, root) {
				return "", false
			}
		}
	}
	return abs, true
}

// resolved is p with its links followed as far as it exists: for a path
// not there, its deepest folder that is, with the rest after it.
func resolved(p string) string {
	rest := ""
	for q := p; ; q = filepath.Dir(q) {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(q) == q {
			return p
		}
		rest = filepath.Join(filepath.Base(q), rest)
	}
}

// copyFile copies the file from to to, with the mode perm and the
// modification time mod.
func copyFile(from, to string, perm fs.FileMode, mod time.Time) error {
	in, err := os.Open(from)
	if err != nil {
		return nil // a file that cannot be read is left out
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chmod(to, perm); err != nil {
		return err
	}
	// Where the time cannot be set, the copy keeps its own: still the
	// same files, only newer.
	os.Chtimes(to, mod, mod)
	return nil
}

// within reports whether p is dir or inside it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func samePath(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// ---- what a run made ---------------------------------------------------------------

// fileState is what tells a file changed.
type fileState struct {
	size int64
	mod  time.Time
	mode fs.FileMode
}

// manifestMax bounds the files a manifest reads.
const manifestMax = 200_000

// manifest is every file under dir by its path (with forward slashes),
// leaving out the folders search tools skip (.git, node_modules…).
func manifest(dir string) map[string]fileState {
	out := map[string]fileState{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && tools.SkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if len(out) >= manifestMax {
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		out[filepath.ToSlash(rel)] = fileState{size: info.Size(), mod: info.ModTime(), mode: info.Mode()}
		return nil
	})
	return out
}

// compare lists the files after has that before had not (made), those
// that differ (changed), and counts those it lost (removed).
func compare(before, after map[string]fileState) (made, changed []string, removed int) {
	for p, a := range after {
		b, ok := before[p]
		switch {
		case !ok:
			made = append(made, p)
		case a.size != b.size || !a.mod.Equal(b.mod) || a.mode != b.mode:
			changed = append(changed, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			removed++
		}
	}
	sortByDepth(made)
	sortByDepth(changed)
	return made, changed, removed
}

// sortByDepth orders paths as a reader looks for them: the top folder's
// first, then deeper ones, each level by name.
func sortByDepth(ps []string) {
	sort.Slice(ps, func(i, j int) bool {
		di, dj := strings.Count(ps[i], "/"), strings.Count(ps[j], "/")
		if di != dj {
			return di < dj
		}
		return ps[i] < ps[j]
	})
}
