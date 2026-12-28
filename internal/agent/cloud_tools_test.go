package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color/palette"
	"image/gif"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// cloudConsole is a console's /v1/cloud picture routes: a PNG for a new
// picture, a GIF and a WebP for an animation; calls counts its requests.
func cloudConsole(t *testing.T) (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var items []any
		if strings.HasSuffix(r.URL.Path, "/animate") {
			g := &gif.GIF{Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 8, 8), palette.Plan9)}, Delay: []int{10}}
			var b bytes.Buffer
			gif.EncodeAll(&b, g)
			wp := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f\x07\xc0\x01\x00"), make([]byte, 16)...)
			items = []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(b.Bytes()), "mime": "image/gif", "width": 8, "height": 8},
				map[string]any{"b64_json": base64.StdEncoding.EncodeToString(wp), "mime": "image/webp"}}
		} else {
			var b bytes.Buffer
			png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 16, 12)))
			items = []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(b.Bytes()), "mime": "image/png", "width": 16, "height": 12}}
		}
		body, _ := json.Marshal(map[string]any{"data": items, "model": "Sparky-Image"})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: done\ndata: %s\n\n", body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// cloudOn is Kyro Cloud on, through the console at srv.
func cloudOn(t *testing.T, srv *httptest.Server) (*cloud.Service, *cloud.Live) {
	svc := &cloud.Service{Base: srv.URL + "/v1/cloud", Console: "kyro", HTTP: srv.Client(), Caps: cloud.Defaults(), Home: t.TempDir()}
	return svc, cloud.NewLive(svc, cloud.State{On: true}, svc.Caps)
}

func cloudAgent(t *testing.T, modelURL string, live *cloud.Live, log *session.Log) (*Agent, *recUI) {
	ui := &recUI{}
	c := provider.New(modelURL, "")
	cfg := Config{
		Root: t.TempDir(), Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "test system", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log,
	}
	if live != nil {
		_, _, caps := live.Get()
		cfg.Cloud, cfg.CloudCaps = live, caps
	}
	return New(cfg, ui), ui
}

func regNames(a *Agent) []string {
	var out []string
	for _, d := range a.reg.Defs(nil) {
		out = append(out, d.Function.Name)
	}
	return out
}

// The three tools are listed when Kyro Cloud is on as the agent starts,
// right after the built-in tools; never while it is off or not there.
func TestCloudToolsListedWhenOn(t *testing.T) {
	srv, _ := cloudConsole(t)
	_, live := cloudOn(t, srv)
	a, _ := cloudAgent(t, "http://127.0.0.1:9", live, nil)
	names := regNames(a)
	n := len(builtinTools(Config{}))
	if len(names) < n+3 || strings.Join(names[n:n+3], " ") != "make_picture retouch_picture make_song" {
		t.Fatalf("tools: %v", names)
	}
	off := cloud.NewLive(nil, cloud.State{Code: cloud.CodeOff, Line: "off"}, cloud.Defaults())
	for _, l := range []*cloud.Live{off, nil} {
		b, _ := cloudAgent(t, "http://127.0.0.1:9", l, nil)
		for _, name := range regNames(b) {
			if cloud.IsTool(name) {
				t.Fatalf("listed while off: %v", regNames(b))
			}
		}
	}
}

// A made picture reaches the screen as Media and the log as a "media"
// event (its hash, no data), never the model: the next request has the
// result's words only. An animation's still has its hash too.
func TestCloudMediaNeverToTheModel(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	srv, _ := cloudConsole(t)
	_, live := cloudOn(t, srv)
	var bodies []map[string]any
	model := scripted(t, [][]string{
		{toolDelta("c1", "make_picture", `{"prompt":"a fox"}`)},
		{`{"choices":[{"delta":{"content":"Here it is."},"finish_reason":"stop"}]}`},
		{toolDelta("c2", "retouch_picture", `{"image":"face.png","action":"animate"}`)},
	}, &bodies)
	defer model.Close()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, ui := cloudAgent(t, model.URL, live, log)
	if err := a.Run(context.Background(), "draw a fox"); err != nil {
		t.Fatal(err)
	}
	var end *Event
	for i, e := range ui.events {
		if e.Kind == EvToolEnd && e.Tool == "make_picture" {
			end = &ui.events[i]
		}
	}
	if end == nil || len(end.Media) != 1 || len(end.Images) != 0 || end.IsError {
		t.Fatalf("tool end: %+v", end)
	}
	sent := messagesText(bodies[1])
	if !strings.Contains(sent, "Made the picture with Kyro Cloud") || strings.Contains(sent, "image_url") || strings.Contains(sent, "base64") ||
		strings.Contains(sent, "Images from the tool calls") {
		t.Fatalf("the next request: %.600s", sent)
	}
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 20, 20)))
	os.WriteFile(a.cfg.Root+"/face.png", b.Bytes(), 0o644)
	if err := a.Run(context.Background(), "animate it"); err != nil {
		t.Fatal(err)
	}
	log.Close()
	raw, _ := os.ReadFile(log.Path)
	var media []map[string]any
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var rec struct {
			Kind string         `json:"kind"`
			Data map[string]any `json:"data"`
		}
		if json.Unmarshal(line, &rec) == nil && rec.Kind == "media" {
			media = append(media, rec.Data)
		}
	}
	if len(media) != 2 || media[0]["id"] != "c1" || media[0]["tool"] != "make_picture" {
		t.Fatalf("media events: %v", media)
	}
	first := media[0]["items"].([]any)[0].(map[string]any)
	if len(fmt.Sprint(first["sha256"])) != 64 || first["kind"] != "image" || first["path"] != end.Media[0].Path || first["data"] != nil {
		t.Fatalf("item: %v", first)
	}
	anim := media[1]["items"].([]any)
	if len(anim) != 1 || len(fmt.Sprint(anim[0].(map[string]any)["poster_sha256"])) != 64 || len(anim[0].(map[string]any)["also"].([]any)) != 1 {
		t.Fatalf("animation: %v", anim)
	}
	if bytes.Contains(raw, []byte("iVBOR")) || bytes.Contains(raw, []byte("R0lGOD")) {
		t.Fatal("the log holds a picture's data")
	}
}

// Within a conversation the tool list stays as it began: Kyro Cloud
// switched off mid-way leaves the tools listed (the same bytes), and a call
// answers the console's line with no request; the next fresh start lists
// them no more, and once it is on again they are back, the same bytes.
func TestCloudToolsFixedWithinAConversation(t *testing.T) {
	srv, calls := cloudConsole(t)
	svc, live := cloudOn(t, srv)
	var bodies []map[string]any
	const line = "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."
	model := scripted(t, [][]string{
		{`{"choices":[{"delta":{"content":"Hello."},"finish_reason":"stop"}]}`},
		{toolDelta("c1", "make_picture", `{"prompt":"a fox"}`)},
	}, &bodies)
	defer model.Close()
	a, _ := cloudAgent(t, model.URL, live, nil)
	toolsOf := func(i int) string { b, _ := json.Marshal(bodies[i]["tools"]); return string(b) }
	a.Run(context.Background(), "hi")
	first := toolsOf(0)
	if !strings.Contains(first, `"make_picture"`) {
		t.Fatal("not listed at the start")
	}
	a.SetCloud(nil, cloud.State{Code: cloud.CodeOff, Line: line}, svc.Caps)
	a.Run(context.Background(), "draw a fox")
	if toolsOf(1) != first {
		t.Fatal("the tool list changed within the conversation")
	}
	if got := messagesText(bodies[2]); !strings.Contains(got, line) || calls.Load() != 0 {
		t.Fatalf("the call: %d requests, %.400s", calls.Load(), got)
	}
	a.Reset()
	a.Run(context.Background(), "hi")
	if strings.Contains(toolsOf(len(bodies)-1), `"make_picture"`) {
		t.Fatal("still listed after a fresh start while off")
	}
	a.SetCloud(svc, cloud.State{On: true}, svc.Caps)
	a.Reset()
	a.Run(context.Background(), "hi")
	if toolsOf(len(bodies)-1) != first {
		t.Fatalf("back on: not the same bytes:\n%s\n%s", first, toolsOf(len(bodies)-1))
	}
}

// The prompt start with Kyro Cloud on is the same bytes for chat 1, chat 2
// after /new, and chat 3 of a new process whose probe got no answer and
// took the cached state (its caps read back from the cache's JSON).
func TestPromptStartStableWithKyroCloud(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	srv, starts := fakeStarts(t)
	cons, _ := cloudConsole(t)
	svc, live := cloudOn(t, cons)
	p := newSkillsProcess(t, root)
	agentOn := func(p *skillsProcess, l *cloud.Live) *Agent {
		c := provider.New(srv.URL, "")
		_, _, caps := l.Get()
		return New(Config{
			Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
			Mode: permission.Full, Headless: true, System: p.system(), TmpDir: t.TempDir(), MemDir: t.TempDir(), Ext: p.ex,
			Memory: p.store, MemProject: config.ProjectSlug(root), SkillsFingerprint: p.fingerprint,
			Cloud: l, CloudCaps: caps,
		}, &recUI{})
	}
	chat := func(a *Agent) sentStart {
		before := len(starts())
		if err := a.Run(context.Background(), "write fizzbuzz.py"); err != nil {
			t.Fatal(err)
		}
		return starts()[before]
	}
	a := agentOn(p, live)
	c1 := chat(a)
	if !strings.Contains(c1.tools, `"make_song"`) {
		t.Fatal("no cloud tools in chat 1")
	}
	a.Reset()
	if c2 := chat(a); c2.hash() != c1.hash() {
		t.Fatal("chat 2 differs")
	}
	// The cache as cmd/kyro keeps it: the caps as JSON, read back.
	b, _ := json.Marshal(svc.Caps)
	var cached cloud.Caps
	json.Unmarshal(b, &cached)
	c3 := chat(agentOn(newSkillsProcess(t, root), cloud.NewLive(&cloud.Service{Base: svc.Base, Caps: cached}, cloud.State{On: true}, cached)))
	if c3.hash() != c1.hash() {
		t.Fatal("chat 3 (a new process on the cached state) differs")
	}
	// Off from the start: the start differs only by the tools.
	off := chat(agentOn(newSkillsProcess(t, root), cloud.NewLive(nil, cloud.State{Code: cloud.CodeOff}, cached)))
	if off.system != c1.system || off.tools == c1.tools {
		t.Fatal("off: the system prompt changed, or the tools did not")
	}
}
