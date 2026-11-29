package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// What a run made, for the user to try: a page that opens as it is, a
// server Kyro starts and opens once it answers, or else the folder, with
// the command to run what is in it.

// Kinds of product.
const (
	ProductPage   = "page"
	ProductServer = "server"
	ProductFolder = "folder"
)

// Product is what a run made, for the user to try.
type Product struct {
	Kind string `json:"kind"`
	// Path is the page to open, relative to the run folder: index.html,
	// or the one a build wrote (dist/index.html).
	Path string `json:"path,omitempty"`
	// Command starts the server, in the run folder; for a folder it is how
	// to run what is in it ("" when nothing there runs).
	Command string `json:"command,omitempty"`
	Port    int    `json:"port,omitempty"` // the port the server's code names, when it prints no address
	URL     string `json:"url,omitempty"`  // the address the server answered at
}

// buildDirs are the folders a build writes a site to.
var buildDirs = []string{"dist", "build", "out", "_site"}

// safeName is a file name that goes into a command as it is.
var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// FindProduct is what the run in dir made, for the user to try: a page
// at the folder's top (when neither a package.json script nor a server it
// wrote serves it) or in a build's folder; a project with a start, dev or
// preview script, or a server it wrote, to start; else the folder, with
// how to run it.
func FindProduct(dir string) Product {
	has := func(rel string) bool {
		fi, err := os.Stat(filepath.Join(dir, rel))
		return err == nil && !fi.IsDir()
	}
	pkg := readPackage(dir)
	server, wrote := serverItWrote(dir)
	if has("index.html") && pkg == nil {
		if wrote {
			return server
		}
		return Product{Kind: ProductPage, Path: "index.html"}
	}
	for _, b := range buildDirs {
		if has(b + "/index.html") {
			return Product{Kind: ProductPage, Path: b + "/index.html"}
		}
	}
	if pkg != nil {
		for _, s := range []string{"start", "dev", "preview"} {
			if v, ok := pkg.Scripts[s]; ok && strings.TrimSpace(v) != "" {
				return Product{Kind: ProductServer, Command: packageRunner(dir, s), Port: portIn(v)}
			}
		}
	}
	if wrote {
		return server
	}
	if has("index.html") {
		return Product{Kind: ProductPage, Path: "index.html"}
	}
	return Product{Kind: ProductFolder, Command: runCommand(dir)}
}

type packageJSON struct {
	Main    string            `json:"main"`
	Scripts map[string]string `json:"scripts"`
}

func readPackage(dir string) *packageJSON {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil
	}
	var p packageJSON
	if json.Unmarshal(b, &p) != nil {
		return &packageJSON{}
	}
	return &p
}

// packageRunner is the command that runs a package.json script, with the
// package manager its lock file names.
func packageRunner(dir, script string) string {
	has := func(f string) bool { _, err := os.Stat(filepath.Join(dir, f)); return err == nil }
	switch {
	case has("pnpm-lock.yaml"):
		return "pnpm run " + script
	case has("yarn.lock"):
		return "yarn " + script
	case has("bun.lockb") || has("bun.lock"):
		return "bun run " + script
	case script == "start":
		return "npm start"
	}
	return "npm run " + script
}

// serverMarks tell a program that serves web pages, by its language.
var serverMarks = map[string][]string{
	".js":  {".listen(", "createServer("},
	".mjs": {".listen(", "createServer("},
	".cjs": {".listen(", "createServer("},
	".py":  {"serve_forever(", "HTTPServer(", "app.run(", "uvicorn.run(", "web.run_app("},
	".go":  {"ListenAndServe("},
}

// serverItWrote is a program at the folder's top that serves web pages.
func serverItWrote(dir string) (Product, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Product{}, false
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && safeName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return serverRank(names[i]) < serverRank(names[j]) })
	for _, n := range names {
		ext := strings.ToLower(filepath.Ext(n))
		marks := serverMarks[ext]
		if len(marks) == 0 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil || len(b) > 1<<20 {
			continue
		}
		src := string(b)
		served := false
		for _, mk := range marks {
			if strings.Contains(src, mk) {
				served = true
			}
		}
		if !served {
			continue
		}
		cmd := ""
		switch ext {
		case ".js", ".mjs", ".cjs":
			cmd = "node " + n
		case ".py":
			cmd = pythonName() + " " + n
		case ".go":
			cmd = "go run ."
		}
		return Product{Kind: ProductServer, Command: cmd, Port: portIn(src)}, true
	}
	return Product{}, false
}

// serverRank puts the names a server goes by first.
func serverRank(name string) string {
	stem := strings.TrimSuffix(strings.ToLower(name), filepath.Ext(name))
	for i, s := range []string{"server", "app", "main", "index"} {
		if stem == s {
			return strconv.Itoa(i) + name
		}
	}
	return "9" + name
}

func pythonName() string {
	if runtime.GOOS == "windows" {
		return "python"
	}
	return "python3"
}

// runCommand is how to run what a folder holds: its script, by kind ("" when
// nothing in it runs).
func runCommand(dir string) string {
	has := func(f string) bool { _, err := os.Stat(filepath.Join(dir, f)); return err == nil }
	switch {
	case has("go.mod"):
		return "go run ."
	case has("Cargo.toml"):
		return "cargo run"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, kind := range []struct{ ext, run string }{{".sh", "sudo bash "}, {".py", pythonName() + " "}, {".ps1", "pwsh -File "}, {".js", "node "}} {
		for _, e := range entries {
			n := e.Name()
			if !e.IsDir() && strings.EqualFold(filepath.Ext(n), kind.ext) && safeName.MatchString(n) {
				run := kind.run
				if kind.ext == ".sh" && !needsRoot(filepath.Join(dir, n)) {
					run = "bash "
				}
				return run + n
			}
		}
	}
	return ""
}

// needsRoot reports a script that changes the system, which runs as root.
func needsRoot(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	s := string(b)
	for _, w := range []string{"EUID", "id -u", "apt-get", "apt ", "systemctl", "ufw ", "nft ", "iptables", "/etc/"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// rePort finds the port a program names: listen(3000, PORT || 8080,
// port=8000, get("PORT", "8123"), or a port option's default, as in
// add_argument("--port", type=int, default=8137).
var rePort = regexp.MustCompile(`(?i)(?:listen\(\s*|port['"]?\s*(?:\|\||\?\?|or|=|:|,)\s*['"]?|\bport\w*['"]?[^\n]{0,80}?\bdefault\s*[=:]\s*['"]?|--port[ =]|-p\s+|:)(\d{4,5})\b`)

// portIn is the first port the text names (0 when none).
func portIn(text string) int {
	for _, m := range rePort.FindAllStringSubmatch(text, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 1024 && n <= 65535 {
			return n
		}
	}
	return 0
}

// reAddress is a local address a server prints when it is ready.
var reAddress = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]|[A-Za-z0-9.-]+\.local):\d{2,5}(?:/[^\s'"<>)]*)?`)

// addressIn is the first local address in a server's output ("" for none),
// with 0.0.0.0 and [::] as localhost.
func addressIn(out string) string {
	m := reAddress.FindString(ansi.Strip(out))
	if m == "" {
		return ""
	}
	for _, any := range []string{"//0.0.0.0:", "//[::]:"} {
		m = strings.Replace(m, any, "//localhost:", 1)
	}
	return strings.TrimRight(m, ".,;")
}

// answers reports whether something answers at the address: any answer
// over HTTP counts.
func answers(ctx context.Context, addr string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// ServerEnv is what a server Kyro starts for a bench gets on top of what
// every command gets: its output goes to a file, which Python fills in
// blocks, so the address it prints would stay unwritten while it serves.
var ServerEnv = []string{"PYTHONUNBUFFERED=1"}

// ServerWait is how long a server Kyro starts has to answer.
var ServerWait = 90 * time.Second

// serverSettle is how long a server that answered is watched before its
// address counts: one that ends meanwhile did not give the answer.
var serverSettle = time.Second

// PortToWatch is the port to wait at for a server about to start: the one
// its code names, or 0 when something already listens there, so only the
// address the server prints counts and another program's answer never
// does.
func PortToWatch(ctx context.Context, port int) int {
	if port <= 0 {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort("localhost", strconv.Itoa(port)))
	if err != nil {
		return port
	}
	c.Close()
	return 0
}

// WithTakenPort adds to why a server did not answer that the port its
// code names was in use before it started, when Kyro did not wait at it
// for that reason (watch is what PortToWatch gave for named).
func WithTakenPort(err error, named, watch int) error {
	if err == nil || named <= 0 || watch == named {
		return err
	}
	return fmt.Errorf("%v (port %d was in use before it started)", err, named)
}

// WaitForServer waits until the server job that job reads answers and
// returns its address: the first one it prints, or else the port its code
// names (0 for none). It fails when the job ends first, or within a
// moment of the first answer, or nothing answers within timeout.
func WaitForServer(ctx context.Context, job func() (tools.BackgroundItem, bool), port int, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	guess := ""
	if port > 0 {
		guess = "http://localhost:" + strconv.Itoa(port) + "/"
	}
	for {
		it, ok := job()
		if !ok {
			return "", errors.New("the job is gone")
		}
		out := jobLog(it)
		addr := addressIn(out)
		if addr == "" {
			addr = guess
		}
		if addr != "" && answers(ctx, addr) {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(serverSettle):
			}
			it, ok := job()
			if !ok {
				return "", errors.New("the job is gone")
			}
			if !it.Running {
				return "", jobEnded(it, jobLog(it))
			}
			return addr, nil
		}
		if !it.Running {
			return "", jobEnded(it, out)
		}
		if time.Now().After(deadline) {
			if addr == "" {
				return "", fmt.Errorf("it printed no address within %s", tools.Took(timeout))
			}
			return "", fmt.Errorf("nothing answered at %s within %s", addr, tools.Took(timeout))
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// jobLog is what a job has written so far.
func jobLog(it tools.BackgroundItem) string {
	b, err := os.ReadFile(it.Log)
	if err != nil {
		return ""
	}
	return string(b)
}

// jobEnded is why a server job that ended is not served, with the last
// words of its output.
func jobEnded(it tools.BackgroundItem, out string) error {
	why := fmt.Sprintf("it ended (%s) before it answered", it.State)
	if tail := lastLine(tools.TerminalText(out)); tail != "" {
		why += ": " + shortLine(tail, 160)
	}
	return errors.New(why)
}

// lastLine is the last line of s that says something.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
