package tools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A trivial change costs no extra step: the docs, comments or blank lines
// only, or two lines or fewer in one file that was there. A new file, three
// lines, or two files are not trivial, and neither is a list of
// dependencies however it is named.
func TestTrivialChanges(t *testing.T) {
	code := "package a\n\nfunc A() int {\n\treturn 1\n}\n"
	type change struct{ path, old, new string }
	cases := []struct {
		name    string
		changes []change
		trivial bool
	}{
		{"docs", []change{{"README.md", "# A\n", "# A\n\nMany\nnew\nlines\nof\nprose.\n"}, {"docs/guide.rst", "", "Guide\n=====\n"}}, true},
		{"comments", []change{{"a.go", code, "// Package a says one.\npackage a\n\n// A is one.\n// Always.\nfunc A() int {\n\treturn 1\n}\n"}}, true},
		{"two lines", []change{{"a.go", code, "package a\n\nfunc A() int {\n\treturn 2 // two\n}\n"}}, true},
		{"three lines", []change{{"a.go", code, "package a\n\nfunc A() int {\n\tx := 1\n\ty := 2\n\treturn x + y\n}\n"}}, false},
		{"a new file", []change{{"b.go", "", "package a\n"}}, false},
		{"two files", []change{{"a.go", code, strings.Replace(code, "1", "2", 1)}, {"c.go", code, strings.Replace(code, "1", "3", 1)}}, false},
		{"dependencies", []change{{"requirements.txt", "", "flask\n"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := newEnv(t)
			for _, ch := range c.changes {
				p := filepath.Join(env.Root, ch.path)
				var old []byte
				if ch.old != "" {
					old = []byte(ch.old)
				}
				markFile(env, p, old, []byte(ch.new), ch.old == "")
			}
			if got := env.State.Trivial(); got != c.trivial {
				t.Fatalf("trivial: %v, want %v", got, c.trivial)
			}
			if !env.State.Unverified() {
				t.Fatal("any change, trivial or not, is unverified until checked")
			}
		})
	}
	if docFile("CMakeLists.txt") || docFile("requirements-dev.txt") || !docFile("notes.txt") || !docFile("LICENSE") {
		t.Error("docs are prose no program reads")
	}
}

// A command's changes are named file by file from the patch of them, with
// what each did, so a page a generator wrote is a page.
func TestMarkDiffNamesEachFile(t *testing.T) {
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "index.html"), []byte("<h1>x</h1>\n"), 0o644)
	patch := strings.Join([]string{
		"diff --git a/index.html b/index.html",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/index.html",
		"@@ -0,0 +1 @@",
		"+<h1>x</h1>",
		"diff --git a/src/app.py b/src/app.py",
		"--- a/src/app.py",
		"+++ b/src/app.py",
		"@@ -1,2 +1,2 @@",
		"-# old note",
		"+# new note",
		"diff --git a/my notes.md b/my notes.md",
		"deleted file mode 100644",
		"--- a/my notes.md",
		"+++ /dev/null",
		"@@ -1 +0,0 @@",
		"-gone",
		"diff --git a/logo.png b/logo.png",
		"Binary files a/logo.png and b/logo.png differ",
		"",
	}, "\n")
	if n := MarkDiff(env, patch, nil, time.Time{}); n != 3 {
		t.Fatalf("recorded %d files", n)
	}
	var got []string
	for _, p := range env.State.SinceProof() {
		got = append(got, filepath.ToSlash(Rel(env.Root, p)))
	}
	if strings.Join(got, ",") != "index.html,my notes.md,src/app.py" {
		t.Fatalf("files (a picture is no change of the work): %v", got)
	}
	if !env.State.UIChanged() || !env.State.DrawsScreen(filepath.Join(env.Root, "index.html")) {
		t.Fatal("the page a command wrote draws a screen")
	}
	if env.State.Trivial() {
		t.Fatal("a new page is not trivial")
	}
	only := newEnv(t)
	MarkDiff(only, patch, func(abs string) bool { return strings.HasSuffix(abs, "app.py") }, time.Time{})
	if !only.State.Trivial() || len(only.State.SinceProof()) != 1 {
		t.Fatal("a change of comments alone is trivial, and keep picks the files")
	}
}

// A page needs one wide and one narrow honest shot after the last change:
// a shot of a page that failed does not count, nor one before a change.
func TestShotNeedsWideAndNarrow(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	s.MarkChanged("/p/web/index.html")
	if ok, need := s.RecordChecks(true, "", "test passed"); ok || !need {
		t.Fatal("a changed page needs its pictures")
	}
	wide, narrow := ShotWideName+" of index.html", ShotNarrowName+" of index.html"
	if !slices.Equal(s.ShotsMissing(), []string{wide, narrow}) {
		t.Fatalf("missing: %v", s.ShotsMissing())
	}
	s.AddPicture(Pic{Place: "broken wide", W: 1280, H: 800, Own: true, NoProof: "the page logged 1 script error"})
	if !slices.Contains(s.ShotsMissing(), wide) {
		t.Fatal("a shot of a broken page counts for nothing")
	}
	if seen(s, "wide", 1280) || !slices.Equal(s.ShotsMissing(), []string{narrow}) || !s.ShotDue() {
		t.Fatalf("a wide shot alone: %v", s.ShotsMissing())
	}
	if seen(s, "tablet", 768) || !s.ShotDue() {
		t.Fatal("a shot in between is neither")
	}
	if !seen(s, "narrow", 390) || s.Unverified() || s.ShotDue() {
		t.Fatal("both shots after the passing checks verify it")
	}
	if got := strings.Join(s.Evidence, " | "); got != "test passed | #2 wide 1280×800 | #3 tablet 768×800 | #4 narrow 390×800" {
		t.Fatalf("evidence: %s", got)
	}
	// A change after them needs both again, and a Go file alone none.
	s.MarkChanged("/p/web/style.css")
	s.RecordChecks(true, "", "")
	if !slices.Equal(s.ShotsMissing(), []string{ShotWideName, ShotNarrowName}) {
		t.Fatalf("after a change: %v", s.ShotsMissing())
	}
	seen(s, "wide", 1280)
	seen(s, "narrow", 390)
	s.MarkChanged("/p/main.go")
	if len(s.ShotsMissing()) != 0 || s.UIChanged() {
		t.Fatal("pictures are asked for the screens changed since the last ones, not all the session's")
	}
}

// A window shot proves a desktop app's window; a page needs its own.
func TestWindowNeedsAWindowShot(t *testing.T) {
	old := WindowShotsWork
	WindowShotsWork = func() bool { return true }
	t.Cleanup(func() { WindowShotsWork = old })
	withBrowser(t, true)
	root := t.TempDir()
	app := filepath.Join(root, "app.py")
	os.WriteFile(app, []byte("import tkinter as tk\nroot = tk.Tk()\nroot.mainloop()\n"), 0o644)
	s := NewState()
	s.MarkChange(app, Delta{Made: true, Sized: true, Added: 3, Screen: screenOf(root, app, nil)})
	if !s.WindowChanged() || s.UIChanged() {
		t.Fatal("a tkinter program draws a window, not a page")
	}
	s.RecordChecks(true, "", "")
	if !slices.Equal(s.ShotsMissing(), []string{ShotWindowName}) {
		t.Fatalf("missing: %v", s.ShotsMissing())
	}
	s.AddPicture(Pic{Place: "window \"app\"", W: 800, H: 600, Window: true})
	if s.ReviewPictures("", reviewed); s.Unverified() {
		t.Fatal("a window shot after the checks verifies it")
	}
}

// Which files draw which screen: a script is a page's in a web project and
// nowhere else, an Electron app's pages show in its window, and a program
// that imports a window library opens one.
func TestScreenOf(t *testing.T) {
	web := t.TempDir()
	os.WriteFile(filepath.Join(web, "index.html"), []byte("<canvas></canvas>"), 0o644)
	plain := t.TempDir()
	electron := t.TempDir()
	os.WriteFile(filepath.Join(electron, "package.json"), []byte(`{"devDependencies": {"electron": "^30.0.0"}}`), 0o644)
	react := t.TempDir()
	os.WriteFile(filepath.Join(react, "package.json"), []byte(`{"dependencies": {"react": "^19.0.0"}}`), 0o644)
	express := t.TempDir()
	os.WriteFile(filepath.Join(express, "package.json"), []byte(`{"dependencies": {"express": "^5.0.0"}}`), 0o644)
	os.MkdirAll(filepath.Join(express, "coverage"), 0o755)
	os.WriteFile(filepath.Join(express, "coverage", "index.html"), []byte("<p>report</p>"), 0o644)
	for _, c := range []struct {
		root, file, content, want string
	}{
		{web, "game.js", "let x = 1", ScreenPage},
		{web, "src/main.ts", "let x = 1", ScreenPage},
		{web, "api.php", "<?php echo json_encode([1]);", ""},
		{plain, "index.php", "<?php $t = 'Shop'; ?>\n<h1><?= $t ?></h1>\n", ScreenPage},
		{plain, "views/home.php", "<?php echo $x;", ScreenPage},
		{plain, "tool.js", "console.log(1)", ""},
		{plain, "components/Button.js", "export const b = 1", ScreenPage},
		{react, "src/util.ts", "export const x = 1", ScreenPage},
		{react, "src/sum.test.js", "test('x', () => {})", ""},
		{react, "vite.config.ts", "export default {}", ""},
		{react, "src/__tests__/a.js", "x", ""},
		{express, "server.js", "const express = require('express')", ""},
		{express, "src/routes/users.ts", "export const r = 1", ""},
		{express, "test/users.test.js", "x", ""},
		{web, "coverage/index.html", "<p>x</p>", ""},
		{react, "tailwind.config.js", "export default {}", ScreenPage},
		{plain, "test_gui.py", "import tkinter\n", ""},
		{electron, "main.js", "const { app } = require('electron')", ScreenWindow},
		{electron, "index.html", "<p>x</p>", ScreenWindow},
		{plain, "app.py", "import pygame\n", ScreenWindow},
		{plain, "gui.py", "from PySide6.QtWidgets import QApplication\n", ScreenWindow},
		{plain, "calc.py", "import sys\nprint(sum(map(int, sys.argv[1:])))\n", ""},
		{plain, "main.go", "import \"fyne.io/fyne/v2/app\"", ScreenWindow},
		{plain, "Form1.cs", "using System.Windows.Forms;\n", ScreenWindow},
		{plain, "MainWindow.xaml", "<Window/>", ScreenWindow},
		{plain, "style.css", "a{}", ScreenPage},
		{plain, "main.go", "package main", ""},
	} {
		p := filepath.Join(c.root, filepath.FromSlash(c.file))
		if got := screenOf(c.root, p, []byte(c.content)); got != c.want {
			t.Errorf("%s: %q, want %q", c.file, got, c.want)
		}
	}
}

// A claim that a failing check failed before the change holds only once
// try_checks saw it fail on the last commit, after it failed here.
func TestFailedBeforeNeedsTheLastCommit(t *testing.T) {
	s := NewState()
	start := time.Now()
	s.MarkChanged("/p/a.go")
	s.MarkChecksFailed()
	s.NoteFailing([]string{"go test ./..."}, nil)
	if s.FailedBefore(start) {
		t.Fatal("nothing showed it failed before")
	}
	s.NoteHeadFail("go vet ./...")
	if s.FailedBefore(start) {
		t.Fatal("another check failing on the last commit shows nothing")
	}
	s.NoteHeadFail("go test ./...")
	if !s.FailedBefore(start) {
		t.Fatal("the same check failing on the last commit shows it")
	}
	if s.FailedBefore(time.Now().Add(time.Second)) {
		t.Fatal("a run before the turn began does not count")
	}
}

// A change made on a host is tried there: a command run on the host after
// it, other than one that only looks, is the try.
func TestHostProofDue(t *testing.T) {
	s := NewState()
	start := time.Now()
	s.AddHostChange("web1:/srv/app/README.md", 40, 0)
	if s.HostProofDue(start) {
		t.Fatal("docs need no try")
	}
	s.AddHostChange("web1:/srv/app/app.py", 12, 3)
	if !s.HostProofDue(start) || s.Unverified() {
		t.Fatal("code changed on the host needs a try there, and leaves this machine's checks as they are")
	}
	if s.HostProofDue(time.Now().Add(time.Second)) {
		t.Fatal("a later turn is not asked about a change an earlier one left untried")
	}
	s.HostRan()
	if s.HostProofDue(start) {
		t.Fatal("a command run there after it is the try")
	}
	s.AddHostChange("web1:/srv/app/app.py", 1, 1)
	if s.HostProofDue(start) {
		t.Fatal("a line changed since is trivial")
	}
}
