package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// Going back a version. kyro update v0.1.72 installs that release, and
// kyro update --previous the program from before the last update, which each
// update keeps beside the new one (kyro.prev-v0.1.72; its name says which it
// is). Both hold the version: nothing newer is said or installed until a
// plain kyro update.

// lastOld is the last version that knows no held version, drops settings it
// does not know when it saves them, and on Windows reads keys only from
// keys.json.
const lastOld = "v0.1.73"

// oldKyro reports a release up to lastOld.
func oldKyro(v string) bool { return !devBuild(v) && !newer(v, lastOld) }

const updateHelp = `  kyro update             install the latest version (and let go of a held one)
  kyro update v0.1.72     install that version and hold it: no newer one until a plain kyro update
  kyro update --previous  go back to the version from before the last update, without a download, and hold it`

var releaseTag = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+$`)

func runUpdate(args []string) error {
	if len(args) == 0 {
		return updateLatest()
	}
	if len(args) == 1 {
		switch a := args[0]; {
		case a == "--previous" || a == "-previous":
			return updatePrevious()
		case a == "help" || a == "--help" || a == "-h":
			fmt.Println(updateHelp)
			return nil
		case releaseTag.MatchString(a):
			return updateTo("v" + strings.TrimPrefix(a, "v"))
		}
	}
	return errors.New("kyro update takes a version such as v0.1.72, --previous, or nothing for the latest")
}

// updateTo installs the release tag, checked as any update is, and holds it.
// You run it, so it sends your GitHub token when there is one.
func updateTo(tag string) error {
	if tag == version.Version {
		return holdAt(tag, "Kyro "+tag+" is the version you have.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	token := githubToken()
	resp, err := ghGet(ctx, releasesAPI()+"tags/"+tag, "application/vnd.github+json", token)
	if err != nil {
		return fmt.Errorf("%s: %w", tag, err)
	}
	defer resp.Body.Close()
	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return err
	}
	reg, _ := bg.Register(bg.Entry{Kind: bg.KindUpdate, State: bg.StateWorking}, version.Version)
	defer reg.Close()
	if err := installRelease(ctx, &rel, token, func(s string) { tui.Say("", s) }); err != nil {
		return err
	}
	return holdAt(tag, "Installed "+tag+". Start kyro again to use it.")
}

// updatePrevious puts the version kept from before the last update back, and
// keeps the one it replaces: doing it again returns to that.
func updatePrevious() error {
	self, err := programPath()
	if err != nil {
		return err
	}
	kept, ver := keptProgram(self)
	if kept == "" {
		return errors.New("no version is kept here from before an update (each update from now on keeps one): kyro update v0.1.72, say, downloads and installs that one")
	}
	if programVersion(kept) != ver {
		return fmt.Errorf("the copy kept of %s does not start, so nothing was changed: kyro update with a version downloads one", ver)
	}
	reg, _ := bg.Register(bg.Entry{Kind: bg.KindUpdate, State: bg.StateWorking}, version.Version)
	defer reg.Close()
	if err := swapProgram(self, kept, runtime.GOOS == "windows"); err != nil {
		return err
	}
	return holdAt(ver, "Kyro is "+ver+" again. Start kyro again to use it.")
}

// holdAt holds the version just installed, and says so after done, with what
// an older version does differently.
func holdAt(tag, done string) error {
	tui.Say("ok", done)
	old := oldKyro(tag)
	settings := ""
	if old {
		settings = keepSettings(tag)
	}
	if err := config.HoldVersion(tag, old); err != nil {
		return fmt.Errorf("%s could not be held, so a newer version may be said or installed: %w", tag, err)
	}
	tui.Say("ok", "Held at "+tag+": nothing newer is said or installed until you run kyro update.")
	if old {
		tui.Say("dim", tag+" knows no held version: Updates is off in its settings, and comes back with a newer version.")
		if settings != "" {
			tui.Say("dim", "When "+tag+" saves its settings it drops those only newer versions know. Yours are copied to "+settings+".")
		}
		if config.KeysInSystemOnly() {
			tui.Say("warn", tag+" cannot see the keys in "+config.KeyStore()+": type them again there (/settings → Servers and keys), or set the servers' environment variables.")
		}
	}
	if line := stillRunning(tag); line != "" {
		tui.Say("dim", line)
	}
	return nil
}

// keepSettings copies settings.json for a version that drops part of it, and
// returns the copy's path ("" for none).
func keepSettings(tag string) string {
	b, err := os.ReadFile(config.SettingsPath())
	if err != nil {
		return ""
	}
	path := config.Path("settings-before-" + tag + ".json")
	if os.WriteFile(path, b, 0o600) != nil {
		return ""
	}
	return path
}

// endOldHold lets go of a held version that is no longer the one installed:
// an installer put another here, or the kyro update of a version that knows
// no hold.
func endOldHold() {
	if held := config.HeldVersion(); held != "" && held != version.Version && !devBuild(version.Version) {
		config.EndHold()
	}
}

// versionLine is what kyro version prints.
func versionLine() string {
	line := "kyro " + version.Version
	if config.HeldVersion() == version.Version {
		line += " (held until you run kyro update)"
	}
	return line
}

// updateLines are the doctor's lines on a held version and the one kept.
func updateLines(self string) []string {
	var out []string
	if config.HeldVersion() == version.Version {
		out = append(out, "updates: held at "+version.Version+" until you run kyro update")
	}
	if _, ver := keptProgram(self); ver != "" {
		out = append(out, "updates: "+ver+" is kept from before the last one (kyro update --previous goes back to it)")
	}
	return out
}

// programPath is the installed program: this one, through any link. A
// variable so tests can update a program of their own.
var programPath = func() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return self, nil
}

var versionName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)

// programVersion asks the program at path which version it is, "" when it
// does not say. The running Kyro's own version may not be the installed
// one's: another Kyro may have updated since it started.
var programVersion = func(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.Env = append(os.Environ(), tools.AskpassEnv+"=") // it is asked for its version, not a password
	out, err := cmd.Output()
	f := strings.Fields(string(out))
	if err != nil || len(f) < 2 || f[0] != "kyro" || !versionName.MatchString(f[1]) {
		return ""
	}
	return f[1]
}

// beside lists the files next to the program self whose names are its own
// followed by kind: ".old" for programs moved aside, ".prev-" for the one
// kept.
func beside(self, kind string) []string {
	entries, _ := os.ReadDir(filepath.Dir(self))
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(self)+kind) {
			out = append(out, filepath.Join(filepath.Dir(self), e.Name()))
		}
	}
	return out
}

// keptProgram is the program kept from before the last update and its
// version, "" for none. More than one is there only when an update was cut
// off: the last is as good as any.
func keptProgram(self string) (path, ver string) {
	for _, p := range beside(self, ".prev-") {
		path, ver = p, strings.TrimPrefix(filepath.Base(p), filepath.Base(self)+".prev-")
	}
	return path, ver
}

// keepProgram keeps the program an update replaced, moved to aside, as the
// one to go back to, in the place of the one kept before. One that does not
// say its version is not kept.
func keepProgram(self, aside, ver string) {
	if ver == "" {
		return // moved aside on Windows, it goes at the next update
	}
	keep := self + ".prev-" + ver
	if os.Rename(aside, keep) != nil {
		os.Remove(aside) // still running on Windows: it goes at the next update
		return
	}
	for _, p := range beside(self, ".prev-") {
		if p != keep && os.Remove(p) != nil {
			os.Rename(p, asideName(self))
		}
	}
}

// asideName is a free name for a program moved out of the way.
func asideName(self string) string {
	aside := fmt.Sprintf("%s.old-%d", self, os.Getpid())
	for n := 2; ; n++ {
		if _, err := os.Lstat(aside); err != nil {
			return aside
		}
		aside = fmt.Sprintf("%s.old-%d-%d", self, os.Getpid(), n)
	}
}

// linkOrCopy gives the program at from a second name.
func linkOrCopy(from, to string) error {
	if os.Link(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(to)
	}
	return err
}
