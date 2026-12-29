package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"fmt"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"golang.org/x/term"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// githubToken finds a GitHub token when there is one, only to lift GitHub's
// rate limit: KYRO_GITHUB_TOKEN, GITHUB_TOKEN, or the GitHub CLI's sign-in.
// Only kyro update, which you run, sends it. What Kyro asks GitHub by itself
// (the check for a new version, and the install when Updates is automatic)
// goes without one, so GitHub cannot tell whose Kyro asked.
func githubToken() string {
	for _, e := range []string{"KYRO_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if v := os.Getenv(e); v != "" {
			return v
		}
	}
	if out, err := exec.Command("gh", "auth", "token").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

type release struct {
	Tag    string  `json:"tag_name"`
	Assets []asset `json:"assets"`
}

type asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// ghGet asks GitHub's API for url, with token when it is not "" (see
// githubToken).
func ghGet(ctx context.Context, url, accept, token string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		switch resp.StatusCode {
		case 404:
			return nil, errors.New("release not found on GitHub")
		case 403, 429:
			if token != "" {
				return nil, errors.New("GitHub limits how often one account can ask: try again later")
			}
			return nil, errors.New("GitHub limits how often one address can ask: try again later, or set KYRO_GITHUB_TOKEN")
		}
		return nil, fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	return resp, nil
}

func assetName() string {
	n := fmt.Sprintf("kyro-%s-%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return n
}

// latestRelease reads the newest release from GitHub, with token when it is
// not "".
func latestRelease(ctx context.Context, token string) (*release, error) {
	resp, err := ghGet(ctx, releasesURL, "application/vnd.github+json", token)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// maxDownload is the largest build Kyro downloads.
const maxDownload = 200 << 20

// installRelease downloads this system's build, with token when it is not
// "", checks it and replaces the running program. Nothing is installed
// unless the release's checksums.txt has the build's checksum and the
// download matches it.
func installRelease(ctx context.Context, rel *release, token string, say func(string)) error {
	var bin, sums *asset
	for i, a := range rel.Assets {
		switch a.Name {
		case assetName():
			bin = &rel.Assets[i]
		case "checksums.txt":
			sums = &rel.Assets[i]
		}
	}
	if bin == nil {
		return fmt.Errorf("release %s has no build for %s/%s", rel.Tag, runtime.GOOS, runtime.GOARCH)
	}
	if sums == nil {
		return fmt.Errorf("release %s has no checksums.txt, so the download cannot be checked; nothing was installed", rel.Tag)
	}
	get := func(a *asset) ([]byte, error) {
		r, err := ghGet(ctx, fmt.Sprintf("%sassets/%d", releasesAPI(), a.ID), "application/octet-stream", token)
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		return readDownload(r.Body, a.Name, a.Size, r.ContentLength)
	}
	say("Downloading Kyro " + rel.Tag + "…")
	data, err := get(bin)
	if err != nil {
		return err
	}
	list, err := get(sums)
	if err != nil {
		return err
	}
	if err := verifyDownload(data, list, assetName()); err != nil {
		return err
	}
	self, err := programPath()
	if err != nil {
		return err
	}
	return replaceProgram(self, data, runtime.GOOS == "windows")
}

// readDownload reads a whole download, refusing one cut short or longer
// than it should be: size is what the release says, length what the server
// sent (each -1 or 0 when not known).
func readDownload(r io.Reader, name string, size, length int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("the download of %s broke off (%v); nothing was installed", name, err)
	}
	n := int64(len(b))
	switch {
	case n > maxDownload:
		return nil, fmt.Errorf("%s is larger than %d MB; nothing was installed", name, maxDownload>>20)
	case size > 0 && n != size, length > 0 && n != length:
		return nil, fmt.Errorf("the download of %s is incomplete (%d bytes); nothing was installed", name, n)
	}
	return b, nil
}

// verifyDownload checks data against its line in checksums.txt.
func verifyDownload(data, sums []byte, name string) error {
	want := ""
	for _, l := range strings.Split(string(sums), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return fmt.Errorf("checksums.txt has no checksum for %s; nothing was installed", name)
	}
	h := sha256.Sum256(data)
	if want != hex.EncodeToString(h[:]) {
		return errors.New("checksum does not match; the download was not installed")
	}
	return nil
}

// replaceProgram puts data in place of the program at self, through a file of
// its own in the same folder. With moveAside (Windows) the running program
// cannot be replaced, only moved aside: it goes to self.old-<pid> and comes
// back if the new one cannot be put in place. The program replaced is kept
// for kyro update --previous (keepProgram); copies moved aside before are
// removed where they no longer run.
func replaceProgram(self string, data []byte, moveAside bool) error {
	f, err := os.CreateTemp(filepath.Dir(self), filepath.Base(self)+".new-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o755)
	}
	if err == nil {
		err = swapProgram(self, tmp, moveAside)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// swapProgram puts the program at tmp in place of the one at self, which it
// keeps (see replaceProgram).
func swapProgram(self, tmp string, moveAside bool) error {
	for _, p := range beside(self, ".old") {
		os.Remove(p) // one still running stays, for next time
	}
	ver, aside := programVersion(self), asideName(self)
	if !moveAside {
		if ver != "" && linkOrCopy(self, aside) != nil {
			ver = "" // an update matters more than a way back
		}
		if err := os.Rename(tmp, self); err != nil {
			os.Remove(aside)
			return err
		}
		keepProgram(self, aside, ver)
		return nil
	}
	if err := os.Rename(self, aside); err != nil {
		return err
	}
	if err := os.Rename(tmp, self); err != nil {
		if rerr := os.Rename(aside, self); rerr != nil {
			return fmt.Errorf("%v; the program before the update could not be put back either: it is %s", err, aside)
		}
		return err
	}
	keepProgram(self, aside, ver)
	return nil
}

// newer reports whether version a is newer than b (v1.2.3 style).
func newer(a, b string) bool {
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.SplitN(v, "-", 2)[0], "v")
		var out []int
		for _, p := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	x, y := parse(a), parse(b)
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

// updateLatest is a plain kyro update: the newest version, and a held one is
// let go of. You run it, so it sends your GitHub token when there is one.
func updateLatest() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	token := githubToken()
	rel, err := latestRelease(ctx, token)
	if err != nil {
		return err
	}
	if !newer(rel.Tag, version.Version) && !strings.Contains(version.Version, "-") {
		noteUpdate(rel.Tag, false)
		tui.Say("ok", "Kyro "+version.Version+" is the latest version.")
		return letGo()
	}
	// While it replaces the program, kyro --kill leaves it alone.
	reg, _ := bg.Register(bg.Entry{Kind: bg.KindUpdate, State: bg.StateWorking}, version.Version)
	defer reg.Close()
	if err := installRelease(ctx, rel, token, func(s string) { tui.Say("", s) }); err != nil {
		return err
	}
	noteUpdate(rel.Tag, true)
	tui.Say("ok", "Updated to "+rel.Tag+". Start kyro again to use it.")
	if line := stillRunning(rel.Tag); line != "" {
		tui.Say("dim", line)
	}
	return letGo()
}

// letGo ends a hold, if there is one, and says so.
func letGo() error {
	held := config.HeldVersion()
	if err := config.EndHold(); err != nil {
		return fmt.Errorf("Kyro is still held at %s: %w", held, err)
	}
	if held != "" {
		tui.Say("ok", "No longer held at "+held+": newer versions are said or installed again, as Updates in /settings says.")
	}
	return nil
}

// stillRunning says how many background sessions still run an older
// version after an update to tag ("" for none).
func stillRunning(tag string) string {
	sessions, _ := bg.Clean()
	n := 0
	old := ""
	for _, e := range sessions {
		if e.Version != tag && e.Kind == bg.KindRemote { // a kyro bg task ends by itself
			n++
			old = e.Version
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("1 background session still runs %s: kyro stop all, then start it again to use %s.", old, tag)
	}
	return fmt.Sprintf("%d background sessions still run other versions: kyro stop all, then start them again to use %s.", n, tag)
}

// Kyro looks for a newer release at start, when the last look is over an
// hour old, and every 2 hours while it runs. Every Kyro on the computer
// shares what the last one found (update.json), so a session whose tick
// finds a look younger than that asks GitHub nothing. One request at a
// time, with a short timeout and no retry: offline, the next try is a
// whole interval later; when GitHub says its rate limit is reached, none
// goes before the time it gives. A new version is then said (Updates:
// notify), or installed in the background (auto) by one Kyro only, once.
const (
	updateStartAge = time.Hour       // at start: ask when the last check is older
	updateEvery    = 2 * time.Hour   // while running: a tick, asking when the last check is older
	updateAskFor   = 6 * time.Second // one request, no retry
	updateWaitMax  = 6 * time.Hour   // the longest a rate limit holds the next request back
	updateLockOld  = 10 * time.Minute
)

// releasesURL is where the newest release is read.
var releasesURL = "https://api.github.com/repos/" + version.Repo + "/releases/latest"

// releasesAPI is the address the releases are under.
func releasesAPI() string { return strings.TrimSuffix(releasesURL, "latest") }

// updateCache is update.json, shared by every Kyro on the computer.
type updateCache struct {
	Checked   time.Time `json:"checked"`
	Latest    string    `json:"latest"`
	ETag      string    `json:"etag,omitempty"`
	NotBefore time.Time `json:"not_before,omitempty"` // GitHub's rate limit said so
	Installed string    `json:"installed,omitempty"`  // auto installed; no other session installs it again
}

// updater checks for a newer release and, set to automatic, installs it.
type updater struct {
	now     func() time.Time
	ask     func(ctx context.Context, etag string) (tag, newETag string, same bool, retryAt time.Time, err error)
	install func(ctx context.Context, tag string) error
	path    string        // ~/.kyro/update.json
	version string        // the running build's
	mode    func() string // s.Updates, read at every check: notify (""), auto, off
	held    func() string // the version held, read at every check: another terminal may have held one since
}

// newUpdater is the updater for the settings s, asking GitHub.
func newUpdater(s *config.Settings) *updater {
	return &updater{
		now: time.Now, ask: askRelease, install: installTag,
		path: config.Path("update.json"), version: version.Version,
		mode: func() string { return s.Updates }, held: config.HeldVersion,
	}
}

// devBuild reports a build that is never updated: one made from the source.
func devBuild(v string) bool {
	return v == "" || strings.Contains(v, "dev") || strings.Contains(v, "test")
}

// check reads update.json, asks GitHub when the last look there is maxAge
// old or more (and no rate limit holds it back), and says what there is:
// nothing when this is the newest version, a version is held, Updates is off
// or the build is a test one.
func (u *updater) check(ctx context.Context, maxAge time.Duration) tui.UpdateState {
	mode := u.mode()
	if mode == "off" || devBuild(u.version) || u.held != nil && u.held() != "" {
		return tui.UpdateState{}
	}
	now := u.now()
	c := u.read(now)
	if now.Sub(c.Checked) >= maxAge && !now.Before(c.NotBefore) {
		actx, cancel := context.WithTimeout(ctx, updateAskFor)
		tag, etag, same, retryAt, err := u.ask(actx, c.ETag)
		cancel()
		switch {
		case !retryAt.IsZero():
			c.NotBefore = minTime(retryAt, now.Add(updateWaitMax))
		case err == nil && !same && tag != "":
			c.Latest, c.ETag = tag, etag
		}
		c.Checked = now // offline too: the next try is a whole interval later
		u.write(c)
	}
	if c.Latest == "" || !newer(c.Latest, u.version) {
		return tui.UpdateState{}
	}
	st := tui.UpdateState{Latest: c.Latest}
	if mode != "auto" {
		return st
	}
	if c.Installed == c.Latest {
		st.Installed = true
		return st
	}
	unlock, ok := u.lock(now)
	if !ok {
		return st // another Kyro installs it now; the next look says so
	}
	defer unlock()
	if u.held != nil && u.held() != "" {
		return tui.UpdateState{}
	}
	if c = u.read(now); c.Installed == st.Latest {
		st.Installed = true
		return st
	}
	if err := u.install(ctx, st.Latest); err != nil {
		st.Failed = strings.TrimRight(err.Error(), ".")
		return st
	}
	c.Installed = st.Latest
	u.write(c)
	st.Installed = true
	return st
}

// read is update.json as it is; missing or broken, it is an old one, and a
// look dated in the future counts as none.
func (u *updater) read(now time.Time) updateCache {
	var c updateCache
	if b, err := os.ReadFile(u.path); err == nil && json.Unmarshal(b, &c) != nil {
		c = updateCache{}
	}
	if c.Checked.After(now) {
		c.Checked = time.Time{}
	}
	if c.NotBefore.After(now.Add(updateWaitMax)) {
		c.NotBefore = time.Time{}
	}
	return c
}

// write puts update.json in place whole, through a file of its own.
func (u *updater) write(c updateCache) {
	b, _ := json.MarshalIndent(c, "", "  ")
	os.MkdirAll(filepath.Dir(u.path), 0o700)
	f, err := os.CreateTemp(filepath.Dir(u.path), ".update-*.json")
	if err != nil {
		return
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), u.path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
}

// lock takes update.lock beside update.json, so only one Kyro installs; a
// lock older than updateLockOld was left by one that stopped.
func (u *updater) lock(now time.Time) (func(), bool) {
	path := filepath.Join(filepath.Dir(u.path), "update.lock")
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, true
		}
		fi, serr := os.Stat(path)
		if serr != nil || now.Sub(fi.ModTime()) < updateLockOld {
			return nil, false
		}
		os.Remove(path)
	}
	return nil, false
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// askRelease asks GitHub for the newest release's tag, once: same when it
// answers that nothing changed since etag (which its rate limit does not
// count); retryAt when it says how long to wait. Kyro asks by itself, so no
// GitHub token goes with it.
func askRelease(ctx context.Context, etag string) (tag, newETag string, same bool, retryAt time.Time, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		return "", "", false, time.Time{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", false, time.Time{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		var rel release
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
			return "", "", false, time.Time{}, err
		}
		return rel.Tag, resp.Header.Get("ETag"), false, time.Time{}, nil
	case http.StatusNotModified:
		return "", etag, true, time.Time{}, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		return "", "", false, rateLimitEnds(resp.Header, time.Now()), fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	return "", "", false, time.Time{}, fmt.Errorf("GitHub answered %d", resp.StatusCode)
}

// rateLimitEnds is when GitHub says to ask again: Retry-After seconds, else
// the X-RateLimit-Reset time, else a minute from now.
func rateLimitEnds(h http.Header, now time.Time) time.Time {
	if n, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && n > 0 {
		return now.Add(time.Duration(n) * time.Second)
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-RateLimit-Reset")), 10, 64); err == nil && n > 0 {
		return time.Unix(n, 0)
	}
	return now.Add(time.Minute)
}

// installTag installs the release tag in the background: downloaded,
// checked against its checksums and put in place of the program, which
// keeps running (on Windows it is moved aside). Kyro does it by itself, so
// no GitHub token goes with it.
func installTag(ctx context.Context, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	rel, err := latestRelease(ctx, "")
	if err != nil {
		return err
	}
	if rel.Tag != tag {
		return fmt.Errorf("GitHub now has %s, not %s", rel.Tag, tag)
	}
	return installRelease(ctx, rel, "", func(string) {})
}

// updateCheck is the screen's check: at start the last look may be an hour
// old, while running 2 hours.
func updateCheck(u *updater) func(ctx context.Context, startup bool) tui.UpdateState {
	return func(ctx context.Context, startup bool) tui.UpdateState {
		if startup {
			return u.check(ctx, updateStartAge)
		}
		return u.check(ctx, updateEvery)
	}
}

// noteUpdate records what kyro update found and did in update.json, so the
// screen's checks agree with it.
func noteUpdate(tag string, installed bool) {
	u := newUpdater(&config.Settings{})
	c := u.read(time.Now())
	c.Checked, c.Latest = time.Now(), tag
	if installed {
		c.Installed = tag
	}
	u.write(c)
}

// runSessions lists the sessions in the current folder.
func runSessions() error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	config.MoveProjectData(root)
	list := session.List(config.Path("sessions", config.ProjectSlug(root)))
	if len(list) == 0 {
		tui.Say("", "No sessions in this folder yet.")
		return nil
	}
	tui.Say("title", fmt.Sprintf("%d sessions in this folder", len(list)))
	last := ""
	if l, ok := bg.ReadLast(root); ok {
		last = absPath(l.Log)
	}
	for i, si := range list {
		fmt.Println(sessionRow(i+1, si, absPath(si.Path) == last && last != "", session.InUse(si.Path)))
	}
	fmt.Println("\n  " + tui.Dim("kyro --continue reopens the newest · kyro --resume <n, id or name> opens one · kyro --rc goes on with ⌁ in the same chat"))
	return nil
}

// sessionRow is one row of kyro sessions: its number, when it started, its
// title, its turns and the short id (kyro --resume takes either), ⌁ on the
// folder's last remote conversation, and "open" while another Kyro Code
// holds it.
func sessionRow(n int, si session.Info, remoteLast, open bool) string {
	mark := " "
	if remoteLast {
		mark = "⌁"
	}
	tail := fmt.Sprintf("%d turns · %s", si.Turns, session.ShortID(session.RemoteID(si.Path)))
	if open {
		tail += " · open"
	}
	return fmt.Sprintf("  %2d %s %-17s %-50s %s", n, mark, si.Started.Format("Mon 2 Jan 15:04"), si.Title, tui.Dim(tail))
}

func runDoctor() error {
	tui.Say("title", "Kyro doctor")
	self, _ := os.Executable()
	tui.Say("ok", "kyro "+version.Version+" at "+self)
	if p, err := programPath(); err == nil {
		for _, l := range updateLines(p) {
			tui.Say("dim", l)
		}
	}
	colours, full := tui.TerminalColours()
	python := func() string { return "" }
	if runtime.GOOS == "windows" {
		python = func() string { return findPython(pythonRuns) }
	}
	for _, l := range platformLines(runtime.GOOS, colours, full, tools.DefaultShell(), python) {
		tui.Say(l[0], l[1])
	}
	tui.Say(glyphLine(tui.LogoGlyphs()))
	if !config.Exists() {
		tui.Say("warn", "Not set up yet: run kyro setup")
		return nil
	}
	if sessions, _ := bg.Clean(); len(sessions) > 0 {
		tui.Say("ok", plural(len(sessions), "background session")+" run: kyro ps")
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, r := range connections(ctx, s, web.New(web.Options{ExaKey: config.GetKey(s.ExaKeyName, "EXA_API_KEY")})) {
		if r.OK {
			tui.Say("ok", fmt.Sprintf("%s · %s · %s · %s", r.Name, r.Address, r.Account, r.Ping))
		} else {
			tui.Say("warn", fmt.Sprintf("%s · %s · %s · %s", r.Name, r.Address, r.Account, r.Detail))
		}
	}
	if line := modelLine(s); line != "" {
		tui.Say("warn", line)
	}
	if root, err := os.Getwd(); err == nil {
		if line := notesLine(root); line != "" {
			tui.Say("ok", line)
		}
	}
	tui.Say("ok", "keys: kept in "+config.KeyStore())
	if note := config.KeyStoreNote(); note != "" {
		tui.Say("dim", "keys: "+note)
	}
	for _, l := range sandboxLines(s) {
		tui.Say(l[0], l[1])
	}
	if _, err := exec.LookPath("git"); err == nil {
		tui.Say("ok", "git found: snapshots and /undo work")
	} else {
		tui.Say("warn", "git not found: /undo and the done gate's change detection are off")
	}
	if _, err := exec.LookPath("rg"); err == nil {
		tui.Say("ok", "ripgrep found: fast search")
	} else {
		tui.Say("dim", "ripgrep not found: search uses the built-in engine")
	}
	if b := tools.FindBrowser(); b != "" {
		tui.Say("ok", "browser for screenshots: "+b)
	} else {
		tui.Say("warn", "no Chrome, Chromium, Edge or Brave: screenshots are off")
	}
	inPath := false
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, filepath.Base(self))); err == nil {
			inPath = true
		}
	}
	if inPath {
		tui.Say("ok", "kyro is on your PATH")
	} else {
		tui.Say("warn", "kyro is not on your PATH: open a new terminal, or add "+filepath.Dir(self))
	}
	return nil
}

// notesLine names the instruction files Kyro uses in the folder, or "".
func notesLine(root string) string {
	name, _, _ := agent.ProjectNotes(root, "")
	switch {
	case name == "":
		return ""
	case !config.IsTrusted(root):
		return "instructions in this folder: " + agent.NotesShown(name) + ", read once you trust the folder"
	}
	return "instructions in this folder: " + agent.NotesShown(name)
}

// moveKeys moves the keys an older version left in keys.json to Windows'
// store. While a Kyro that reads only the file still runs, it waits for a
// later start: that one would lose its keys at its next connection.
func moveKeys() {
	if runtime.GOOS != "windows" || len(config.FileKeyNames()) == 0 {
		return
	}
	sessions, procs := bg.Clean()
	for _, e := range append(sessions, procs...) {
		if oldKyro(e.Version) {
			return
		}
	}
	config.MoveKeys()
}

// modelLine is the doctor's line when no model is chosen with servers set
// up ("" when one is, or no server is yet: setup says that).
func modelLine(s *config.Settings) string {
	switch {
	case len(s.Providers) == 0 || config.UsableModel(s):
		return ""
	case s.Model.Provider != "":
		if _, ok := s.Provider(s.Model.Provider); !ok {
			return "model: " + s.Model.Provider + " is not set up any more; kyro asks which model to use when it starts, or pick one with /model"
		}
	}
	return "model: none chosen; kyro takes the one loaded on the console when it starts, or asks; /model picks one"
}

// platformLines are the doctor's lines about this terminal and system, each
// a Say kind and its text: how many colours the terminal shows, the shell
// commands run in and, on Windows, which Python command works.
func platformLines(goos, colours string, trueColour bool, shell string, python func() string) [][2]string {
	var out [][2]string
	switch {
	case trueColour:
		out = append(out, [2]string{"ok", "terminal: " + colours})
	case strings.HasPrefix(colours, "256"):
		out = append(out, [2]string{"ok", "terminal: " + colours})
	default:
		out = append(out, [2]string{"warn", "terminal: " + colours})
	}
	if h := colourHint(colours); !trueColour && h != "" {
		out = append(out, [2]string{"dim", "if your terminal shows true colour, " + h})
	}
	out = append(out, [2]string{"ok", "shell: " + shell})
	if goos == "windows" {
		if p := python(); p != "" {
			out = append(out, [2]string{"ok", "Python: " + p})
		} else {
			out = append(out, [2]string{"dim", "Python not found (python3, python or py -3)"})
		}
	}
	return out
}

// glyphLine is the doctor's line on the glyphs the logo is drawn with: the
// full ones, or the ones every console font has, with why.
func glyphLine(safe bool, face string) (string, string) {
	switch {
	case !safe:
		return "ok", "logo: full glyphs"
	case face != "":
		return "dim", "logo: safe glyphs (" + face + " has no quadrant blocks; Cascadia Mono shows the full logo)"
	}
	return "dim", "logo: safe glyphs (KYRO_GLYPHS=safe; KYRO_GLYPHS=full draws the full logo)"
}

// colourHint is how to have true colour when the terminal shows it but Kyro
// draws with fewer, for what settled the colours (the reason in brackets
// that TerminalColours gives): KYRO_COLOURS and the Colours setting are
// changed where they are set, and nothing helps with NO_COLOR or output
// that is not a terminal. COLORTERM is named only when it is not already
// set to true colour.
func colourHint(colours string) string {
	switch {
	case strings.Contains(colours, "(KYRO_COLOURS="):
		return "unset KYRO_COLOURS or set it to truecolor"
	case strings.Contains(colours, "(/settings"):
		return "set /settings → Colours to true colour"
	case strings.Contains(colours, "NO_COLOR"), strings.Contains(colours, "not a terminal"):
		return ""
	case strings.Contains(colours, "COLORTERM=truecolor"), strings.Contains(colours, "COLORTERM=24bit"):
		return "use /settings → Colours"
	}
	return "use /settings → Colours or COLORTERM=truecolor (over SSH: SendEnv COLORTERM in ssh_config and AcceptEnv COLORTERM on the server)"
}

// findPython is the first Python command that runs: python3, python, then
// the py launcher.
func findPython(runs func(name string, args ...string) bool) string {
	for _, c := range [][]string{{"python3"}, {"python"}, {"py", "-3"}} {
		if runs(c[0], append(c[1:], "-c", "0")...) {
			return strings.Join(c, " ")
		}
	}
	return ""
}

// pythonRuns reports whether a command exits 0 within 2 s. The Microsoft
// Store's python3 stub exits 9009.
func pythonRuns(name string, args ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run() == nil
}

// desktopSharesNote says, before everything is removed, that Kyro Desktop
// on this computer uses this folder: its memory and the skills it added
// from links are here (it shares with Kyro Code unless that is turned off
// in it); "" when it does not.
func desktopSharesNote() string {
	d, ok := product.HomeOf(product.KyroDesktop)
	if !ok || product.Get().ID != product.KyroCode.ID {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(d, "settings.json"))
	if err != nil {
		return "" // Kyro Desktop never started here
	}
	var their struct {
		Share *bool `json:"share_with_kyro_code"`
	}
	json.Unmarshal(b, &their)
	if their.Share != nil && !*their.Share {
		return ""
	}
	return "Kyro Desktop uses this folder too: removing everything also removes Kyro Desktop's memory notes and the skills it added from links."
}

// runUninstall removes Kyro: the program, the PATH line the installer added
// and, with everything, the settings, sessions, memory and stored keys.
//
//	kyro uninstall           asks which
//	kyro uninstall --all     everything, after one confirmation
//	kyro uninstall --all -y  everything, no questions
func runUninstall(args []string) error {
	all, yes := false, false
	for _, a := range args {
		switch a {
		case "--all":
			all = true
		case "--yes", "-y":
			yes = true
		}
	}
	if !yes && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("kyro uninstall asks first: run it in a terminal, or add -y (and --all to remove settings and keys too)")
	}
	shared := desktopSharesNote()
	if !yes {
		opts := []string{"Remove the program only", "Remove everything: program, settings, sessions, memory and keys", "Cancel"}
		if all {
			opts = []string{"Remove everything: program, settings, sessions, memory and keys", "Cancel"}
		}
		i, err := tui.Choose("Remove Kyro?", shared, opts, nil)
		if err != nil || i == len(opts)-1 {
			return tui.ErrCancelled
		}
		all = all || i == 1
	} else if all && shared != "" {
		tui.Say("dim", shared)
	}
	// The background sessions say bye to the console first; kyro --kill
	// leaves this one alone while it removes the program.
	reg, _ := bg.Register(bg.Entry{Kind: bg.KindUpdate, State: bg.StateWorking}, version.Version)
	defer reg.Close()
	if line := stopBackground("", "kyro uninstall"); line != "" {
		tui.Say("dim", line)
	}
	self, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	binDir := filepath.Join(config.Dir(), "bin")
	for _, p := range append(beside(self, ".prev-"), beside(self, ".old")...) {
		os.Remove(p) // the version kept from before the last update, and those moved aside
	}
	if runtime.GOOS == "windows" {
		// A running program cannot be deleted on Windows, but it can be moved
		// out of the way and deleted once it has exited.
		// Moving fails across drives: the program is then deleted where it is.
		old := filepath.Join(os.TempDir(), fmt.Sprintf("kyro-removed-%d.exe", os.Getpid()))
		if os.Rename(self, old) == nil {
			self = old
		}
	}
	if all {
		if s, err := config.Load(); err == nil {
			signOutAll(s)
			for _, p := range s.Providers {
				if p.KeyName != "" {
					config.DeleteKey(p.KeyName)
				}
			}
			if s.ExaKeyName != "" {
				config.DeleteKey(s.ExaKeyName)
			}
		}
		if err := config.DeleteAllKeys(); err != nil {
			tui.Say("warn", "Some keys are still in "+err.Error()+". Delete the entries named kyro-harness: there, in the Control Panel.")
		}
		os.RemoveAll(config.Dir())
	}
	cleaned := removePathEntry(binDir)
	links := removeLinks(binDir)
	// The program goes (on Windows once Kyro has exited), then the folders
	// left empty: the bin folder, and with everything Kyro's own.
	empty := []string{binDir}
	if all {
		empty = append(empty, config.Dir())
	}
	removeProgram(self, empty)
	msg := "Kyro removed."
	if len(cleaned) > 0 {
		msg += " Its PATH line is gone from " + strings.Join(cleaned, ", ") + "."
	}
	if len(links) > 0 {
		msg += " Its link is gone from " + strings.Join(links, ", ") + "."
	}
	tui.Say("ok", msg+" Open a new terminal to finish.")
	return nil
}

// signOutAll signs out every server signed in with a Kyro account, at the
// console too, before Kyro's folder and the sign-ins in it go.
func signOutAll(s *config.Settings) {
	for _, p := range s.Providers {
		if !signin.SignedIn(p.Name) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		signin.For(p.Name).SignOut(ctx)
		cancel()
	}
}

// deleteLaterCommand is the cmd.exe command line that deletes the program
// once Kyro has exited (a running program cannot be deleted on Windows),
// then removes the folders in dirs that are left empty. It is passed to
// cmd.exe as it is: Go's quoting of arguments does not suit cmd.exe.
func deleteLaterCommand(program string, dirs []string) string {
	line := `cmd.exe /d /c ping -n 3 127.0.0.1 >nul & del /f /q "` + program + `"`
	for _, d := range dirs {
		line += ` & rmdir "` + d + `" 2>nul`
	}
	return line
}

// removeLinks removes the links the installer made so kyro works in the
// terminal that installed it: a "kyro" in a folder on PATH, or in one of the
// folders it tries, that points at the program in binDir. Any other kyro
// stays. It returns the folders a link went from.
func removeLinks(binDir string) []string {
	if runtime.GOOS == "windows" {
		return nil
	}
	home, _ := os.UserHomeDir()
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"))
	}
	dirs = append(dirs, "/usr/local/bin", "/opt/homebrew/bin")
	want := filepath.Join(binDir, "kyro")
	var done []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" || seen[d] || d == binDir {
			continue
		}
		seen[d] = true
		p := filepath.Join(d, "kyro")
		if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if to, err := os.Readlink(p); err == nil && to == want && os.Remove(p) == nil {
			done = append(done, d)
		}
	}
	return done
}

// removePathEntry undoes what the installer added to PATH: the "# Kyro
// Harness" line and the line after it in the shell profiles, or the folder in
// the Windows user PATH. It returns where something was removed.
func removePathEntry(binDir string) []string {
	var done []string
	if runtime.GOOS == "windows" {
		ps := "$d='" + strings.ReplaceAll(binDir, "'", "''") + "'; $p=[Environment]::GetEnvironmentVariable('Path','User'); " +
			"if ($p -and ($p -split ';') -contains $d) { [Environment]::SetEnvironmentVariable('Path', (($p -split ';') | Where-Object { $_ -and $_ -ne $d }) -join ';', 'User'); 'removed' }"
		if out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).Output(); err == nil && strings.Contains(string(out), "removed") {
			done = append(done, "your user PATH")
		}
		return done
	}
	home, _ := os.UserHomeDir()
	for _, rc := range []string{".zshrc", ".bash_profile", ".bashrc", ".profile", ".config/fish/config.fish"} {
		p := filepath.Join(home, rc)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if out, changed := dropKyroLines(string(b), binDir); changed {
			if st, err := os.Stat(p); err == nil && os.WriteFile(p, []byte(out), st.Mode().Perm()) == nil {
				done = append(done, "~/"+rc)
			}
		}
	}
	return done
}

// dropKyroLines removes the installer's block from a shell profile: the
// "# Kyro Code" comment ("# Kyro Harness" from installs before the
// rename), the PATH line for binDir and the blank line the installer put
// before them.
func dropKyroLines(text, binDir string) (string, bool) {
	lines := strings.Split(text, "\n")
	var out []string
	changed := false
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		isPath := strings.Contains(l, binDir) && (strings.HasPrefix(l, "export PATH=") || strings.HasPrefix(l, "fish_add_path"))
		mark := l == "# Kyro Code" || l == "# Kyro Harness"
		if mark || isPath {
			if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" && mark {
				out = out[:n-1]
			}
			changed = true
			continue
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n"), changed
}
