package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

// A request sent to a local server by hand while the work is unproven is
// told once that verify runs it itself; a reviewer or critic, which proves
// nothing with verify, is never told.
func TestHandRequestPointsAtVerify(t *testing.T) {
	env := newEnv(t)
	env.Port = 8457
	const note = "[Kyro] verify runs checks itself and keeps them as proof: give it a request like this as a check directly, rather than running it here first."
	if r := run(t, env, RunShell{}, map[string]any{"command": "true || curl -s localhost:$KYRO_PORT/"}); strings.Contains(r.Content, note) {
		t.Fatalf("nothing to prove yet: %s", r.Content)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.php", "content": "<?php echo 'hi';\n"})
	if r := run(t, env, RunShell{}, map[string]any{"command": "echo GET; true || curl -s localhost:$KYRO_PORT/index.php"}); !strings.Contains(r.Content, note) {
		t.Fatalf("a request by hand: %s", r.Content)
	}
	if r := run(t, env, RunShell{}, map[string]any{"command": "true || curl -s -d a=1 http://127.0.0.1:8457/index.php"}); strings.Contains(r.Content, note) {
		t.Fatalf("told twice: %s", r.Content)
	}
	critic := newEnv(t)
	critic.Sub = "critic"
	critic.State.MarkChanged("index.php")
	if r := run(t, critic, RunShell{}, map[string]any{"command": "true || curl -s localhost:8000/"}); strings.Contains(r.Content, "verify runs checks itself") {
		t.Fatalf("a critic: %s", r.Content)
	}
}

// A reviewer's or critic's server that runs the project in place (php -S
// in it) is told to serve a copy under $KYRO_TMP; a server of files, one
// run from elsewhere, and a builder's are not.
func TestCriticServerInTheProject(t *testing.T) {
	env := newEnv(t)
	env.Sub = "critic"
	root := env.Root
	for c, want := range map[string]bool{
		"php -S 127.0.0.1:8123 -t .":                                 true,
		"php -S 127.0.0.1:$KYRO_PORT":                                true,
		"php -S127.0.0.1:8123 router.php":                            true,
		"rm -f votes.json; php -S 127.0.0.1:18901 -t . > log 2>&1 &": true,
		"python manage.py runserver 8000":                            true,
		"flask run --port 8000":                                      true,
		`php -S 127.0.0.1:8201 -t "$d"`:                              false,
		`php -S 127.0.0.1:8201 -t ` + filepath.ToSlash(env.TmpDir):   false,
		`cd "$KYRO_TMP/probe" && php -S 127.0.0.1:18902 -t .`:        false,
		"python -m http.server 8000":                                 false,
		"php -l index.php":                                           false,
		"npx serve .":                                                false,
	} {
		if got := servedFromProject(env, root, c) != ""; got != want {
			t.Errorf("%s: %v, want %v", c, got, want)
		}
	}
	if note := servedFromProject(env, root, "php -S 127.0.0.1:8123 -t ."); !strings.Contains(note, "which a critic never changes. To try saving, serve a copy instead") {
		t.Errorf("the note: %s", note)
	}
	if servedFromProject(env, env.TmpDir, "php -S 127.0.0.1:8123") != "" {
		t.Error("run from a folder outside the project")
	}
	env.Sub = "builder"
	if servedFromProject(env, root, "php -S 127.0.0.1:8123 -t .") != "" {
		t.Error("a builder changes the project")
	}
}
