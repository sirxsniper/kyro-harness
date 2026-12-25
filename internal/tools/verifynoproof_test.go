package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What only writes or removes files sets up or resets test data: it
// proves nothing of what was built.
func TestWriteOnly(t *testing.T) {
	for c, want := range map[string]bool{
		`printf '[]\n' > messages.json`:                                  true,
		"rm -f votes.json":                                               true,
		"cp seed.json data.json && echo reset":                           true,
		": > log.txt":                                                    true,
		`echo '{}' | tee data.json`:                                      true,
		"Set-Content data.json '[]'":                                     true,
		"git checkout -- messages.json":                                  true,
		"git restore votes.json && rm -f out.json":                       true,
		"> votes.json":                                                   true,
		"git -C web checkout -- poll.json":                               true,
		"git diff --exit-code":                                           false,
		"git status --short":                                             false,
		"echo ok":                                                        false,
		"grep -q x a.txt > /dev/null":                                    false,
		"cat a.txt 2>&1":                                                 false,
		`grep -q '<form>' index.html`:                                    false,
		"curl -s localhost:8000/ > out.html":                             false,
		"printf '[]' > data.json && curl -fsS localhost/":                false,
		"php -r 'echo 1;' > out.txt":                                     false,
		"node app.js | tee out.txt":                                      false,
		"cat <<EOF > data.json\n[]\nEOF":                                 false,
		`curl -s -X POST localhost:8000/ > /dev/null; php -r 'exit(0);'`: false,
	} {
		if got := writeOnly(c); got != want {
			t.Errorf("writeOnly(%q) = %v, want %v", c, got, want)
		}
	}
}

// A reset given among the checks runs where it was given, but it is no
// check: it is not counted, and alone it is refused as nothing was run.
func TestVerifyRunsAResetButDoesNotCountIt(t *testing.T) {
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 42", `printf '[]\n' > messages.json`}})
	if r.IsError || r.Display != "1 check passed" || env.State.Unverified() {
		t.Fatalf("the check proves it, the reset is not counted: %+v", r)
	}
	if !strings.Contains(r.Content, "RAN  printf '[]\\n' > messages.json") || !strings.Contains(r.Content, "not counted as a check") || strings.Contains(r.Content, "PASS  printf") {
		t.Fatalf("the reset is marked: %s", r.Content)
	}
	if b, err := os.ReadFile(filepath.Join(env.Root, "messages.json")); err != nil || string(b) != "[]\n" {
		t.Fatalf("the reset ran: %q %v", b, err)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 43\n"})
	r = run(t, env, Verify{}, map[string]any{"checks": []any{"rm -f messages.json"}})
	if !r.IsError || !strings.Contains(r.Content, "nothing was run") || !env.State.Unverified() {
		t.Fatalf("a reset alone proves nothing: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(env.Root, "messages.json")); err != nil {
		t.Fatalf("nothing was run: %v", err)
	}
}

// A check that only looks at files, given beside one that runs what was
// built, passes with a note that it proves nothing.
func TestVerifyMarksALookingCheck(t *testing.T) {
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 42", "grep -q echo app.sh"}})
	if r.IsError {
		t.Fatalf("%+v", r)
	}
	for _, l := range strings.Split(r.Content, "\n") {
		marked := strings.Contains(l, "no proof that it works")
		if strings.HasPrefix(l, "PASS  grep") != marked {
			t.Fatalf("only the grep is marked: %q\n%s", l, r.Content)
		}
	}
}

// A syntax check given a file of another kind checks nothing (php -l
// passes any file without <?php): refused, with the check that reads it.
// A file whose kind is not known (a Drupal module, a dotfile) is let be.
func TestVerifyRefusesAWrongSyntaxCheck(t *testing.T) {
	for c, want := range map[string]string{
		"php -l index.php":                           "",
		"node --check game.js":                       "",
		"python -m py_compile app.py":                "",
		"sh -n run":                                  "",
		"node --check src/app.ts":                    "",
		"php -l app.js":                              "php -l app.js proves nothing: php -l reads only .php files, not app.js. For app.js use node --check app.js. Nothing was run.",
		"php -l index.php && php -l app.js":          "For app.js use node --check app.js.",
		"node --check index.php":                     "For index.php use php -l index.php.",
		"python3 -m py_compile run.sh":               "For run.sh use bash -n run.sh.",
		"bash -n deploy.ps1":                         "For deploy.ps1 use a check that runs what reads it.",
		`php -l "styles.css"`:                        "php -l reads only .php files, not styles.css.",
		"php -d display_errors=1 -l lib/a.php":       "",
		"php -l index.php > out.txt 2>err.log":       "",
		"php -l index.php >> log.txt":                "",
		"node app.js | grep -q 42":                   "",
		"curl -fsS localhost:8000/app.js":            "",
		"php -l web/modules/custom/shop/shop.module": "",
		"php -l shop.install && php -l site.theme":   "",
		"bash -n .envrc":                             "",
		"node --check src/index.jsx":                 "node --check reads only .js files, not src/index.jsx.",
		"php -l README.md":                           "php -l reads only .php files, not README.md.",
	} {
		got := wrongSyntaxCheck(c)
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("wrongSyntaxCheck(%q) = %q, want %q", c, got, want)
		}
	}
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 42", "php -l app.js > ran.txt"}})
	if !r.IsError || !strings.Contains(r.Content, "node --check app.js") || !env.State.Unverified() {
		t.Fatalf("refused: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(env.Root, "ran.txt")); err == nil {
		t.Fatal("nothing was run")
	}
}

// A check given again is run once in a call; one that passed at the last
// passing verify, which wrote no file, is not run again while the files are
// as it left them. Once a file changes, or the checks wrote one, it runs.
func TestVerifyDoesNotRunAPassedCheckAgain(t *testing.T) {
	env := newEnv(t)
	runs := filepath.ToSlash(filepath.Join(t.TempDir(), "runs"))
	count := func() int {
		b, _ := os.ReadFile(runs)
		return strings.Count(string(b), "run\n")
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	data := filepath.Join(env.Root, "data.txt")
	os.WriteFile(data, []byte("a"), 0o644)
	env.Tree = func() string { b, _ := os.ReadFile(data); return string(b) }
	check := "echo run >> '" + runs + "'; sh app.sh | grep -q 42"
	r := run(t, env, Verify{}, map[string]any{"checks": []any{check, check + " "}})
	if r.IsError || count() != 1 || r.Display != "1 check passed" {
		t.Fatalf("given twice, run once: %d %+v", count(), r)
	}
	r = run(t, env, Verify{}, map[string]any{"checks": []any{check}})
	if r.IsError || count() != 1 || !strings.Contains(r.Content, "passed at the last verify, and no file changed since: not run again") || env.State.Unverified() {
		t.Fatalf("not run again: %d %+v", count(), r)
	}
	os.WriteFile(data, []byte("b"), 0o644)
	if r = run(t, env, Verify{}, map[string]any{"checks": []any{check}}); r.IsError || count() != 2 || strings.Contains(r.Content, "not run again") {
		t.Fatalf("a file changed, so it runs: %d %+v", count(), r)
	}
	// A check that writes a file (a request the server saves) leaves no
	// record: the next run may differ.
	writes := "echo x >> data.txt; " + check
	run(t, env, Verify{}, map[string]any{"checks": []any{writes}})
	run(t, env, Verify{}, map[string]any{"checks": []any{writes}})
	if count() != 4 {
		t.Fatalf("a check that writes runs each time: %d", count())
	}
}

// A check that reads a file outside the project (a test under $KYRO_TMP)
// is not run again only while that file is as it was too: one changed
// since runs, and so does one that names a folder there.
func TestVerifyRunsACheckWhoseFileOutsideChanged(t *testing.T) {
	env := newEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	env.Tree = func() string { return "T1" }
	test := filepath.Join(ScratchDir(env), "t.sh")
	os.WriteFile(test, []byte("sh app.sh | grep -q 42\n"), 0o644)
	check := `sh "$KYRO_TMP/t.sh"`
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{check}}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{check}}); !strings.Contains(r.Content, "not run again") {
		t.Fatalf("the same test on the same files: %s", r.Content)
	}
	os.WriteFile(test, []byte("sh app.sh | grep -q 43\n"), 0o644)
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{check}}); !r.IsError || strings.Contains(r.Content, "not run again") {
		t.Fatalf("the test changed, so it runs and fails: %s", r.Content)
	}
	os.WriteFile(filepath.Join(ScratchDir(env), "in.sh"), []byte("sh '"+filepath.ToSlash(filepath.Join(env.Root, "app.sh"))+"' | grep -q 42\n"), 0o644)
	in := `cd "$KYRO_TMP" && sh in.sh`
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{in}}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{in}}); strings.Contains(r.Content, "not run again") {
		t.Fatalf("a check in a folder outside the project runs each time: %s", r.Content)
	}
}
