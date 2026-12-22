package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Worktree is a git worktree Kyro made for a session of its own (kyro -w).
// Its record is one of Kyro's own files, so nothing a session does in the
// worktree changes what Kyro knows about it.
type Worktree struct {
	Name string `json:"name"`
	// Path is the worktree's own folder, From the top of the checkout it was
	// made from, whose trust it shares, and Repo the repository's shared git
	// folder.
	Path string `json:"path"`
	From string `json:"from"`
	Repo string `json:"repo"`
	// Branch is its own branch; Base the branch it was cut from ("" when
	// that was a commit with no branch) at Commit.
	Branch  string    `json:"branch"`
	Base    string    `json:"base,omitempty"`
	Commit  string    `json:"commit"`
	Created time.Time `json:"created"`
	// Roots are the folders in it sessions worked in, which Kyro keeps
	// snapshots and logs for.
	Roots []string `json:"roots,omitempty"`
}

// WorktreesDir is where the worktrees are: beside Kyro's own folder and not
// in it, since everything in there is protected as Kyro's own and goes with
// kyro uninstall --all.
func WorktreesDir() string { return Dir() + "-worktrees" }

var reWorktreeName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)

// reDeviceName are the names Windows keeps for its devices.
var reDeviceName = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// ValidWorktreeName says whether name can name a worktree: it is a folder
// and the end of a branch's name on every system.
func ValidWorktreeName(name string) bool {
	return reWorktreeName.MatchString(name) && !reDeviceName.MatchString(name) &&
		!strings.Contains(name, "..") && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, ".lock")
}

// WorktreeProject is the folder name the worktrees of the repository whose
// shared git folder is repo are kept under. It is short, for the paths
// Windows has no room for.
func WorktreeProject(repo string) string {
	top := filepath.Clean(repo)
	if filepath.Base(top) == ".git" {
		top = filepath.Dir(top)
	}
	slug := ProjectSlug(top)
	if cut := len(slug) - 9; cut > 20 {
		slug = strings.TrimRight(slug[:20], "-") + slug[cut:]
	}
	return slug
}

// worktreeBase is WorktreesDir with its links followed, as git and the
// system name a folder in it.
func worktreeBase() string {
	base := WorktreesDir()
	if r, err := filepath.EvalSymlinks(base); err == nil {
		return r
	}
	return base
}

// WorktreePath is where the worktree called name of that repository goes.
func WorktreePath(repo, name string) string {
	return filepath.Join(worktreeBase(), WorktreeProject(repo), name)
}

func worktreeRecord(project, name string) string {
	return Path("worktrees", project, name+".json")
}

func readWorktree(project, name string) (Worktree, error) {
	var w Worktree
	b, err := os.ReadFile(worktreeRecord(project, name))
	if err != nil {
		return w, err
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return w, err
	}
	if w.Name != name || w.Path == "" || w.From == "" || w.Repo == "" || w.Branch == "" {
		return w, errors.New("the record of the worktree " + name + " is not complete")
	}
	return w, nil
}

// ReadWorktree is the record of the worktree called name of the repository
// whose shared git folder is repo.
func ReadWorktree(repo, name string) (Worktree, error) {
	return readWorktree(WorktreeProject(repo), name)
}

// Save writes the worktree's record.
func (w Worktree) Save() error {
	path := worktreeRecord(WorktreeProject(w.Repo), w.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(w, "", "  ")
	return writeAtomic(path, append(b, '\n'), 0o600)
}

// Forget removes the worktree's record.
func (w Worktree) Forget() error {
	path := worktreeRecord(WorktreeProject(w.Repo), w.Name)
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	os.Remove(filepath.Dir(path)) // gone with its last worktree
	return err
}

// Worktrees lists the worktrees Kyro made, by project and name: those of
// the repository whose shared git folder is repo, or all of them with "".
func Worktrees(repo string) []Worktree {
	var projects []string
	if repo != "" {
		projects = []string{WorktreeProject(repo)}
	} else {
		dirs, _ := os.ReadDir(Path("worktrees"))
		for _, d := range dirs {
			projects = append(projects, d.Name())
		}
	}
	var out []Worktree
	for _, p := range projects {
		files, _ := os.ReadDir(Path("worktrees", p))
		for _, f := range files {
			name, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok {
				continue
			}
			if w, err := readWorktree(p, name); err == nil {
				out = append(out, w)
			}
		}
	}
	return out
}

// WorktreeAt is the worktree Kyro made that the folder dir is in, and where
// in it dir is ("." for its top). There is none when the folder was not made
// by Kyro, or is no longer a worktree of the repository it was made from.
func WorktreeAt(dir string) (w Worktree, sub string, ok bool) {
	dir = filepath.Clean(dir)
	for _, base := range []string{WorktreesDir(), worktreeBase()} {
		rel, err := filepath.Rel(base, dir)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		parts := strings.SplitN(filepath.ToSlash(rel), "/", 3)
		if len(parts) < 2 {
			continue
		}
		// The record's name is in lower case; the folder may be typed in
		// another where that names the same one.
		name := parts[1]
		if caseless {
			name = strings.ToLower(name)
		}
		w, err := readWorktree(parts[0], name)
		if err != nil || pathKey(filepath.Join(worktreeBase(), parts[0], name)) != pathKey(w.Path) || !w.Linked() {
			continue
		}
		sub = "."
		if len(parts) == 3 {
			sub = filepath.FromSlash(parts[2])
		}
		return w, sub, true
	}
	return Worktree{}, "", false
}

// Linked says whether the worktree's folder is there and its .git file still
// names its own place in the repository it was made from.
func (w Worktree) Linked() bool {
	b, err := os.ReadFile(filepath.Join(w.Path, ".git"))
	if err != nil {
		return false
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return false
	}
	dir = filepath.FromSlash(strings.TrimSpace(dir))
	if !filepath.IsAbs(dir) { // worktree.useRelativePaths
		dir = filepath.Join(w.Path, dir)
	}
	return pathKey(filepath.Dir(dir)) == pathKey(filepath.Join(w.Repo, "worktrees"))
}

// Origin is the folder of the project that the folder sub of the worktree
// stands for.
func (w Worktree) Origin(sub string) string { return filepath.Join(w.From, sub) }

// ProjectFolder is the project folder root belongs to: in a worktree Kyro
// made, the folder it stands for; else root itself.
func ProjectFolder(root string) string {
	if w, sub, ok := WorktreeAt(root); ok {
		return w.Origin(sub)
	}
	return root
}

// WorktreeRules adds to r, the rules of the worktree folder root, the ask and
// deny rules of the project folder it stands for: .kyro/settings.local.json
// is ignored by git, so it is not in the worktree. The project's allow rules
// are not taken, so nothing runs unasked in the worktree because of them.
func WorktreeRules(root string, r Rules) Rules {
	from := ProjectFolder(root)
	if from == root || !IsTrusted(root) {
		return r
	}
	p := ProjectRules(from)
	add := func(to, more []string) []string {
		for _, m := range more {
			if !slices.Contains(to, m) {
				to = append(to, m)
			}
		}
		return to
	}
	r.Ask, r.Deny = add(r.Ask, p.Ask), add(r.Deny, p.Deny)
	return r
}

// DropWorktreeData removes what Kyro kept for the worktree folder root and
// nobody can use once it is gone: the snapshots, the scratch folder, the
// logs and the answers saved. The conversations stay.
func DropWorktreeData(root string) {
	slug := ProjectSlug(root)
	for _, d := range []string{"snapshots", "tmp", "logs"} {
		os.RemoveAll(Path(d, slug))
	}
	os.Remove(Path("approvals", slug+".json"))
}
