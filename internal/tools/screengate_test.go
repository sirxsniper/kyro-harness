package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withBrowser makes a browser installed (true) or absent (false) for the
// test, whatever this machine has.
func withBrowser(t *testing.T, installed bool) {
	t.Helper()
	t.Setenv("PATH", "/nonexistent")
	if installed {
		self, _ := os.Executable() // any program that is there
		t.Setenv("KYRO_BROWSER", self)
	} else {
		t.Setenv("KYRO_BROWSER", filepath.Join(t.TempDir(), "no-browser")) // points nowhere
	}
}

func buildingEnv(t *testing.T) *Env {
	t.Helper()
	env := newEnv(t)
	env.Checks = []string{"true"}
	startBuild(t, env, map[string]any{"goal": "g"})
	return env
}

// With no browser installed a screen change cannot be pictured: the checks
// decide, verify says the screen was not seen, and the build moves on.
func TestNoBrowserScreenChangeNeedsNoScreenshot(t *testing.T) {
	withBrowser(t, false)
	if browserReady() {
		t.Fatal("a KYRO_BROWSER that points nowhere is no browser")
	}
	env := buildingEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "web/index.html", "content": "<h1>x</h1>"})
	r := run(t, env, Verify{}, nil)
	if r.IsError || env.State.Unverified() || !strings.Contains(r.Content, "All checks passed.") || !strings.Contains(r.Content, "no browser is installed here") || strings.Contains(r.Content, "take a screenshot") {
		t.Fatalf("the checks decide alone: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "built"}); r.IsError {
		t.Fatalf("the build moves on to critique: %s", r.Content)
	}
	shot := run(t, env, Screenshot{}, map[string]any{"url": "web/index.html"})
	if !shot.IsError || !strings.Contains(shot.Content, "do not install one") || !strings.Contains(shot.Content, "not checked by eye") {
		t.Fatalf("the screenshot says to report the screen unchecked: %+v", shot)
	}
}

// A phone app's screen (Swift, Kotlin) and code in a folder of screens
// cannot be pictured here, so they need no screenshot even where a browser
// is installed.
func TestNativeScreenNeedsNoScreenshot(t *testing.T) {
	withBrowser(t, true)
	for _, f := range []string{"App/Views/Main.swift", "app/src/main/MainActivity.kt", "web/components/button.go", "app/views/README.md"} {
		env := buildingEnv(t)
		run(t, env, WriteFile{}, map[string]any{"file_path": f, "content": "x\n"})
		if env.State.UIChanged() {
			t.Fatalf("%s draws no page a browser can picture", f)
		}
		if r := run(t, env, Verify{}, nil); r.IsError || env.State.Unverified() || strings.Contains(r.Content, "screen") {
			t.Fatalf("%s: verify alone finishes it: %+v", f, r)
		}
	}
}

// A template in a folder of screens still needs a screenshot where a
// browser is installed, and the gates say that only the screenshot is
// missing once the checks passed.
func TestTemplateNeedsScreenshotWithABrowser(t *testing.T) {
	withBrowser(t, true)
	for _, f := range []string{"app/templates/page.jinja", "site/views/index.pug", "src/components/card.liquid", "web/index.html"} {
		env := newEnv(t)
		env.State.MarkChanged(filepath.Join(env.Root, f))
		if !env.State.UIChanged() {
			t.Fatalf("%s draws a page", f)
		}
	}
	env := buildingEnv(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": "app/templates/page.jinja", "content": "<p>{{ x }}</p>"})
	r := run(t, env, Verify{}, nil)
	if !strings.Contains(r.Content, "take a screenshot") || !env.State.Unverified() || strings.Contains(r.Content, "no browser") {
		t.Fatalf("a template needs a screenshot: %+v", r)
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "built"})
	if !r.IsError || !strings.Contains(r.Content, "the checks passed, but a changed file draws a screen: take its screenshots (screenshot tool), then advance. Still to take after your last change: "+ShotWideName+" and "+ShotNarrowName) {
		t.Fatalf("the critique gate names the missing screenshot: %s", r.Content)
	}
	shootBoth(env.State)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "built"}); r.IsError {
		t.Fatal(r.Content)
	}
	for _, p := range []string{"review", "fix"} {
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": p, "result": p + " done", "confirmed": []any{"show y"}}); r.IsError {
			t.Fatalf("%s: %s", p, r.Content)
		}
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app/templates/page.jinja", "content": "<p>{{ y }}</p>\n<p>{{ z }}</p>\n<p>{{ w }}</p>\n"})
	run(t, env, Verify{}, nil)
	// The fix is pictured before the final checks, which only verify.
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "final_checks", "result": "fixed"})
	if !r.IsError || !strings.Contains(r.Content, "take its screenshots (screenshot tool), then advance. Still to take after your last change: "+ShotWideName+" and "+ShotNarrowName) {
		t.Fatalf("the gate after the fix names the missing screenshot: %s", r.Content)
	}
	shootBoth(env.State)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "final_checks", "result": "fixed"}); r.IsError {
		t.Fatal(r.Content)
	}
	// The checks of the fix do not count for done.
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"})
	if !r.IsError || !strings.Contains(r.Content, "the final checks have not passed") {
		t.Fatalf("done needs the final checks: %s", r.Content)
	}
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatal(r.Content)
	}
}

// The browser is given a local file as a file address it can open: on
// Windows with plain slashes and the drive after a slash of its own.
func TestPageAddressOfALocalFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "my page.html"), []byte("<p>x</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := pageAddress(root, "my page.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "/my%20page.html") || strings.Contains(got, "%5C") {
		t.Fatalf("not an address a browser opens: %s", got)
	}
}

// shootBoth records an honest wide and an honest narrow screenshot.
func shootBoth(s *State) {
	s.RecordShot("wide shot", 1280, true)
	s.RecordShot("narrow shot", 390, true)
}
