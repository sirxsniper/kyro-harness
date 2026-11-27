package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// gitBranch reads the current branch without running git. It looks in root
// and then in each folder above it, so a folder inside a repository and a
// git worktree (whose .git is a "gitdir:" file) both have their branch. A
// detached head reads "detached " and the start of its commit.
func gitBranch(root string) string {
	if root == "" {
		return ""
	}
	dir, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	for {
		if head, ok := gitHead(dir); ok {
			b, err := os.ReadFile(head)
			if err != nil {
				return ""
			}
			return headBranch(string(b))
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// gitHead is the HEAD file of the repository whose .git is in dir: inside
// a .git folder, or in the folder a .git file names ("gitdir: <path>",
// relative to dir unless absolute).
func gitHead(dir string) (string, bool) {
	dotGit := filepath.Join(dir, ".git")
	fi, err := os.Stat(dotGit)
	if err != nil {
		return "", false
	}
	if fi.IsDir() {
		return filepath.Join(dotGit, "HEAD"), true
	}
	b, err := os.ReadFile(dotGit)
	if err != nil {
		return "", true
	}
	gd, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return "", true
	}
	gd = strings.TrimSpace(gd)
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(dir, gd)
	}
	return filepath.Join(gd, "HEAD"), true
}

// headBranch reads a HEAD file: the branch it points at, or "detached "
// and the first 7 characters of the commit it holds.
func headBranch(head string) string {
	s := strings.TrimSpace(head)
	if b, ok := strings.CutPrefix(s, "ref: refs/heads/"); ok {
		return b
	}
	if strings.HasPrefix(s, "ref: ") || s == "" {
		return strings.TrimPrefix(s, "ref: ")
	}
	if len(s) > 7 {
		s = s[:7]
	}
	return "detached " + s
}

// kTokens writes a token count briefly: 950, 4.2k, 22k, 1.2M. Every figure
// on the screen goes through it, so the same count reads the same
// everywhere.
func kTokens(n int) string {
	switch {
	case n >= 999_500:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 9_950: // 9,950 and up would read "10.0k"
		return strconv.Itoa((n+500)/1000) + "k"
	case n >= 1000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.Itoa(n)
}
