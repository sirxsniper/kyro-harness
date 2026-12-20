package tui

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func write(t *testing.T, root, rel, body string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	os.Chtimes(p, when, when)
	return p
}

func TestListAndMatchFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "cmd/kyro/main.go", "", 3*time.Hour)
	write(t, root, "internal/tui/model.go", "", 2*time.Hour)
	write(t, root, "internal/tui/mention.go", "", time.Hour)
	write(t, root, "docs/domain.md", "", 4*time.Hour)
	write(t, root, "node_modules/x/main.go", "", 0)
	write(t, root, ".git/HEAD", "", 0)
	files := listProjectFiles(root, 100)
	if len(files) != 4 {
		t.Fatalf("want 4 files (skipping .git and node_modules), got %+v", files)
	}
	if files[0].rel != "internal/tui/mention.go" {
		t.Fatalf("newest first: %+v", files[0])
	}
	got := matchFiles(files, "", 10)
	if strings.Join(got, ",") != "internal/tui/mention.go,internal/tui/model.go,cmd/kyro/main.go,docs/domain.md" {
		t.Fatalf("empty query: %v", got)
	}
	// names first (newest first), then paths, then letters in order
	got = matchFiles(files, "ma", 10)
	if strings.Join(got, ",") != "cmd/kyro/main.go,docs/domain.md" {
		t.Fatalf("name matches: %v", got)
	}
	got = matchFiles(files, "TUI", 10)
	if strings.Join(got, ",") != "internal/tui/mention.go,internal/tui/model.go" {
		t.Fatalf("path matches, any case: %v", got)
	}
	got = matchFiles(files, "tumod", 10)
	if strings.Join(got, ",") != "internal/tui/model.go" {
		t.Fatalf("fuzzy: %v", got)
	}
	if got := matchFiles(files, "zzz", 10); len(got) != 0 {
		t.Fatalf("no match: %v", got)
	}
	if got := matchFiles(files, "", 2); len(got) != 2 {
		t.Fatalf("limit: %v", got)
	}
}

func TestMentionAtAndComplete(t *testing.T) {
	cases := []struct {
		text      string
		cur       int // -1 = end
		ok        bool
		query     string
		tok       string
		completed string
	}{
		{"explain @mai", -1, true, "mai", "@mai", "explain @cmd/main.go "},
		{"@", -1, true, "", "@", "@cmd/main.go "},
		{"mail me@home", -1, false, "", "", ""},
		{"see @a.go ", -1, false, "", "", ""},
		{"see @mo and more", 7, true, "mo", "@mo", "see @cmd/main.go and more"},
		{"see @mod.go then", 6, true, "m", "@mod.go", "see @cmd/main.go then"},
		{`open @"my fi`, -1, true, "my fi", `@"my fi`, "open @cmd/main.go "},
		{"line one\n@x", -1, true, "x", "@x", "line one\n@cmd/main.go "},
	}
	for _, c := range cases {
		rs := []rune(c.text)
		cur := c.cur
		if cur < 0 {
			cur = len(rs)
		}
		start, end, q, ok := mentionAt(rs, cur)
		if ok != c.ok || q != c.query {
			t.Errorf("%q: got ok=%v q=%q", c.text, ok, q)
			continue
		}
		if !ok {
			continue
		}
		if tok := string(rs[start:end]); tok != c.tok {
			t.Errorf("%q: token %q, want %q", c.text, tok, c.tok)
		}
		out, at := completeMention(rs, start, end, "cmd/main.go")
		if string(out) != c.completed {
			t.Errorf("%q: completed %q, want %q", c.text, string(out), c.completed)
		}
		if string(out[at-1:at]) != " " {
			t.Errorf("%q: cursor should follow the space, at %d", c.text, at)
		}
	}
	out, _ := completeMention([]rune("@sh"), 0, 3, "shots/My Shot.png")
	if string(out) != `@"shots/My Shot.png" ` {
		t.Fatalf("paths with spaces are quoted: %q", string(out))
	}
}

func TestMentionPathsAndResolve(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n", 0)
	write(t, root, "My Shot.png", "x", 0)
	got := mentionPaths(`look at @main.go. and @"My Shot.png", me@example.com @ @missing`)
	if strings.Join(got, "|") != `main.go.|My Shot.png|missing` {
		t.Fatalf("got %q", got)
	}
	if p, ok := resolveMention(root, "main.go."); !ok || filepath.Base(p) != "main.go" {
		t.Fatalf("trailing full stop: %q %v", p, ok)
	}
	if p, ok := resolveMention(root, "main.go's"); !ok || filepath.Base(p) != "main.go" {
		t.Fatalf("possessive: %q %v", p, ok)
	}
	if _, ok := resolveMention(root, "missing"); ok {
		t.Fatal("missing files are not mentions")
	}
}

func TestBuildInput(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n\nfunc main() {}\n", 0)
	write(t, root, "notes.md", "use ```code``` here\n", 0)
	write(t, root, "shot.png", "\x89PNG\r\n\x1a\nfake", 0)
	write(t, root, "bin.dat", "a\x00b", 0)
	big := strings.Repeat("0123456789abcdef\n", 20000) // 340 KB
	write(t, root, "big.log", big, 0)
	os.MkdirAll(filepath.Join(root, "src"), 0o755)

	text := "explain @main.go and @notes.md with @shot.png, again @main.go; @bin.dat @src @big.log"
	in, atts, warns := buildInput(root, text)
	if in.Text != text {
		t.Fatalf("text changed: %q", in.Text)
	}
	if len(atts) != 4 {
		t.Fatalf("want main.go, notes.md, shot.png, big.log: %+v", atts)
	}
	if !strings.HasPrefix(in.Prompt, "[Attached file: main.go]\n```go\npackage main\n\nfunc main() {}\n```\n\n[Attached file: notes.md]\n````markdown\nuse ```code``` here\n````\n\n") {
		t.Fatalf("prompt start: %q", in.Prompt[:200])
	}
	if !strings.HasSuffix(in.Prompt, "\n\n"+text) {
		t.Fatal("the message goes after the files")
	}
	if strings.Count(in.Prompt, "[Attached file: main.go]") != 1 {
		t.Fatal("a file mentioned twice is attached once")
	}
	if len(in.Images) != 1 || in.Images[0].MIME != "image/png" || in.Images[0].Note != "shot.png" {
		t.Fatalf("images: %+v", in.Images)
	}
	if !strings.Contains(in.Prompt, "[Attached file: big.log, the first 200 KB of 333 KB; read_file reads the rest]") {
		t.Fatal("big files are cut and say so")
	}
	if i := strings.Index(in.Prompt, "[Attached file: big.log"); len(in.Prompt[i:]) > maxTextAttach+500 {
		t.Fatal("big file not cut at 200 KB")
	}
	if len(warns) != 2 || !strings.Contains(warns[0], "bin.dat is not a text file") || !strings.Contains(warns[1], "@src is a folder") {
		t.Fatalf("warnings: %q", warns)
	}
	if typed, ok := session.TypedText(in.Prompt); !ok || typed != text {
		t.Fatalf("the typed text must be readable back: %q", typed)
	}
	sum := attachSummary(atts)
	if sum != "@main.go 29 B · @notes.md 20 B · @shot.png image · @big.log 200 KB of 333 KB" {
		t.Fatalf("summary: %q", sum)
	}

	plain, atts, _ := buildInput(root, "no files here, mail me@x.com")
	if plain.Prompt != "" || len(atts) != 0 || len(plain.Images) != 0 {
		t.Fatalf("nothing to attach: %+v", plain)
	}
}

// A large picture attached, pasted or dropped goes scaled to 2000 pixels on
// its long edge; the copy sent is the one kept in the history.
func TestAttachedPicturesAreScaled(t *testing.T) {
	root := t.TempDir()
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1800, 3600)), nil)
	os.WriteFile(filepath.Join(root, "photo.jpg"), b.Bytes(), 0o644)
	in, atts, _ := buildInput(root, "look at @photo.jpg")
	if len(in.Images) != 1 || len(atts) != 1 || in.Images[0].MIME != "image/jpeg" {
		t.Fatalf("images: %+v", in.Images)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(in.Images[0].Data))
	if err != nil || format != "jpeg" || cfg.Width != 1000 || cfg.Height != 2000 {
		t.Fatalf("sent %d×%d %s (%v), want 1000×2000 jpeg", cfg.Width, cfg.Height, format, err)
	}
	if atts[0].size != int64(len(in.Images[0].Data)) {
		t.Fatalf("the size shown is not the size sent: %d", atts[0].size)
	}
}

func TestSplitPastedAndPastedImages(t *testing.T) {
	cases := map[string][]string{
		`/tmp/a.png`:                          {"/tmp/a.png"},
		`/Users/me/My\ Shot\ 1.png`:           {"/Users/me/My Shot 1.png"},
		`'/home/me/My Shot.png' `:             {"/home/me/My Shot.png"},
		`"/home/me/My Shot.png"`:              {"/home/me/My Shot.png"},
		"/a/one.png /b/two\\ 2.jpg\n/c/3.gif": {"/a/one.png", "/b/two 2.jpg", "/c/3.gif"},
		`'it'\''s.png'`:                       {"it's.png"},
	}
	for in, want := range cases {
		got := splitPasted(in, true)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := splitPasted(`"C:\Users\me\shot.png"`, false); len(got) != 1 || got[0] != `C:\Users\me\shot.png` {
		t.Errorf("windows paths keep backslashes: %q", got)
	}

	root := t.TempDir()
	a := write(t, root, "My Shot.png", "x", 0)
	b := write(t, root, "pics/b.JPG", "x", 0)
	write(t, root, "notes.txt", "x", 0)
	// A dropped path with a space as the terminal writes it: \ before the
	// space, or in double quotes on Windows, where \ parts the folders.
	esc := strings.ReplaceAll(a, " ", `\ `)
	if runtime.GOOS == "windows" {
		esc = `"` + a + `"`
	}
	if got := pastedImages(root, esc+" '"+b+"'\n"); len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("two dropped pictures: %q", got)
	}
	// file:///home/me/My%20Shot.png, and file:///C:/Users/me/My%20Shot.png
	// on Windows.
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(a)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	if got := pastedImages(root, u.String()); len(got) != 1 || got[0] != a {
		t.Fatalf("file URL %s: %q", u.String(), got)
	}
	if got := pastedImages(root, "pics/b.JPG"); len(got) != 1 {
		t.Fatalf("relative path: %q", got)
	}
	for _, s := range []string{"notes.txt", esc + " notes.txt", "missing.png", "look at this picture", ""} {
		if got := pastedImages(root, s); got != nil {
			t.Errorf("%q must stay text, got %q", s, got)
		}
	}
	if got := mentionFor(root, a); got != `@"My Shot.png"` {
		t.Fatalf("mention inside the project: %q", got)
	}
	if got := mentionFor(root, "/elsewhere/x.png"); got != "@/elsewhere/x.png" {
		t.Fatalf("mention outside the project: %q", got)
	}
}

func TestParseOSAPNG(t *testing.T) {
	data := []byte("\x89PNG\r\n\x1a\nrest")
	out := "«data PNGf" + strings.ToUpper(hex.EncodeToString(data)) + "»\n"
	got, err := parseOSAPNG(out)
	if err != nil || string(got) != string(data) {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := parseOSAPNG("some text"); err != errNoImage {
		t.Fatalf("no picture: %v", err)
	}
	if _, err := parseOSAPNG("«data PNGf00112233»"); err != errNoImage {
		t.Fatalf("not a PNG: %v", err)
	}
}

func TestUserLineShowsAttachments(t *testing.T) {
	line := strings.TrimSuffix(ansi.Strip(renderUserWith("explain this", "@main.go 2 KB · @shot.png image", 80)), "\n")
	if !strings.HasPrefix(line, " › explain this  @main.go 2 KB · @shot.png image") || len([]rune(line)) != 80 {
		t.Fatalf("got %q", line)
	}
	narrow := strings.Split(strings.TrimSuffix(ansi.Strip(renderUserWith("explain this please", "@internal/tui/model.go 40 KB", 40)), "\n"), "\n")
	if len(narrow) != 2 || strings.TrimSpace(narrow[1]) != "@internal/tui/model.go 40 KB" {
		t.Fatalf("attachments go on their own line when they do not fit: %q", narrow)
	}
}

// fakeServer streams the same short reply to every request.
func fakeServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"}}]}\n\ndata: [DONE]\n\n")
	}))
}

func TestRewindTakesTheTurnOffTheScreen(t *testing.T) {
	srv := fakeServer()
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.width = 80
	m.emit(static("header"))
	for _, s := range []string{"first", "second", "third"} {
		m.markTurn()
		m.emit(func(w int) string { return renderUser(s, w) })
		if err := a.Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		m.emit(static("reply to " + s))
	}
	m.doRewind(1, "second", false, true)
	got := printedText(m)
	if len(got) != 4 || got[0] != "header" || !strings.Contains(got[1], "first") || got[2] != "reply to first" {
		t.Fatalf("screen after rewind: %q", got)
	}
	if !strings.Contains(strings.Join(strings.Fields(got[3]), " "), "Your message is back in the input box") {
		t.Fatalf("missing notice: %q", got[3])
	}
	if m.ta.Value() != "second" {
		t.Fatalf("input box: %q", m.ta.Value())
	}
	if n := len(a.Turns()); n != 1 {
		t.Fatalf("agent turns: %d", n)
	}
	if _, ok := m.turnAt[1]; ok {
		t.Fatal("screen marks after the cut must go")
	}
}

func TestResizeRedraws(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	if !m.sized || m.drawnWidth != 100 || m.drawnHeight != 30 {
		t.Fatal("first size draws the start screen")
	}
	if _, cmd := m.Update(teaSize(100, 50)); cmd == nil || m.resizeSeq != 1 {
		t.Fatal("a height change while the conversation is short lays the window out again")
	}
	if _, cmd := m.Update(resizeDoneMsg{seq: m.resizeSeq}); cmd == nil || m.drawnHeight != 50 {
		t.Fatal("the height change is redrawn after the settle delay")
	}
	for range 80 {
		m.emit(func(int) string { return "a line of the conversation" })
	}
	if _, cmd := m.Update(teaSize(90, 50)); cmd == nil || m.resizeSeq != 2 {
		t.Fatal("a width change schedules a redraw")
	}
	m.Update(teaSize(100, 50)) // back to the drawn size before the redraw ran
	if _, cmd := m.Update(resizeDoneMsg{seq: m.resizeSeq}); cmd != nil {
		t.Fatal("nothing to redraw at the size already drawn")
	}
	m.Update(teaSize(70, 50))
	if _, cmd := m.Update(resizeDoneMsg{seq: m.resizeSeq}); cmd == nil || m.drawnWidth != 70 {
		t.Fatal("the redraw runs after the settle delay")
	}
	seq := m.resizeSeq
	if _, cmd := m.Update(teaSize(70, 60)); cmd != nil || m.resizeSeq != seq {
		t.Fatal("a taller window once the conversation fills it must not redraw")
	}
	// A shorter one is redrawn: the terminal keeps its bottom row, and rows
	// of the view may have gone into its scrollback.
	if _, cmd := m.Update(teaSize(70, 40)); cmd == nil || m.resizeSeq != seq+1 {
		t.Fatal("a shorter window does not schedule a redraw")
	}
	if _, cmd := m.Update(resizeDoneMsg{seq: m.resizeSeq}); cmd == nil || m.drawnHeight != 40 {
		t.Fatal("the shorter window is not redrawn after the settle delay")
	}
}

func teaSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }

// The count and then the turn's time, written as every other time is
// (turnMeta(0, d) is the time alone).
func TestTurnMetaCountsOneToolCall(t *testing.T) {
	if got, want := turnMeta(1, 32*time.Second), "1 tool call · "+turnMeta(0, 32*time.Second); got != want {
		t.Errorf("turnMeta(1) = %q, want %q", got, want)
	}
	if got, want := turnMeta(5, 29*time.Second), "5 tool calls · "+turnMeta(0, 29*time.Second); got != want {
		t.Errorf("turnMeta(5) = %q, want %q", got, want)
	}
}

func TestToolCountSingular(t *testing.T) {
	if toolCount(1) != "1 tool" || toolCount(3) != "3 tools" {
		t.Fatalf("toolCount gives %q and %q", toolCount(1), toolCount(3))
	}
}

func TestClosingATallMenuRedrawsTheConversation(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	m.View()
	if m.hiddenGap(viewRows(m.view())) {
		t.Fatal("the start screen has blank rows above the input but nothing hidden")
	}
	for range 40 {
		m.emit(func(int) string { return "a line of the conversation" })
	}
	m.View()
	idle := m.viewTop
	if h := viewRows(m.view()); m.hiddenGap(h-1) || m.hiddenGap(h-3) || !m.hiddenGap(h-4) {
		t.Fatal("a row or two above the input is space; more is a gap to fill")
	}
	items := make([]pickItem, 30)
	for i := range items {
		items[i] = pickItem{Label: fmt.Sprintf("item %d", i)}
	}
	m.pick = &picker{title: "Settings", items: items}
	m.View()
	if m.viewTop >= idle {
		t.Fatalf("a tall menu scrolls the window: top %d, before %d", m.viewTop, idle)
	}
	m.lastReflow = time.Time{}
	m.pick = nil
	before := m.onScreen
	if m.Update(tickMsg(time.Now())); m.lastReflow.IsZero() {
		t.Fatal("closing the menu redraws the conversation")
	}
	if m.onScreen != before || m.viewTop != 0 {
		t.Fatalf("after the redraw: %d rows printed (was %d), top %d", m.onScreen, before, m.viewTop)
	}
	m.View()
	m.lastReflow = time.Time{}
	if m.Update(tickMsg(time.Now())); !m.lastReflow.IsZero() {
		t.Fatal("one redraw is enough")
	}
}

// While Kyro works, a large gap left by a closed panel (a subagent that
// finished) is filled too, but never mid-stream and at most every two
// seconds; a small one waits for the end of the turn.
func TestGapFilledWhileWorking(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	m.View()
	for range 40 {
		m.emit(func(int) string { return "a line of the conversation" })
	}
	m.View()
	items := make([]pickItem, 30)
	for i := range items {
		items[i] = pickItem{Label: fmt.Sprintf("item %d", i)}
	}
	m.pick = &picker{title: "Settings", items: items}
	m.View()
	m.pick = nil
	m.running = true

	m.lastReflow = time.Now().Add(-time.Second)
	if m.Update(tickMsg(time.Now())); time.Since(m.lastReflow) < 500*time.Millisecond {
		t.Fatal("at most one redraw every two seconds while working")
	}
	m.lastReflow = time.Time{}
	m.live.WriteString("streaming")
	if m.Update(tickMsg(time.Now())); !m.lastReflow.IsZero() {
		t.Fatal("never in the middle of streamed text")
	}
	m.live.Reset()
	if m.Update(tickMsg(time.Now())); m.lastReflow.IsZero() {
		t.Fatal("a large gap is filled while working")
	}
}
