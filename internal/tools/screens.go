package tools

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What a change did decides what Kyro asks for before the work counts as
// done. A change to the docs only, to comments or blank lines only, or of
// two lines or fewer in one file that was there already is trivial: it is
// never gated, so a typo costs no extra step. A file that draws a screen
// needs pictures of it: a page a browser pictures (one wide and one narrow
// shot), or the window of a desktop app or a game (a window shot).

// The kinds of screen a changed file draws.
const (
	ScreenPage   = "page"   // a web page, its styles, scripts and templates
	ScreenWindow = "window" // a desktop app's or a game's own window
)

// The widths a page is pictured at to count: one shot at least ShotWide
// pixels wide and one at most ShotNarrow, both after the last change.
const (
	ShotWide   = 1024
	ShotNarrow = 480
)

// Delta is what a change did to one file.
type Delta struct {
	Added, Removed int
	Made           bool   // the change made the file
	Gone           bool   // the change deleted the file
	Sized          bool   // Added and Removed are known
	Quiet          bool   // every line it changed is blank or a comment
	Screen         string // ScreenPage or ScreenWindow when the file draws one
	By             string // the call that made the change, as the model is told it ("" when not known)
}

// ChangeOf is the change from old to new of the file p under root; old is
// nil for a file the change made.
func ChangeOf(root, p string, old, new []byte, made bool) Delta {
	return changeOf(root, p, newLineChange(old, new), new, made)
}

// changeOf is ChangeOf with the diff of the change found already.
func changeOf(root, p string, c *lineChange, new []byte, made bool) Delta {
	ext := changeExt(p)
	d := Delta{Made: made, Sized: true, Quiet: true, Screen: screenOf(root, p, new)}
	var openA, openB []bool // a /* */ comment open before each line, where the language has them
	if slices.Contains(commentMarks(ext), "/*") {
		openA, openB = blockOpen(c.al), blockOpen(c.bl)
	}
	for _, o := range c.ops {
		line, open := "", false
		switch o.kind {
		case '+':
			d.Added++
			line = c.bl[o.b]
			open = openB != nil && openB[o.b]
		case '-':
			d.Removed++
			line = c.al[o.a]
			open = openA != nil && openA[o.a]
		default:
			continue
		}
		d.Quiet = d.Quiet && commentLine(ext, line, open)
	}
	return d
}

// blockOpen says for each line whether a /* comment is open before it: a
// line that starts with "* " is a comment there only (in CSS it is also
// the selector of every element).
func blockOpen(lines []string) []bool {
	out := make([]bool, len(lines))
	open := false
	for i, l := range lines {
		out[i] = open
		open = blockAfter(l, open)
	}
	return out
}

// blockAfter says whether a /* comment is open after a line, from whether
// one was open before it.
func blockAfter(line string, open bool) bool {
	for {
		mark := "/*"
		if open {
			mark = "*/"
		}
		j := strings.Index(line, mark)
		if j < 0 {
			return open
		}
		open, line = !open, line[j+2:]
	}
}

// changeExt is a file's extension for its comments: its own, or its name
// for a file such as Makefile that has none.
func changeExt(p string) string {
	if e := strings.ToLower(filepath.Ext(p)); e != "" {
		return e
	}
	return strings.ToLower(filepath.Base(p))
}

// commentMarks are the ways a line of a language's file starts that make
// it a comment; nil where Kyro does not know them, so every line counts.
// "* " (a line inside a /* */ comment) counts only inside one, and a PHP
// attribute (#[Route]) is code.
func commentMarks(ext string) []string {
	switch ext {
	case ".go", ".js", ".mjs", ".cjs", ".ts", ".jsx", ".tsx", ".java", ".kt", ".kts", ".swift", ".c", ".cc", ".cpp", ".h", ".hpp",
		".cs", ".rs", ".dart", ".scala", ".scss", ".less", ".zig", ".groovy", ".gradle":
		return []string{"//", "/*", "* ", "*/"}
	case ".php":
		return []string{"//", "/*", "* ", "*/", "#"}
	case ".css":
		return []string{"/*", "* ", "*/"}
	case ".py", ".sh", ".bash", ".zsh", ".rb", ".pl", ".yaml", ".yml", ".toml", ".ps1", ".r", ".cmake", ".mk", ".conf",
		"makefile", "dockerfile", ".dockerfile", ".gitignore":
		return []string{"#"}
	case ".html", ".htm", ".xml", ".vue", ".svelte", ".xaml", ".svg":
		return []string{"<!--", "-->"}
	case ".sql", ".lua", ".hs":
		return []string{"--"}
	case ".ini", ".cfg":
		return []string{";", "#"}
	case ".bat", ".cmd":
		return []string{"rem ", "::"}
	}
	return nil
}

// commentLine reports whether a line is blank or a comment in a file of
// the extension ext; inBlock says a /* */ comment is open before it.
func commentLine(ext, line string, inBlock bool) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return true
	}
	if t == "*" {
		t = "* "
	}
	low := strings.ToLower(t)
	for _, m := range commentMarks(ext) {
		switch {
		case !strings.HasPrefix(low, m):
		case m == "* " && !inBlock: // CSS's * { margin: 0 }
		case m == "#" && ext == ".php" && strings.HasPrefix(low, "#["): // an attribute
		default:
			return true
		}
	}
	return false
}

// docNames are files with no extension that hold docs.
var docNames = map[string]bool{"readme": true, "license": true, "licence": true, "changelog": true, "authors": true, "notice": true, "copying": true, "contributing": true}

// docFile reports whether a file holds docs only: prose that no build or
// program reads. A list of dependencies (requirements.txt) and a build
// file (CMakeLists.txt) are not docs, whatever their extension.
func docFile(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	switch filepath.Ext(base) {
	case ".md", ".markdown", ".rst", ".adoc":
		return true
	case ".txt":
		return !strings.HasPrefix(base, "requirements") && !strings.HasPrefix(base, "constraints") && base != "cmakelists.txt"
	case "":
		return docNames[base]
	}
	return false
}

// pageExt are the files that draw a page a browser pictures, wherever they
// are.
var pageExt = map[string]bool{".html": true, ".htm": true, ".css": true, ".scss": true, ".sass": true, ".less": true, ".jsx": true, ".tsx": true,
	".vue": true, ".svelte": true, ".astro": true, ".twig": true, ".blade": true, ".erb": true, ".hbs": true, ".ejs": true}

// notPage are code, native screens, scripts, settings and text: no browser
// pictures them, even in a folder of screens. A template language (.jinja,
// .pug...) is not one of them.
var notPage = map[string]bool{".go": true, ".rs": true, ".java": true, ".kt": true, ".swift": true, ".c": true, ".cc": true, ".cpp": true,
	".h": true, ".hpp": true, ".cs": true, ".xaml": true, ".sh": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
	".md": true, ".txt": true, ".py": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".php": true}

// reGUI is the import of a library that opens a window, by the files of
// each language that may hold one.
var reGUI = map[string]*regexp.Regexp{
	".py":  regexp.MustCompile(`(?m)^\s*(?:import|from)\s+(?:tkinter|Tkinter|customtkinter|pygame|pyglet|arcade|PyQt[456]|PySide[26]?|wx|kivy|dearpygui|flet)\b`),
	".go":  regexp.MustCompile(`"(?:fyne\.io/fyne|gioui\.org|github\.com/hajimehoshi/ebiten|github\.com/gen2brain/raylib-go|github\.com/wailsapp/wails)`),
	".rs":  regexp.MustCompile(`(?m)^\s*(?:use|extern crate)\s+(?:eframe|egui|iced|macroquad|bevy|ggez|slint|tauri)\b`),
	".cs":  regexp.MustCompile(`(?m)^\s*using\s+(?:System\.Windows(?:\.Forms|\.Controls)?|Avalonia|Microsoft\.UI\.Xaml|Raylib_cs|MonoGame|Microsoft\.Xna)\b`),
	".js":  regexp.MustCompile(`require\(\s*['"]electron['"]\s*\)|from\s+['"]electron['"]`),
	".mjs": regexp.MustCompile(`from\s+['"]electron['"]`),
	".cjs": regexp.MustCompile(`require\(\s*['"]electron['"]\s*\)`),
	".ts":  regexp.MustCompile(`from\s+['"]electron['"]|require\(\s*['"]electron['"]\s*\)`),
}

// screenOf is the screen a file draws: a page, a window, or "" for none.
// content is the file as it is now (nil: read from disk). root is the
// project, for the files that draw a page only in a web project (a
// script) or a window only in an Electron app; "" when it is not known. A
// test, a setting, a server's code and a test report draw none.
func screenOf(root, p string, content []byte) string {
	ext := strings.ToLower(filepath.Ext(p))
	if strings.Contains(p, ":") && !filepath.IsAbs(p) {
		return "" // a file on a host: nothing here pictures it
	}
	rel := filepath.ToSlash(p)
	if root != "" {
		rel = Rel(root, p)
	}
	if testOrReport(rel) {
		return ""
	}
	if re := reGUI[ext]; re != nil {
		if content == nil {
			content = fileHead(p)
		}
		if re.Match(content) {
			return ScreenWindow
		}
	}
	electron := root != "" && electronApp(root)
	switch {
	case ext == ".xaml" || ext == ".pyw": // WPF's screens; a Python program run without a console
		return ScreenWindow
	case pageExt[ext] && electron:
		return ScreenWindow // an Electron app's pages show in its own window
	case pageExt[ext]:
		return ScreenPage
	case ext == ".js" || ext == ".mjs" || ext == ".ts":
		switch {
		case root == "":
		case electron:
			return ScreenWindow
		case serverCode(root, rel):
			return ""
		case webProject(root):
			return ScreenPage
		}
	case ext == ".php":
		// A page of markup, wherever it is; code alone (a model, a route
		// that answers JSON) draws none.
		if content == nil {
			content = fileHead(p)
		}
		if reMarkup.Match(content) {
			return ScreenPage
		}
	case notPage[ext]:
		return ""
	}
	if viewPath(rel) {
		return ScreenPage
	}
	return ""
}

// viewPath reports whether a file is in a folder of a page's parts:
// templates, views or components.
func viewPath(rel string) bool {
	s := "/" + strings.ToLower(rel)
	return strings.Contains(s, "/templates/") || strings.Contains(s, "/views/") || strings.Contains(s, "/components/")
}

// reMarkup is a page's markup in a file that mixes it with code: a
// document, or one of the tags a page is built of.
var reMarkup = regexp.MustCompile(`(?i)<(?:!doctype|html|head|body|div|span|p|a|form|input|button|table|ul|ol|li|h[1-6]|section|main|header|footer|nav|img|link|script)[\s>/]`)

// testOrReport reports whether a file (relative to the project, with
// forward slashes) is a test, a setting or a test report: no page shows
// it, whatever its kind. Tailwind's settings are the page's own styles.
func testOrReport(rel string) bool {
	low := strings.ToLower(rel)
	base := path.Base(low)
	for _, mark := range []string{".test.", ".spec.", ".config.", ".e2e."} {
		if strings.Contains(base, mark) && !strings.HasPrefix(base, "tailwind.") {
			return true
		}
	}
	if name := strings.TrimSuffix(base, path.Ext(base)); strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test") {
		return true // pytest's and Go's
	}
	for _, dir := range strings.Split(path.Dir(low), "/") {
		switch dir {
		case "test", "tests", "__tests__", "spec", "e2e", "cypress", "coverage", "htmlcov":
			return true
		}
	}
	return false
}

// serverCode reports whether a script is a server's or a tool's, by its
// name (server.js) or the folder it is in (server, api, routes,
// middleware, bin, migrations, and a Node project's scripts): it draws no
// page, even in a web project.
func serverCode(root, rel string) bool {
	low := strings.ToLower(rel)
	for _, dir := range strings.Split(path.Dir(low), "/") {
		switch dir {
		case "server", "api", "routes", "middleware", "bin", "migrations":
			return true
		case "scripts":
			if _, err := os.Stat(filepath.Join(root, "package.json")); err == nil {
				return true
			}
		}
	}
	return strings.TrimSuffix(path.Base(low), path.Ext(low)) == "server"
}

// fileHead is the start of a file, enough for its imports.
func fileHead(p string) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	return b
}

// webDeps are the packages that make a package.json a web project's: the
// ones of the pages a browser shows. A server's alone (express) do not:
// the pages it serves are found by their own files (.html, .ejs, .hbs).
var webDeps = []string{"react", "react-dom", "vue", "svelte", "vite", "next", "nuxt", "astro", "@angular/core", "preact", "solid-js", "lit",
	"webpack", "parcel", "three", "phaser", "pixi.js", "jquery", "alpinejs", "htmx.org", "@sveltejs/kit"}

// packageDeps are a package.json's dependencies of every kind.
func packageDeps(root string) map[string]bool {
	b, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil
	}
	var pkg map[string]json.RawMessage
	if json.Unmarshal(b, &pkg) != nil {
		return nil
	}
	deps := map[string]bool{}
	for _, k := range []string{"dependencies", "devDependencies", "peerDependencies"} {
		var m map[string]any
		if json.Unmarshal(pkg[k], &m) == nil {
			for d := range m {
				deps[d] = true
			}
		}
	}
	return deps
}

// electronApp reports whether the project is an Electron app.
func electronApp(root string) bool { return packageDeps(root)["electron"] }

// webProject reports whether the project makes web pages: it has an HTML
// file at its top or one folder down (not a test report's or a build's),
// or its package.json is a web one's.
func webProject(root string) bool {
	deps := packageDeps(root)
	for _, d := range webDeps {
		if deps[d] {
			return true
		}
	}
	top, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	isPage := func(name string) bool {
		e := strings.ToLower(filepath.Ext(name))
		return e == ".html" || e == ".htm"
	}
	for _, e := range top {
		if !e.IsDir() && isPage(e.Name()) {
			return true
		}
	}
	for _, e := range top {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || notPages[strings.ToLower(e.Name())] {
			continue
		}
		sub, err := os.ReadDir(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		for _, f := range sub {
			if !f.IsDir() && isPage(f.Name()) {
				return true
			}
		}
	}
	return false
}

// notPages are folders whose HTML files are no page of the project's own:
// packages, test reports and build output.
var notPages = map[string]bool{"node_modules": true, "vendor": true, "coverage": true, "htmlcov": true, "dist": true, "build": true}

// markFile records a change the edit tool made to the file p, from what
// it held before (old, nil for a file it made) to what it holds now.
func markFile(env *Env, p string, old, new []byte, made bool) {
	env.State.inRoot(env.Root)
	d := ChangeOf(env.Root, p, old, new, made)
	d.By = "edit"
	env.State.MarkChange(p, d)
}

// MarkDiff records each file a patch from git diff changes, with what it
// did to it, as changes of the work; keep says which of them (by absolute
// path) to record, nil for all. With since set, each is recorded at its
// own modification time when that is after since (a change Kyro learns of
// later), else now. A file Kyro keeps for itself (a plan, a check script,
// a file the user sent by remote control), a picture (most often the
// model's own screenshot of the work, which counts as one when read) and
// the project's data (dataFiles: a command wrote it, the program at work)
// are left out. It gives how many it recorded.
func MarkDiff(env *Env, patch string, keep func(abs string) bool, since time.Time) int {
	return MarkDiffBy(env, patch, keep, since, "")
}

// MarkDiffBy is MarkDiff of the changes one call made, by (as the model
// is told it).
func MarkDiffBy(env *Env, patch string, keep func(abs string) bool, since time.Time, by string) int {
	return markDiff(env, patch, keep, since, by, "")
}

// markDiff is MarkDiffBy of the changes a command made ("" for changes
// no command made): the project's data it wrote by name with something in
// it is a change of the work (commandData).
func markDiff(env *Env, patch string, keep func(abs string) bool, since time.Time, by, command string) int {
	env.State.inRoot(env.Root)
	files := patchFiles(patch)
	var rels []string
	for _, f := range files {
		rels = append(rels, f.path)
	}
	data := commandData(env, rels, command)
	n := 0
	for _, f := range files {
		abs := filepath.Join(env.Root, filepath.FromSlash(f.path))
		if notWork(env.Root, abs, f.path) || data[f.path] || keep != nil && !keep(abs) {
			continue
		}
		d := f.delta
		d.Gone, d.By = f.gone, by
		var now []byte
		var at time.Time
		if !f.gone {
			now = fileHead(abs)
			if fi, err := os.Stat(abs); err == nil && !since.IsZero() && fi.ModTime().After(since) {
				at = fi.ModTime()
			}
		}
		d.Screen = screenOf(env.Root, abs, now)
		env.State.MarkChangeAt(abs, d, at)
		n++
	}
	return n
}

// notWork reports whether a file (abs, and rel relative to the project
// with forward slashes) is no part of the work a change of it needs
// proof for: a file Kyro keeps for itself or a picture.
func notWork(root, abs, rel string) bool {
	return IsPlanFile(root, abs) || IsCheckFile(root, abs) || uploadFile(rel) || pictureFile(rel)
}

// uploadFile reports whether a file (relative to the project, with forward
// slashes) is one the user sent by remote control: theirs, not the work's.
func uploadFile(rel string) bool {
	return strings.HasPrefix(strings.ToLower(rel), ".kyro/uploads/")
}

// pictureFile reports whether a file is a picture: a PNG, JPEG, GIF, WebP,
// BMP or icon.
func pictureFile(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico":
		return true
	}
	return false
}

// patchFile is one file of a patch: its path (relative, with forward
// slashes), what was done to it, and whether it was deleted.
type patchFile struct {
	path  string
	delta Delta
	gone  bool
}

// patchFiles reads a patch as git diff writes it, file by file. A file's
// ---/+++ lines come before its first hunk (@@): after it, a line that
// starts so is a removed "-- " or an added "++ " line.
func patchFiles(patch string) []patchFile {
	var out []patchFile
	var cur *patchFile
	ext := ""
	hunks := false        // the current file's hunks have begun
	var openA, openB bool // a /* */ comment open on the old side and the new, from the hunk's start
	for _, l := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			out = append(out, patchFile{path: headerPath(strings.TrimPrefix(l, "diff --git ")), delta: Delta{Sized: true, Quiet: true}})
			cur = &out[len(out)-1]
			ext = changeExt(cur.path)
			hunks = false
		case cur == nil:
		case strings.HasPrefix(l, "@@"):
			hunks, openA, openB = true, false, false
		case !hunks && strings.HasPrefix(l, "new file mode"):
			cur.delta.Made = true
		case !hunks && strings.HasPrefix(l, "deleted file mode"):
			cur.gone = true
		case !hunks && strings.HasPrefix(l, "Binary files "):
			cur.delta.Sized, cur.delta.Quiet = false, false
		case !hunks && (strings.HasPrefix(l, "+++ ") || strings.HasPrefix(l, "--- ")):
			if p := patchPath(l[4:]); p != "" {
				cur.path = p
				ext = changeExt(p)
			}
		case !hunks:
		case strings.HasPrefix(l, "+"):
			cur.delta.Added++
			cur.delta.Quiet = cur.delta.Quiet && commentLine(ext, l[1:], openB)
			openB = blockAfter(l[1:], openB)
		case strings.HasPrefix(l, "-"):
			cur.delta.Removed++
			cur.delta.Quiet = cur.delta.Quiet && commentLine(ext, l[1:], openA)
			openA = blockAfter(l[1:], openA)
		case strings.HasPrefix(l, " "):
			openA, openB = blockAfter(l[1:], openA), blockAfter(l[1:], openB)
		}
	}
	return out
}

// headerPath is the file a diff --git line names: a/X b/X, with the two
// the same as no renames are looked for.
func headerPath(rest string) string {
	if strings.HasPrefix(rest, `"`) {
		if i := strings.Index(rest, `" `); i > 0 {
			return patchPath(rest[:i+1])
		}
	}
	if n := len(rest); n >= 5 && (n-1)%2 == 0 {
		return strings.TrimPrefix(rest[:(n-1)/2], "a/")
	}
	if a, _, ok := strings.Cut(rest, " b/"); ok {
		return strings.TrimPrefix(a, "a/")
	}
	return rest
}

// patchPath is the path of a ---/+++ line, "" for /dev/null.
func patchPath(s string) string {
	s = strings.TrimRight(s, "\t")
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
	}
	if s == "/dev/null" {
		return ""
	}
	if len(s) > 2 && (s[:2] == "a/" || s[:2] == "b/") {
		return s[2:]
	}
	return s
}

// WindowShotsWork reports whether a window of a program can be pictured
// here: on Windows always; on macOS with screencapture; on Linux with a
// display, xdotool and ImageMagick's import.
var WindowShotsWork = func() bool {
	switch runtime.GOOS {
	case "windows":
		return true
	case "darwin":
		_, err := exec.LookPath("screencapture")
		return err == nil
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	_, e1 := exec.LookPath("import")
	_, e2 := exec.LookPath("xdotool")
	return e1 == nil && e2 == nil
}
