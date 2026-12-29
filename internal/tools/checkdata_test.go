package tools

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// dataProject is a project whose code keeps messages.json, votes.json and
// data/log.json, with notes.json beside them that no code names.
func dataProject(t *testing.T) *Env {
	t.Helper()
	env := newEnv(t)
	for rel, s := range map[string]string{
		"index.php":     "<?php $m = __DIR__ . '/messages.json'; $v = 'votes.json'; $l = 'data/log.json';\n",
		"messages.json": `[{"name":"Ada"}]` + "\n",
		"votes.json":    `{"a":3}`,
		"notes.json":    "[]",
	} {
		p := filepath.Join(env.Root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	return env
}

// projectFile is a file of the project, "gone" when it is not there.
func projectFile(env *Env, rel string) string {
	b, err := os.ReadFile(filepath.Join(env.Root, filepath.FromSlash(rel)))
	if err != nil {
		return "gone"
	}
	return string(b)
}

// What verify's checks write into the project's data is put back once the
// call is over, a file they made is gone again and one they deleted is
// back; the checks see each other's writes as they run, and a file the
// code does not name stays as they left it.
func TestVerifyPutsBackTheProjectsData(t *testing.T) {
	env := dataProject(t)
	r := run(t, env, Verify{}, map[string]any{"checks": []any{
		`sh -c 'printf "[]" > messages.json; printf "{\"a\":9}" > votes.json; mkdir -p data; printf "{}" > data/log.json; printf "[1]" > notes.json'`,
		`sh -c 'grep -q 9 votes.json && sh app.sh | grep -q 42'`,
	}})
	if r.IsError || r.Display != "2 checks passed" {
		t.Fatalf("verify: %+v", r)
	}
	if !strings.Contains(r.Content, "The project's data the checks wrote was put back as it was before them: data/log.json, messages.json, votes.json.\n") {
		t.Fatalf("what was put back is not said: %s", r.Content)
	}
	for rel, want := range map[string]string{"messages.json": `[{"name":"Ada"}]` + "\n", "votes.json": `{"a":3}`, "data/log.json": "gone", "notes.json": "[1]"} {
		if got := projectFile(env, rel); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}

	// A check that deletes the data has it back too, and a call whose
	// checks leave the data alone says nothing of it.
	r = run(t, env, Verify{}, map[string]any{"checks": []any{`sh -c 'rm votes.json && sh app.sh | grep -q 42'`}})
	if r.IsError || projectFile(env, "votes.json") != `{"a":3}` || !strings.Contains(r.Content, "put back as it was before them: votes.json.") {
		t.Fatalf("a deleted data file: %+v", r)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\necho 43\n"})
	if r = run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 43"}}); r.IsError || strings.Contains(r.Content, "put back") {
		t.Fatalf("nothing to put back: %+v", r)
	}
}

// What the project's own checks write (its build's output, a test's) is
// theirs and stays; only what the checks the model wrote write is put
// back, as the first of them found it.
func TestVerifyKeepsWhatTheProjectsOwnChecksWrite(t *testing.T) {
	env := dataProject(t)
	env.Checks = []string{`sh -c 'printf "{\"a\":5}" > votes.json'`}
	r := run(t, env, Verify{}, map[string]any{"checks": []any{`sh -c 'printf "{\"a\":6}" > votes.json; printf "[]" > messages.json; sh app.sh | grep -q 42'`}})
	if r.IsError || !strings.Contains(r.Content, "put back as it was before them: messages.json, votes.json.") {
		t.Fatalf("verify: %+v", r)
	}
	if got := projectFile(env, "votes.json"); got != `{"a":5}` {
		t.Errorf("votes.json: %q, want what the project's own check wrote", got)
	}
	if got := projectFile(env, "messages.json"); got != `[{"name":"Ada"}]`+"\n" {
		t.Errorf("messages.json: %q", got)
	}
}

// try_checks in the project puts its data back as verify does; a copy is
// not the project, and is left as its checks leave it.
func TestTryChecksPutBackTheProjectsData(t *testing.T) {
	env := dataProject(t)
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{`sh -c 'printf "[]" > messages.json'`}})
	if r.IsError || projectFile(env, "messages.json") != `[{"name":"Ada"}]`+"\n" || !strings.Contains(r.Content, "put back as it was before them: messages.json.") {
		t.Fatalf("try_checks in the project: %+v", r)
	}
}

// What a check makes by running the project's own program (a report a
// script writes) is the program's output, not test data: it stays as the
// fixed program wrote it, whether it was there before verify or not.
func TestVerifyKeepsWhatTheProgramWrites(t *testing.T) {
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "gen.sh", "content": "printf '[1]' > report.json\n"})
	if r := run(t, env, RunShell{}, map[string]any{"command": "sh gen.sh"}); r.IsError {
		t.Fatalf("gen.sh: %+v", r)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "gen.sh", "content": "printf '[2]' > report.json\n"})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh gen.sh && grep -q 2 report.json"}})
	if r.IsError || strings.Contains(r.Content, "put back") || projectFile(env, "report.json") != "[2]" {
		t.Fatalf("the fixed output: %q, %+v", projectFile(env, "report.json"), r)
	}
	os.Remove(filepath.Join(env.Root, "report.json"))
	run(t, env, WriteFile{}, map[string]any{"file_path": "gen.sh", "content": "printf '[3]' > report.json\n"})
	if r = run(t, env, Verify{}, map[string]any{"checks": []any{"sh gen.sh && grep -q 3 report.json"}}); r.IsError || projectFile(env, "report.json") != "[3]" {
		t.Fatalf("an output verify made first: %q, %+v", projectFile(env, "report.json"), r)
	}
}

// Test data is what checks write or remove by name, also in a shell's -c
// script, and all of it once a check sends a request to a local server;
// running the project's own program writes none.
func TestTestDataOfChecks(t *testing.T) {
	env := newEnv(t)
	for check, want := range map[string]string{
		`printf '[]' > votes.json`:                         "votes.json",
		`sh -c 'rm -f data/votes.json && sh app.sh'`:       "votes.json",
		`cp seed.json messages.json; sh app.sh`:            "messages.json",
		`curl -fsS -d a=1 localhost:8123/vote`:             "served",
		`sh -c 'curl -fsS -X POST http://127.0.0.1:8123/'`: "served",
		`sh gen.sh && grep -q 2 report.json`:               "",
		`python convert.py in.csv`:                         "",
	} {
		names, served := testData(env, []string{check})
		got := strings.Join(slices.Sorted(maps.Keys(names)), ",")
		if served {
			got = "served"
		}
		if got != want {
			t.Errorf("%s: %q, want %q", check, got, want)
		}
	}
}

// kd-014: the owner's checks ran the project's generator (node
// tools/probe.mjs, writing snapshot.json and snapshot.js) and fetched the
// page from the agent's own python -m http.server job. A request to a
// local server counted as one that may save what it sends, so every data
// file was put back: snapshot.json went back to before the run while
// snapshot.js stayed new, and the two disagreed. A server that only
// serves files saves nothing: the generator's output stays whole.
func TestVerifyKeepsTheProgramsOutputWhenAChecksFetchesFromAFileServer(t *testing.T) {
	env := newEnv(t)
	gen := func(v string) string {
		return "mkdir -p data\nprintf '{\"v\":" + v + "}' > data/snapshot.json\nprintf 'window.SNAP={\"v\":" + v + "}' > data/snapshot.js\n"
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "gen.sh", "content": gen("1")})
	if r := run(t, env, RunShell{}, map[string]any{"command": "sh gen.sh"}); r.IsError {
		t.Fatalf("gen.sh: %+v", r)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "gen.sh", "content": gen("2")})
	env.BG = NewBackground()
	env.BG.add(&bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Command: "cd /d/Kyro && python -m http.server 8471 --bind 127.0.0.1", Ports: []int{8471}}})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{
		"sh gen.sh && grep -q 2 data/snapshot.json",
		"curl -fsS http://127.0.0.1:8471/ | grep -c 'An AI system' | grep -qx 1 || true",
	}})
	if r.IsError || strings.Contains(r.Content, "put back") {
		t.Fatalf("verify: %+v", r)
	}
	if json, js := projectFile(env, "data/snapshot.json"), projectFile(env, "data/snapshot.js"); json != `{"v":2}` || js != `window.SNAP={"v":2}` {
		t.Fatalf("the generator's output: %q and %q, want both of the run", json, js)
	}
	for check, want := range map[string]bool{
		"curl -fsS http://127.0.0.1:8471/":            false, // the agent's own server of files
		"curl -fsS -d a=1 http://127.0.0.1:8471/vote": false,
		"curl -fsS -d a=1 localhost:8472/vote":        true, // no job of the agent's: it may save
	} {
		if _, served := testData(env, []string{check}); served != want {
			t.Errorf("%s: served %v, want %v", check, served, want)
		}
	}
}
