package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// releases is a stand-in for GitHub's releases API: it counts the requests,
// answers 304 to its own ETag and can be down or rate limited.
type releases struct {
	srv      *httptest.Server
	asked    atomic.Int32
	mu       sync.Mutex
	tag      string
	down     bool
	limitTil time.Time // 403 with X-RateLimit-Reset until then
	etags    []string  // If-None-Match of each request
	auths    []string  // Authorization of each request
}

func newReleases(t *testing.T, tag string) *releases {
	r := &releases{tag: tag}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.asked.Add(1)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.etags = append(r.etags, req.Header.Get("If-None-Match"))
		r.auths = append(r.auths, req.Header.Get("Authorization"))
		switch {
		case r.down:
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		case !r.limitTil.IsZero():
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(r.limitTil.Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		etag := `"` + r.tag + `"`
		if req.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		json.NewEncoder(w).Encode(map[string]any{"tag_name": r.tag})
	}))
	t.Cleanup(r.srv.Close)
	old := releasesURL
	releasesURL = r.srv.URL + "/repos/sirxsniper/kyro-harness/releases/latest"
	t.Cleanup(func() { releasesURL = old })
	// A token is there, as on a computer signed in to GitHub: the checks
	// must not send it (and no gh auth token runs if one did look).
	t.Setenv("KYRO_GITHUB_TOKEN", "test-token")
	return r
}

// clock is a fake clock the tests move on.
type clock struct{ t time.Time }

func (c *clock) now() time.Time             { return c.t }
func (c *clock) add(d time.Duration) *clock { c.t = c.t.Add(d); return c }

// testUpdater is an updater for version v of Kyro in a folder of its own,
// on the fake clock, with installs counted.
func testUpdater(dir string, c *clock, v, mode string, installs *atomic.Int32) *updater {
	return &updater{
		now: c.now, ask: askRelease, path: filepath.Join(dir, "update.json"), version: v,
		mode: func() string { return mode },
		install: func(ctx context.Context, tag string) error {
			installs.Add(1)
			return nil
		},
	}
}

// At start Kyro asks only when the last look is an hour old.
func TestUpdateStartChecksAfterAnHour(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	dir, c, n := t.TempDir(), &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	u := testUpdater(dir, c, "v0.1.66", "", n)
	if st := u.check(context.Background(), updateStartAge); st.Latest != "v0.1.67" || st.Installed || r.asked.Load() != 1 {
		t.Fatalf("first start: %+v, %d requests", st, r.asked.Load())
	}
	c.add(59 * time.Minute)
	if st := u.check(context.Background(), updateStartAge); st.Latest != "v0.1.67" || r.asked.Load() != 1 {
		t.Fatalf("59 min later: %+v, %d requests", st, r.asked.Load())
	}
	c.add(2 * time.Minute)
	u.check(context.Background(), updateStartAge)
	if r.asked.Load() != 2 {
		t.Fatalf("61 min later: %d requests", r.asked.Load())
	}
	if n.Load() != 0 {
		t.Fatal("tell me installs nothing")
	}
}

// While Kyro runs it looks every 2 hours, and a look another session made
// counts: it asks nothing then.
func TestUpdateTickEveryTwoHours(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	dir, c, n := t.TempDir(), &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	other := testUpdater(dir, c, "v0.1.66", "", n)
	other.check(context.Background(), updateStartAge) // another session, at 9:00
	u := testUpdater(dir, c.add(time.Hour), "v0.1.66", "", n)
	if st := u.check(context.Background(), updateEvery); st.Latest != "v0.1.67" || r.asked.Load() != 1 {
		t.Fatalf("an hour after another session looked: %+v, %d requests", st, r.asked.Load())
	}
	c.add(time.Hour)
	u.check(context.Background(), updateEvery)
	if r.asked.Load() != 2 {
		t.Fatalf("2 hours after: %d requests", r.asked.Load())
	}
	// The newest release is this one: nothing to say.
	if st := testUpdater(dir, c, "v0.1.67", "", n).check(context.Background(), updateEvery); st != (tui.UpdateState{}) {
		t.Fatalf("up to date: %+v", st)
	}
}

// Offline: one try, then none until the next interval.
func TestUpdateOfflineNoStorm(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	r.down = true
	dir, c, n := t.TempDir(), &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	u := testUpdater(dir, c, "v0.1.66", "", n)
	if st := u.check(context.Background(), updateStartAge); st.Latest != "" || r.asked.Load() != 1 {
		t.Fatalf("down: %+v, %d requests", st, r.asked.Load())
	}
	for i := 0; i < 5; i++ {
		c.add(20 * time.Minute)
		u.check(context.Background(), updateEvery)
	}
	if r.asked.Load() != 1 {
		t.Fatalf("asked again within 2 hours: %d", r.asked.Load())
	}
	c.add(20 * time.Minute)
	r.down = false
	if st := u.check(context.Background(), updateEvery); st.Latest != "v0.1.67" || r.asked.Load() != 2 {
		t.Fatalf("2 hours on: %+v, %d", st, r.asked.Load())
	}
}

// GitHub's rate limit: nothing is asked before the time it gives.
func TestUpdateRateLimitWaits(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	dir, c, n := t.TempDir(), &clock{time.Now().Truncate(time.Second)}, &atomic.Int32{}
	r.limitTil = c.t.Add(50 * time.Minute)
	u := testUpdater(dir, c, "v0.1.66", "", n)
	u.check(context.Background(), updateStartAge)
	if r.asked.Load() != 1 {
		t.Fatal("first request")
	}
	// The next start, an hour and a half later would ask, but not before
	// the limit ends; a check after it asks.
	c.add(49 * time.Minute)
	u.check(context.Background(), 0)
	if r.asked.Load() != 1 {
		t.Fatalf("asked inside the rate limit: %d", r.asked.Load())
	}
	r.limitTil = time.Time{}
	c.add(2 * time.Minute)
	if st := u.check(context.Background(), 0); st.Latest != "v0.1.67" || r.asked.Load() != 2 {
		t.Fatalf("after it: %+v %d", st, r.asked.Load())
	}
	var cache updateCache
	b, _ := os.ReadFile(u.path)
	json.Unmarshal(b, &cache)
	if !cache.NotBefore.Equal(c.t.Add(-time.Minute)) {
		t.Fatalf("not_before = %v", cache.NotBefore)
	}
}

// 304 keeps what the last 200 said, and the ETag goes with each request.
func TestUpdateNotModifiedKeepsLatest(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	dir, c, n := t.TempDir(), &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	u := testUpdater(dir, c, "v0.1.66", "", n)
	u.check(context.Background(), updateEvery)
	c.add(3 * time.Hour)
	if st := u.check(context.Background(), updateEvery); st.Latest != "v0.1.67" {
		t.Fatalf("after a 304: %+v", st)
	}
	if fmt.Sprint(r.etags) != `[ "v0.1.67"]` {
		t.Fatalf("If-None-Match sent: %q", r.etags)
	}
}

// The checks Kyro makes by itself send no GitHub token, though one is there:
// not the first, not one after a 304, not one GitHub's rate limit held back.
func TestUpdateCheckSendsNoToken(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	t.Setenv("GITHUB_TOKEN", "test-token-2")
	t.Setenv("GH_TOKEN", "test-token-3")
	dir, c, n := t.TempDir(), &clock{time.Now().Truncate(time.Second)}, &atomic.Int32{}
	u := testUpdater(dir, c, "v0.1.66", "", n)
	u.check(context.Background(), updateStartAge)
	c.add(3 * time.Hour)
	u.check(context.Background(), updateEvery) // a 304
	r.limitTil = c.t.Add(time.Minute)
	c.add(3 * time.Hour)
	u.check(context.Background(), updateEvery) // a 403
	if r.asked.Load() != 3 {
		t.Fatalf("%d requests", r.asked.Load())
	}
	for i, a := range r.auths {
		if a != "" {
			t.Fatalf("request %d sent Authorization %q", i+1, a)
		}
	}
}

// Automatic: two sessions on one cache install once; both say installed.
func TestAutoInstallsOncePerVersion(t *testing.T) {
	newReleases(t, "v0.1.67")
	dir, c, n := t.TempDir(), &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	a := testUpdater(dir, c, "v0.1.66", "auto", n)
	b := testUpdater(dir, c, "v0.1.66", "auto", n)
	if st := a.check(context.Background(), updateStartAge); !st.Installed || st.Latest != "v0.1.67" {
		t.Fatalf("a: %+v", st)
	}
	if st := b.check(context.Background(), updateStartAge); !st.Installed {
		t.Fatalf("b: %+v", st)
	}
	c.add(3 * time.Hour)
	a.check(context.Background(), updateEvery)
	if n.Load() != 1 {
		t.Fatalf("%d installs", n.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, "update.lock")); !os.IsNotExist(err) {
		t.Fatal("the lock is left")
	}
	// A failed install says why, and is tried again at the next look.
	failing := testUpdater(t.TempDir(), c, "v0.1.66", "auto", n)
	failing.install = func(context.Context, string) error { return fmt.Errorf("checksum does not match.") }
	if st := failing.check(context.Background(), updateStartAge); st.Installed || st.Failed != "checksum does not match" {
		t.Fatalf("failed: %+v", st)
	}
}

// Off asks nothing; nor does a build made from the source.
func TestUpdatesOffAndDevBuilds(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	c, n := &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	for _, u := range []*updater{
		testUpdater(t.TempDir(), c, "v0.1.66", "off", n),
		testUpdater(t.TempDir(), c, "dev", "auto", n),
		testUpdater(t.TempDir(), c, "v0.1.66-test.1", "", n),
	} {
		if st := u.check(context.Background(), 0); st != (tui.UpdateState{}) {
			t.Fatalf("%s %s: %+v", u.version, u.mode(), st)
		}
	}
	if r.asked.Load() != 0 || n.Load() != 0 {
		t.Fatalf("%d requests, %d installs", r.asked.Load(), n.Load())
	}
}

// While a version is held nothing is asked, said or installed, also when
// another terminal holds it between the look and the install.
func TestNoUpdateWhileHeld(t *testing.T) {
	r := newReleases(t, "v0.1.67")
	c, n := &clock{time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, &atomic.Int32{}
	for _, mode := range []string{"", "auto"} {
		u := testUpdater(t.TempDir(), c, "v0.1.66", mode, n)
		u.held = func() string { return "v0.1.66" }
		if st := u.check(context.Background(), updateStartAge); st != (tui.UpdateState{}) || r.asked.Load() != 0 || n.Load() != 0 {
			t.Fatalf("%q, held: %+v, %d requests, %d installs", mode, st, r.asked.Load(), n.Load())
		}
	}
	u := testUpdater(t.TempDir(), c, "v0.1.66", "auto", n)
	u.held = func() string {
		if r.asked.Load() == 0 {
			return ""
		}
		return "v0.1.65"
	}
	if st := u.check(context.Background(), updateStartAge); st != (tui.UpdateState{}) || r.asked.Load() != 1 || n.Load() != 0 {
		t.Fatalf("held meanwhile: %+v, %d requests, %d installs", st, r.asked.Load(), n.Load())
	}
}
