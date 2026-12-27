package ui

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// Kyro Desktop's own updates: its releases on GitHub (tags desktop-v*,
// assets KyroDesktop-Setup-x64.exe, or KyroDesktop-Setup-<v>.exe as the
// first builds named it, and checksums.txt), never Kyro Code's.
// Checked a minute after start and every 2 hours (prefs.updates: notify,
// the default, tells; auto also downloads it and installs it when the app
// quits; off looks only when asked); a newer one is downloaded when asked,
// its size and SHA-256 checked against the release's checksums file, and
// installed with the per-user installer (silent) once every session has
// ended, the app started again after it. Off for development builds, a
// throwaway home and the portable app.

// releasesURL lists the releases (tests point it at a fake server).
var releasesURL = "https://api.github.com/repos/sirxsniper/kyro-harness/releases?per_page=40"

// setupAsset is the installer's name in a release (Windows x64).
const setupAsset = "KyroDesktop-Setup-x64.exe"

// updateEvery is how often a newer version is looked for.
const updateEvery = 2 * time.Hour

type updater struct {
	d      *Desktop
	mu     sync.Mutex
	info   api.UpdateInfo
	asset  releaseAsset // the newer release's installer
	sums   string       // its checksums file's address
	file   string       // the downloaded installer, checked
	busy   bool
	client *http.Client
	dir    string
	off    bool
	// feed is a test's release feed ($KYRO_DESKTOP_UPDATE_FEED, honoured
	// only with a throwaway home): checked and downloaded from like
	// GitHub's, but what it gives is never run (installed.txt in the
	// updates folder says what would have been).
	feed string
}

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type release struct {
	Tag        string         `json:"tag_name"`
	Body       string         `json:"body"`
	Page       string         `json:"html_url"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

func newUpdater(d *Desktop) *updater {
	u := &updater{d: d, client: &http.Client{Timeout: 30 * time.Minute}, dir: filepath.Join(d.Paths.Home, "cache", "updates")}
	u.off = isDev() || d.Paths.Isolated || d.Paths.Portable || runtime.GOOS != "windows"
	if f := strings.TrimSpace(os.Getenv("KYRO_DESKTOP_UPDATE_FEED")); f != "" && d.Paths.Isolated && !d.Paths.Portable && runtime.GOOS == "windows" {
		u.feed, u.off = f, false
	}
	u.info = api.UpdateInfo{Current: Version, State: "idle"}
	if u.off {
		u.info.State = "off"
	}
	return u
}

// start looks for a newer version now and then.
func (u *updater) start() {
	if u.off {
		return
	}
	go func() {
		t := time.NewTimer(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-u.d.stop:
				return
			case <-t.C:
				switch u.d.prefs.Get().Updates {
				case "off":
				case "auto":
					if u.check(context.Background()).Available {
						if err := u.download(context.Background()); err != nil {
							u.set(func(i *api.UpdateInfo) { i.State, i.Error = "failed", err.Error() })
						}
					}
				default:
					u.check(context.Background())
				}
				t.Reset(updateEvery)
			}
		}
	}()
}

func (u *updater) get() api.UpdateInfo {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.info
}

func (u *updater) set(f func(i *api.UpdateInfo)) {
	u.mu.Lock()
	f(&u.info)
	info := u.info
	u.mu.Unlock()
	u.d.emit(api.EvUpdate, info)
}

// check asks GitHub for the newest Kyro Desktop.
func (u *updater) check(ctx context.Context) api.UpdateInfo {
	if u.off {
		return u.get()
	}
	u.mu.Lock()
	if u.busy || u.info.State == "downloading" || u.info.State == "ready" {
		info := u.info
		u.mu.Unlock()
		return info
	}
	u.busy = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.busy = false; u.mu.Unlock() }()
	u.set(func(i *api.UpdateInfo) { i.State, i.Error = "checking", "" })
	rel, err := u.newest(ctx)
	if err != nil {
		u.d.log.warn("update check: %v", err)
		u.set(func(i *api.UpdateInfo) { i.State, i.Error = "failed", err.Error() })
		return u.get()
	}
	if rel == nil {
		u.set(func(i *api.UpdateInfo) { i.State, i.Available, i.Latest = "idle", false, Version })
		return u.get()
	}
	v := strings.TrimPrefix(rel.Tag, "desktop-v")
	setup, sums := releaseAssets(rel)
	if setup.URL == "" || sums == "" {
		u.set(func(i *api.UpdateInfo) {
			i.State, i.Latest, i.Available, i.Error = "failed", v, false, "the release "+v+" has no installer or no checksums file"
		})
		return u.get()
	}
	u.mu.Lock()
	u.asset, u.sums = setup, sums
	u.mu.Unlock()
	u.set(func(i *api.UpdateInfo) {
		i.State, i.Latest, i.Available, i.Notes, i.URL = "idle", v, true, rel.Body, rel.Page
	})
	return u.get()
}

// newest is the newest Kyro Desktop release newer than this one (nil:
// none).
func (u *updater) newest(ctx context.Context) (*release, error) {
	list, err := u.releases(ctx)
	if err != nil {
		return nil, err
	}
	var best *release
	for i := range list {
		r := &list[i]
		if newer(strings.TrimPrefix(r.Tag, "desktop-v"), Version) && (best == nil || newer(strings.TrimPrefix(r.Tag, "desktop-v"), strings.TrimPrefix(best.Tag, "desktop-v"))) {
			best = r
		}
	}
	return best, nil
}

// releases are Kyro Desktop's releases in the feed (no drafts, no
// pre-releases, only desktop-v tags).
func (u *updater) releases(ctx context.Context) ([]release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	feed := releasesURL
	if u.feed != "" {
		feed = u.feed
	}
	req, err := http.NewRequestWithContext(ctx, "GET", feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "kyro-desktop/"+Version)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the releases could not be read: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("the releases could not be read: %s", resp.Status)
	}
	var list []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&list); err != nil {
		return nil, fmt.Errorf("the releases could not be read: %w", err)
	}
	var out []release
	for _, r := range list {
		if !r.Draft && !r.Prerelease && strings.HasPrefix(r.Tag, "desktop-v") {
			out = append(out, r)
		}
	}
	return out, nil
}

// releaseAssets are a release's installer and its checksums file's address.
func releaseAssets(rel *release) (setup releaseAsset, sums string) {
	v := strings.TrimPrefix(rel.Tag, "desktop-v")
	for _, a := range rel.Assets {
		switch {
		case strings.EqualFold(a.Name, setupAsset):
			setup = a
		case strings.EqualFold(a.Name, "KyroDesktop-Setup-"+v+".exe") && setup.URL == "":
			setup = a
		case strings.EqualFold(a.Name, "checksums.txt"):
			sums = a.URL
		}
	}
	return setup, sums
}

// InstallVersion installs another release than the newest (Settings ›
// Updates: Install a version…, Go back to the previous version): version
// ("0.1.2", "v0.1.2"), or "" for the newest one before this. It is
// downloaded, checked and installed as InstallUpdate does it.
func (d *Desktop) InstallVersion(version string) error {
	u := d.upd
	if u.off {
		return errors.New("this build of Kyro Desktop is not updated by itself")
	}
	if err := u.choose(context.Background(), version); err != nil {
		return err
	}
	return d.InstallUpdate()
}

// choose makes a release the one InstallUpdate installs: version, or ""
// for the newest one before this.
func (u *updater) choose(ctx context.Context, version string) error {
	want := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(version), "desktop-"), "v")
	if want != "" && want == strings.TrimPrefix(Version, "v") {
		return fmt.Errorf("Kyro Desktop %s is the version running", want)
	}
	list, err := u.releases(ctx)
	if err != nil {
		return err
	}
	var pick *release
	for i := range list {
		v := strings.TrimPrefix(list[i].Tag, "desktop-v")
		switch {
		case want != "":
			if v == want {
				pick = &list[i]
			}
		case newer(Version, v) && (pick == nil || newer(v, strings.TrimPrefix(pick.Tag, "desktop-v"))):
			pick = &list[i]
		}
	}
	if pick == nil {
		if want == "" {
			return errors.New("there is no earlier Kyro Desktop to go back to")
		}
		return fmt.Errorf("there is no Kyro Desktop %s release", want)
	}
	v := strings.TrimPrefix(pick.Tag, "desktop-v")
	setup, sums := releaseAssets(pick)
	if setup.URL == "" || sums == "" {
		return fmt.Errorf("the release %s has no installer or no checksums file", v)
	}
	u.mu.Lock()
	u.asset, u.sums, u.file = setup, sums, ""
	u.mu.Unlock()
	u.set(func(i *api.UpdateInfo) { i.State, i.Latest, i.Error, i.URL = "idle", v, "", pick.Page })
	return nil
}

// newer reports whether version a is newer than b (1.2.10 > 1.2.9; a
// "-dev" or other suffix counts as before its number).
func newer(a, b string) bool {
	pa, sa := versionParts(a)
	pb, sb := versionParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return sa == "" && sb != ""
}

func versionParts(v string) ([3]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	suffix := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v, suffix = v[:i], v[i:]
	}
	var out [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out, suffix
}

// download fetches the installer, checks it and keeps it ready.
func (u *updater) download(ctx context.Context) error {
	u.mu.Lock()
	a, sums, file := u.asset, u.sums, u.file
	u.mu.Unlock()
	if file != "" {
		return nil
	}
	if a.URL == "" {
		return errors.New("no newer version is known: check first")
	}
	want, err := u.checksum(ctx, sums, a.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	dst := filepath.Join(u.dir, filepath.Base(a.Name))
	part := dst + ".part"
	u.set(func(i *api.UpdateInfo) { i.State, i.Progress, i.Error = "downloading", 0, "" })
	req, err := http.NewRequestWithContext(ctx, "GET", a.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "kyro-desktop/"+Version)
	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("the download failed: %s", resp.Status)
	}
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	var got int64
	last := time.Now()
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			got += int64(n)
			if a.Size > 0 && got > a.Size {
				out.Close()
				os.Remove(part)
				return errors.New("the download is bigger than the release says")
			}
			h.Write(buf[:n])
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				os.Remove(part)
				return err
			}
			if time.Since(last) > 250*time.Millisecond && a.Size > 0 {
				last = time.Now()
				p := float64(got) / float64(a.Size)
				u.set(func(i *api.UpdateInfo) { i.Progress = p })
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.Remove(part)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(part)
		return err
	}
	if a.Size > 0 && got != a.Size {
		os.Remove(part)
		return fmt.Errorf("the download is %d bytes, the release says %d", got, a.Size)
	}
	if sum := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(sum, want) {
		os.Remove(part)
		return errors.New("the download does not match the release's checksum: it was not kept")
	}
	if err := os.Rename(part, dst); err != nil {
		os.Remove(part)
		return err
	}
	u.mu.Lock()
	u.file = dst
	u.mu.Unlock()
	u.set(func(i *api.UpdateInfo) { i.State, i.Progress = "ready", 1 })
	return nil
}

// checksum is the SHA-256 the release's checksums file gives a name.
func (u *updater) checksum(ctx context.Context, url, name string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "kyro-desktop/"+Version)
	resp, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("the checksums could not be read: %s", resp.Status)
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.EqualFold(strings.TrimPrefix(f[1], "*"), name) && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", errors.New("the checksums file does not name " + name)
}

// Update says whether a newer Kyro Desktop is out.
func (d *Desktop) Update(check bool) (api.UpdateInfo, error) {
	if check {
		return d.upd.check(context.Background()), nil
	}
	return d.upd.get(), nil
}

// InstallUpdate downloads (when not done yet) and installs the newer
// version: every session ends as /exit ends it, the installer runs
// silently, and the app starts again.
func (d *Desktop) InstallUpdate() error {
	u := d.upd
	if u.off {
		return errors.New("this build of Kyro Desktop is not updated by itself")
	}
	if err := u.download(context.Background()); err != nil {
		u.set(func(i *api.UpdateInfo) { i.State, i.Error = "failed", err.Error() })
		return err
	}
	u.mu.Lock()
	file := u.file
	u.mu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.quitting = true
	d.mu.Unlock()
	d.stopAll()
	if err := u.run(file, exe); err != nil {
		return err
	}
	if d.app != nil {
		d.app.Quit()
	}
	return nil
}

// runInstaller starts a shell of its own that waits for this app to end,
// runs the installer silently, then starts the app again (restart: its
// path; "": it stays closed).
func runInstaller(file, restart string) error {
	line := fmt.Sprintf(`/s /c "ping -n 3 127.0.0.1 >nul & "%s" /S"`, file)
	if restart != "" {
		line = fmt.Sprintf(`/s /c "ping -n 3 127.0.0.1 >nul & "%s" /S & start "" "%s""`, file, restart)
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
	hideConsole(cmd)
	setRawArgs(cmd, line)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the installer could not start: %w", err)
	}
	cmd.Process.Release()
	return nil
}

// installOnQuit installs a downloaded newer version as the app quits, when
// prefs.updates is auto: the sessions have ended; the app is not started
// again (the next start is the new version).
func (u *updater) installOnQuit() {
	if u.off || u.d.prefs.Get().Updates != "auto" {
		return
	}
	u.mu.Lock()
	ready, file := u.info.State == "ready", u.file
	u.mu.Unlock()
	if !ready || file == "" {
		return
	}
	if err := u.run(file, ""); err != nil {
		u.d.log.warn("the update could not be installed as the app quit: %v", err)
	}
}

// run starts the downloaded installer (runInstaller); from a test's feed it
// only writes down what it would have run.
func (u *updater) run(file, restart string) error {
	if u.feed != "" {
		line := fmt.Sprintf("%s /S\nrestart %s\n", file, restart)
		return os.WriteFile(filepath.Join(u.dir, "installed.txt"), []byte(line), 0o600)
	}
	return runInstaller(file, restart)
}
