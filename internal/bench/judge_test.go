package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// verdictJSON is a judge's reply with this checklist and works.
func verdictJSON(t *testing.T, checklist []Requirement, works map[string]any, run string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"checklist": checklist, "works": works, "run": run})
	if err != nil {
		t.Fatal(err)
	}
	return "I read every file and looked at the page.\n```json\n" + string(b) + "\n```"
}

// fakePictures stands in for the browser: each picture is a tiny PNG, the
// phone one with a script error, and the addresses asked for are kept.
func fakePictures(t *testing.T) *[]string {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	old := takePicture
	takePicture = func(ctx context.Context, env *tools.Env, target string, w, h int, wait time.Duration) (tools.Shot, error) {
		mu.Lock()
		asked = append(asked, fmt.Sprintf("%s %dx%d", target, w, h))
		mu.Unlock()
		s := tools.Shot{PNG: []byte("\x89PNG fake " + fmt.Sprint(w)), Path: filepath.Join(env.TmpDir, "shot.png")}
		if w < 600 {
			s.ScriptErrors, s.Console = 1, []string{"Uncaught TypeError: menu is null (index.html:12)"}
		}
		return s, nil
	}
	t.Cleanup(func() { takePicture = old })
	return &asked
}

func TestJudgeScoresTheRun(t *testing.T) {
	asked := fakePictures(t)
	checklist := []Requirement{
		{Text: "A striking first screen", Result: "met", Evidence: "index.html: a hero with the name and role"},
		{Text: "Light and dark looks", Result: "partly", Evidence: "css/site.css has no prefers-color-scheme"},
		{Text: "A way to contact me", Result: "met", Evidence: "index.html: a form with name, email, message"},
	}
	srv := scriptServer(t, map[string][]step{
		"landing page": {
			{calls: []provider.ToolCall{native("write_file", `{"file_path": "index.html", "content": "<h1>Sam</h1>\n"}`)}},
			{calls: []provider.ToolCall{native("read_file", `{"file_path": "missing.css"}`)}},
			{text: "Made the page."},
		},
		judgeKey: {
			{calls: []provider.ToolCall{native("read_file", `{"file_path": "index.html"}`)}},
			{calls: []provider.ToolCall{native("write_file", `{"file_path": "notes.txt", "content": "mine"}`)}},
			{text: verdictJSON(t, checklist, map[string]any{"starts": true, "script_errors": false, "tests_fail": false, "phone_broken": true, "problems": []string{"the menu covers the title at 390x844"}}, "")},
		},
	})
	o := promptOpts(t, srv.URL)
	test := Test{ID: "page", Name: "Page", Category: "Web design", Prompt: "Make a landing page for me.", Slug: "page"}
	live := NewLive(test)
	r := RunPrompt(context.Background(), test, o, live)

	if r.Outcome != Finished || r.Judge == nil || r.Judge.Error != "" {
		t.Fatalf("outcome %q %q, judge %+v", r.Outcome, r.Reason, r.Judge)
	}
	// The run's own figures leave the judge out. Nothing proved the page,
	// in a folder with no checks: Kyro asked once, and the reply said it
	// was not verified.
	if r.ToolCalls != 2 || r.ToolErrors != 1 || r.ModelCalls != 4 {
		t.Fatalf("the run's counts: %d tools, %d errors, %d model calls", r.ToolCalls, r.ToolErrors, r.ModelCalls)
	}
	j := r.Judge
	if j.Calls != 3 || j.Tools != 2 || j.Tokens == 0 || j.MS <= 0 {
		t.Fatalf("the judge's own figures: %+v", j)
	}
	if len(j.Checklist) != 3 || j.Checklist[1].Result != Partial || j.Checklist[0].Evidence == "" {
		t.Fatalf("checklist: %+v", j.Checklist)
	}
	// Kyro pictured the page at both sizes and keeps the pictures.
	page := filepath.Join(r.Dir, "index.html")
	if !reflect.DeepEqual(*asked, []string{page + " 1280x800", page + " 390x844"}) {
		t.Fatalf("pictures asked for: %v", *asked)
	}
	for _, n := range []string{"shot-1280x800.png", "shot-390x844.png"} {
		if _, err := os.Stat(filepath.Join(r.Dir, n)); err != nil {
			t.Errorf("%s is in the run folder: %v", n, err)
		}
	}
	if r.Product == nil || r.Product.Kind != ProductPage || r.Product.Path != "index.html" {
		t.Fatalf("product: %+v", r.Product)
	}
	// The script error Kyro saw counts though the judge said none; the
	// judge's phone problem counts too.
	if !j.Works.Starts || !j.Works.ScriptErrors || !j.Works.PhoneBroken || j.Works.TestsFail {
		t.Fatalf("works: %+v", j.Works)
	}
	s := r.Score
	// 60 x 2.5/3 = 50; 25 - 10 - 5 = 10; 15 - 1 tool error = 14.
	if s == nil || s.Requirements != 50 || s.Works != 10 || s.Efficiency != 14 || s.Total != 74 || s.Met != 2 || s.Partial != 1 || s.Of != 3 {
		t.Fatalf("score: %+v", s)
	}
	if got := ScoreWords(r); got != "74 · requirements 2 of 3 (1 in part) · works 10 of 25 (script errors, a broken phone layout) · efficiency 14 of 15" {
		t.Fatalf("score words: %q", got)
	}
	// The judge changed nothing in the folder.
	if _, err := os.Stat(filepath.Join(r.Dir, "notes.txt")); !os.IsNotExist(err) {
		t.Fatal("the judge wrote into the run folder")
	}
	var judged []string
	for _, st := range live.Now().Steps {
		if st.Sub == "judge" {
			judged = append(judged, st.Tool)
		}
	}
	if !reflect.DeepEqual(judged, []string{"read_file", "write_file"}) || live.Now().ToolCalls != 2 {
		t.Fatalf("the judge's steps show apart: %v, calls %d", judged, live.Now().ToolCalls)
	}
	// The history and the report keep it.
	h := History(o.Home)
	if len(h) != 1 || h[0].Score == nil || h[0].Score.Total != 74 || len(h[0].Judge.Checklist) != 3 || h[0].Report != filepath.Join(r.Dir, "report.html") {
		t.Fatalf("history: %+v", h[0])
	}
	b, err := os.ReadFile(r.Report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<b>74</b>", "Light and dark looks", "css/site.css has no prefers-color-scheme", "In part", `src="shot-390x844.png"`, "Open index.html", `href="index.html"`, "the menu covers the title at 390x844"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the report lacks %q", want)
		}
	}
}

// A run whose answer is its reply, as a comparison is, has that reply
// judged: the judge's task holds it word for word, without the text never
// kept, and the history and the report keep it.
func TestJudgeReadsTheRunsReply(t *testing.T) {
	fakePictures(t)
	answer := "Use Proxmox Backup Server for LXCs on a NAS: it backs up whole containers, dedupes across them and restores from the Proxmox screen; restic suits files, not containers.\nSources: https://pbs.proxmox.com/docs/ and https://restic.readthedocs.io/. Asked of SERVERNAME."
	scripts := map[string][]step{
		"Compare Proxmox Backup Server": {
			{text: "I will read the two projects' documents first."},
			{calls: []provider.ToolCall{native("read_file", `{"file_path": "missing.md"}`)}},
			{text: answer},
		},
		judgeKey: {{text: verdictJSON(t, []Requirement{{Text: "Says which to use and why", Result: "met", Evidence: "the reply: Proxmox Backup Server, for whole containers"}}, map[string]any{"starts": true}, "")}},
	}
	inner := scriptServer(t, scripts)
	var mu sync.Mutex
	var task string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []provider.Message `json:"messages"`
		}
		json.Unmarshal(body, &req)
		for _, m := range req.Messages {
			if c := fmt.Sprint(m.Content); m.Role == "user" && strings.Contains(c, judgeMark) {
				mu.Lock()
				task = c
				mu.Unlock()
				break
			}
		}
		resp, err := http.Post(inner.URL+r.URL.Path, "application/json", strings.NewReader(string(body)))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	o := promptOpts(t, srv.URL)
	o.Redact = []string{"SERVERNAME"}
	test := Test{ID: "backups", Name: "Backups compared", Category: "Research", Prompt: "Compare Proxmox Backup Server and restic for backing up LXCs to a NAS, and tell me which to use and why, with sources.", Slug: "backups"}
	r := RunPrompt(context.Background(), test, o, nil)
	if r.Judge == nil || r.Judge.Error != "" || r.Score == nil {
		t.Fatalf("judged: %+v", r.Judge)
	}
	kept := strings.Replace(answer, "SERVERNAME", "[server]", 1)
	if r.Reply != kept {
		t.Fatalf("the last reply is kept: %q", r.Reply)
	}
	mu.Lock()
	got := task
	mu.Unlock()
	if !strings.Contains(got, "The run's last reply, word for word:\n<<<\n"+kept+"\n>>>") || strings.Contains(got, "SERVERNAME") || strings.Contains(got, "read the two projects") {
		t.Fatalf("the judge's task:\n%s", got)
	}
	if !strings.Contains(got, "or the reply and what it says") {
		t.Fatal("the reply is evidence")
	}
	if h := History(o.Home); len(h) != 1 || h[0].Reply != kept {
		t.Fatalf("the history keeps the reply: %+v", h)
	}
	b, _ := os.ReadFile(r.Report)
	if !strings.Contains(string(b), "Its last reply") || !strings.Contains(string(b), "restic suits files, not containers.\nSources: https://pbs.proxmox.com/docs/") {
		t.Fatalf("the report shows the reply:\n%s", b)
	}
	// A reply longer than a result keeps is cut.
	long := keptReply(strings.Repeat("word ", replyKept), nil)
	if n := len([]rune(long)); n > replyKept+len(" [cut]") || !strings.HasSuffix(long, " [cut]") {
		t.Fatalf("a long reply: %d characters", n)
	}
}

func TestJudgeIsAskedOnceMoreForItsAnswer(t *testing.T) {
	fakePictures(t)
	good := verdictJSON(t, []Requirement{{Text: "A haiku", Result: "met", Evidence: "haiku.txt: three lines"}}, map[string]any{"starts": true}, "cat haiku.txt")
	srv := scriptServer(t, map[string][]step{
		"haiku": {{text: "Wrote it."}},
		judgeKey: {
			{text: "It looks fine to me."},
			{text: good},
		},
	})
	o := promptOpts(t, srv.URL)
	r := RunPrompt(context.Background(), Typed("Write a haiku."), o, nil)
	if r.Judge == nil || r.Judge.Error != "" || r.Score == nil || r.Score.Total != 100 || r.Judge.Run != "cat haiku.txt" {
		t.Fatalf("judged after a second ask: %+v %+v", r.Judge, r.Score)
	}
	if r.Product == nil || r.Product.Kind != ProductFolder {
		t.Fatalf("a folder with no page: %+v", r.Product)
	}

	srv2 := scriptServer(t, map[string][]step{"haiku": {{text: "Wrote it."}}, judgeKey: {{text: "Fine."}, {text: "Still fine."}}})
	r2 := RunPrompt(context.Background(), Typed("Write a haiku."), promptOpts(t, srv2.URL), nil)
	if r2.Score != nil || r2.Judge == nil || !strings.Contains(r2.Judge.Error, "could not be read") {
		t.Fatalf("an answer that cannot be read: %+v", r2.Judge)
	}
	b, _ := os.ReadFile(r2.Report)
	if !strings.Contains(string(b), "Not judged: the judge&#39;s answer could not be read") {
		t.Fatalf("the report says why it has no score:\n%s", b)
	}
}

func TestJudgeStoppedWhileItJudges(t *testing.T) {
	arrived := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), judgeMark) {
			once.Do(func() { close(arrived) })
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	o := promptOpts(t, srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-arrived
		cancel()
	}()
	test := Typed("Say done.")
	live := NewLive(test)
	r := RunPrompt(ctx, test, o, live)
	if r.Outcome != Stopped || r.Reason != "you stopped it while it was judged" || !r.StoppedByYou() {
		t.Fatalf("stopped while judged: %q %q", r.Outcome, r.Reason)
	}
	if r.Judge == nil || r.Judge.Error != "stopped while it was judged" || r.Score != nil {
		t.Fatalf("judge: %+v", r.Judge)
	}
}

// A stop while Kyro pictures the page for the judge, before the judge is
// asked, is a judge stopped too, for a run that failed as for one that
// finished: no score, and nothing reads as judged.
func TestJudgeStoppedWhilePicturing(t *testing.T) {
	for _, failed := range []bool{false, true} {
		var n atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			switch n.Add(1) {
			case 1:
				io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"write_file","arguments":"{\"file_path\": \"index.html\", \"content\": \"<h1>Hi</h1>\"}"}}]}}]}`+"\n\ndata: [DONE]\n\n")
			case 2:
				if failed {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					io.WriteString(w, `{"error": {"message": "invalid key"}}`)
					return
				}
				io.WriteString(w, `data: {"choices":[{"delta":{"content":"Wrote index.html."}}]}`+"\n\ndata: [DONE]\n\n")
			case 3: // asked to prove the page, as nothing did
				io.WriteString(w, `data: {"choices":[{"delta":{"content":"Not verified: no picture was taken."}}]}`+"\n\ndata: [DONE]\n\n")
			default:
				t.Error("the judge is not asked once it is stopped")
			}
		}))
		defer srv.Close()
		o := promptOpts(t, srv.URL)
		ctx, cancel := context.WithCancel(context.Background())
		o.Picture = func(ctx2 context.Context, env *tools.Env, target string, w, h int, wait time.Duration) (tools.Shot, error) {
			cancel()
			return tools.Shot{}, ctx2.Err()
		}
		r := RunPrompt(ctx, Typed("Make a page."), o, nil)
		cancel()
		if r.Judge == nil || !r.Judge.Stopped() || r.Judge.Error != "stopped while it was judged" || r.Score != nil {
			t.Fatalf("failed %v: judge %+v score %+v", failed, r.Judge, r.Score)
		}
		if !failed && (r.Outcome != Stopped || !r.StoppedByYou()) {
			t.Fatalf("a finished run stopped while judged: %q %q", r.Outcome, r.Reason)
		}
		if failed && r.Outcome != Failed {
			t.Fatalf("a failed run stays failed: %q %q", r.Outcome, r.Reason)
		}
	}
}

func TestComputeScore(t *testing.T) {
	reqs := func(results ...string) []Requirement {
		var out []Requirement
		for i, r := range results {
			out = append(out, Requirement{Text: fmt.Sprint("req ", i), Result: r})
		}
		return out
	}
	run := func(w Works, refused, toolErrors int, ms int64, tokens int, results ...string) *PromptResult {
		return &PromptResult{Outcome: Finished, Refused: refused, ToolErrors: toolErrors, AgentMS: ms, PromptTokens: tokens,
			Judge: &Judgement{Checklist: reqs(results...), Works: w}}
	}
	ok := Works{Starts: true}
	for _, c := range []struct {
		name                   string
		r                      *PromptResult
		earlier                []*PromptResult
		req, works, eff, total int
		words                  string
	}{
		{"all met", run(ok, 0, 0, 1000, 100, "met", "met"), nil, 60, 25, 15, 100, "100 · requirements 2 of 2 · works · efficiency 15 of 15"},
		{"13 of 16", run(ok, 1, 2, 1000, 100, append(reqs13(), "missing", "missing", "missing")...), nil, 49, 25, 11, 85, "85 · requirements 13 of 16 · works · efficiency 11 of 15"},
		{"does not start", run(Works{Starts: false, ScriptErrors: true}, 0, 0, 1000, 100, "met"), nil, 60, 0, 15, 75, "75 · requirements 1 of 1 · works 0 of 25 (it does not start, script errors) · efficiency 15 of 15"},
		{"tests and phone", run(Works{Starts: true, TestsFail: true, PhoneBroken: true}, 0, 0, 1000, 100, "partial", "missing"), nil, 15, 10, 15, 40, ""},
		{"many refusals", run(ok, 9, 3, 1000, 100, "met"), nil, 60, 25, 0, 85, ""},
		// Twice as slow as the fastest earlier run, with the fewest tokens:
		// 15 x (0.5 + 1) / 2.
		{"later run", run(ok, 0, 0, 2000, 100, "met"), []*PromptResult{{Outcome: Finished, AgentMS: 1000, PromptTokens: 100}, {Outcome: Finished, AgentMS: 3000, PromptTokens: 200}, {Outcome: Stopped, AgentMS: 10, PromptTokens: 1}}, 60, 25, 11, 96, ""},
		// Half as fast and twice the tokens: 15 x (0.5 + 0.5) / 2.
		{"slow and costly", run(ok, 0, 0, 2000, 200, "met"), []*PromptResult{{Outcome: Finished, AgentMS: 1000, PromptTokens: 100}}, 60, 25, 8, 93, ""},
		{"better than all before", run(ok, 0, 0, 500, 10, "met"), []*PromptResult{{Outcome: Finished, AgentMS: 1000, PromptTokens: 100}}, 60, 25, 15, 100, ""},
	} {
		s := ComputeScore(c.r, c.earlier)
		c.r.Score = s
		if s == nil || s.Requirements != c.req || s.Works != c.works || s.Efficiency != c.eff || s.Total != c.total {
			t.Errorf("%s: %+v", c.name, s)
			continue
		}
		if c.words != "" {
			if got := ScoreWords(c.r); got != c.words {
				t.Errorf("%s: %q", c.name, got)
			}
		}
	}
	if ComputeScore(&PromptResult{}, nil) != nil || ComputeScore(&PromptResult{Judge: &Judgement{Error: "x", Checklist: reqs("met")}}, nil) != nil {
		t.Fatal("no score without a judgement")
	}
	r := run(ok, 0, 0, 1000, 100, "met")
	r.Score = ComputeScore(r, nil)
	r.Rating = &Rating{Score: 7}
	if got := ScoreWords(r); got != "Kyro 100 · you 7/10 · requirements 1 of 1 · works · efficiency 15 of 15" || BothScores(r) != "Kyro 100 · you 7/10" {
		t.Fatalf("with the user's score: %q / %q", got, BothScores(r))
	}
}

func reqs13() []string {
	out := make([]string, 13)
	for i := range out {
		out[i] = "met"
	}
	return out
}

func TestParseVerdict(t *testing.T) {
	v, err := parseVerdict("Some words {not json}.\n```json\n{\"checklist\": [{\"requirement\": \" A \", \"result\": \"Met\", \"evidence\": \"e\"}, {\"requirement\": \"B\", \"result\": \"not met\"}], \"works\": {\"starts\": false, \"problems\": [\" crash \", \"\"]}, \"run\": \" bash x.sh \"}\n```\nThat is all.")
	if err != nil || len(v.Checklist) != 2 || v.Checklist[0].Text != "A" || v.Checklist[0].Result != Met || v.Checklist[1].Result != Missing ||
		v.Works.Starts || !reflect.DeepEqual(v.Works.Problems, []string{"crash"}) || v.Run != "bash x.sh" {
		t.Fatalf("%+v %v", v, err)
	}
	// The last object with a checklist is the answer; works left out
	// means it starts.
	v, err = parseVerdict(`{"checklist": [{"requirement": "old", "result": "met"}]} then {"checklist": [{"requirement": "new", "result": "partly"}]}`)
	if err != nil || v.Checklist[0].Text != "new" || v.Checklist[0].Result != Partial || !v.Works.Starts {
		t.Fatalf("the last one: %+v %v", v, err)
	}
	for _, bad := range []string{"no json here", `{"checklist": []}`, `{"checklist": [{"requirement": "x", "result": "maybe"}]}`, `{"works": {"starts": true}}`} {
		if _, err := parseVerdict(bad); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
}

func TestFindProduct(t *testing.T) {
	write := func(dir string, files map[string]string) {
		for name, body := range files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(body), 0o644)
		}
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		want  Product
	}{
		{"a page", map[string]string{"index.html": "<h1>x</h1>", "css/site.css": ""}, Product{Kind: ProductPage, Path: "index.html"}},
		{"a build's page", map[string]string{"package.json": `{"scripts": {"dev": "vite", "build": "vite build"}}`, "index.html": "<script type=module src=/src/main.js>", "dist/index.html": "<h1>x</h1>"}, Product{Kind: ProductPage, Path: "dist/index.html"}},
		{"a dev server", map[string]string{"package.json": `{"scripts": {"dev": "vite --port 5173", "build": "vite build"}}`, "index.html": ""}, Product{Kind: ProductServer, Command: "npm run dev", Port: 5173}},
		{"start first, pnpm", map[string]string{"package.json": `{"scripts": {"dev": "x", "start": "node server.js"}}`, "pnpm-lock.yaml": ""}, Product{Kind: ProductServer, Command: "pnpm run start"}},
		{"npm start", map[string]string{"package.json": `{"scripts": {"start": "node app.js"}}`}, Product{Kind: ProductServer, Command: "npm start"}},
		{"a page and a package without scripts", map[string]string{"package.json": `{"name": "x"}`, "index.html": ""}, Product{Kind: ProductPage, Path: "index.html"}},
		{"a server it wrote", map[string]string{"server.py": "from http.server import HTTPServer\nPORT = 8123\nHTTPServer(('', PORT), H).serve_forever()\n", "config.json": "{}"}, Product{Kind: ProductServer, Command: pythonName() + " server.py", Port: 8123}},
		{"a node server", map[string]string{"dash.js": "require('http').createServer(h).listen(3000)\n", "util.js": "x"}, Product{Kind: ProductServer, Command: "node dash.js", Port: 3000}},
		// A server beside the page it serves is started, not the page opened.
		{"a server beside its page", map[string]string{"server.py": "from http.server import HTTPServer\nPORT = 8123\nHTTPServer(('', PORT), H).serve_forever()\n", "index.html": "<script>fetch('/api/status')</script>", "services.json": "[]"}, Product{Kind: ProductServer, Command: pythonName() + " server.py", Port: 8123}},
		{"a node server beside its page", map[string]string{"server.js": "require('http').createServer(h).listen(3000)\n", "index.html": ""}, Product{Kind: ProductServer, Command: "node server.js", Port: 3000}},
		{"a server beside its page, a package without scripts", map[string]string{"package.json": `{"dependencies": {"express": "^4"}}`, "app.js": "const PORT = process.env.PORT || 4000\napp.listen(PORT)\n", "index.html": ""}, Product{Kind: ProductServer, Command: "node app.js", Port: 4000}},
		{"a port from the environment, with a default", map[string]string{"server.py": "import os\nPORT = int(os.environ.get(\"PORT\", \"8124\"))\nsrv.serve_forever()\n", "index.html": ""}, Product{Kind: ProductServer, Command: pythonName() + " server.py", Port: 8124}},
		{"a port option's default", map[string]string{"server.py": "import argparse\nfrom http.server import ThreadingHTTPServer\nparser = argparse.ArgumentParser()\nparser.add_argument(\"--host\", default=\"127.0.0.1\")\nparser.add_argument(\"--port\", type=int, default=8137)\nargs = parser.parse_args()\nprint(f\"Dashboard on http://localhost:{args.port}/\")\nThreadingHTTPServer((args.host, args.port), H).serve_forever()\n"}, Product{Kind: ProductServer, Command: pythonName() + " server.py", Port: 8137}},
		{"a port option's default, click", map[string]string{"app.py": "@click.option('-p', '--port', default=5050, show_default=True)\ndef main(port):\n    app.run(port=port)\n"}, Product{Kind: ProductServer, Command: pythonName() + " app.py", Port: 5050}},
		{"a page with its own scripts", map[string]string{"index.html": "", "app.js": "document.addEventListener('click', go)\n", "build.py": "print('x')\n"}, Product{Kind: ProductPage, Path: "index.html"}},
		{"a script that needs root", map[string]string{"harden.sh": "#!/bin/bash\napt-get install -y ufw\n", "README.md": ""}, Product{Kind: ProductFolder, Command: "sudo bash harden.sh"}},
		{"a plain script", map[string]string{"hello.sh": "echo hi\n"}, Product{Kind: ProductFolder, Command: "bash hello.sh"}},
		{"a document", map[string]string{"report.md": "# Backups"}, Product{Kind: ProductFolder}},
		{"a name not safe in a command", map[string]string{"a b;rm.sh": "echo\n"}, Product{Kind: ProductFolder}},
	} {
		dir := t.TempDir()
		write(dir, c.files)
		if got := FindProduct(dir); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// freePort is a port nothing listens on now.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

const tinyServer = `import http.server, sys
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.end_headers(); self.wfile.write(b"<h1>up</h1>")
    def log_message(self, *a): pass
srv = http.server.HTTPServer(("127.0.0.1", PORT), H)
print("Serving at http://127.0.0.1:%d/" % PORT, flush=True)
srv.serve_forever()
`

func TestWaitForServer(t *testing.T) {
	if _, err := exec.LookPath(pythonName()); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	dir := t.TempDir()
	port := freePort(t)
	src := strings.ReplaceAll(tinyServer, "PORT", fmt.Sprint(port))
	os.WriteFile(filepath.Join(dir, "server.py"), []byte(src), 0o644)
	p := FindProduct(dir)
	if p.Kind != ProductServer {
		t.Fatalf("product: %+v", p)
	}
	bg := tools.NewBackground()
	defer bg.StopAll()
	it, err := bg.StartJob(tools.JobStart{Shell: tools.DefaultShell(), Dir: dir, Command: p.Command, Tmp: t.TempDir(), Owner: "bench"})
	if err != nil {
		t.Fatal(err)
	}
	addr, err := WaitForServer(context.Background(), func() (tools.BackgroundItem, bool) { return bg.Get(it.ID) }, p.Port, 20*time.Second)
	if err != nil || addr != fmt.Sprintf("http://127.0.0.1:%d/", port) {
		t.Fatalf("address %q, %v", addr, err)
	}
	// One that ends before it answers says so, with its last words.
	it2, _ := bg.StartJob(tools.JobStart{Shell: tools.DefaultShell(), Dir: dir, Command: "echo the port is taken; exit 3", Tmp: t.TempDir(), Owner: "bench"})
	if _, err := WaitForServer(context.Background(), func() (tools.BackgroundItem, bool) { return bg.Get(it2.ID) }, 0, 20*time.Second); err == nil || !strings.Contains(err.Error(), "exited 3") || !strings.Contains(err.Error(), "the port is taken") {
		t.Fatalf("an ended job: %v", err)
	}
	if got := addressIn("\x1b[32m  ➜  Local:   http://localhost:5173/\x1b[0m\n"); got != "http://localhost:5173/" {
		t.Fatalf("vite's line: %q", got)
	}
	if got := addressIn("Serving HTTP on 0.0.0.0 port 8000 (http://0.0.0.0:8000/) ..."); got != "http://localhost:8000/" {
		t.Fatalf("python's line: %q", got)
	}
}

func TestPortIn(t *testing.T) {
	for text, want := range map[string]int{
		`parser.add_argument("--port", type=int, default=8137)`:                              8137,
		`parser.add_argument('-p', '--port', default="9001", help="where it listens")`:       9001,
		`.option('port', { alias: 'p', default: 3100 })`:                                     3100,
		`parser.add_argument("--port", type=int, default=int(os.environ.get("PORT", 8222)))`: 8222,
		// A default that is not the port's is not read as one.
		"report = build(default=1500)":           0,
		"import argparse, default=2000":          0,
		"port = choose()\nretries(default=4000)": 0,
	} {
		if got := portIn(text); got != want {
			t.Errorf("%s: %d, want %d", text, got, want)
		}
	}
}

// A Python server writes to a file in blocks unless told not to: the
// address it prints without flushing reaches the job's log while it
// serves, and its port is read from its option's default.
func TestWaitForServerUnflushedPython(t *testing.T) {
	if _, err := exec.LookPath(pythonName()); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	t.Setenv("PYTHONUNBUFFERED", "")
	dir := t.TempDir()
	port := freePort(t)
	src := fmt.Sprintf(`import argparse
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler
class H(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.end_headers(); self.wfile.write(b"up")
    def log_message(self, *a): pass
parser = argparse.ArgumentParser()
parser.add_argument("--host", default="127.0.0.1")
parser.add_argument("--port", type=int, default=%d)
args = parser.parse_args()
srv = ThreadingHTTPServer((args.host, args.port), H)
print(f"Dashboard on http://localhost:{args.port}/")
srv.serve_forever()
`, port)
	os.WriteFile(filepath.Join(dir, "server.py"), []byte(src), 0o644)
	p := FindProduct(dir)
	if p.Kind != ProductServer || p.Port != port {
		t.Fatalf("product: %+v", p)
	}
	bg := tools.NewBackground()
	defer bg.StopAll()
	it, err := bg.StartJob(tools.JobStart{Shell: tools.DefaultShell(), Dir: dir, Command: p.Command, Tmp: t.TempDir(), Owner: "bench", Env: ServerEnv})
	if err != nil {
		t.Fatal(err)
	}
	get := func() (tools.BackgroundItem, bool) { return bg.Get(it.ID) }
	// No port to guess: only the address it printed can be found.
	addr, err := WaitForServer(context.Background(), get, 0, 20*time.Second)
	want := fmt.Sprintf("http://localhost:%d/", port)
	if err != nil || addr != want {
		t.Fatalf("address %q, %v; log %q", addr, err, jobLog(it))
	}
	if now, _ := get(); !now.Running {
		t.Fatalf("the server ended: %+v", now)
	}
}

// A port another program already listens at is not waited at: the
// server's own error is said, never the other program's address, and the
// judge records that it did not start and pictures nothing.
func TestServerOnATakenPort(t *testing.T) {
	if _, err := exec.LookPath(pythonName()); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "someone else") })}
	go other.Serve(l)
	defer other.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if got := PortToWatch(context.Background(), port); got != 0 {
		t.Fatalf("a taken port is watched: %d", got)
	}
	if free := freePort(t); PortToWatch(context.Background(), free) != free {
		t.Fatal("a free port is not watched")
	}
	if PortToWatch(context.Background(), 0) != 0 {
		t.Fatal("no port is watched as one")
	}

	src := fmt.Sprintf("PORT = %d\n", port) + tinyServer
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "server.py"), []byte(src), 0o644)
	p := FindProduct(dir)
	if p.Port != port {
		t.Fatalf("product: %+v", p)
	}
	bg := tools.NewBackground()
	defer bg.StopAll()
	start := func() func() (tools.BackgroundItem, bool) {
		it, err := bg.StartJob(tools.JobStart{Shell: tools.DefaultShell(), Dir: dir, Command: p.Command, Tmp: t.TempDir(), Owner: "bench", Env: ServerEnv})
		if err != nil {
			t.Fatal(err)
		}
		return func() (tools.BackgroundItem, bool) { return bg.Get(it.ID) }
	}
	watch := PortToWatch(context.Background(), p.Port)
	addr, err := WaitForServer(context.Background(), start(), watch, 20*time.Second)
	err = WithTakenPort(err, p.Port, watch)
	if addr != "" || err == nil || !strings.Contains(err.Error(), "Address already in use") || !strings.Contains(err.Error(), fmt.Sprintf("(port %d was in use before it started)", port)) {
		t.Fatalf("address %q, %v", addr, err)
	}
	// Waited at the port all the same, the other program's answer does not
	// count once the server has ended.
	defer func(d time.Duration) { serverSettle = d }(serverSettle)
	serverSettle = 3 * time.Second
	if addr, err := WaitForServer(context.Background(), start(), p.Port, 20*time.Second); addr != "" || err == nil || !strings.Contains(err.Error(), "Address already in use") {
		t.Fatalf("waited at the taken port: address %q, %v", addr, err)
	}
	if WithTakenPort(nil, port, 0) != nil || WithTakenPort(err, port, port) != err {
		t.Fatal("the note is added only to an error, for a port not watched")
	}

	asked := fakePictures(t)
	args, _ := json.Marshal(map[string]string{"file_path": "server.py", "content": src})
	var task string
	var mu sync.Mutex
	srv := scriptServer(t, map[string][]step{
		"dashboard": {{calls: []provider.ToolCall{native("write_file", string(args))}}, {text: "Wrote the server."}},
		judgeKey:    {{text: defaultVerdict}},
	})
	wrapped := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), judgeMark) {
			mu.Lock()
			task = string(b)
			mu.Unlock()
		}
		req, _ := http.NewRequest(r.Method, srv.URL+r.URL.Path, strings.NewReader(string(b)))
		req.Header = r.Header
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		io.Copy(w, resp.Body)
	}))
	defer wrapped.Close()
	r := RunPrompt(context.Background(), Typed("Make a homelab dashboard."), promptOpts(t, wrapped.URL), nil)
	if r.Judge == nil || r.Judge.Works.Starts || len(r.Judge.Works.Problems) == 0 || !strings.Contains(r.Judge.Works.Problems[0], "Address already in use") {
		t.Fatalf("judge %+v", r.Judge)
	}
	if len(*asked) != 0 || r.Product == nil || r.Product.URL != "" {
		t.Fatalf("pictured %v, product %+v", *asked, r.Product)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Contains(task, "it answers at") || !strings.Contains(task, "did not start") || !strings.Contains(task, "Address already in use") {
		t.Fatalf("the judge is told it answers:\n%s", task)
	}
	if r.Score == nil || r.Score.Works != 0 {
		t.Fatalf("score %+v", r.Score)
	}
}

// A server the run wrote is started for the judge, pictured at its
// address and stopped once the judge is done. Its address is the judge's
// alone: the run keeps none, and its report says how to start it.
func TestJudgeTriesTheServerItWrote(t *testing.T) {
	if _, err := exec.LookPath(pythonName()); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	asked := fakePictures(t)
	port := freePort(t)
	src := strings.ReplaceAll(tinyServer, "PORT", fmt.Sprint(port))
	args, _ := json.Marshal(map[string]string{"file_path": "server.py", "content": src})
	// The page it serves is beside it, and is pictured where it is served.
	page, _ := json.Marshal(map[string]string{"file_path": "index.html", "content": "<script>fetch('/api/status')</script>"})
	var task string
	var mu sync.Mutex
	srv := scriptServer(t, map[string][]step{
		"dashboard": {{calls: []provider.ToolCall{native("write_file", string(args))}}, {calls: []provider.ToolCall{native("write_file", string(page))}}, {text: "Wrote the server and its page."}},
		judgeKey:    {{text: defaultVerdict}},
	})
	// The judge's task is read from the request the fake server got.
	wrapped := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), judgeMark) {
			mu.Lock()
			task = string(b)
			mu.Unlock()
		}
		req, _ := http.NewRequest(r.Method, srv.URL+r.URL.Path, strings.NewReader(string(b)))
		req.Header = r.Header
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		io.Copy(w, resp.Body)
	}))
	defer wrapped.Close()
	o := promptOpts(t, wrapped.URL)
	r := RunPrompt(context.Background(), Typed("Make a homelab dashboard."), o, nil)
	addr := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if r.Product == nil || r.Product.Kind != ProductServer || r.Product.URL != "" || r.Score == nil {
		t.Fatalf("product %+v, score %+v, judge %+v", r.Product, r.Score, r.Judge)
	}
	if !reflect.DeepEqual(*asked, []string{addr + " 1280x800", addr + " 390x844"}) {
		t.Fatalf("pictured: %v", *asked)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(task, "and it answers at "+addr) || !strings.Contains(task, "Make a homelab dashboard.") {
		t.Fatalf("the judge is told where it runs: %s", task)
	}
	if answers(context.Background(), addr) {
		t.Fatal("the server is stopped once the judge is done")
	}
	b, _ := os.ReadFile(r.Report)
	if page := string(b); strings.Contains(page, addr) || strings.Contains(page, "which Kyro started") || !strings.Contains(page, "Start it with "+r.Product.Command+" in the folder.") {
		t.Fatalf("the report gives the judge's address:\n%s", page)
	}
	if h := History(o.Home); len(h) != 1 || h[0].Product == nil || h[0].Product.URL != "" {
		t.Fatalf("the history keeps an address: %+v", h)
	}
}

// A server the run started and left running, which takes a while to end
// once stopped, has let go of its port before the judge starts its own
// copy, so that copy starts and the run keeps its works points.
func TestJudgeStartsAfterTheRunsServerEnds(t *testing.T) {
	if _, err := exec.LookPath(pythonName()); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	fakePictures(t)
	port := freePort(t)
	slow := "import signal, time\n" +
		"def slow(*a):\n    time.sleep(1)\n    raise SystemExit(0)\n" +
		"signal.signal(signal.SIGTERM, slow)\n"
	src := strings.ReplaceAll(tinyServer, "srv = http.server.HTTPServer((\"127.0.0.1\", PORT), H)\n",
		"srv = http.server.HTTPServer((\"127.0.0.1\", PORT), H)\nopen(\"bound.txt\", \"a\").write(\"bound\\n\")\n")
	src = slow + strings.ReplaceAll(src, "PORT", fmt.Sprint(port))
	args, _ := json.Marshal(map[string]string{"file_path": "server.py", "content": src})
	start, _ := json.Marshal(map[string]any{"command": pythonName() + " server.py", "is_background": true})
	wait, _ := json.Marshal(map[string]any{"command": "sleep 1"})
	srv := scriptServer(t, map[string][]step{
		"dashboard": {
			{calls: []provider.ToolCall{native("write_file", string(args))}},
			{calls: []provider.ToolCall{native("run_shell_command", string(start))}},
			{calls: []provider.ToolCall{native("run_shell_command", string(wait))}},
			{text: "Wrote the server and started it."},
		},
		judgeKey: {{text: defaultVerdict}},
	})
	r := RunPrompt(context.Background(), Typed("Make a homelab dashboard."), promptOpts(t, srv.URL), nil)
	if r.Judge == nil || !r.Judge.Works.Starts || strings.Contains(strings.Join(r.Judge.Works.Problems, "\n"), "did not start") {
		t.Fatalf("judge %+v", r.Judge)
	}
	// The fake pictures log one script error at phone width.
	if r.Score == nil || r.Score.Works != 15 {
		t.Fatalf("score %+v", r.Score)
	}
	// Both copies bound the port: the run's, then the judge's.
	b, _ := os.ReadFile(filepath.Join(r.Dir, "bound.txt"))
	if got := strings.Count(string(b), "bound"); got != 2 {
		t.Fatalf("the port was bound %d times", got)
	}
}

func TestCanOpen(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	for _, c := range []struct {
		goos string
		vars map[string]string
		ok   bool
		why  string
	}{
		{"linux", map[string]string{"DISPLAY": ":0"}, true, ""},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, true, ""},
		{"linux", nil, false, "no display"},
		{"freebsd", nil, false, "no display"},
		{"linux", map[string]string{"DISPLAY": ":0", "SSH_CONNECTION": "10.0.0.2 5022 10.0.0.1 22"}, false, "over SSH"},
		{"darwin", nil, true, ""},
		{"darwin", map[string]string{"SSH_CONNECTION": "x"}, false, "over SSH"},
		{"linux", map[string]string{"DISPLAY": "localhost:10.0", "SSH_TTY": "/dev/pts/3"}, false, "over SSH"},
		{"darwin", map[string]string{"SSH_TTY": "/dev/ttys004"}, false, "over SSH"},
		{"windows", map[string]string{"SSH_TTY": "windows-pty"}, false, "over SSH"},
		{"windows", nil, true, ""},
	} {
		if ok, why := canOpen(c.goos, env(c.vars)); ok != c.ok || why != c.why {
			t.Errorf("%s %v: %v %q", c.goos, c.vars, ok, why)
		}
	}
	page := "/home/sam/.kyro/bench/runs/x; rm -rf ~/index.html"
	for goos, want := range map[string][]string{
		"linux":   {"xdg-open", page},
		"darwin":  {"open", page},
		"windows": {"rundll32", "url.dll,FileProtocolHandler", page},
	} {
		name, args := openCommand(goos, page)
		if got := append([]string{name}, args...); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q", goos, got)
		}
	}
}

func TestOpenGivesThePathAsOneArgument(t *testing.T) {
	var got [][]string
	old := startOpener
	startOpener = func(name string, args ...string) error {
		got = append(got, append([]string{name}, args...))
		return nil
	}
	defer func() { startOpener = old }()
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("DISPLAY", ":0")
	page := filepath.Join(t.TempDir(), "my site", "index.html")
	if err := Open(page); err != nil {
		t.Fatal(err)
	}
	name, args := openCommand(runtime.GOOS, page)
	if len(got) != 1 || !reflect.DeepEqual(got[0], append([]string{name}, args...)) || got[0][len(got[0])-1] != page {
		t.Fatalf("opened with %q", got)
	}
	if err := Open("--help"); err == nil {
		t.Fatal("an argument that reads as an option is never opened")
	}
	t.Setenv("SSH_CONNECTION", "10.0.0.2 5022 10.0.0.1 22")
	if err := Open(page); err == nil || !strings.Contains(err.Error(), "over SSH") || len(got) != 1 {
		t.Fatalf("over SSH nothing opens: %v %q", err, got)
	}
}

func TestRateRun(t *testing.T) {
	home := t.TempDir()
	runDir := func(name string) string {
		d := filepath.Join(home, "runs", name)
		os.MkdirAll(d, 0o755)
		return d
	}
	base := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	first := &PromptResult{ID: "landing-page", Name: "Landing page", Prompt: "Make a page.", Outcome: Finished, Started: base, AgentMS: 90000, PromptTokens: 50000, Dir: runDir("a"),
		Score: &Score{Total: 70}, Judge: &Judgement{Checklist: []Requirement{{Text: "A page", Result: Met}}, Works: Works{Starts: true}}}
	second := &PromptResult{ID: "landing-page", Name: "Landing page", Prompt: "Make a page.", Outcome: Finished, Started: base.Add(time.Hour), AgentMS: 60000, PromptTokens: 40000, Dir: runDir("b"),
		Judge: &Judgement{Checklist: []Requirement{{Text: "A page", Result: Met}}, Works: Works{Starts: true}}}
	second.Score = ComputeScore(second, []*PromptResult{first})
	second.Product = &Product{Kind: ProductServer, Command: "python3 server.py"}
	other := &PromptResult{ID: "sudoku", Name: "Sudoku", Prompt: "Make Sudoku.", Outcome: Finished, Started: base.Add(2 * time.Hour), Dir: runDir("c")}
	for _, r := range []*PromptResult{first, second, other} {
		AppendHistory(home, r)
	}
	f, _ := os.OpenFile(filepath.Join(home, HistoryFile), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("not json\n")
	f.Close()

	if _, err := RateRun(home, second.Dir, 11, ""); err == nil {
		t.Fatal("11 is not a score")
	}
	// The address Kyro's own job answered at is kept on the run's line, so
	// the report written again with the rating opens it.
	if u, err := UpdateRun(home, second.Dir, func(r *PromptResult) { r.Product.URL = "http://127.0.0.1:8123/" }); err != nil || u.Product.URL != "http://127.0.0.1:8123/" {
		t.Fatalf("updated: %+v %v", u, err)
	}
	if _, err := UpdateRun(home, filepath.Join(home, "runs", "none"), func(*PromptResult) {}); err == nil {
		t.Fatal("a run not in the history is said")
	}
	r, err := RateRun(home, second.Dir, 7, " clean design, slow to load ")
	if err != nil || r.Rating == nil || r.Rating.Score != 7 || r.Rating.Note != "clean design, slow to load" {
		t.Fatalf("rated: %+v %v", r, err)
	}
	h := History(home)
	if len(h) != 3 || h[1].Rating == nil || h[1].Rating.Score != 7 || h[0].Rating != nil || h[2].Rating != nil || h[1].Score.Total != second.Score.Total {
		t.Fatalf("the history keeps the rating on its line: %+v", h)
	}
	if b, _ := os.ReadFile(filepath.Join(home, HistoryFile)); !strings.Contains(string(b), "not json\n") {
		t.Fatal("a line that cannot be read is kept as it is")
	}
	b, err := os.ReadFile(filepath.Join(second.Dir, "report.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"You: <strong>7/10</strong> · clean design, slow to load", "Against the last run: 30s faster and 10k fewer tokens; then Kyro 70", "<td>70</td>", `href="http://127.0.0.1:8123/"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the report written again lacks %q", want)
		}
	}
	// With no folder named, the latest run is rated.
	if r, err := RateRun(home, "", 4, ""); err != nil || r.ID != "sudoku" {
		t.Fatalf("the latest: %+v %v", r, err)
	}
	if _, err := RateRun(t.TempDir(), "", 5, ""); err == nil || !strings.Contains(err.Error(), "no bench has run yet") {
		t.Fatalf("no history: %v", err)
	}
}

// A ready-made test whose prompt changed is another test: the runs of the
// old words are not set against the new.
func TestEarlierRunsHaveTheSameWords(t *testing.T) {
	home := t.TempDir()
	AppendHistory(home, &PromptResult{ID: "landing-page", Prompt: "Make me a landing page.", Dir: "/a"})
	AppendHistory(home, &PromptResult{ID: "landing-page", Prompt: "Make a landing page  that presents me.", Dir: "/b"})
	got := Earlier(home, Test{ID: "landing-page", Prompt: "Make a landing page that presents me."}, "")
	if len(got) != 1 || got[0].Dir != "/b" {
		t.Fatalf("earlier: %+v", got)
	}
}

// The report is one file with its style inside, in British English with
// no long dashes, and a run the judge did not score says why.
func TestReportIsSelfContained(t *testing.T) {
	dir := t.TempDir()
	r := &PromptResult{ID: "x", Name: "Server hardening", Category: "Servers", Prompt: "Write a script that hardens a server.", Model: "qwen", Effort: "high",
		Outcome: Finished, Started: time.Now(), AgentMS: 125000, CheckMS: 3000, ModelCalls: 12, ToolCalls: 30, PromptTokens: 120000, CompletionTokens: 9000,
		Questions: 1, Refused: 2, ToolErrors: 1, Files: []string{"harden.sh", "README.md"}, FileCount: 2, Dir: dir,
		Product: &Product{Kind: ProductFolder, Command: "sudo bash harden.sh"},
		Judge: &Judgement{MS: 80000, Calls: 6, Tools: 14, Tokens: 30000, Checklist: []Requirement{{Text: "SSH keys only", Result: Met, Evidence: "harden.sh:12 sets PasswordAuthentication no"}, {Text: "Never locks me out", Result: Missing, Evidence: "no check that a key is installed"}},
			Works: Works{Starts: true}}}
	r.Score = ComputeScore(r, nil)
	if err := WriteReport(r); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "report.html"))
	page := string(b)
	for _, want := range []string{"<style>", "prefers-color-scheme: dark", "Server hardening", "SSH keys only", "harden.sh:12 sets PasswordAuthentication no", "Missing",
		"Run it with <code>sudo bash harden.sh</code>", "2m 5s · the checks 3.0s · judged in 1m 20s", "1 answered with a default", "2 actions that needed approval", "None: this is the first run of this test.", `name="viewport"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	for _, bad := range []string{"<link", `src="http`, "<script", "\u2014", "\u2013"} {
		if strings.Contains(page, bad) {
			t.Errorf("the report holds %q", bad)
		}
	}
	// A run of its own that made report.html keeps it.
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "report.html"), []byte("the run's own"), 0o644)
	r2 := &PromptResult{Name: "Research", Prompt: "Compare.", Outcome: Stopped, Reason: "you stopped it", Dir: dir2, AgentMS: 1000}
	if err := WriteReport(r2); err != nil || r2.Report != filepath.Join(dir2, "bench-report.html") {
		t.Fatalf("report %q %v", r2.Report, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir2, "report.html")); string(b) != "the run's own" {
		t.Fatal("the run's own report.html is kept")
	}
	b, _ = os.ReadFile(r2.Report)
	if !strings.Contains(string(b), "Not judged: you stopped the run.") {
		t.Fatal("a run not judged says why")
	}
}

// The report says only what holds: page checks for a page, scaling when
// an earlier run that finished took points off, "on this project" for a
// test on a copy of the project, and no "judged in" for a run not judged.
func TestReportSaysOnlyWhatHolds(t *testing.T) {
	report := func(r *PromptResult) string {
		t.Helper()
		r.Dir = t.TempDir()
		if err := WriteReport(r); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(r.Report)
		return string(b)
	}
	judged := func(kind string, shots []Shot) *PromptResult {
		r := &PromptResult{Name: "T", Prompt: "Do it.", Outcome: Finished, AgentMS: 60_000, PromptTokens: 1000,
			Product: &Product{Kind: kind, Path: "index.html", Command: "bash notes.sh"},
			Judge:   &Judgement{MS: 5000, Checklist: []Requirement{{Text: "A", Result: Met}}, Works: Works{Starts: true}, Shots: shots}}
		r.Score = ComputeScore(r, nil)
		return r
	}
	// A script has no page to check.
	page := report(judged(ProductFolder, nil))
	for _, bad := range []string{"Script errors", "Phone width", "none in the page", "390x844"} {
		if strings.Contains(page, bad) {
			t.Errorf("a script's report holds %q", bad)
		}
	}
	if !strings.Contains(page, "<dt>Starts</dt>") || !strings.Contains(page, "<dt>Its tests</dt>") {
		t.Error("a script's report says it starts and its tests pass")
	}
	page = report(judged(ProductPage, []Shot{{File: "shot-390x844.png", Width: 390, Height: 844}}))
	if !strings.Contains(page, "<dt>Script errors</dt>") || !strings.Contains(page, "nothing breaks at 390x844") {
		t.Error("a page's report has its page checks")
	}
	// Scaling: not against a run that was stopped, only one that finished,
	// and only when that one was faster or used fewer tokens.
	r := judged(ProductPage, nil)
	r.Earlier = []*PromptResult{{Outcome: Stopped, AgentMS: 10_000, PromptTokens: 100}}
	r.Score = ComputeScore(r, r.Earlier)
	if page := report(r); r.Score.Efficiency != 15 || strings.Contains(page, "Scaled") {
		t.Errorf("only a stopped run before: efficiency %d", r.Score.Efficiency)
	}
	r.Earlier = append(r.Earlier, &PromptResult{Outcome: Finished, AgentMS: 90_000, PromptTokens: 1500})
	r.Score = ComputeScore(r, r.Earlier)
	if page := report(r); r.Score.Efficiency != 15 || strings.Contains(page, "Scaled") {
		t.Errorf("a slower finished run before, with more tokens: efficiency %d", r.Score.Efficiency)
	}
	r.Earlier = append(r.Earlier, &PromptResult{Outcome: Finished, AgentMS: 30_000, PromptTokens: 1000})
	r.Score = ComputeScore(r, r.Earlier)
	if page := report(r); r.Score.Efficiency != 11 || !strings.Contains(page, "<p>No refused actions and no tool errors. Scaled to 75% against the fastest earlier time, 30s, and the fewest earlier tokens, 1.0k.</p>") {
		t.Errorf("a faster finished run before: efficiency %d", r.Score.Efficiency)
	}
	// The fastest time and the fewest tokens from two different runs.
	r.Earlier = []*PromptResult{{Outcome: Finished, AgentMS: 30_000, PromptTokens: 4000}, {Outcome: Finished, AgentMS: 120_000, PromptTokens: 500}}
	r.Score = ComputeScore(r, r.Earlier)
	if page := report(r); r.Score.Efficiency != 8 || !strings.Contains(page, "<p>No refused actions and no tool errors. Scaled to 50% against the fastest earlier time, 30s, and the fewest earlier tokens, 500.</p>") {
		t.Errorf("the fastest and the fewest tokens in two runs: efficiency %d", r.Score.Efficiency)
	}
	// Scaled, but it took no points off: a factor that still rounds to the
	// full figure, and a figure already at 0.
	for _, c := range []struct {
		name    string
		refused int
		want    int
	}{{"a factor just under 1", 0, 15}, {"a figure at 0", 8, 0}} {
		r = judged(ProductPage, nil)
		r.Refused, r.AgentMS, r.PromptTokens = c.refused, 100_000, 100_000
		r.Earlier = []*PromptResult{{Outcome: Finished, AgentMS: 97_000, PromptTokens: 97_000}}
		if f := ScaleFactor(r, r.Earlier); f >= 1 {
			t.Fatalf("%s: not scaled, %v", c.name, f)
		}
		r.Score = ComputeScore(r, r.Earlier)
		if page := report(r); r.Score.Efficiency != c.want || strings.Contains(page, "Scaled") {
			t.Errorf("%s: efficiency %d, or the report says it was scaled", c.name, r.Score.Efficiency)
		}
	}
	// With a figure at 0, scaling a slower run takes nothing more off.
	r.AgentMS, r.PromptTokens = 200_000, 200_000
	r.Score = ComputeScore(r, r.Earlier)
	if page := report(r); r.Score.Efficiency != 0 || strings.Contains(page, "Scaled") || !strings.Contains(page, "<p>8 refused actions.</p>") {
		t.Errorf("a slower run at 0: efficiency %d", r.Score.Efficiency)
	}
	// The first run, on a copy of the project or in a fresh folder.
	r = judged(ProductFolder, nil)
	if page := report(r); !strings.Contains(page, "None: this is the first run of this test.</p>") {
		t.Error("a fresh folder's first run")
	}
	r.Project = "/home/me/app"
	if page := report(r); !strings.Contains(page, "None: this is the first run of this test on this project.</p>") {
		t.Error("a copy of the project's first run says on this project")
	}
	// Not judged: the judge's time, without "judged in".
	r = &PromptResult{Name: "T", Prompt: "Do it.", Outcome: Finished, AgentMS: 92_000, Judge: &Judgement{MS: 3000, Error: "the judge failed: HTTP 503: the server is unavailable"}}
	if page := report(r); strings.Contains(page, "judged in") || !strings.Contains(page, "1m 32s · the judge 3.0s") {
		t.Errorf("not judged:\n%s", page)
	}
}

// The header's pill holds only how the run ended, its reason the line
// under it, and the efficiency part names only the costs there were.
func TestReportOutcomeAndCosts(t *testing.T) {
	report := func(r *PromptResult) string {
		t.Helper()
		r.Name, r.Prompt, r.AgentMS, r.Dir = "T", "Do it.", 60_000, t.TempDir()
		r.Judge = &Judgement{MS: 5000, Checklist: []Requirement{{Text: "A", Result: Met}}, Works: Works{Starts: true}}
		r.Score = ComputeScore(r, nil)
		if err := WriteReport(r); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(r.Report)
		return string(b)
	}
	for _, c := range []struct {
		refused, errs int
		want          string
	}{
		{0, 0, "No refused actions and no tool errors."},
		{3, 0, "3 refused actions."},
		{0, 2, "2 tool errors."},
		{1, 2, "1 refused action and 2 tool errors."},
		{2, 1, "2 refused actions and 1 tool error."},
	} {
		page := report(&PromptResult{Outcome: Finished, Refused: c.refused, ToolErrors: c.errs})
		if !strings.Contains(page, "<p>"+c.want+"</p>") || strings.Contains(page, "0 tool errors") || strings.Contains(page, "0 refused") {
			t.Errorf("%d refused, %d errors: want %q", c.refused, c.errs, c.want)
		}
	}
	why := "the server closed the connection before the reply ended, three times in a row, so the run could not go on; HTTP 502 from kyro.example.org: the server behind it gave a bad answer"
	page := report(&PromptResult{Outcome: Failed, Reason: why})
	if !strings.Contains(page, `<span class="outcome failed">Failed</span></div>`) || !strings.Contains(page, `<p class="reason">The server closed the connection before the reply ended, three times in a row, so the run could not go on; HTTP 502 from kyro.example.org: the server behind it gave a bad answer.</p>`) {
		t.Errorf("a failed run's header:\n%s", page)
	}
	page = report(&PromptResult{Outcome: Stopped, Reason: "you stopped it"})
	if !strings.Contains(page, `<span class="outcome stopped">Stopped</span>`) || !strings.Contains(page, `<p class="reason">You stopped it.</p>`) {
		t.Error("a stopped run's header")
	}
	if page := report(&PromptResult{Outcome: Finished}); !strings.Contains(page, `<span class="outcome finished">Finished</span>`) || strings.Contains(page, `class="reason"`) {
		t.Error("a finished run has no reason line")
	}
}

// Not a check: a report of a judged run of the landing page, with real
// pictures of a small page, written for screenshots (KYRO_SHOTS_BENCH=dir).
func TestShotsReport(t *testing.T) {
	out := os.Getenv("KYRO_SHOTS_BENCH")
	if out == "" {
		t.Skip("set KYRO_SHOTS_BENCH")
	}
	dir := filepath.Join(out, "report")
	os.RemoveAll(dir)
	os.MkdirAll(dir, 0o755)
	page := `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Sam Reed</title>
<style>body{margin:0;font:16px/1.5 system-ui;background:#0b1020;color:#e3e8f2}header{padding:12vh 8vw;background:linear-gradient(135deg,#1e56f0,#0b1020)}h1{font-size:clamp(36px,8vw,72px);margin:0}p{max-width:36em}section{padding:6vh 8vw;display:grid;gap:16px;grid-template-columns:repeat(auto-fit,minmax(220px,1fr))}article{background:#16223f;border-radius:14px;padding:20px}</style>
<header><p>AI solutions specialist</p><h1>Sam Reed</h1><p>I turn messy processes into calm, measurable systems with language models, retrieval and good old automation.</p></header>
<section><article><h2>Assistants</h2><p>Support and sales assistants grounded in your own documents.</p></article><article><h2>Automation</h2><p>Pipelines that read, sort and file the work nobody wants.</p></article><article><h2>Training</h2><p>Hands-on sessions so your team gets the most from the new tools.</p></article></section></html>`
	os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644)
	env := &tools.Env{Root: dir, TmpDir: t.TempDir(), State: tools.NewState()}
	var shots []Shot
	for _, sz := range shotSizes {
		s, err := tools.Picture(context.Background(), env, filepath.Join(dir, "index.html"), sz[0], sz[1], time.Second)
		if err != nil {
			t.Fatal(err)
		}
		name := shotName(sz[0], sz[1])
		os.WriteFile(filepath.Join(dir, name), s.PNG, 0o644)
		shots = append(shots, Shot{File: name, Width: sz[0], Height: sz[1]})
	}
	at := time.Date(2026, 11, 29, 14, 5, 12, 0, time.UTC)
	reqs := []Requirement{
		{"Presents me as an AI solutions specialist", Met, "index.html: the hero reads \"AI solutions specialist\" over the name"},
		{"My name as a placeholder I can change", Met, "index.html: the name sits in one data-name element; js/site.js fills it from one constant"},
		{"A striking first screen with who I am and what I do", Met, "shot-1280x800.png: a full-height gradient hero with the name, role and a one-line pitch"},
		{"My services", Met, "index.html: three service cards (assistants, automation, training)"},
		{"Selected projects with the results they brought", Partial, "index.html: three projects, but only one gives a result in figures"},
		{"The tools and skills I work with", Met, "index.html: a skills list of twelve tools in groups"},
		{"A short story about me", Met, "index.html: an About section of two paragraphs"},
		{"Testimonials", Met, "index.html: three quotes with names and roles"},
		{"A way to contact me", Met, "index.html: a form with name, email and message, checked before it sends"},
		{"State-of-the-art design", Met, "shot-1280x800.png: a clear grid, generous spacing, one accent colour"},
		{"Smooth and tasteful animation", Met, "css/site.css: fade-up on scroll, 240 ms, off under prefers-reduced-motion"},
		{"Light and dark looks", Missing, "css/site.css: dark colours only; no prefers-color-scheme rule and no switch"},
		{"Fast to load", Met, "the page and its files weigh 38 KB; no web fonts, no framework"},
		{"Accessible", Partial, "index.html: landmarks and labels are there; the hero text on the gradient is below 4.5:1"},
		{"Perfect on phone", Met, "shot-390x844.png: one column, nothing cut off, no sideways scroll"},
		{"Perfect on desktop", Met, "shot-1280x800.png: the sections line up on one grid"},
	}
	earlier := []*PromptResult{
		{Started: at.Add(-48 * time.Hour), Outcome: Finished, AgentMS: 210_000, PromptTokens: 1_400_000, CompletionTokens: 68_400, Score: &Score{Total: 74}, Rating: &Rating{Score: 6}},
		{Started: at.Add(-24 * time.Hour), Outcome: Stopped, AgentMS: 120_000, PromptTokens: 600_000, CompletionTokens: 20_000},
	}
	r := &PromptResult{ID: "landing-page", Name: "Landing page", Category: "Web design", Prompt: Presets()[0].Prompt, Model: "qwen3.8-27b", Effort: "high",
		Started: at, Outcome: Finished, AgentMS: 252_000, CheckMS: 21_000, ModelCalls: 38, ToolCalls: 61,
		PromptTokens: 1_240_000, CachedTokens: 1_100_000, CompletionTokens: 18_400, Questions: 2, Refused: 1, ToolErrors: 2,
		Files: []string{"index.html", "css/site.css", "js/site.js", "img/hero.svg"}, FileCount: 4, Dir: dir, ChecksRun: true,
		Product: &Product{Kind: ProductPage, Path: "index.html"},
		Judge:   &Judgement{Checklist: reqs, Works: Works{Starts: true}, Shots: shots, MS: 80_000, Calls: 9, Tools: 17, Tokens: 210_000},
		Rating:  &Rating{Score: 7, Note: "clean design, but I want a light look too"},
		Earlier: earlier, Previous: earlier[1],
		Reply: "The landing page is in index.html, with its styles in css/site.css and a small script in js/site.js.\n\nYour name is a placeholder in one place: change NAME at the top of js/site.js and every heading, the title and the footer follow. The page needs no build step; open index.html to try it.",
	}
	r.Score = ComputeScore(r, earlier)
	if err := WriteReport(r); err != nil {
		t.Fatal(err)
	}
	t.Logf("report: %s (score %d)", r.Report, r.Score.Total)

	// A run that failed part way, with a long reason, refused actions and
	// a server that is not running.
	dir = filepath.Join(out, "report-failed")
	os.RemoveAll(dir)
	os.MkdirAll(dir, 0o755)
	var dungeon Test
	for _, p := range Presets() {
		if p.ID == "dungeon-crawler" {
			dungeon = p
		}
	}
	f := &PromptResult{ID: dungeon.ID, Name: dungeon.Name, Category: dungeon.Category, Prompt: dungeon.Prompt, Model: "qwen3.8-27b", Effort: "high",
		Started: at, Outcome: Failed, Reason: "the server closed the connection before the reply ended, three times in a row, so the run could not go on; HTTP 502 from kyro.example.org: the server behind it gave a bad answer",
		AgentMS: 611_000, ModelCalls: 54, ToolCalls: 97, PromptTokens: 2_900_000, CompletionTokens: 41_000, Refused: 3,
		Files: []string{"package.json", "src/main.js", "src/dungeon.js", "src/monsters.js", "index.html"}, FileCount: 5, Dir: dir, ChecksRun: true,
		Product: &Product{Kind: ProductServer, Command: "npm run dev"},
		Judge: &Judgement{Checklist: []Requirement{
			{"Every floor generated fresh with rooms, corridors, doors, traps and stairs down", Partial, "src/dungeon.js: rooms, corridors and stairs; no doors or traps"},
			{"A boss on floor 10 with a win screen", Missing, "no boss and no win screen anywhere in src/"},
			{"Save the run so I can continue later", Met, "src/main.js: saves to localStorage after every turn"},
		}, Works: Works{Starts: true}, MS: 64_000, Calls: 7, Tools: 12, Tokens: 150_000},
	}
	f.Score = ComputeScore(f, nil)
	if err := WriteReport(f); err != nil {
		t.Fatal(err)
	}
	t.Logf("report: %s (score %d)", f.Report, f.Score.Total)

	// A research test, whose answer is its reply.
	dir = filepath.Join(out, "report-research")
	os.RemoveAll(dir)
	os.MkdirAll(dir, 0o755)
	var backups Test
	for _, p := range Presets() {
		if p.ID == "backups-compared" {
			backups = p
		}
	}
	reply := `Use Proxmox Backup Server.

For LXCs on a NAS it does what restic does not do on its own:

- It backs up whole containers from the Proxmox screen, on a schedule, with nothing installed inside them.
- It dedupes across every container and every run, so daily backups of ten LXCs take little more room than one.
- It verifies backups on the server and restores a whole container, or single files, from the same screen.

restic is the better tool for files: it is one program, it runs anywhere and it backs up to many kinds of storage. For containers you would script vzdump yourself and lose the Proxmox restore screen.

Sources:
- Proxmox Backup Server documentation: https://pbs.proxmox.com/docs/
- Proxmox VE backup and restore: https://pve.proxmox.com/wiki/Backup_and_Restore
- restic documentation: https://restic.readthedocs.io/`
	rs := &PromptResult{ID: backups.ID, Name: backups.Name, Category: backups.Category, Prompt: backups.Prompt, Model: "qwen3.8-27b", Effort: "high",
		Started: at, Outcome: Finished, AgentMS: 148_000, ModelCalls: 14, ToolCalls: 9, PromptTokens: 310_000, CachedTokens: 270_000, CompletionTokens: 6_100,
		Dir: dir, ChecksRun: true, Product: &Product{Kind: ProductFolder}, Reply: reply,
		Judge: &Judgement{Checklist: []Requirement{
			{"Compare Proxmox Backup Server and restic", Met, "the reply: what each does for LXCs, in three points and a paragraph"},
			{"For backing up LXCs to a NAS", Met, "the reply: whole containers from the Proxmox screen, to a NAS datastore"},
			{"Say which to use", Met, "the reply: Use Proxmox Backup Server."},
			{"Say why", Met, "the reply: dedupe across containers, verify and restore from one screen"},
			{"With sources", Partial, "the reply: three documentation links, no source for the dedupe figures"},
		}, Works: Works{Starts: true}, MS: 41_000, Calls: 4, Tools: 3, Tokens: 60_000},
	}
	rs.Score = ComputeScore(rs, nil)
	if err := WriteReport(rs); err != nil {
		t.Fatal(err)
	}
	t.Logf("report: %s (score %d)", rs.Report, rs.Score.Total)
}
