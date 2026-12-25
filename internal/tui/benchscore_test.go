package tui

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// scoredResult is cardResult judged: 13 of 16 requirements met.
func scoredResult() *bench.PromptResult {
	r := cardResult()
	var list []bench.Requirement
	for i := range 16 {
		res := bench.Met
		if i >= 13 {
			res = bench.Missing
		}
		list = append(list, bench.Requirement{Text: fmt.Sprintf("Requirement %d", i+1), Result: res, Evidence: "index.html"})
	}
	r.Judge = &bench.Judgement{Checklist: list, Works: bench.Works{Starts: true}, MS: 80_000}
	r.Refused, r.ToolErrors = 1, 2
	r.Previous = nil
	r.Score = bench.ComputeScore(r, nil)
	r.Product = &bench.Product{Kind: bench.ProductPage, Path: "index.html"}
	r.Report = filepath.Join(r.Dir, "report.html")
	return r
}

func TestBenchCardShowsTheScore(t *testing.T) {
	r := scoredResult()
	card := ansi.Strip(renderBenchCardWith(r, &benchOpen{try: "index.html, opened in the browser", report: "report.html, opened in a second tab"}, 120, 0))
	for _, want := range []string{
		"Score       85 · requirements 13 of 16 · works · efficiency 11 of 15",
		"Time        4m 12s · the checks 21s · judged in 1m 20s",
		"Try it      index.html, opened in the browser",
		"Report      report.html, opened in a second tab",
	} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}
	// Rated, it shows both scores.
	r.Rating = &bench.Rating{Score: 7}
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Score       Kyro 85 · you 7/10 · requirements 13 of 16") {
		t.Fatalf("both scores:\n%s", card)
	}
	// Not judged: why.
	r.Score, r.Judge = nil, &bench.Judgement{Error: "the judge failed: HTTP 503 from example.org: the server is unavailable", MS: 2000}
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Score       not judged: the judge failed: HTTP 503") || !strings.Contains(card, "Time        4m 12s · the checks 21s · the judge 2.0s") || strings.Contains(card, "judged in") {
		t.Fatalf("not judged:\n%s", card)
	}
	// A comparison shows the last run's scores.
	r.Previous = &bench.PromptResult{Outcome: bench.Finished, AgentMS: 301_000, PromptTokens: 1_400_000, Score: &bench.Score{Total: 74}, Rating: &bench.Rating{Score: 6}}
	if words := lastRunWords(r); !strings.Contains(words, "1.4M tokens (Kyro 74 · you 6/10) · now") {
		t.Fatalf("the last run: %q", words)
	}
}

// opened records what the screen opened.
func opened(t *testing.T, can bool, why string) *[]string {
	t.Helper()
	var mu sync.Mutex
	var got []string
	oldOpen, oldCan := openTarget, canOpenHere
	openTarget = func(target string) error {
		mu.Lock()
		got = append(got, target)
		mu.Unlock()
		return nil
	}
	canOpenHere = func() (bool, string) { return can, why }
	t.Cleanup(func() { openTarget, canOpenHere = oldOpen, oldCan })
	return &got
}

func TestBenchOpensThePageThenItsReport(t *testing.T) {
	got := opened(t, true, "")
	url, _, _ := benchServer(t, []benchReply{
		{tool: "write_file", args: `{"file_path": "index.html", "content": "<h1>Sam</h1>\n"}`},
		{text: "Made it."},
	})
	m := benchModel(t, url, 160, 45)
	d := waitDone(t, startCmds(m.slash("/bench Make a page about me.")))
	m.Update(d)
	page := filepath.Join(d.r.Dir, "index.html")
	if len(*got) != 2 || (*got)[0] != page || (*got)[1] != filepath.Join(d.r.Dir, "report.html") {
		t.Fatalf("opened: %q", *got)
	}
	card := lastPrinted(m, 160)
	for _, want := range []string{"Score       90 · requirements 2 of 3 (1 in part) · works · efficiency 15 of 15", "Try it      index.html, opened in the browser", "Report      report.html, opened in a second tab"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}
	for _, n := range []string{"shot-1280x800.png", "shot-390x844.png", "report.html"} {
		if _, err := os.Stat(filepath.Join(d.r.Dir, n)); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}

	// Over SSH nothing opens, and the card says where they are.
	*got = nil
	canOpenHere = func() (bool, string) { return false, "over SSH" }
	d = waitDone(t, startCmds(m.slash("/bench Make a page about me.")))
	m.Update(d)
	card = lastPrinted(m, 160)
	if len(*got) != 0 || !strings.Contains(card, "index.html in the folder (not opened: over SSH)") || !strings.Contains(card, "report.html in the folder (not opened: over SSH)") {
		t.Fatalf("over SSH: %q\n%s", *got, card)
	}

	// With the setting off nothing opens either.
	canOpenHere = func() (bool, string) { return true, "" }
	off := false
	m.o.Settings.BenchOpen = &off
	d = waitDone(t, startCmds(m.slash("/bench Make a page about me.")))
	m.Update(d)
	if card := lastPrinted(m, 160); len(*got) != 0 || !strings.Contains(card, "Try it      index.html in the folder") || strings.Contains(card, "not opened") {
		t.Fatalf("setting off: %q\n%s", *got, card)
	}
}

func TestBenchOpensTheFolderAndSaysHowToRunIt(t *testing.T) {
	got := opened(t, true, "")
	url, _, _ := benchServer(t, []benchReply{
		{tool: "write_file", args: `{"file_path": "harden.sh", "content": "#!/bin/bash\napt-get install -y ufw\n"}`},
		{text: "Wrote it."},
	})
	m := benchModel(t, url, 160, 45)
	d := waitDone(t, startCmds(m.slash("/bench Harden my server.")))
	m.Update(d)
	if len(*got) != 2 || (*got)[0] != d.r.Dir || !strings.HasSuffix((*got)[1], "report.html") {
		t.Fatalf("opened: %q", *got)
	}
	if card := lastPrinted(m, 160); !strings.Contains(card, "Try it      the folder, opened in the file manager · run it with sudo bash harden.sh") {
		t.Fatalf("the card:\n%s", card)
	}
}

// runAll runs cmd and every command it batches, and returns the messages
// that are not batches.
func runAll(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	var out []tea.Msg
	var mu sync.Mutex
	var wg sync.WaitGroup
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		defer wg.Done()
		switch v := c().(type) {
		case tea.BatchMsg:
			for _, cc := range v {
				if cc != nil {
					wg.Add(1)
					go run(cc)
				}
			}
		case nil:
		default:
			mu.Lock()
			out = append(out, v)
			mu.Unlock()
		}
	}
	wg.Add(1)
	go run(cmd)
	wg.Wait()
	return out
}

func TestBenchStartsTheServerItWroteAsAJob(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	got := opened(t, true, "")
	// Python fills a file in blocks unless told not to: the address this
	// server prints without flushing reaches the job's log all the same.
	t.Setenv("PYTHONUNBUFFERED", "")
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	src := fmt.Sprintf("import argparse, http.server\nclass H(http.server.BaseHTTPRequestHandler):\n    def do_GET(self):\n        self.send_response(200); self.end_headers(); self.wfile.write(b'up')\n    def log_message(self, *a): pass\nparser = argparse.ArgumentParser()\nparser.add_argument('--port', type=int, default=%d)\nargs = parser.parse_args()\nsrv = http.server.ThreadingHTTPServer(('127.0.0.1', args.port), H)\nprint(f'Dashboard on http://localhost:{args.port}/')\nsrv.serve_forever()\n", port)
	args, _ := json.Marshal(map[string]string{"file_path": "server.py", "content": src})
	url, _, _ := benchServer(t, []benchReply{{tool: "write_file", args: string(args)}, {text: "Wrote the dashboard."}})
	m := benchModel(t, url, 160, 45)
	d := waitDone(t, startCmds(m.slash("/bench Make a homelab dashboard.")))
	msgs := runAll(m.benchDone(d))
	if m.bnApp == 0 {
		t.Fatal("the server is started as a job")
	}
	card := lastPrinted(m, 160)
	if !strings.Contains(card, fmt.Sprintf("python3 server.py, started as job %d: opens in the browser once it answers", m.bnApp)) || !strings.Contains(card, fmt.Sprintf("stop %d stops it", m.bnApp)) {
		t.Fatalf("the card:\n%s", card)
	}
	m.slash("/jobs")
	if jobs := lastPrinted(m, 160); !strings.Contains(jobs, "python3 server.py") {
		t.Fatalf("/jobs lists it:\n%s", jobs)
	}
	var ready *benchAppMsg
	for _, msg := range msgs {
		if a, ok := msg.(benchAppMsg); ok {
			ready = &a
		}
	}
	if ready == nil || ready.err != nil {
		t.Fatalf("it answered: %+v", ready)
	}
	addr := fmt.Sprintf("http://localhost:%d/", port)
	for _, it := range m.a.Background() {
		if b, _ := os.ReadFile(it.Log); it.ID == m.bnApp && (!it.Running || !strings.Contains(string(b), "Dashboard on "+addr)) {
			t.Fatalf("the job's log while it serves: %q", b)
		}
	}
	// Until Kyro's own job answers, the report gives no address: the one
	// the judge tried has stopped.
	if b, _ := os.ReadFile(d.r.Report); strings.Contains(string(b), addr) || !strings.Contains(string(b), "Start it with python3 server.py in the folder.") {
		t.Fatalf("the report before the job answers:\n%s", b)
	}
	m.Update(*ready)
	if len(*got) != 2 || (*got)[0] != addr || !strings.HasSuffix((*got)[1], "report.html") {
		t.Fatalf("opened: %q", *got)
	}
	if line := lastPrinted(m, 160); !strings.Contains(line, "answers at "+addr) {
		t.Fatalf("said: %s", line)
	}
	if b, _ := os.ReadFile(d.r.Report); !strings.Contains(string(b), `href="`+addr+`"`) {
		t.Fatal("the report opens the address")
	}
	// The history keeps it, so the report written again by /bench rate
	// still opens it.
	if h := bench.History(benchHome()); len(h) != 1 || h[0].Product == nil || h[0].Product.URL != addr {
		t.Fatalf("the history: %+v", h)
	}
	m.slash("/bench rate 8 tidy")
	if b, _ := os.ReadFile(d.r.Report); !strings.Contains(string(b), `href="`+addr+`"`) || !strings.Contains(string(b), "You: <strong>8/10</strong> · tidy") {
		t.Fatalf("the report after /bench rate:\n%s", b)
	}
	// The next bench stops it.
	job := m.bnApp
	d2 := waitDone(t, startCmds(m.slash("/bench Say hi.")))
	m.Update(d2)
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(addr)
		if err != nil {
			break
		}
		resp.Body.Close()
		if time.Now().After(deadline) {
			t.Fatalf("job %d still answers after the next bench", job)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A server that never answers opens its report, written again to say how
// to start it, with no address in it or in the history.
func TestBenchServerThatDoesNotAnswer(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	got := opened(t, true, "")
	src := "import http.server, sys\nprint('the port is taken', flush=True)\nsys.exit(3)\nhttp.server.HTTPServer(('127.0.0.1', 9), None).serve_forever()\n"
	args, _ := json.Marshal(map[string]string{"file_path": "server.py", "content": src})
	url, _, _ := benchServer(t, []benchReply{{tool: "write_file", args: string(args)}, {text: "Wrote the dashboard."}})
	m := benchModel(t, url, 160, 45)
	d := waitDone(t, startCmds(m.slash("/bench Make a homelab dashboard.")))
	msgs := runAll(m.benchDone(d))
	var ready *benchAppMsg
	for _, msg := range msgs {
		if a, ok := msg.(benchAppMsg); ok {
			ready = &a
		}
	}
	if ready == nil || ready.err == nil {
		t.Fatalf("it did not answer: %+v", ready)
	}
	// A stale address, as an older run kept, goes too.
	d.r.Product.URL = "http://127.0.0.1:9/"
	m.Update(*ready)
	if len(*got) != 1 || (*got)[0] != d.r.Report {
		t.Fatalf("opened: %q", *got)
	}
	if line := lastPrinted(m, 160); !strings.Contains(line, "did not answer") {
		t.Fatalf("said: %s", line)
	}
	b, _ := os.ReadFile(d.r.Report)
	if page := string(b); strings.Contains(page, "127.0.0.1:9") || strings.Contains(page, "which Kyro started") || !strings.Contains(page, "Start it with python3 server.py in the folder.") {
		t.Fatalf("the report:\n%s", page)
	}
	if h := bench.History(benchHome()); len(h) != 1 || h[0].Product == nil || h[0].Product.URL != "" {
		t.Fatalf("the history: %+v", h)
	}
}

// A server whose port another program already listens at is said not to
// answer, with its own error, and only its report opens: the other
// program's address is never opened nor kept.
func TestBenchServerOnATakenPort(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs python3")
	}
	got := opened(t, true, "")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "someone else") })}
	go other.Serve(l)
	defer other.Close()
	port := l.Addr().(*net.TCPAddr).Port
	src := fmt.Sprintf("import http.server\nPORT = %d\nsrv = http.server.HTTPServer(('127.0.0.1', PORT), http.server.SimpleHTTPRequestHandler)\nprint('Serving at http://127.0.0.1:%%d/' %% PORT)\nsrv.serve_forever()\n", port)
	args, _ := json.Marshal(map[string]string{"file_path": "server.py", "content": src})
	url, _, _ := benchServer(t, []benchReply{{tool: "write_file", args: string(args)}, {text: "Wrote the dashboard."}})
	m := benchModel(t, url, 160, 45)
	d := waitDone(t, startCmds(m.slash("/bench Make a homelab dashboard.")))
	if d.r.Judge == nil || d.r.Judge.Works.Starts {
		t.Fatalf("the judge: %+v", d.r.Judge)
	}
	msgs := runAll(m.benchDone(d))
	var ready *benchAppMsg
	for _, msg := range msgs {
		if a, ok := msg.(benchAppMsg); ok {
			ready = &a
		}
	}
	if ready == nil || ready.err == nil || ready.url != "" {
		t.Fatalf("it did not answer: %+v", ready)
	}
	m.Update(*ready)
	if len(*got) != 1 || (*got)[0] != d.r.Report {
		t.Fatalf("opened: %q", *got)
	}
	line := lastPrinted(m, 200)
	if !strings.Contains(line, "did not answer") || !strings.Contains(line, "Address already in use") || !strings.Contains(line, fmt.Sprintf("port %d was in use before it started", port)) {
		t.Fatalf("said: %s", line)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if b, _ := os.ReadFile(d.r.Report); strings.Contains(string(b), `href="http://`+addr) {
		t.Fatalf("the report opens the other program:\n%s", b)
	}
	if h := bench.History(benchHome()); len(h) != 1 || h[0].Product == nil || h[0].Product.URL != "" {
		t.Fatalf("the history: %+v", h)
	}
}

// A run the user stops while it is judged opens nothing and starts no
// server: the card gives the report's place only.
func TestBenchStoppedWhileJudgedOpensNothing(t *testing.T) {
	got := opened(t, true, "")
	for _, c := range []struct{ file, content string }{
		{"index.html", "<h1>Sam</h1>\n"},
		{"server.py", "print('Serving at http://127.0.0.1:8000/')\n"},
	} {
		args, _ := json.Marshal(map[string]string{"file_path": c.file, "content": c.content})
		// Nothing proved it: Kyro asks once, and the reply says it is not
		// verified.
		url, held, _ := benchServer(t, []benchReply{{tool: "write_file", args: string(args)}, {text: "Made it."}, {text: "Not verified: not run here."}, {judge: true, hold: true, text: benchVerdict}})
		m := benchModel(t, url, 160, 45)
		done := startCmds(m.slash("/bench Make it."))
		waitHeld(t, held)
		if m.stopBench() == "" {
			t.Fatal("the bench runs while it is judged")
		}
		d := waitDone(t, done)
		if !d.r.StoppedByYou() || !d.r.Judge.Stopped() {
			t.Fatalf("%s: %q %q %+v", c.file, d.r.Outcome, d.r.Reason, d.r.Judge)
		}
		msgs := runAll(m.benchDone(d))
		if len(*got) != 0 || m.bnApp != 0 || len(m.a.Background()) != 0 || len(msgs) != 0 {
			t.Fatalf("%s: opened %q, job %d, jobs %+v, msgs %v", c.file, *got, m.bnApp, m.a.Background(), msgs)
		}
		card := lastPrinted(m, 160)
		if strings.Contains(card, "Try it") || !strings.Contains(card, "Report      report.html in the folder") || strings.Contains(card, "judged in") {
			t.Fatalf("%s: the card:\n%s", c.file, card)
		}
	}
}

func TestBenchRate(t *testing.T) {
	url, _, _ := benchServer(t, []benchReply{{text: "Done."}})
	m := benchModel(t, url, 160, 45)
	m.slash("/bench rate")
	if !strings.Contains(lastPrinted(m, 160), "Rate the last bench run from 1 to 10, with a note if you like: /bench rate 7 clean design, slow to load.") {
		t.Fatalf("usage: %s", lastPrinted(m, 160))
	}
	m.slash("/bench rate 7")
	if !strings.Contains(lastPrinted(m, 160), "Not rated: no bench has run yet.") {
		t.Fatalf("nothing to rate: %s", lastPrinted(m, 160))
	}
	d := waitDone(t, startCmds(m.slash("/bench Write the notes.")))
	m.Update(d)
	// A word after rate that is no whole number from 1 to 10 is said how
	// to use, never run as a prompt.
	for _, words := range []string{"11", "0", "-3", "7.5 nice", "8.5/10", "7,5", "seven", "great work", "my CV out of ten"} {
		m.slash("/bench rate " + words)
		if !strings.Contains(lastPrinted(m, 160), "Rate the last bench run from 1 to 10") || m.benchRunning() {
			t.Fatalf("%q is not a score: %s", words, lastPrinted(m, 160))
		}
	}
	m.slash("/bench rate 7/10 clean, but slow to load")
	if said := lastPrinted(m, 160); !strings.Contains(said, "Rated Write the notes.: Kyro 90 · you 7/10. Kept in the history and in report.html.") {
		t.Fatalf("rated: %s", said)
	}
	h := bench.History(benchHome())
	if len(h) != 1 || h[0].Rating == nil || h[0].Rating.Score != 7 || h[0].Rating.Note != "clean, but slow to load" {
		t.Fatalf("history: %+v", h)
	}
	if b, _ := os.ReadFile(d.r.Report); !strings.Contains(string(b), "You: <strong>7/10</strong> · clean, but slow to load") {
		t.Fatal("the report is written again with the rating")
	}
	// The card drawn from the run shows both scores now.
	card := ""
	for i := len(m.printed) - 1; i >= 0 && card == ""; i-- {
		if c := ansi.Strip(m.printed[i](160)); strings.Contains(c, "BENCH") {
			card = c
		}
	}
	if !strings.Contains(card, "Score       Kyro 90 · you 7/10") {
		t.Fatalf("the card:\n%s", card)
	}
	// The next run is compared with both scores.
	d = waitDone(t, startCmds(m.slash("/bench Write the notes.")))
	m.Update(d)
	if card := lastPrinted(m, 160); !strings.Contains(card, "(Kyro 90 · you 7/10) · now") {
		t.Fatalf("the comparison shows both:\n%s", card)
	}
}

func TestBenchOpenSetting(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 120, 40)
	m.o.Settings = &config.Settings{}
	t.Setenv("KYRO_HOME", t.TempDir())
	if !m.o.Settings.OpenBenchResults() {
		t.Fatal("on by default")
	}
	m.cmdConfig()
	at := -1
	for i, it := range m.pick.items {
		if it.Label == "Open bench results in the browser" {
			at = i
			if it.Detail != "on: what a bench made, then its report" {
				t.Fatalf("its row: %+v", it)
			}
		}
	}
	if at < 0 {
		t.Fatal("/settings has the row")
	}
	m.pick.sel = at
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || m.pick.title != "Open bench results in the browser" {
		t.Fatalf("its picker: %+v", m.pick)
	}
	m.pick.sel = 1 // Off
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.o.Settings.OpenBenchResults() || m.o.Settings.BenchOpen == nil {
		t.Fatal("turned off")
	}
	b, _ := os.ReadFile(config.Path("settings.json"))
	if !strings.Contains(string(b), `"bench_open_browser": false`) {
		t.Fatalf("saved: %s", b)
	}
}
