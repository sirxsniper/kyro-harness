package tools

import (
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
		t.Setenv("KYRO_BROWSER", "/bin/true")
	} else {
		t.Setenv("KYRO_BROWSER", filepath.Join(t.TempDir(), "no-browser")) // points nowhere
	}
}

func buildingEnv(t *testing.T) *Env {
	t.Helper()
	env := newEnv(t)
	env.AutoApprove = true
	env.Checks = []string{"true"}
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	toBuild(t, env)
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
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"}); r.IsError {
		t.Fatalf("the build moves on to review: %s", r.Content)
	}
	shot := run(t, env, Screenshot{}, map[string]any{"url": "web/index.html"})
	if !shot.IsError || !strings.Contains(shot.Content, "do not install one") || !strings.Contains(shot.Content, "not checked by eye") {
		t.Fatalf("the screenshot says to report the screen unchecked: %+v", shot)
	}
}

// A native screen (Swift, Kotlin, XAML) and code in a folder of screens
// cannot be pictured in a browser, so they need no screenshot even where a
// browser is installed.
func TestNativeScreenNeedsNoScreenshot(t *testing.T) {
	withBrowser(t, true)
	for _, f := range []string{"App/Views/Main.swift", "app/src/main/MainActivity.kt", "ui/MainWindow.xaml", "web/components/button.go", "app/views/README.md"} {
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
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"})
	if !r.IsError || !strings.Contains(r.Content, "the checks passed, but a changed file draws a screen: take a screenshot of it (screenshot tool), then advance") {
		t.Fatalf("the review gate names the missing screenshot: %s", r.Content)
	}
	env.State.RecordShot("shot")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"}); r.IsError {
		t.Fatal(r.Content)
	}
	for _, p := range []string{"critique", "fix"} {
		if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": p, "result": p + " done"}); r.IsError {
			t.Fatalf("%s: %s", p, r.Content)
		}
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app/templates/page.jinja", "content": "<p>{{ y }}</p>"})
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "final_checks", "result": "fixed"}); r.IsError {
		t.Fatal(r.Content)
	}
	// The checks of the fix do not count for done.
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"})
	if !r.IsError || !strings.Contains(r.Content, "the final checks have not passed") {
		t.Fatalf("done needs the final checks: %s", r.Content)
	}
	run(t, env, Verify{}, nil)
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"})
	if !r.IsError || !strings.Contains(r.Content, "take a screenshot of it (screenshot tool)") {
		t.Fatalf("the done gate names the missing screenshot: %s", r.Content)
	}
	env.State.RecordShot("shot")
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatal(r.Content)
	}
}
