package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// cloudFake is a signed-in Kyro console with Kyro Cloud on: its own model
// nova, and /v1/cloud with Sparky (a chat that calls make_picture once)
// and pictures. Its fields change what /v1/cloud and its models answer.
type cloudFake struct {
	srv         *httptest.Server
	mu          sync.Mutex
	paths       []string
	bodies      map[string][]string
	status      func(w http.ResponseWriter) // GET /v1/cloud (nil: on)
	models      func(w http.ResponseWriter) // GET /v1/cloud/models (nil: Sparky and a picture row)
	statusDelay time.Duration
	chats       int
	novaVision  bool
	callArgs    string // the arguments of Sparky's make_picture call ("": a fox)
}

func newCloudFake(t *testing.T) *cloudFake {
	f := &cloudFake{bodies: map[string][]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *cloudFake) serve(w http.ResponseWriter, r *http.Request) {
	var body bytes.Buffer
	body.ReadFrom(r.Body)
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.bodies[r.URL.Path] = append(f.bodies[r.URL.Path], body.String())
	status, models, delay := f.status, f.models, f.statusDelay
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/oauth/revoke" {
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+meToken {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"the access token is not valid"}}`)
		return
	}
	switch r.URL.Path {
	case "/v1/models":
		fmt.Fprintf(w, `{"object":"list","data":[{"id":"nova","object":"model","loaded":true,"capabilities":{"vision":%v}}]}`, f.novaVision)
	case "/v1/me":
		fmt.Fprint(w, `{"object":"account","account":{"display_name":"Dana Cole","plan":{"role":"owner"}}}`)
	case "/v1/cloud":
		time.Sleep(delay)
		if status != nil {
			status(w)
			return
		}
		var m map[string]any
		b, _ := json.Marshal(cloud.Defaults())
		json.Unmarshal(b, &m)
		m["object"], m["enabled"], m["upstream"] = "kyro_cloud", true, "ok"
		json.NewEncoder(w).Encode(m)
	case "/v1/cloud/models":
		if models != nil {
			models(w)
			return
		}
		fmt.Fprint(w, `{"object":"list","data":[{"id":"Sparky","object":"model","owned_by":"Kyro Cloud","name":"Sparky","description":"1M context · sees pictures","context_length":1048576,"capabilities":{"completion_chat":true,"tools":true,"vision":true}},{"id":"Sparky-Image","object":"model","mode":"image_generation","capabilities":{"completion_chat":false}}]}`)
	case "/v1/cloud/chat/completions":
		f.mu.Lock()
		f.chats++
		n, args := f.chats, f.callArgs
		f.mu.Unlock()
		if args == "" {
			args = `{"prompt":"a red fox in fresh snow"}`
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			quoted, _ := json.Marshal(args)
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"make_picture","arguments":%s}}]}}]}`+"\n\n", quoted)
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Here is the fox."},"finish_reason":"stop"}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	case "/v1/cloud/images/generations":
		var b bytes.Buffer
		png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 32, 24)))
		done, _ := json.Marshal(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(b.Bytes()), "mime": "image/png", "width": 32, "height": 24}}, "model": "Sparky-Image"})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: progress\ndata: {\"text\":\"Kyro Cloud is making the picture\"}\n\nevent: done\ndata: %s\n\n", done)
	default:
		http.NotFound(w, r)
	}
}

// signIn keeps a sign-in of the fake as server's.
func (f *cloudFake) signIn(t *testing.T, server string) {
	t.Helper()
	u := f.srv.URL
	if _, err := signin.Save(server, &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke", MeURL: u + "/v1/me",
		Access: meToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_0000000000000000000000000000000000000000002",
		RefreshUntil: time.Now().Add(60 * 24 * time.Hour), SignedIn: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func (f *cloudFake) settings() *config.Settings {
	return &config.Settings{IdleTimeoutSec: 60, Providers: []config.Provider{{Name: "kyro", Kind: provider.KindOpenAI, BaseURL: f.srv.URL + "/v1", Preset: "kyro"}}}
}

func cloudHome(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("KYRO_NO_LOCAL_SCAN", "1")
}

// Kyro Cloud is a provider of every console that signs in with a Kyro
// account, named for the console when there are several; a console set up
// with a key has none.
func TestCloudVirtualProvider(t *testing.T) {
	cloudHome(t)
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: "https://kyro.example.com/v1", Preset: "kyro"}}}
	p, ok := s.Provider(kyroCloudName)
	if !ok || !isCloud(p) || p.Via != "kyro" || p.BaseURL != "https://kyro.example.com/v1/cloud" {
		t.Fatalf("%+v %v", p, ok)
	}
	if got := keyState(p); got != "not signed in and no key: sign in with /connect or kyro login" {
		t.Fatalf("keyState: %q", got)
	}
	keyed := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: "https://kyro.example.com/v1", Preset: "kyro", KeyName: "kyro"}}}
	if _, ok := keyed.Provider(kyroCloudName); ok {
		t.Fatal("a keyed console has Kyro Cloud")
	}
	if c := cloudService(context.Background(), keyed, t.TempDir()); c.status.State != "key_console" || c.svc != nil {
		t.Fatalf("keyed: %+v", c.status)
	}
	two := &config.Settings{Providers: append(s.Providers, config.Provider{Name: "work", Kind: "openai", BaseURL: "https://work.example.com/v1", Preset: "kyro"})}
	all := two.AllProviders()
	if len(all) != 4 || all[2].Name != "Kyro Cloud · kyro" || all[3].Name != "Kyro Cloud · work" {
		t.Fatalf("two consoles: %+v", all)
	}
}

// /model lists Sparky under Kyro Cloud while the console answers its
// models, never a row of pictures, with no console behaviour; switched off
// it is not listed. The vision model is never Sparky by itself.
func TestCloudModelsAndVision(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	f.signIn(t, "kyro")
	s := f.settings()
	var cloudRows []string
	for _, c := range listModels(context.Background(), s) {
		if c.Provider == kyroCloudName {
			cloudRows = append(cloudRows, c.Info.ID)
			if c.Console || c.Member || c.Info.Description != "Kyro Cloud · 1M context · sees pictures" || c.Info.NotLoaded() {
				t.Errorf("row: %+v", c)
			}
		}
	}
	if strings.Join(cloudRows, ",") != "Sparky" {
		t.Fatalf("Kyro Cloud rows: %v", cloudRows)
	}
	f.models = func(w http.ResponseWriter) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":"cloud_off","message":"Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."}}`)
	}
	for _, c := range listModels(context.Background(), s) {
		if c.Provider == kyroCloudName {
			t.Fatalf("listed while off: %+v", c)
		}
	}
	f.models = nil
	main, err := connectModel(s, config.ModelRef{Provider: "kyro", Model: "nova"})
	if err != nil || main.Info.Vision {
		t.Fatalf("nova: %+v %v", main.Info, err)
	}
	if v := pickVision(s, main); v != nil {
		t.Fatalf("the vision model was picked by itself: %s/%s", v.Provider, v.Info.ID)
	}
}

// A saved Kyro Cloud/Sparky is kept whatever the start finds: signed out
// it says to sign in, an older console (404) says Kyro Cloud is not on it,
// and settings.json is never changed.
func TestSavedCloudModelIsKept(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	s := f.settings()
	s.Model = config.ModelRef{Provider: kyroCloudName, Model: "Sparky"}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(config.SettingsPath())
	if _, err := startModel(s, ""); err == nil || err.Error() != "Not signed in to this Kyro console: sign in with /connect." {
		t.Fatalf("signed out: %v", err)
	}
	f.signIn(t, "kyro")
	f.models = func(w http.ResponseWriter) {
		w.WriteHeader(404)
		fmt.Fprint(w, `{"error":{"code":"not_found","message":"no route"}}`)
	}
	if _, err := startModel(s, ""); err == nil || err.Error() != "Kyro Cloud is not on kyro (it may be running an older version). Pick another model with /model." {
		t.Fatalf("older console: %v", err)
	}
	f.models = func(w http.ResponseWriter) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":"cloud_off","message":"Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."}}`)
	}
	_, err := startModel(s, "")
	if err == nil || err.Error() != "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on." ||
		headlessConnectError(err).Error() != err.Error() {
		t.Fatalf("switched off: %v", err)
	}
	if after, _ := os.ReadFile(config.SettingsPath()); !bytes.Equal(before, after) {
		t.Fatalf("settings.json changed:\n%s\n%s", before, after)
	}
	f.models = nil
	m, err := startModel(s, "")
	if err != nil || m.Provider != kyroCloudName || m.Info.ID != "Sparky" || m.Client.ConsolePreset() {
		t.Fatalf("on: %+v %v", m, err)
	}
	// Its requests carry the console's sign-in, and no console rule (no
	// max_completion_tokens: -1).
	if _, err := m.Client.Complete(context.Background(), provider.Request{Model: "Sparky", Messages: []provider.Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	sent := f.bodies["/v1/cloud/chat/completions"]
	f.mu.Unlock()
	if len(sent) != 1 || strings.Contains(sent[0], "max_completion_tokens") || !strings.Contains(sent[0], `"model":"Sparky"`) {
		t.Fatalf("sent: %v", sent)
	}
}

// /connect's Kyro Cloud row: on through the console, switched off,
// signed out; a keyed console's row says to sign in instead.
func TestCloudConnections(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	s := f.settings()
	exa := httptest.NewServer(http.NotFoundHandler())
	defer exa.Close()
	w := web.New(web.Options{ExaURL: exa.URL})
	row := func() string {
		for _, r := range connections(context.Background(), s, w) {
			if r.Kind == kyroCloudName {
				return r.Account + " | " + r.Detail
			}
		}
		return "none"
	}
	if got := row(); !strings.HasPrefix(got, "sign in to kyro first (/connect)") {
		t.Fatalf("signed out: %q", got)
	}
	f.signIn(t, "kyro")
	if got := row(); got != "on · through kyro with your Kyro sign-in | chat: Sparky · pictures · songs" {
		t.Fatalf("on: %q", got)
	}
	f.status = func(w http.ResponseWriter) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":"cloud_off","message":"Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."}}`)
	}
	if got := row(); !strings.HasPrefix(got, "switched off for your account on kyro | Kyro Cloud is switched off") {
		t.Fatalf("off: %q", got)
	}
	s.Providers[0].KeyName = "kyro"
	config.SetKey("kyro", "kyro_sk_key")
	rows := connections(context.Background(), s, w)
	if rows[0].Kind == kyroCloudName || !strings.HasSuffix(rows[0].Detail, "Kyro Cloud: sign in with your Kyro account instead of a key to use it") || row() != "none" {
		t.Fatalf("keyed: %+v", rows[0])
	}
}

// The state cache: what the console answered is kept (no token in it); a
// probe with no answer takes it, the same caps; an answer that it is off
// replaces it; one over 7 days old or of another sign-in is not used; a
// sign-out deletes it.
func TestCloudStateCache(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	f.signIn(t, "kyro")
	s := f.settings()
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	on := cloudService(context.Background(), s, root)
	if !on.st.On || on.svc == nil || on.status.State != "on" || on.status.Folder != filepath.Join(config.Dir(), "media", config.ProjectSlug(root)) {
		t.Fatalf("on: %+v", on)
	}
	path := cloudCachePath("kyro")
	b, err := os.ReadFile(path)
	if err != nil || bytes.Contains(b, []byte(meToken)) || bytes.Contains(b, []byte("kyro_rt_")) {
		t.Fatalf("cache: %v\n%s", err, b)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if _, err := os.Stat(filepath.Join(config.Dir(), "media")); !os.IsNotExist(err) {
		t.Fatal("the media folder was made before anything was saved")
	}
	// No answer within the probe's time: the kept state, the same caps.
	f.statusDelay = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	slow := cloudService(ctx, s, root)
	cancel()
	a, _ := json.Marshal(on.caps)
	c, _ := json.Marshal(slow.caps)
	if !slow.st.On || !bytes.Equal(a, c) {
		t.Fatalf("no answer: %+v\n%s\n%s", slow.st, a, c)
	}
	f.statusDelay = 0
	if cached := cloudCached(s, root); !cached.st.On || !bytes.Equal(mustJSON(cached.caps), a) {
		t.Fatalf("cached: %+v", cached.st)
	}
	// Switched off: the answer replaces what was kept.
	f.status = func(w http.ResponseWriter) {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":"cloud_off","message":"Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."}}`)
	}
	if off := cloudService(context.Background(), s, root); off.st.On || off.st.Code != cloud.CodeOff || off.svc != nil {
		t.Fatalf("off: %+v", off.st)
	}
	if kept, _ := readCloudCache("kyro"); kept.State.Code != cloud.CodeOff {
		t.Fatalf("kept: %+v", kept.State)
	}
	// An old cache, or another sign-in's, is not used when nothing answers.
	f.status = nil
	cloudService(context.Background(), s, root)
	kept, _ := readCloudCache("kyro")
	f.statusDelay = time.Second
	probe := func() cloudStart {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		return cloudService(ctx, s, root)
	}
	old := kept
	old.At = time.Now().Add(-8 * 24 * time.Hour)
	writeCloudCache("kyro", old)
	if got := probe(); got.st.On || got.st.Code != cloud.CodeUnreachable {
		t.Fatalf("an old cache: %+v", got.st)
	}
	other := kept
	other.Account = "another"
	writeCloudCache("kyro", other)
	if got := probe(); got.st.On {
		t.Fatalf("another sign-in's cache: %+v", got.st)
	}
	f.statusDelay = 0
	// kyro logout deletes it.
	cloudService(context.Background(), s, root)
	if _, err := captureOutput(t, func() error { return runLogout([]string{"kyro"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the cache outlived the sign-out")
	}
	if got := cloudService(context.Background(), s, root); got.st.Code != cloud.CodeSignedOut || got.status.State != "signed_out" {
		t.Fatalf("signed out: %+v", got.st)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// kyro -p with Kyro Cloud: the picture Sparky asked for is saved under
// <home>/media/<project>/, said on stderr ("· saved …") and listed in the
// JSON's media; the model got its path, not the picture.
func TestHeadlessCloudMedia(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	f.signIn(t, "kyro")
	s := f.settings()
	root := t.TempDir()
	main, err := connectModel(s, config.ModelRef{Provider: kyroCloudName, Model: "Sparky"})
	if err != nil {
		t.Fatal(err)
	}
	cs := cloudService(context.Background(), s, root)
	cfg := agent.Config{Root: root, Main: main, Mode: permission.Auto, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Cloud: newCloudLive(cs, s), CloudCaps: cs.caps}
	var runErr error
	out, errs := captured(t, func() { runErr = runHeadless(cfg, "draw a fox", nil, true, nil) })
	if runErr != nil {
		t.Fatalf("%v\n%s", runErr, errs)
	}
	var res struct {
		Reply string           `json:"reply"`
		Media []map[string]any `json:"media"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(res.Media) != 1 {
		t.Fatalf("media: %s", out)
	}
	path, _ := res.Media[0]["path"].(string)
	dir := filepath.Join(config.Dir(), "media", config.ProjectSlug(root))
	if filepath.Dir(path) != dir || res.Media[0]["kind"] != "image" || res.Media[0]["mime"] != "image/png" || res.Media[0]["width"] != float64(32) {
		t.Fatalf("media: %v (dir %s)", res.Media[0], dir)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatalf("file: %v", err)
	}
	if !strings.Contains(errs, "  · saved "+path+" · 32×24 · ") {
		t.Fatalf("stderr: %s", errs)
	}
	f.mu.Lock()
	second := f.bodies["/v1/cloud/chat/completions"][1]
	f.mu.Unlock()
	if !strings.Contains(second, "Made the picture with Kyro Cloud") || strings.Contains(second, "image_url") {
		t.Fatalf("the model was sent: %.500s", second)
	}
}

// kyro -p takes rules naming Kyro Cloud's tools, as docs/headless.md says:
// --allow make_picture lets it through unasked, --deny make_song keeps it
// off.
func TestScriptedRulesNameCloudTools(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := loaded(t, "", "--allow", "make_picture", "--allow", "retouch_picture", "--deny", "make_song")
	if err != nil {
		t.Fatal(err)
	}
	c := &permission.Checker{Root: t.TempDir(), Mode: permission.Ask, KyroHome: config.Dir(), Rules: permission.Rules{Allow: s.allow, Deny: s.deny}}
	if v := c.Tool("make_picture", map[string]any{"prompt": "a fox"}); v.Decision != permission.Allow {
		t.Errorf("make_picture: %v", v.Decision)
	}
	if v := c.Tool("make_song", map[string]any{"prompt": "a song"}); v.Decision != permission.Deny {
		t.Errorf("make_song: %v", v.Decision)
	}
	for _, n := range cloud.Names {
		if got, ok := agent.ToolNamed(n); !ok || got != n {
			t.Errorf("ToolNamed(%s): %q %v", n, got, ok)
		}
	}
}

// A console whose service answers "ok" with songs null has no song model:
// that is news, so make_song is not listed and the cache keeps no songs,
// with or without whole caps kept before. "down" is no news: the kept caps.
func TestCloudNoSongsIsNews(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	f.signIn(t, "kyro")
	s := f.settings()
	root := t.TempDir()
	answer := func(upstream string, songs bool) func(w http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			var m map[string]any
			json.Unmarshal(mustJSON(cloud.Defaults()), &m)
			m["object"], m["enabled"], m["upstream"] = "kyro_cloud", true, upstream
			if !songs {
				m["songs"] = nil
			}
			if upstream == "down" {
				m["images"], m["songs"] = nil, nil
			}
			json.NewEncoder(w).Encode(m)
		}
	}
	names := func(c cloudStart) string {
		var out []string
		for _, tl := range cloud.Tools(cloud.NewLive(c.svc, c.st, c.caps), c.caps) {
			out = append(out, tl.Name())
		}
		return strings.Join(out, ",")
	}
	// No cache: the console's answer as it is.
	f.status = answer("ok", false)
	if c := cloudService(context.Background(), s, root); !c.st.On || c.caps.Songs != nil || names(c) != "make_picture,retouch_picture" {
		t.Fatalf("no cache: %+v %s", c.caps, names(c))
	}
	if kept, _ := readCloudCache("kyro"); kept.Caps.Songs != nil {
		t.Fatalf("the cache kept songs: %+v", kept.Caps)
	}
	// Whole caps kept first, then songs null: songs go, in the cache too.
	f.status = answer("ok", true)
	if c := cloudService(context.Background(), s, root); names(c) != "make_picture,retouch_picture,make_song" {
		t.Fatalf("whole: %s", names(c))
	}
	f.status = answer("ok", false)
	if c := cloudService(context.Background(), s, root); names(c) != "make_picture,retouch_picture" {
		t.Fatalf("after whole: %s", names(c))
	}
	if kept, _ := readCloudCache("kyro"); kept.Caps.Songs != nil || kept.Caps.Images == nil {
		t.Fatalf("the cache: %+v", kept.Caps)
	}
	// Down is no news: the caps kept (no songs), the same bytes.
	kept, _ := readCloudCache("kyro")
	f.status = answer("down", true)
	if c := cloudService(context.Background(), s, root); !bytes.Equal(mustJSON(c.caps), mustJSON(kept.Caps)) || names(c) != "make_picture,retouch_picture" {
		t.Fatalf("down: %+v %s", c.caps, names(c))
	}
}

// The vision model is looked for among the user's own servers only: Kyro
// Cloud's models are never asked, so a slow /v1/cloud/models never holds a
// start.
func TestPickVisionAsksNoCloudModels(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	f.signIn(t, "kyro")
	s := f.settings()
	main, err := connectModel(s, config.ModelRef{Provider: "kyro", Model: "nova"})
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.paths = nil
	f.mu.Unlock()
	f.models = func(w http.ResponseWriter) { time.Sleep(3 * time.Second); fmt.Fprint(w, `{"object":"list","data":[]}`) }
	began := time.Now()
	if v := pickVision(s, main); v != nil {
		t.Fatalf("picked %s/%s", v.Provider, v.Info.ID)
	}
	f.mu.Lock()
	paths := strings.Join(f.paths, " ")
	f.mu.Unlock()
	if strings.Contains(paths, "/v1/cloud") || time.Since(began) > 2*time.Second {
		t.Fatalf("asked %s in %v", paths, time.Since(began))
	}
	f.novaVision = true
	if v := pickVision(s, main); v == nil || v.Provider != "kyro" || v.Info.ID != "nova" {
		t.Fatalf("the console's own vision model: %+v", v)
	}
}

// kyro -p in Auto: a save_as of "." (the project itself) is refused with
// its line and nothing is written beside the project, where the picture
// once landed as <project>.png with no question; nothing goes to Kyro
// Cloud's picture route.
func TestHeadlessSaveAsFolderWritesNothing(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	f.signIn(t, "kyro")
	f.callArgs = `{"prompt":"a red fox","save_as":"."}`
	s := f.settings()
	root := filepath.Join(t.TempDir(), "proj")
	os.MkdirAll(root, 0o755)
	main, err := connectModel(s, config.ModelRef{Provider: kyroCloudName, Model: "Sparky"})
	if err != nil {
		t.Fatal(err)
	}
	cs := cloudService(context.Background(), s, root)
	cfg := agent.Config{Root: root, Main: main, Mode: permission.Auto, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Cloud: newCloudLive(cs, s), CloudCaps: cs.caps}
	var runErr error
	_, errs := captured(t, func() { runErr = runHeadless(cfg, "draw a fox", nil, true, nil) })
	if runErr != nil {
		t.Fatalf("%v\n%s", runErr, errs)
	}
	if _, err := os.Stat(root + ".png"); err == nil {
		t.Fatal("proj.png was written beside the project")
	}
	f.mu.Lock()
	second := f.bodies["/v1/cloud/chat/completions"][1]
	_, sent := f.bodies["/v1/cloud/images/generations"]
	f.mu.Unlock()
	if sent || !strings.Contains(second, "save_as . is a folder: give it a file name, such as picture.png.") {
		t.Fatalf("sent %v; the model was told: %.600s", sent, second)
	}
}

// A run without the screen starts on the kept state when it is fresh, as
// the screen does, so a slow console never holds it up; with nothing kept
// it must wait for the console; with no sign-in there is nothing to ask.
func TestCloudKeptForHeadless(t *testing.T) {
	cloudHome(t)
	f := newCloudFake(t)
	s := f.settings()
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if c, ok := cloudKept(s, root); !ok || c.st.On {
		t.Fatalf("signed out: nothing to ask, off: %+v %v", c.st, ok)
	}
	f.signIn(t, "kyro")
	if _, ok := cloudKept(s, root); ok {
		t.Fatal("nothing kept yet: the run must wait for the console")
	}
	on := cloudService(context.Background(), s, root) // the console answered once
	f.statusDelay = 3 * time.Second
	start := time.Now()
	kept, ok := cloudKept(s, root)
	if !ok || !kept.st.On || kept.svc == nil || !bytes.Equal(mustJSON(kept.caps), mustJSON(on.caps)) {
		t.Fatalf("kept: %+v %v", kept.st, ok)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("waited %v for a slow console", took)
	}
}
