package tools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A redirection to cmd's nul goes to /dev/null, also inside a command
// substitution; a here-document's body, anything else that only looks like
// one and a command bash cannot read stay as they are.
func TestNulRedirects(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"dir 2>nul", "dir 2>/dev/null"},
		{"node x.js >nul 2>&1", "node x.js >/dev/null 2>&1"},
		{"echo hi >> NUL", "echo hi >> /dev/null"},
		{"npm test &>nul", "npm test &>/dev/null"},
		{"a >Nul;b 2> nul", "a >/dev/null;b 2> /dev/null"},
		{"(a 2>nul) && b 1>NUL|c", "(a 2>/dev/null) && b 1>/dev/null|c"},
		{"a >|nul", "a >|/dev/null"},
		{"a >&nul", "a >&/dev/null"},
		{"a <nul", "a </dev/null"},
		{"a 2>nul\nb >nul", "a 2>/dev/null\nb >/dev/null"},
		{"a 2>nul.txt", "a 2>nul.txt"},
		{"a >null", "a >null"},
		{"a >nul2", "a >nul2"},
		{"a > ./nul", "a > ./nul"},
		{`echo "2>nul"`, `echo "2>nul"`},
		{`echo '>nul'`, `echo '>nul'`},
		{`echo \>nul`, `echo \>nul`},
		{`echo "it's" >nul`, `echo "it's" >/dev/null`},
		{"cat <<nul\nnul\n", "cat <<nul\nnul\n"},
		{"cat > run.cmd <<'EOF'\n@echo off\nnode app.js >nul 2>&1\nEOF\nrun.cmd 2>nul", "cat > run.cmd <<'EOF'\n@echo off\nnode app.js >nul 2>&1\nEOF\nrun.cmd 2>/dev/null"},
		{"cat > run.bat <<EOF\nnode app.js >nul\nEOF\n", "cat > run.bat <<EOF\nnode app.js >nul\nEOF\n"},
		{"cat <<EOF\n$(git rev-parse HEAD 2>nul)\nEOF\n", "cat <<EOF\n$(git rev-parse HEAD 2>/dev/null)\nEOF\n"},
		{"cat <<< nul", "cat <<< nul"},
		{`v="$(node -v 2>nul)"`, `v="$(node -v 2>/dev/null)"`},
		{"echo \"`git rev-parse HEAD 2>nul`\"", "echo \"`git rev-parse HEAD 2>/dev/null`\""},
		{"for f in *.js; do node $f >NUL; done", "for f in *.js; do node $f >/dev/null; done"},
		{`a >"nul"`, `a >"nul"`},
		{"a >\\nul", "a >\\nul"},
		{"if [ ; then >nul", "if [ ; then >nul"},
		{"grep -c nul notes.txt", "grep -c nul notes.txt"},
		{"a 2>&1", "a 2>&1"},
		{"", ""},
	} {
		if got := nulRedirects(c.in); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

// withHost runs the rest of a test as if Kyro ran on goos.
func withHost(t *testing.T, goos string) {
	t.Helper()
	old := hostOS
	hostOS = goos
	t.Cleanup(func() { hostOS = old })
}

// Only bash on Windows has the redirection rewritten.
func TestNulRedirectsOnlyForBashOnWindows(t *testing.T) {
	withHost(t, "windows")
	if !windowsBash(`C:\Program Files\Git\bin\bash.exe`) || windowsBash("powershell") || windowsBash(`C:\Program Files\PowerShell\7\pwsh.exe`) || windowsBash(`C:\Windows\System32\CMD.EXE`) {
		t.Fatal("bash on Windows only")
	}
	if got := shellCmd(t.Context(), "bash", "dir 2>nul").Args; got[len(got)-1] != "dir 2>/dev/null" {
		t.Fatalf("bash on Windows: %q", got)
	}
	if got := shellCmd(t.Context(), "pwsh", "dir 2>nul").Args; got[len(got)-1] != "dir 2>nul" {
		t.Fatalf("PowerShell: %q", got)
	}
	hostOS = "linux"
	if windowsBash("bash") {
		t.Fatal("not elsewhere")
	}
	if got := shellCmd(t.Context(), "bash", "dir 2>nul").Args; got[len(got)-1] != "dir 2>nul" {
		t.Fatalf("on Linux nul is a file name like any other: %q", got)
	}
}

// A nul file that appeared in the folder a command ran in or in the project
// root is removed; one that was there before, another file and a folder
// named nul stay. Each nul is in a folder of its own, as on Windows and
// macOS names that differ only in case are one name.
func TestNewNulFilesAreRemoved(t *testing.T) {
	root := t.TempDir()
	sub, old, lib := filepath.Join(root, "web"), filepath.Join(root, "old"), filepath.Join(root, "lib")
	mustMake := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{sub, old, lib} {
		mustMake(os.Mkdir(d, 0o755))
	}
	mustMake(os.Mkdir(reservedPath(lib, "nul"), 0o755))
	mustMake(os.WriteFile(reservedPath(old, "Nul"), []byte("old"), 0o644))
	before := nulFiles(sub, root, old, lib, root)
	if len(before) != 1 || !before[filepath.Join(old, "Nul")] {
		t.Fatalf("before: %v", before)
	}
	mustMake(os.WriteFile(reservedPath(root, "nul"), nil, 0o644))
	mustMake(os.WriteFile(reservedPath(sub, "NUL"), nil, 0o644))
	mustMake(os.WriteFile(reservedPath(root, "nul.txt"), nil, 0o644))
	gone := removeNewNulFiles(root, before, sub, root, old, lib)
	if !slices.Equal(gone, []string{"nul", "web/NUL"}) {
		t.Fatalf("removed: %v", gone)
	}
	for _, c := range []struct {
		dir  string
		want []string
	}{
		{root, []string{"lib", "nul.txt", "old", "web"}},
		{old, []string{"Nul"}},
		{lib, []string{"nul"}},
		{sub, nil},
	} {
		if got := entryNames(t, c.dir); !slices.Equal(got, c.want) {
			t.Fatalf("left in %s: %v, want %v", Rel(root, c.dir), got, c.want)
		}
	}
	if n := nulNote(gone); n != "Removed nul, web/NUL, made by output sent to nul: the shell is bash, so discard output with /dev/null, never nul.\n" {
		t.Fatalf("note: %q", n)
	}
	if nulNote(nil) != "" {
		t.Fatal("nothing to say")
	}
}

// entryNames lists the names in dir, sorted: on Windows a reserved name
// cannot be looked up by its plain path, so it is found by listing.
func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out
}

// On Windows a command's "2>nul" makes no file, and a nul file a script
// makes all the same is removed and named in the result. Elsewhere a file
// named nul is the user's like any other.
func TestShellLeavesNoNulFileOnWindows(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no sh here")
	}
	withHost(t, "windows")
	env := newEnv(t)
	env.Shell = "/bin/sh"
	r := run(t, env, RunShell{}, map[string]any{"command": "echo hi 2>nul >nul"})
	if r.IsError || strings.Contains(r.Content, "hi") || strings.Contains(r.Content, "Removed") {
		t.Fatalf("sent to /dev/null: %s", r.Content)
	}
	if _, err := os.Stat(filepath.Join(env.Root, "nul")); err == nil {
		t.Fatal("no nul file")
	}
	os.MkdirAll(filepath.Join(env.Root, "web"), 0o755)
	r = run(t, env, RunShell{}, map[string]any{"command": `echo hi >"nul"; echo hi >"$(pwd)/../NUL"`, "directory": "web"})
	if !strings.Contains(r.Content, "Removed NUL, web/nul, made by output sent to nul") {
		t.Fatalf("a quoted nul makes the file; it is removed: %s", r.Content)
	}
	for _, p := range []string{"NUL", "web/nul"} {
		if _, err := os.Stat(filepath.Join(env.Root, p)); err == nil {
			t.Fatalf("%s is removed", p)
		}
	}

	hostOS = "linux"
	r = run(t, env, RunShell{}, map[string]any{"command": "echo hi >nul"})
	if _, err := os.Stat(filepath.Join(env.Root, "nul")); err != nil || strings.Contains(r.Content, "Removed") {
		t.Fatalf("kept on Linux: %v %s", err, r.Content)
	}
}

// A verify check that makes a nul file on Windows leaves none behind.
func TestVerifyLeavesNoNulFileOnWindows(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no sh here")
	}
	withHost(t, "windows")
	env := newEnv(t)
	env.Shell = "/bin/sh"
	env.State.Workflow = &Workflow{Phase: "build", Checks: []string{`echo ok >"nul"`}}
	r := run(t, env, Verify{}, nil)
	if !strings.Contains(r.Content, "Removed nul, made by output sent to nul") {
		t.Fatalf("verify: %s", r.Content)
	}
	if _, err := os.Stat(filepath.Join(env.Root, "nul")); err == nil {
		t.Fatal("no nul file after verify")
	}
}

// A background job on Windows leaves no nul file in its folder or the
// project root once it ends.
func TestBackgroundJobLeavesNoNulFileOnWindows(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no sh here")
	}
	withHost(t, "windows")
	root := t.TempDir()
	dir := filepath.Join(root, "web")
	os.MkdirAll(dir, 0o755)
	b := NewBackground()
	it, err := b.StartJob(JobStart{Shell: "/bin/sh", Dir: dir, Root: root, Command: `echo x 2>nul; echo x >"nul"; echo x >"../NUL"`, Tmp: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, ended, _ := b.Wait(t.Context(), it.ID, 10*time.Second); !ended {
		t.Fatal("the job did not end")
	}
	for _, p := range []string{"web/nul", "NUL"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Fatalf("%s is removed", p)
		}
	}
}

// try_checks on Windows leaves no nul file in the project or in the copy it
// keeps, and says which it removed.
func TestTryChecksLeaveNoNulFileOnWindows(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no sh here")
	}
	withHost(t, "windows")
	env := newEnv(t)
	env.Shell = "/bin/sh"
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{`echo ok >"nul"`, "echo ok 2>nul"}})
	if r.IsError || !strings.HasSuffix(r.Content, "\n\nRemoved nul, made by output sent to nul: the shell is bash, so discard output with /dev/null, never nul.") {
		t.Fatalf("in the project: %s", r.Content)
	}
	if names := nulNames(env.Root); len(names) != 0 {
		t.Fatalf("left in the project: %v", names)
	}

	env, check := variantRepo(t)
	env.Shell = "/bin/sh"
	r = run(t, env, TryChecks{}, map[string]any{"checks": []any{`echo ok >"nul"; ` + check}, "variants": []any{
		map[string]any{"name": "minus", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"},
	}})
	copies, _ := filepath.Glob(filepath.Join(ScratchDir(env), CopyName+"-*"))
	if r.IsError || len(copies) != 1 || !strings.Contains(r.Content, "1 of 1 planted bugs caught") || !strings.HasSuffix(r.Content, "\n\nRemoved nul, made by output sent to nul: the shell is bash, so discard output with /dev/null, never nul.") {
		t.Fatalf("with variants (copies %v): %s", copies, r.Content)
	}
	if names := nulNames(copies[0]); len(names) != 0 {
		t.Fatalf("left in the unchanged copy: %v", names)
	}
	if names := nulNames(env.Root); len(names) != 0 {
		t.Fatalf("left in the project: %v", names)
	}
}
