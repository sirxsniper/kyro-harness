// Package sandbox has the operating system hold a shell command to the
// folders it should write to: Landlock and a mount view of its own on Linux,
// sandbox-exec on macOS. It is a second line behind the permission checks,
// which judge the command first and know nothing of it.
package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Support is what this computer can enforce.
type Support struct {
	Works bool
	How   string   // what enforces it: "Landlock version 6"
	Why   string   // why nothing does, when Works is false
	Gaps  []string // what it cannot hold here though it works

	mounts bool // Linux: commands can have a mount view of their own
}

var checked = sync.OnceValue(check)

// Check reports what this computer can enforce. It is found out once, by
// trying it out, never from a version number alone.
func Check() Support { return checked() }

// Status is a line on the sandbox with its tui.Say kind: whether it is on
// and what this computer can enforce.
func Status(on bool) (kind, line string) { return status(on, Check()) }

func status(on bool, s Support) (kind, line string) {
	switch {
	case on && !s.Works:
		return "warn", "sandbox: on, but nothing is enforced on this computer: " + s.Why + ". Commands run as without it; the permission checks stay"
	case on && len(s.Gaps) > 0:
		return "warn", "sandbox: on (" + s.How + "); not held on this computer: " + strings.Join(s.Gaps, "; ")
	case on:
		return "ok", "sandbox: on (" + s.How + ")"
	case !s.Works:
		return "dim", "sandbox: off; this computer could not enforce it: " + s.Why
	}
	return "dim", "sandbox: off; this computer can enforce it (" + s.How + "). Turn it on in /settings"
}

// Options are what a Box is made from.
type Options struct {
	Root     string   // the project folder
	Scratch  string   // Kyro's scratch folder for the project ($KYRO_TMP)
	KyroHome string   // Kyro's own folder (~/.kyro)
	Home     string   // the user's home folder
	Extra    []string // more folders the user lists (sandbox_write)
	Temps    []string // the system's temporary folders (nil: this system's)
}

// Box holds commands to the folders of one project.
type Box struct {
	o     Options
	extra []string
	notes []string
}

// New makes a Box. A folder of the user's that would open what the sandbox
// is there to keep shut is left out: Notes says so.
func New(o Options) *Box {
	o.Root, o.Scratch, o.KyroHome, o.Home = realPath(o.Root), realPath(o.Scratch), realPath(o.KyroHome), realPath(o.Home)
	if o.Temps == nil {
		o.Temps = systemTemps()
	}
	b := &Box{o: o}
	for _, name := range o.Extra {
		dir := strings.TrimSpace(name)
		if dir == "" {
			continue
		}
		if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
			dir = filepath.Join(o.Home, dir[1:])
		}
		real := realPath(dir)
		fi, err := os.Stat(real)
		why := ""
		switch {
		case !filepath.IsAbs(dir):
			why = "give the whole path"
		case err != nil || !fi.IsDir():
			why = "there is no such folder"
		case holds(real, o.Home):
			why = "it holds your home folder"
		case holds(o.KyroHome, real), holds(filepath.Join(o.Home, ".ssh"), real):
			why = "Kyro's own files and ssh keys stay shut"
		}
		if why != "" {
			b.notes = append(b.notes, "the sandbox leaves out the extra folder "+name+": "+why)
			continue
		}
		b.extra = append(b.extra, real)
	}
	if !guardsMissing && holds(o.Root, o.Home) {
		b.notes = append(b.notes, "the project holds your home folder: the sandbox guards the shell start files that are there, but a command could make a new one")
	}
	return b
}

// Notes are things the user should know about this Box, a sentence each.
func (b *Box) Notes() []string { return b.notes }

// systemTemps are the system's folders for throwaway files.
func systemTemps() []string {
	if runtime.GOOS == "windows" {
		return []string{os.TempDir()}
	}
	return []string{"/tmp", "/var/tmp", os.TempDir()}
}

// policy is what one command may write to, as real paths.
type policy struct {
	Write   []string // folders and files it may write
	Protect []string // inside those, never written
	Pins    []string // folders on the way to a protected path: they keep their name
	Open    []string // writable again inside a protected folder
	Hide    []string // never read
}

// policy works out what a command may write to now: a repository or a cache
// may have come since the last one.
func (b *Box) policy() policy {
	var p policy
	add := func(f string) {
		if f == "" {
			return
		}
		f = realPath(f)
		if _, err := os.Stat(f); err == nil && !slices.Contains(p.Write, f) && !onlyRoot(f) {
			p.Write = append(p.Write, f)
		}
	}
	add(b.o.Root)
	add(b.o.Scratch)
	git, never := gitFolders(b.o.Root, b.o.Home)
	found := append(slices.Clone(b.o.Temps), caches(b.o.Home)...)
	open := slices.Concat(p.Write, []string{git}, b.extra)
	for _, f := range found {
		open = append(open, realPath(f))
	}
	for _, f := range slices.Concat(found, []string{git}, b.extra) {
		switch up := realPath(filepath.Dir(filepath.Clean(f))); {
		case holds(realPath(f), b.o.Home): // a variable set to the home folder opens nothing
		case slices.Contains(found, f) && slices.ContainsFunc(open, func(o string) bool { return !onlyRoot(o) && holds(o, up) }):
			// It lies in an open folder: open already, or a link a command
			// may have put there, which must open nothing.
		default:
			add(f)
		}
	}
	slices.Sort(p.Write)

	never = append(never, b.o.KyroHome)
	if b.o.Home != "" {
		for _, f := range homeProtected {
			never = append(never, filepath.Join(b.o.Home, filepath.FromSlash(f)))
		}
	}
	for _, f := range never {
		if f == "" {
			continue
		}
		f = realPath(f)
		if _, err := os.Lstat(f); err != nil && !guardsMissing {
			continue // only what is there can be held
		}
		if slices.Contains(b.extra, f) || slices.Contains(p.Protect, f) {
			continue // the user opened it by its own name
		}
		if slices.ContainsFunc(p.Write, func(w string) bool { return holds(w, f) }) {
			p.Protect = append(p.Protect, f)
		}
	}
	slices.Sort(p.Protect)
	for _, f := range p.Protect {
		// A folder that could be moved away would take what is held with it.
		for d := filepath.Dir(f); !onlyRoot(d) && p.allows(filepath.Dir(d)); d = filepath.Dir(d) {
			if !slices.Contains(p.Pins, d) && !slices.Contains(p.Protect, d) {
				p.Pins = append(p.Pins, d)
			}
		}
	}
	slices.Sort(p.Pins)
	for _, w := range p.Write {
		if slices.ContainsFunc(p.Protect, func(f string) bool { return f != w && holds(f, w) }) {
			p.Open = append(p.Open, w)
		}
	}
	if b.o.KyroHome != "" {
		for _, f := range []string{"keys.json", "signin"} {
			f = filepath.Join(b.o.KyroHome, f)
			if _, err := os.Stat(f); err == nil {
				p.Hide = append(p.Hide, f)
			}
		}
	}
	return p
}

// homeProtected are the files and folders of the home folder no command
// writes even where the project or a listed folder holds them: keys, and
// what a shell, git or the desktop runs or obeys by itself.
var homeProtected = []string{
	".ssh", ".gnupg", ".gitconfig", ".config/git",
	".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".bash_aliases", ".profile",
	".zshrc", ".zshenv", ".zprofile", ".zlogin", ".zlogout", ".config/fish", ".kshrc", ".cshrc", ".tcshrc", ".login",
	".config/autostart", ".config/systemd", "Library/LaunchAgents",
}

// allows reports whether a command may write to the real path f: the
// closest folder of the policy above it decides.
func (p *policy) allows(f string) bool {
	best, ok := -1, false
	for _, w := range p.Write {
		if len(w) > best && holds(w, f) {
			best, ok = len(w), true
		}
	}
	for _, n := range p.Protect {
		if len(n) >= best && holds(n, f) {
			best, ok = len(n), false
		}
	}
	return ok
}

// Wrap has cmd run in the sandbox; it goes after cmd's own attributes are
// set. A nil Box, or a computer that cannot enforce one, leaves cmd as it is.
func (b *Box) Wrap(cmd *exec.Cmd) {
	if b.Enforced() && cmd.Err == nil {
		wrap(cmd, b.policy())
	}
}

// Enforced reports whether commands really run in the sandbox.
func (b *Box) Enforced() bool { return b != nil && Check().Works }

// holds reports whether the folder dir is f or holds it.
func holds(dir, f string) bool {
	if dir == "" || f == "" {
		return false
	}
	if runtime.GOOS != "linux" { // file systems there mostly take any case
		dir, f = strings.ToLower(dir), strings.ToLower(f)
	}
	return dir == f || onlyRoot(dir) || strings.HasPrefix(f, dir) && os.IsPathSeparator(f[len(dir)])
}

// onlyRoot reports whether dir is the top of a file system.
func onlyRoot(dir string) bool { return filepath.Dir(dir) == dir }

// realPath is f with its links followed; the part that does not exist yet
// stays as named.
func realPath(f string) string {
	if f == "" {
		return ""
	}
	f, err := filepath.Abs(f)
	if err != nil {
		return f
	}
	rest := ""
	for d := f; !onlyRoot(d); d = filepath.Dir(d) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(r, rest)
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
	return f
}
