package tools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What only looks at files, or at the code's syntax, proves nothing about
// what was built; anything that runs a program does.
func TestInspectOnly(t *testing.T) {
	for c, want := range map[string]bool{
		"ls -la":                                     true,
		"grep -c data-panel index.html":              true,
		"test -f index.html && wc -l index.html":     true,
		"cat out.txt | grep -q 42":                   true,
		"Get-ChildItem -Recurse":                     true,
		`C:\Windows\System32\findstr.exe /c:x a.txt`: true,
		"! grep -q TODO main.go":                     true,
		"python app.py | grep -q 42":                 false,
		"curl -fsS localhost:8000/ | grep -q Hello":  false,
		`test "$(node app.js)" = 42`:                 false,
		"grep -q 42 <(python app.py)":                false,
		"cd sub && go test ./...":                    false,
		"FOO=1 npm test":                             false,
		"true":                                       true,
		":":                                          true,
		"node --check game.js":                       true,
		"php -l index.php":                           true,
		"python -m py_compile app.py":                true,
		"sh -n run.sh":                               true,
		"node game.js":                               false,
		"php index.php | grep -q Shop":               false,
		"python -m pytest":                           false,
	} {
		if got := InspectOnly(c); got != want {
			t.Errorf("InspectOnly(%q) = %v, want %v", c, got, want)
		}
	}
}

// verify refuses checks that only look at files where they would be the
// whole verdict; one that runs what was built is taken.
func TestVerifyRefusesInspectOnlyChecks(t *testing.T) {
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\necho done\necho bye\n"})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"ls -la", "grep -c echo app.sh"}})
	if !r.IsError || !strings.Contains(r.Content, "only look at files") || !strings.Contains(r.Content, "Not verified:") || !env.State.Unverified() {
		t.Fatalf("checks that only look prove nothing: %+v", r)
	}
	r = run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 42"}})
	if r.IsError || env.State.Unverified() {
		t.Fatalf("running it proves it: %+v", r)
	}
	// With checks of the project's own, the given ones come on top and
	// are not the verdict.
	env.Checks = []string{"true"}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 43\n"})
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"ls"}}); r.IsError {
		t.Fatalf("the project's checks decide: %+v", r)
	}
	// Unless they ran no test (pytest found none): then what only looks
	// is the whole verdict again, and proves nothing.
	os.WriteFile(filepath.Join(env.Root, "pytest"), []byte("#!/bin/sh\nexit 5\n"), 0o755)
	env.Checks = []string{"./pytest -q"}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 44\n"})
	r = run(t, env, Verify{}, map[string]any{"checks": []any{"ls -la"}})
	if !r.IsError || !strings.Contains(r.Content, "the project's checks ran no test") || !env.State.Unverified() {
		t.Fatalf("no test ran, and ls proves nothing: %+v", r)
	}
}

// A check that starts a server would hold verify until its time limit:
// it is refused, and the model told to start it in the background.
func TestVerifyRefusesAServer(t *testing.T) {
	for c, want := range map[string]bool{
		"php -S localhost:8000":          true,
		"python -m http.server 8000":     true,
		"npx serve .":                    true,
		"npm run dev":                    true,
		"vite":                           true,
		"python manage.py runserver":     true,
		"tsc --watch":                    true,
		"npm run dev 2>&1 | tee dev.log": true,
		"php -S localhost:8000 & sleep 1; curl -fsS localhost:8000/": false,
		"timeout 5 npm run dev": false,
		"vite build":            false,
		"npm run build":         false,
		"php -l index.php":      false,
		"curl -fsS localhost:8000/ | grep -q Shop": false,
	} {
		if got := serverStart(c); got != want {
			t.Errorf("serverStart(%q) = %v, want %v", c, got, want)
		}
	}
	env := newEnv(t)
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"php -S localhost:8000"}})
	if !r.IsError || !strings.Contains(r.Content, "is_background") {
		t.Fatalf("a server is started in the background, not in verify: %+v", r)
	}
}

// The usual checks of more kinds of project are found: a Makefile whose
// first line is its test target, Deno, .NET, Gradle, and pytest of the
// project's own virtual environment.
func TestDetectMoreChecks(t *testing.T) {
	dir := func(files map[string]string) string {
		root := t.TempDir()
		for f, c := range files {
			p := filepath.Join(root, filepath.FromSlash(f))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(c), 0o755)
		}
		return root
	}
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"Makefile": "test:\n\t./run-tests\n"}, "make test"},
		{map[string]string{"deno.json": "{}"}, "deno test"},
		{map[string]string{"App.csproj": "<Project/>"}, "dotnet test"},
		{map[string]string{"build.gradle": ""}, "gradle test"},
		{map[string]string{"build.gradle.kts": "", "gradlew": ""}, "./gradlew test"},
		{map[string]string{"pyproject.toml": "", ".venv/bin/pytest": "#!/bin/sh\n"}, ".venv/bin/pytest -q"},
		{map[string]string{"setup.cfg": "", ".venv/Scripts/pytest.exe": ""}, ".venv/Scripts/pytest.exe -q"},
	} {
		if got := DetectChecks(dir(c.files)); !slices.Contains(got, c.want) {
			t.Errorf("%v: %v, want %q among them", c.files, got, c.want)
		}
	}
}

// pytest's exit code 5 (no tests collected) is neither a pass nor a
// failure: verify says nothing was verified.
func TestNoTestsCollected(t *testing.T) {
	shell := DefaultShell()
	err := shellCmd(t.Context(), shell, "exit 5").Run()
	if !noTests("pytest -q", err, "") || !noTests(".venv/Scripts/pytest.exe -q", err, "") || !noTests("python -m pytest", err, "") {
		t.Fatal("pytest's exit 5 is no tests")
	}
	one := shellCmd(t.Context(), shell, "exit 1").Run()
	if !noTests("deno test", one, "error: No test modules found\n") {
		t.Fatal("deno test with no test files is no tests")
	}
	if noTests("go test ./...", err, "") || noTests("pytest -q", one, "") || noTests("deno test", one, "FAILED | 1 failed") {
		t.Fatal("anything else is a failure")
	}
}

// The checks of a plan the user chose to build now, without a workflow,
// run with every verify, as the project's own.
func TestBuildNowPlanChecksAreRun(t *testing.T) {
	env := newEnv(t)
	marker := filepath.ToSlash(filepath.Join(env.Root, "ran"))
	env.State.SetNowChecks([]string{"touch " + marker})
	if got := ProjectChecks(env); !slices.Contains(got, "touch "+marker) {
		t.Fatalf("the plan's checks: %v", got)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.sh", "content": "echo 1\necho 2\necho 3\n"})
	if r := run(t, env, Verify{}, nil); r.IsError || env.State.Unverified() {
		t.Fatalf("verify runs them: %+v", r)
	}
	if _, err := os.Stat(filepath.FromSlash(marker)); err != nil {
		t.Fatal("the plan's check did not run")
	}
	// Built and proven: its checks are done with, and later work is not
	// held to them.
	if got := ProjectChecks(env); slices.Contains(got, "touch "+marker) {
		t.Fatalf("the built plan's checks still run: %v", got)
	}
}
