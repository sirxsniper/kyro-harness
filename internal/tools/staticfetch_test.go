package tools

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A request that fetches a page, a script or a style sheet as it is reads
// a file, as cat does; one that sends data, asks a query or reaches what
// the server runs (a .php, the root) runs what was built.
func TestStaticFetchOnlyLooks(t *testing.T) {
	for c, want := range map[string]bool{
		"curl -fsS localhost:$KYRO_PORT/app.js | grep -q 'Thank you,'":                                                        true,
		"curl -s localhost:8923/index.html | grep -q 'app.js' && curl -s localhost:8923/app.js | grep -q \"fetch('api.php'\"": true,
		`curl -fsS "http://127.0.0.1:8000/style.css" | head -1`:                                                               true,
		"wget -qO- localhost:8000/style.css | grep -q body":                                                                   true,
		"curl -s localhost:8000/index.html -o out.html && grep -q Shop out.html":                                              true,
		"curl -sI localhost:8000/logo.png | grep -q 200":                                                                      true,
		"curl -s -o/dev/null -w%{http_code} localhost:8000/app.js | grep -q 200":                                              true,
		"curl -fsS localhost:8000/ | grep -q Hello":                                                                           false,
		"curl -s localhost:8000/api.php | grep -q title":                                                                      false,
		"curl -s 'localhost:8000/data.json?id=1' | grep -q x":                                                                 false,
		"curl -s -X POST localhost:8000/notes.json":                                                                           false,
		"curl -sXPOST localhost:8000/notes.json":                                                                              false,
		"curl -sd x=1 localhost:8000/notes.json":                                                                              false,
		"curl --data-urlencode a=b localhost:8000/a.json":                                                                     false,
		"curl -s localhost:8000/app.js | node -e 'process.stdin.pipe(process.stdout)'":                                        false,
		"curl -s localhost:8000/index.html && curl -s localhost:8000/vote.php | grep -q x":                                    false,
	} {
		if got := InspectOnly(c); got != want {
			t.Errorf("InspectOnly(%q) = %v, want %v", c, got, want)
		}
	}
	for c, want := range map[string]bool{
		"python -m http.server $KYRO_PORT --bind 127.0.0.1": true,
		"npx serve -l 8000 .":                               true,
		"npx http-server -p 8000":                           true,
		"php -S 127.0.0.1:8000 -t .":                        false,
		"python -m http.server --cgi 8000":                  false,
		"node server.js":                                    false,
	} {
		if got := fileServerCommand(c); got != want {
			t.Errorf("fileServerCommand(%q) = %v, want %v", c, got, want)
		}
	}
}

// A request to the agent's own job that only serves files fetches a file
// as it is, whatever its address: given alone to verify, it proves
// nothing and is refused; the same request to a server that runs code is
// a check.
func TestVerifyTakesAFileServerFetchAsLooking(t *testing.T) {
	env, serve := shellEnv(t, 0)
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>Harbour Beans</h1>\n"})
	r := run(t, env, RunShell{}, map[string]any{"command": serve + " # python -m http.server", "is_background": true})
	if r.IsError {
		t.Fatalf("start: %+v", r)
	}
	it, _ := env.BG.Get(1)
	for deadline := time.Now().Add(10 * time.Second); len(it.Ports) == 0 && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		env.BG.LearnPorts()
		it, _ = env.BG.Get(1)
	}
	if len(it.Ports) != 1 {
		t.Fatalf("the job's port: %+v", it)
	}
	env.Port = it.Ports[0]
	check := "curl -fsS localhost:$KYRO_PORT/ | grep -q 'Harbour Beans'"
	r = run(t, env, Verify{}, map[string]any{"checks": []any{check}})
	if !r.IsError || !strings.Contains(r.Content, "only look at files or at the code's syntax (curl -fsS localhost:$KYRO_PORT/ | grep -q 'Harbour Beans' (a file fetched as it is served))") || !strings.Contains(r.Content, "nothing was run") {
		t.Fatalf("a fetch from a server of files: %+v", r)
	}
	if env.looksOnly(fmt.Sprintf("curl -fsS localhost:%d/ | grep -q x", it.Ports[0]+1)) {
		t.Fatal("a port no job of the agent's serves files on")
	}
	if !env.looksOnly(check) || env.looksOnly(strings.Replace(check, "grep", "node app.js; grep", 1)) {
		t.Fatal("looksOnly")
	}
}

// A request to a server that only sends files fetches a file as it is,
// with a query too; so does one to a server of files the check starts
// itself, and one to PHP's own server for an address that comes to an
// index.html with no index.php on its way. A request PHP runs is a check.
func TestFetchFromAServerOfFilesOnlyLooks(t *testing.T) {
	env := newEnv(t)
	env.Port = 8262
	for c, want := range map[string]bool{
		"python3 -m http.server $KYRO_PORT >/dev/null 2>&1 & S=$!; sleep 1; curl -s localhost:$KYRO_PORT/ | grep -q 'Harbour Beans'; R=$?; kill $S; exit $R": true,
		`npx serve -l $KYRO_PORT . & sleep 1; curl -s "localhost:$KYRO_PORT/app.js?v=1" | grep -q 'Thank you,'`:                                              true,
		"python3 -m http.server $KYRO_PORT & sleep 1; node app.js":                                                                                           false,
		"php -S 127.0.0.1:$KYRO_PORT & sleep 1; curl -s localhost:$KYRO_PORT/api.php | grep -q x":                                                            false,
	} {
		if got := env.looksOnly(c); got != want {
			t.Errorf("looksOnly(%q) = %v, want %v", c, got, want)
		}
	}

	env.BG = NewBackground()
	files := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Command: "python -m http.server 8263", Ports: []int{8263}}}
	php := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Command: "php -S 127.0.0.1:8264 -t .", Ports: []int{8264}}}
	routed := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Command: "php -S 127.0.0.1:8265 router.php", Ports: []int{8265}}}
	env.BG.add(files)
	env.BG.add(php)
	env.BG.add(routed)
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>Harbour Beans</h1>\n"})
	for c, want := range map[string]bool{
		`curl -fsS "localhost:8263/app.js?v=1" | grep -q "Thank you,"`: true,
		"curl -fsS localhost:8264/ | grep -q Harbour":                  true,
		"curl -fsS localhost:8264/about | grep -q Harbour":             true,
		"curl -fsS localhost:8264/api.php | grep -q Harbour":           false,
		"curl -fsS localhost:8265/ | grep -q Harbour":                  false,
	} {
		if got := env.looksOnly(c); got != want {
			t.Errorf("looksOnly(%q) = %v, want %v", c, got, want)
		}
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.php", "content": "<?php echo 'Harbour Beans';\n"})
	if env.looksOnly("curl -fsS localhost:8264/ | grep -q Harbour") {
		t.Error("PHP runs index.php for /")
	}
	r := run(t, env, Verify{}, map[string]any{"checks": []any{`curl -fsS "localhost:8263/index.html?v=2" | grep -q Harbour`}})
	if !r.IsError || !strings.Contains(r.Content, "a page is proven by its pictures") {
		t.Fatalf("verify of a file a server of files sends: %+v", r)
	}
}

// Checks that only look at files, given to verify for pages already
// pictured whole after the last change and reviewed, are not refused with
// an ask for those pictures: the pictures prove the pages, and verify says
// so after the checks' own lines (they run, so what the model says of
// them is true). Lyra in the live suite took and reviewed both pictures,
// was told by three refusals to take them, took them twice more, then got
// past with a check written in Python. A change to the page makes them due
// again.
func TestVerifyOfPicturedPagesSaysThePicturesProveThem(t *testing.T) {
	grep, grepErr := exec.LookPath("grep")
	withBrowser(t, true)
	// The checks run grep: keep its folder on PATH (withBrowser empties PATH so no real browser is found).
	if grepErr == nil {
		t.Setenv("PATH", filepath.Dir(grep))
	}
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<title>Click Counter</title><button>Click me</button>\n"})
	check := map[string]any{"checks": []any{"grep -q 'Click me' index.html"}}
	if r := run(t, env, Verify{}, check); !r.IsError || !strings.Contains(r.Content, "a page is proven by its pictures") {
		t.Fatalf("before the pictures: %+v", r)
	}
	addr := "file:///" + filepath.ToSlash(filepath.Join(env.Root, "index.html"))
	env.State.AddPicture(Pic{Address: addr, Place: "index.html", W: 1280, H: 800, Full: true})
	env.State.AddPicture(Pic{Address: addr, Place: "index.html", W: 390, H: 844, Full: true})
	env.State.ReviewPictures("", "#1 (1280×800): seen: the title and the button; wrong: none; missing: none\n#2 (390×844): seen: the title and the button; wrong: none; missing: none")
	r := run(t, env, Verify{}, check)
	if r.IsError || r.Display != PicturesProve || !strings.Contains(r.Content, "PASS  grep -q 'Click me' index.html") || !strings.Contains(r.Content, "These pages are proven already") || strings.Contains(r.Content, "Take each changed page") {
		t.Fatalf("pictured and reviewed: %+v", r)
	}
	// a check that fails fails as any does
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"grep -q 'Click here' index.html"}}); !r.IsError || !strings.Contains(r.Content, "FAIL") {
		t.Fatalf("a failing look at the file: %+v", r)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<title>Click Counter</title><button>Click</button>\n"})
	if r := run(t, env, Verify{}, check); !r.IsError || !strings.Contains(r.Content, "a page is proven by its pictures") {
		t.Fatalf("changed after its pictures: %+v", r)
	}
}
