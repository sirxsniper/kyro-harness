package tools

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type GrepSearch struct{}

func (GrepSearch) Name() string { return "grep_search" }
func (GrepSearch) Description() string {
	return "Search file contents with a regular expression (case-insensitive). Returns path:line: text. Use glob to filter files, e.g. *.go."
}
func (GrepSearch) Schema() map[string]any {
	return schema([]string{"pattern"}, map[string]any{
		"pattern": prop("string", "Regular expression to search for."),
		"path":    prop("string", "File or folder to search (default: the project)."),
		"glob":    prop("string", "Only search files matching this glob, e.g. *.ts or src/**/*.go."),
		"limit":   prop("integer", "Maximum matching lines (default 100)."),
	})
}

func (GrepSearch) Run(ctx context.Context, env *Env, args map[string]any) Result {
	pat := str(args, "pattern")
	if pat == "" {
		return errResult("pattern is required")
	}
	base := Resolve(env.Root, str(args, "path"))
	limit := num(args, "limit", 100)
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	glob := str(args, "glob")
	var lines []string
	var err error
	if rg, e := exec.LookPath("rg"); e == nil {
		lines, err = ripgrep(ctx, rg, pat, base, glob, limit)
	} else {
		lines, err = nativeGrep(ctx, pat, base, glob, limit)
	}
	if err != nil {
		return errResult("search failed: %v", err)
	}
	if len(lines) == 0 {
		return Result{Content: "No matches for " + pat, Display: fmt.Sprintf("%q · no matches", pat)}
	}
	for i, l := range lines {
		if strings.HasPrefix(l, env.Root+string(filepath.Separator)) {
			lines[i] = strings.TrimPrefix(l, env.Root+string(filepath.Separator))
		}
	}
	out := strings.Join(lines, "\n")
	if len(lines) >= limit {
		out += fmt.Sprintf("\n[stopped at %d matches; narrow the search]", limit)
	}
	out, _ = Cap(out, 30000)
	return Result{Content: out, Display: fmt.Sprintf("%q · %d matches", pat, len(lines))}
}

func ripgrep(ctx context.Context, rg, pat, base, glob string, limit int) ([]string, error) {
	args := []string{"-n", "-i", "--no-heading", "--color", "never", "--max-columns", "400", "--max-columns-preview"}
	if glob != "" {
		args = append(args, "-g", glob)
	}
	args = append(args, "-e", pat, base)
	cmd := exec.CommandContext(ctx, rg, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return nil, nil // no matches
		}
		if stderr.Len() > 0 {
			return nil, fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
		}
		return nil, err
	}
	var lines []string
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() && len(lines) < limit {
		lines = append(lines, sc.Text())
	}
	return lines, nil
}

func nativeGrep(ctx context.Context, pat, base, glob string, limit int) ([]string, error) {
	re, err := regexp.Compile("(?i)" + pat)
	if err != nil {
		return nil, fmt.Errorf("bad pattern: %v", err)
	}
	var gre *regexp.Regexp
	if glob != "" {
		if gre, err = globRegexp(glob); err != nil {
			return nil, err
		}
	}
	var lines []string
	walkErr := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if p != base && SkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if gre != nil {
			rel, _ := filepath.Rel(base, p)
			rel = filepath.ToSlash(rel)
			if !gre.MatchString(rel) && !gre.MatchString(filepath.Base(rel)) {
				return nil
			}
		}
		if fi, err := d.Info(); err != nil || fi.Size() > 4<<20 {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		n := 0
		for sc.Scan() {
			n++
			t := sc.Text()
			if n == 1 && strings.IndexByte(t, 0) >= 0 {
				return nil
			}
			if re.MatchString(t) {
				if len(t) > 400 {
					t = t[:400] + "…"
				}
				lines = append(lines, fmt.Sprintf("%s:%d:%s", p, n, t))
				if len(lines) >= limit {
					return fs.SkipAll
				}
			}
		}
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll && ctx.Err() == nil {
		return lines, walkErr
	}
	return lines, nil
}
