package tools

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// TryChecks runs commands as checks somewhere and reports how each ended,
// without counting as verification: so a reviewer can see a plan's checks
// fail before the change (in the project or a clean copy of the last
// commit) or pass on a changed copy, without writing a script around them.
// Each command is written out, so Kyro can judge it before it runs.
type TryChecks struct{}

func (TryChecks) Name() string { return "try_checks" }
func (TryChecks) Description() string {
	return "Run commands as checks and report each exit code; nothing counts as verified. where: project (default), head (a clean copy of the last commit) or a folder under $KYRO_TMP."
}
func (TryChecks) Schema() map[string]any {
	return schema([]string{"checks"}, map[string]any{
		"checks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"where":  prop("string", "project, head, or a folder under $KYRO_TMP"),
	})
}

// HeadCopyName is the folder under the scratch folder that holds the clean
// copy of the last commit.
const HeadCopyName = "head"

// TryChecksList reads the checks argument: a list, or one given as JSON text.
func TryChecksList(args map[string]any) []string {
	var raw []any
	switch v := args["checks"].(type) {
	case []any:
		raw = v
	case []string:
		for _, s := range v {
			raw = append(raw, s)
		}
	case string:
		json.Unmarshal([]byte(v), &raw)
	}
	var out []string
	for _, c := range raw {
		if s, ok := c.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func (TryChecks) Run(ctx context.Context, env *Env, args map[string]any) Result {
	checks := TryChecksList(args)
	if len(checks) == 0 {
		return errResult("give checks: the commands to run, each written out in full")
	}
	where := strings.TrimSpace(str(args, "where"))
	dir, err := tryDir(ctx, env, where)
	if err != nil {
		return errResult("%v", err)
	}
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	var out strings.Builder
	zero := 0
	for _, c := range checks {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		cmd := shellCmd(cctx, shell, c)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "KYRO=1", "NO_COLOR=1", "CI=1", "TERM=dumb", "KYRO_TMP="+ScratchDir(env))
		setProcGroup(cmd)
		var buf bytes.Buffer
		cmd.Stdout = &capped{w: &buf, max: 1 << 20}
		cmd.Stderr = cmd.Stdout
		start := time.Now()
		err := cmd.Run()
		cancel()
		took := time.Since(start).Round(100 * time.Millisecond)
		code := 0
		if err != nil {
			code = -1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			}
		}
		if code == 0 {
			zero++
			fmt.Fprintf(&out, "exit 0  %s  (%s)\n", c, took)
			continue
		}
		tail, _ := Cap(strings.TrimSpace(buf.String()), 1500)
		fmt.Fprintf(&out, "exit %d  %s  (%s)\n", code, c, took)
		if tail != "" {
			out.WriteString(indent(tail) + "\n")
		}
		if ctx.Err() != nil {
			break
		}
	}
	place := "the project"
	switch {
	case where == HeadCopyName:
		place = "a clean copy of the last commit"
	case where != "" && where != "project":
		place = Rel(env.Root, dir)
	}
	head := fmt.Sprintf("In %s: %d of %s exited 0. This verifies nothing; verify does.\n\n", place, zero, countText(len(checks), "check", "checks"))
	return Result{Content: head + strings.TrimRight(out.String(), "\n"), Display: fmt.Sprintf("%d of %d exited 0", zero, len(checks))} // the line names the place
}

func indent(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "    " + l
	}
	return strings.Join(lines, "\n")
}

// tryDir is where the checks run: the project, the clean copy of the last
// commit, or a folder inside the scratch folder (nothing else).
func tryDir(ctx context.Context, env *Env, where string) (string, error) {
	switch where {
	case "", "project", ".":
		return env.Root, nil
	case HeadCopyName:
		return headCopy(ctx, env)
	}
	scratch := ScratchDir(env)
	p := strings.ReplaceAll(strings.ReplaceAll(where, "${KYRO_TMP}", scratch), "$KYRO_TMP", scratch)
	if !filepath.IsAbs(p) {
		p = filepath.Join(scratch, p)
	}
	p = filepath.Clean(p)
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("no folder %s: make the copy first, under $KYRO_TMP", where)
	}
	realScratch, _ := filepath.EvalSymlinks(scratch)
	if real != realScratch && !strings.HasPrefix(real, realScratch+string(filepath.Separator)) {
		return "", fmt.Errorf("where must be project, head, or a folder under $KYRO_TMP; %s is not", where)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is not a folder", where)
	}
	return real, nil
}

// headCopy makes (or reuses) a clean copy of the last commit's files in the
// scratch folder, from git archive: no working changes, no untracked files.
func headCopy(ctx context.Context, env *Env) (string, error) {
	sha, err := exec.CommandContext(ctx, "git", "-C", env.Root, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", errors.New("head needs a git repository with a commit")
	}
	want := strings.TrimSpace(string(sha))
	dir := filepath.Join(ScratchDir(env), HeadCopyName)
	mark := filepath.Join(dir, ".kyro-head")
	if b, err := os.ReadFile(mark); err == nil && strings.TrimSpace(string(b)) == want {
		return dir, nil
	}
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", "-C", env.Root, "archive", "--format=tar", "HEAD")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	xerr := extractTar(pipe, dir)
	if err := cmd.Wait(); err != nil || xerr != nil {
		os.RemoveAll(dir)
		return "", fmt.Errorf("could not copy the last commit: %v", errors.Join(err, xerr))
	}
	os.WriteFile(mark, []byte(want+"\n"), 0o644)
	return dir, nil
}

// extractTar writes a tar stream under dir; no entry may land outside it.
// Links are made after the files, never inside a linked folder, and each
// is kept only if it leads inside the copy with every link on its way
// followed: links can chain (a -> ., b -> a/..) where each looks inside by
// itself.
func extractTar(r io.Reader, dir string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	type link struct{ path, to string }
	var links []link
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path %q", h.Name)
		}
		target := filepath.Join(root, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			if !rootedPath(h.Linkname) {
				links = append(links, link{target, h.Linkname})
			}
		}
	}
	var made []string
	for _, l := range links {
		if !plainFolders(root, filepath.Dir(l.path)) {
			continue
		}
		os.MkdirAll(filepath.Dir(l.path), 0o755)
		if os.Symlink(l.to, l.path) == nil {
			made = append(made, l.path)
		}
	}
	// Taking a link away can change where another leads: again until all
	// that are left lead inside.
	for again := true; again; {
		again = false
		kept := made[:0]
		for _, p := range made {
			if leadsInside(root, p) {
				kept = append(kept, p)
				continue
			}
			os.Remove(p)
			again = true
		}
		made = kept
	}
	return nil
}

// rootedPath reports whether a link target starts from a root or a drive,
// not from the link's folder.
func rootedPath(p string) bool {
	return filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.VolumeName(p) != ""
}

// plainFolders reports whether no folder from root down to dir is a link.
func plainFolders(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	p := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		p = filepath.Join(p, part)
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

// leadsInside reports whether p, a path in the copy at root, leads to a
// place inside root with every link on the way followed. A part that does
// not exist is taken as written.
func leadsInside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	todo := strings.Split(filepath.ToSlash(rel), "/")
	var at []string // where the path has led so far, below root
	for hops := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(at) == 0 {
				return false
			}
			at = at[:len(at)-1]
			continue
		}
		next := filepath.Join(append([]string{root}, append(at, part)...)...)
		fi, err := os.Lstat(next)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			at = append(at, part)
			continue
		}
		if hops++; hops > 40 {
			return false // a loop
		}
		to, err := os.Readlink(next)
		if err != nil || rootedPath(to) {
			return false
		}
		todo = append(strings.Split(filepath.ToSlash(to), "/"), todo...)
	}
	return true
}
