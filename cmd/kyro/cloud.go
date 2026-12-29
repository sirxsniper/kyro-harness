package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// Kyro Cloud is a provider Kyro makes itself, never saved: one for each
// Kyro console that signs in with a Kyro account (signed in or not: a saved
// "Kyro Cloud/Sparky" stays usable and says to sign in while it is not), at
// the console's /v1/cloud, carrying that console's sign-in. A console set up
// with a key has none: Kyro Cloud is only for a Kyro account's sign-in.

const (
	kyroCloudPreset = "kyro-cloud"
	kyroCloudName   = "Kyro Cloud"
)

func init() { config.Virtual = cloudProviders }

// cloudConsoles are the consoles Kyro Cloud can come through: Kyro
// consoles that use their sign-in (OpenAI-compatible).
func cloudConsoles(s *config.Settings) []config.Provider {
	var out []config.Provider
	for _, p := range s.Providers {
		if usesSignIn(p) && p.Kind != provider.KindAnthropic {
			out = append(out, p)
		}
	}
	return out
}

// cloudProviders are the Kyro Cloud providers of s: "Kyro Cloud", or
// "Kyro Cloud · <console>" for each when there are several consoles.
func cloudProviders(s *config.Settings) []config.Provider {
	consoles := cloudConsoles(s)
	var out []config.Provider
	for _, p := range consoles {
		name := kyroCloudName
		if len(consoles) > 1 {
			name += " · " + p.Name
		}
		out = append(out, config.Provider{Name: name, Kind: provider.KindOpenAI, BaseURL: strings.TrimRight(p.BaseURL, "/") + "/cloud",
			Preset: kyroCloudPreset, Via: p.Name})
	}
	return out
}

// isCloud reports a Kyro Cloud provider.
func isCloud(p config.Provider) bool { return p.Preset == kyroCloudPreset && p.Via != "" }

// cloudConsole is the console Kyro Cloud's tools go through: the first one
// signed in, else the first that could be; keyed reports a Kyro console
// set up with a key (which gets no Kyro Cloud) when there is none.
func cloudConsole(s *config.Settings) (p config.Provider, ok, keyed bool) {
	consoles := cloudConsoles(s)
	for _, c := range consoles {
		if signin.SignedIn(c.Name) {
			return c, true, false
		}
	}
	if len(consoles) > 0 {
		return consoles[0], true, false
	}
	for _, c := range s.Providers {
		if c.Preset == kyroPreset && (c.KeyName != "" || c.KeyEnv != "") {
			keyed = true
		}
	}
	return config.Provider{}, false, keyed
}

// cloudCache is what the console last answered of Kyro Cloud, kept in
// <home>/cache/kyro-cloud/<console>.json, so a start with no answer in 3 s
// (Cloudflare slow, the console restarting, a moment offline) lists the
// same tools, the same bytes, as the last one. It holds no token.
type cloudCache struct {
	State   cloud.State `json:"state"`
	Caps    cloud.Caps  `json:"caps"`
	Account string      `json:"account_id"`
	At      time.Time   `json:"at"`
}

// cloudCacheLife is how long a kept state stands in for an answer.
const cloudCacheLife = 7 * 24 * time.Hour

var cloudCacheMu sync.Mutex

func cloudCachePath(console string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(console) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	h := sha256.Sum256([]byte(console))
	return config.Path("cache", "kyro-cloud", b.String()+"-"+hex.EncodeToString(h[:4])+".json")
}

// signInID names the console's sign-in as it is now (its console and when
// it signed in), never a token: a new sign-in, another account's maybe,
// does not take the last one's state; "" with none.
func signInID(console string) string {
	st := signin.For(console).Stored()
	if st == nil || st.Access == "" && st.Refresh == "" {
		return ""
	}
	h := sha256.Sum256([]byte(signin.Console(st.Console) + "\n" + st.SignedIn.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(h[:8])
}

func readCloudCache(console string) (cloudCache, bool) {
	cloudCacheMu.Lock()
	defer cloudCacheMu.Unlock()
	b, err := os.ReadFile(cloudCachePath(console))
	if err != nil {
		return cloudCache{}, false
	}
	var c cloudCache
	if json.Unmarshal(b, &c) != nil {
		return cloudCache{}, false
	}
	return c, true
}

// writeCloudCache keeps what the console answered: written whole (a file
// renamed over it), only for you to read.
func writeCloudCache(console string, c cloudCache) {
	cloudCacheMu.Lock()
	defer cloudCacheMu.Unlock()
	path := cloudCachePath(console)
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".kyro-cloud-*.tmp")
	if err != nil {
		return
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		os.Chmod(f.Name(), 0o600)
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
}

// forgetCloud deletes the kept state of a console (a sign-out).
func forgetCloud(console string) {
	cloudCacheMu.Lock()
	defer cloudCacheMu.Unlock()
	os.Remove(cloudCachePath(console))
}

// cloudStart is everything a start knows of Kyro Cloud: the service (nil
// while off), its state and caps, and the screens' status.
type cloudStart struct {
	svc    *cloud.Service
	st     cloud.State
	caps   cloud.Caps
	status cloud.Status
}

// toolsOffLine says Kyro Cloud's tools are off in the settings.
const toolsOffLine = "Kyro Cloud's tools are off in Kyro's settings (kyro_cloud.tools)."

// cloudService asks the console what Kyro Cloud is for this account
// (within ctx: 3 s at a start) and keeps the answer in the cache. With no
// answer it takes the cache's state when it is for this sign-in and less
// than 7 days old, else "unreachable" (no tools). Its caps are the
// console's, or, when the console says it has no news of its service
// (upstream "down" or "unknown"), the cache's (else the console's built-in
// ones), so the tools' definitions stay the same bytes. With upstream "ok"
// a null images or songs is news: the service has none (no make_song).
func cloudService(ctx context.Context, s *config.Settings, root string) cloudStart {
	p, ok, keyed := cloudConsole(s)
	if !ok {
		out := cloudStart{st: cloud.State{Code: "no_console"}, status: cloud.Status{State: "no_console"}}
		if keyed {
			out.st = cloud.State{Code: "key_console", Line: "Kyro Cloud needs your Kyro account sign-in; this server uses a key."}
			out.status = cloud.Status{State: "key_console", Line: out.st.Line}
		}
		return out
	}
	svc := cloudServiceFor(p, s)
	acct := signInID(p.Name)
	cached, have := readCloudCache(p.Name)
	fresh := have && acct != "" && cached.Account == acct && time.Since(cached.At) < cloudCacheLife
	var caps cloud.Caps
	var st cloud.State
	if acct == "" {
		st = cloud.State{Code: cloud.CodeSignedOut, Line: "Kyro Cloud needs your Kyro sign-in on " + p.Name + ": sign in with /connect."}
	} else {
		caps, st = cloud.Probe(ctx, svc.HTTP, svc.Base, p.Name)
	}
	switch {
	case st.On:
		if caps.NoNews() {
			switch {
			case fresh && cached.State.On:
				caps = cached.Caps
			case !caps.Whole():
				chat := caps.Chat
				caps = cloud.Defaults()
				if len(chat) > 0 {
					caps.Chat = chat
				}
			}
		}
		writeCloudCache(p.Name, cloudCache{State: st, Caps: caps, Account: acct, At: time.Now()})
	case st.Code == cloud.CodeSignedOut:
		forgetCloud(p.Name)
	case st.Answered():
		writeCloudCache(p.Name, cloudCache{State: st, Account: acct, At: time.Now()})
	case fresh:
		st, caps = cached.State, cached.Caps
	}
	return cloudOf(svc, st, caps, s, root)
}

// cloudCached is cloudService without asking: the cache's state for this
// sign-in, for a start that does not wait (the screen asks right after).
func cloudCached(s *config.Settings, root string) cloudStart {
	p, ok, _ := cloudConsole(s)
	if !ok {
		return cloudService(context.Background(), s, root) // asks nothing either
	}
	svc := cloudServiceFor(p, s)
	acct := signInID(p.Name)
	cached, have := readCloudCache(p.Name)
	if acct == "" || !have || cached.Account != acct || time.Since(cached.At) >= cloudCacheLife {
		st := cloud.State{Code: cloud.CodeUnreachable, Line: "Kyro Cloud has not answered through " + p.Name + " yet."}
		if acct == "" {
			st = cloud.State{Code: cloud.CodeSignedOut, Line: "Kyro Cloud needs your Kyro sign-in on " + p.Name + ": sign in with /connect."}
		}
		return cloudOf(svc, st, cloud.Caps{}, s, root)
	}
	return cloudOf(svc, cached.State, cached.Caps, s, root)
}

// cloudKept is a start's Kyro Cloud from the state last answered, when it
// is fresh (under cloudCacheLife, for the same sign-in), or when there is
// nothing to ask (no console, a key, signed out): a run without the screen
// starts on it as the screen does, and the console's answer, asked beside
// the run, is kept for the next start. False: a start must wait for it.
func cloudKept(s *config.Settings, root string) (cloudStart, bool) {
	p, ok, _ := cloudConsole(s)
	if !ok || signInID(p.Name) == "" {
		return cloudService(context.Background(), s, root), true // asks nothing
	}
	cached, have := readCloudCache(p.Name)
	if !have || cached.Account != signInID(p.Name) || time.Since(cached.At) >= cloudCacheLife {
		return cloudStart{}, false
	}
	return cloudOf(cloudServiceFor(p, s), cached.State, cached.Caps, s, root), true
}

// cloudServiceFor is the service through console p, on its sign-in.
func cloudServiceFor(p config.Provider, s *config.Settings) *cloud.Service {
	base := strings.TrimRight(p.BaseURL, "/") + "/cloud"
	return &cloud.Service{Base: base, Console: p.Name, Home: config.Dir(), Folder: s.KyroCloud.Folder,
		HTTP: &http.Client{Transport: signin.For(p.Name).Wrap(provider.Transport(), base)}}
}

// cloudOf is a start's Kyro Cloud of a state: the service only while on,
// the tools off when the settings say so.
func cloudOf(svc *cloud.Service, st cloud.State, caps cloud.Caps, s *config.Settings, root string) cloudStart {
	folder := ""
	if root != "" {
		folder = cloud.FolderPath(svc.Home, root, svc.Folder)
	}
	out := cloudStart{st: st, caps: caps, status: cloud.StatusOf(st, caps, svc.Console, folder)}
	if !st.On {
		return out
	}
	svc.Caps = caps
	out.svc = svc
	if !s.KyroCloud.ToolsOn() {
		out.svc, out.st = nil, cloud.State{Code: "tools_off", Line: toolsOffLine}
	}
	return out
}

// newCloudLive is the live state of a session, from its start; a call that
// finds Kyro Cloud switched off keeps that in the cache.
func newCloudLive(c cloudStart, s *config.Settings) *cloud.Live {
	l := cloud.NewLive(c.svc, c.st, c.caps)
	l.Changed = func(st cloud.State) {
		if p, ok, _ := cloudConsole(s); ok {
			if acct := signInID(p.Name); acct != "" {
				writeCloudCache(p.Name, cloudCache{State: st, Account: acct, At: time.Now()})
			}
		}
	}
	return l
}

// cloudModelsError is the start's words for a saved Kyro Cloud model whose
// list could not be read: an older console (404) is not on, and says so.
func cloudModelsError(p config.Provider, err error) error {
	var ae *provider.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return errors.New(cloud.NotOnLine(p.Via))
	}
	return nil
}

// cloudAccount is a Kyro Cloud row's account words for /connect.
func cloudAccount(st cloud.State, via string) string {
	switch st.Code {
	case "":
		if st.On {
			return "on · through " + via + " with your Kyro sign-in"
		}
		return "no answer from " + via
	case cloud.CodeOff:
		return "switched off for your account on " + via
	case cloud.CodeOffAll:
		return "switched off on " + via
	case cloud.CodeSignedOut, cloud.CodeNeedsSignIn:
		return "sign in to " + via + " first (/connect)"
	case cloud.CodeNotSetUp:
		return "not set up on " + via
	case "tools_off":
		return "on · through " + via + " with your Kyro sign-in · its tools are off (kyro_cloud.tools)"
	}
	return "no answer from " + via
}

// cloudDetail is what a Kyro Cloud row says it has: "chat: Sparky ·
// pictures · songs".
func cloudDetail(caps cloud.Caps) string {
	var ids []string
	for _, c := range caps.Chat {
		ids = append(ids, c.ID)
	}
	d := "chat: " + strings.Join(ids, ", ")
	if len(ids) == 0 {
		d = "chat"
	}
	if caps.Images != nil {
		d += " · pictures"
	}
	if caps.Songs != nil {
		d += " · songs"
	}
	return d
}

// cloudRow is /connect's row of a Kyro Cloud provider: whether it is on for
// this account, through which console, and what it has.
func cloudRow(ctx context.Context, p config.Provider, s *config.Settings) tui.ConnRow {
	row := tui.ConnRow{Name: p.Name, Kind: kyroCloudName, Address: p.BaseURL, Ping: "—"}
	via, ok := s.Provider(p.Via)
	if !ok {
		row.Account = "its console " + p.Via + " is not set up"
		return row
	}
	svc := cloudServiceFor(via, s)
	began := time.Now()
	caps, st := cloud.Probe(ctx, svc.HTTP, svc.Base, p.Via)
	if st.Answered() {
		row.OK, row.Ping = true, strconv.FormatInt(time.Since(began).Milliseconds(), 10)+" ms"
	}
	if st.On && !s.KyroCloud.ToolsOn() {
		st = cloud.State{On: true, Code: "tools_off"}
	}
	row.Account = cloudAccount(st, p.Via)
	if st.On {
		row.Detail = cloudDetail(caps)
	} else {
		row.Detail = st.Line
	}
	return row
}
