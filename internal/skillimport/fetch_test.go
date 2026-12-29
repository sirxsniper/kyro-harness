package skillimport

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("KYRO_TEST_SLEEPER") == "1" {
		// A "git" that never ends, for the watchdog.
		time.Sleep(20 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// Every git call of an import carries the settings that keep a sign-in
// window and a terminal prompt away, and the hooks, links and line-ending
// changes out.
func TestGitNoPromptFlags(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"skills/pdf/SKILL.md": skillMD("pdf", "PDFs.", "x")})
	var mu sync.Mutex
	var calls [][2][]string
	gitCalls = func(args, env []string) {
		mu.Lock()
		calls = append(calls, [2][]string{args, env})
		mu.Unlock()
	}
	defer func() { gitCalls = nil }()
	if _, err := env.add(Request{Source: "git:" + repo, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	if len(calls) < 5 {
		t.Fatalf("git calls: %d", len(calls))
	}
	for _, c := range calls {
		args := strings.Join(c[0], " ")
		for _, want := range []string{"-c credential.interactive=never", "-c core.symlinks=false", "-c core.autocrlf=false", "-c core.hooksPath=", "-c protocol.allow=never", "-c protocol.https.allow=always", "-c core.longpaths=true"} {
			if !strings.Contains(args, want) {
				t.Fatalf("a git call lacks %q: %s", want, args)
			}
		}
		envs := strings.Join(c[1], "\n")
		for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_LFS_SKIP_SMUDGE=1"} {
			if !strings.Contains(envs, want) {
				t.Fatalf("a git call's environment lacks %s", want)
			}
		}
		for _, kv := range c[1] {
			if strings.HasPrefix(strings.ToUpper(kv), "GIT_ASKPASS=") {
				t.Fatalf("GIT_ASKPASS is left out: %s", kv)
			}
		}
	}
}

// Line endings are never rewritten: a .gitattributes asking for CRLF and
// core.autocrlf=true in git's own settings change nothing; the files are
// upstream's bytes.
func TestCheckoutKeepsBytes(t *testing.T) {
	env := newEnv(t)
	global := filepath.Join(t.TempDir(), "gitconfig")
	write(t, global, "[core]\n\tautocrlf = true\n")
	files := map[string]string{
		".gitattributes":                "* text eol=crlf\n",
		"skills/sh/SKILL.md":            skillMD("sh", "Shell scripts.", "line one\nline two"),
		"skills/sh/scripts/run.sh":      "#!/bin/sh\necho hi\n",
		"skills/sh/references/notes.md": "a\nb\nc\n",
	}
	repo := gitRepo(t, files)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if _, err := env.add(Request{Source: "git:" + repo, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(env.plugins(), "sh", "skills", "sh")
	for rel, text := range files {
		if !strings.HasPrefix(rel, "skills/sh/") {
			continue
		}
		got := read(t, filepath.Join(dest, filepath.FromSlash(strings.TrimPrefix(rel, "skills/sh/"))))
		blob := run(t, repo, "cat-file", "blob", "HEAD:"+rel)
		if got != text || strings.Contains(got, "\r") || strings.TrimRight(got, "\n") != blob {
			t.Fatalf("%s changed: %q (upstream %q)", rel, got, text)
		}
	}
}

// Links (mode 120000) and submodules (160000) are never checked out.
func TestSymlinkAndSubmoduleEntriesSkipped(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"skills/a/SKILL.md": skillMD("a", "A.", "x"), "skills/a/real.txt": "real\n"})
	blob := hashObject(t, repo, "/etc/passwd")
	run(t, repo, "update-index", "--add", "--cacheinfo", "120000,"+blob+",skills/a/link")
	head := run(t, repo, "rev-parse", "HEAD")
	run(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+head+",skills/a/sub")
	run(t, repo, "commit", "-q", "-m", "link and submodule")
	if _, err := env.add(Request{Source: "git:" + repo, Yes: true}, nil); err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	dest := filepath.Join(env.plugins(), "a", "skills", "a")
	if !exists(filepath.Join(dest, "real.txt")) || exists(filepath.Join(dest, "link")) || exists(filepath.Join(dest, "sub")) {
		entries, _ := os.ReadDir(dest)
		t.Fatalf("installed: %v", entries)
	}
	if !strings.Contains(env.said(), "2 links or submodules are left out") {
		t.Fatalf("said:\n%s", env.said())
	}
}

func hashObject(t *testing.T, repo, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "blob")
	write(t, p, text)
	return run(t, repo, "hash-object", "-w", p)
}

// A whole-repository link reads every skill's name and description before
// the pick, and fetches no script of a skill not picked.
func TestPhase1FindsAllSkillDescriptions(t *testing.T) {
	env := newEnv(t)
	files := map[string]string{}
	big := strings.Repeat("# big script\n", 20000) // ~260 KB each
	for i := 1; i <= 20; i++ {
		dir := fmt.Sprintf("packs/p%d/skills/skill-%02d", i%3, i)
		files[dir+"/SKILL.md"] = skillMD(fmt.Sprintf("skill-%02d", i), fmt.Sprintf("Does thing %d.", i), "body")
		files[dir+"/scripts/run.py"] = big + fmt.Sprint(i)
	}
	repo := gitRepo(t, files)
	ctx := context.Background()
	st, err := env.e.fetch(ctx, Link{Kind: "git", Repo: repo}, env.plugins())
	if err != nil {
		t.Fatal(err)
	}
	defer st.cleanup()
	lay, err := Detect(st.root(), st.names())
	if err != nil || lay.Kind != "skill-collection" || len(lay.Skills) != 20 {
		t.Fatalf("%+v %v", lay, err)
	}
	for _, s := range lay.Skills {
		if !strings.HasPrefix(s.Description, "Does thing ") {
			t.Fatalf("no description for %s", s.Name)
		}
	}
	if n := dirSize(st.dir); n > 1<<20 {
		t.Fatalf("phase 1 fetched %d bytes: scripts came too", n)
	}
	if exists(filepath.Join(st.src, "packs", "p1", "skills", "skill-01", "scripts", "run.py")) {
		t.Fatal("a script was checked out before the pick")
	}
	// The pick question lists all 20 with their descriptions.
	a := &asker{choose: []int{1}, many: [][]int{{0, 4}}}
	res, err := env.add(Request{Source: "git:" + repo}, a)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if !strings.Contains(a.titles[0], "has 20 skills. Install which?") || strings.Count(a.details[0], "Does thing") != 20 {
		t.Fatalf("pick question: %q\n%s", a.titles[0], a.details[0])
	}
	if len(res.Skills) != 2 || res.Bytes > 2<<20 {
		t.Fatalf("installed %v, %d bytes", res.Skills, res.Bytes)
	}
	if a.asked != 2 {
		t.Fatalf("the pick is the question (instructions only): asked %d", a.asked)
	}
}

// A folder link takes only that folder's files: a 30 MB file elsewhere in
// the repository is never fetched.
func TestSparseFetchTakesOnlyThePath(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{
		"skills/pdf/SKILL.md": skillMD("pdf", "PDFs.", "x"),
		"skills/pdf/a.txt":    "a\n",
		"media/video.bin":     string(bytes.Repeat([]byte{7, 1, 9, 3}, 30<<18)),
	})
	st, err := env.e.fetch(context.Background(), Link{Kind: "git", Repo: repo, Path: "skills/pdf"}, env.plugins())
	if err != nil {
		t.Fatal(err)
	}
	defer st.cleanup()
	if err := st.take(""); err != nil {
		t.Fatal(err)
	}
	if n := dirSize(st.dir); n > 1<<20 {
		t.Fatalf("the stage holds %d bytes", n)
	}
	if !exists(filepath.Join(st.root(), "a.txt")) || exists(filepath.Join(st.src, "media", "video.bin")) {
		t.Fatal("wrong files checked out")
	}
}

// The watchdog stops git past the bytes (E7) or the time (E8) an import
// may take.
func TestWatchdogStopsBigFetch(t *testing.T) {
	env := newEnv(t)
	exe, _ := os.Executable()
	t.Setenv("KYRO_TEST_SLEEPER", "1")
	old := watchEvery
	watchEvery = 20 * time.Millisecond
	defer func() { watchEvery = old }()
	for _, c := range []struct {
		lim  Limits
		code string
	}{
		{Limits{MaxDownload: 1 << 20, MaxBytes: 1 << 10, MaxFiles: 10, MaxFile: 1 << 20, Timeout: time.Minute}, "E7"},
		{Limits{MaxDownload: 1 << 20, MaxBytes: 1 << 30, MaxFiles: 10, MaxFile: 1 << 20, Timeout: 50 * time.Millisecond}, "E8"},
	} {
		e := New(Options{Settings: env.s, UserDir: env.plugins(), Git: exe, Limits: c.lim})
		st, err := e.newStage(context.Background(), env.plugins(), Link{Kind: "git", Repo: "https://example.com/r.git"})
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(st.dir, "fetched.pack"), strings.Repeat("x", 4<<10))
		began := time.Now()
		_, err = st.run("", "fetch")
		st.cleanup()
		if Code(err) != c.code || time.Since(began) > 10*time.Second {
			t.Fatalf("want %s, got %v after %v", c.code, err, time.Since(began))
		}
	}
}

// A ref with / in it is told from the folder by the refs the repository has.
func TestRefWithSlash(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"README.md": "x\n"})
	run(t, repo, "checkout", "-q", "-b", "feature/x")
	writeAll(t, repo, map[string]string{"skills/a/SKILL.md": skillMD("a", "A on a branch.", "x")})
	commitAll(t, repo, "on feature/x")
	run(t, repo, "checkout", "-q", "main")
	st, err := env.e.fetch(context.Background(), Link{Kind: "git", Repo: repo, Ref: "feature", Path: "x/skills/a", RefPath: "feature/x/skills/a"}, env.plugins())
	if err != nil {
		t.Fatal(err)
	}
	defer st.cleanup()
	if st.ref != "feature/x" || st.path != "skills/a" || !exists(filepath.Join(st.root(), "SKILL.md")) {
		t.Fatalf("ref %q path %q", st.ref, st.path)
	}
}

func TestShortCommit(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"skills/a/SKILL.md": skillMD("a", "First.", "x")})
	first := run(t, repo, "rev-parse", "HEAD")
	write(t, filepath.Join(repo, "skills", "a", "SKILL.md"), skillMD("a", "Second.", "x"))
	commitAll(t, repo, "second")
	st, err := env.e.fetch(context.Background(), Link{Kind: "git", Repo: repo, Ref: first[:8]}, env.plugins())
	if err != nil {
		t.Fatal(err)
	}
	if st.commit != first || !strings.Contains(read(t, filepath.Join(st.root(), "skills", "a", "SKILL.md")), "First.") {
		t.Fatalf("commit %s", st.commit)
	}
	st.cleanup()
	if _, err := env.e.fetch(context.Background(), Link{Kind: "git", Repo: repo, Ref: "deadbee"}, env.plugins()); Code(err) != "E9" {
		t.Fatalf("an unknown short commit: %v", err)
	}
	if _, err := env.e.fetch(context.Background(), Link{Kind: "git", Repo: repo, Path: "skills/none"}, env.plugins()); Code(err) != "E5" {
		t.Fatalf("a folder that is not there: %v", err)
	}
	if n := leftovers(env.plugins()); len(n) != 0 {
		t.Fatalf("failures leave nothing: %v", n)
	}
}

// zipFile writes a zip with these entries (a mode per name, 0 = a file).
func zipFile(t *testing.T, entries map[string]string, modes map[string]fs.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pack.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, text := range entries {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if m, ok := modes[name]; ok {
			h.SetMode(m)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(text))
	}
	zw.Close()
	write(t, p, buf.String())
	return p
}

func TestZipSlip(t *testing.T) {
	env := newEnv(t)
	outside := filepath.Join(env.plugins(), "evil.txt")
	for _, name := range []string{"../evil.txt", "../../evil.txt", "/abs/evil.txt", "C:/evil.txt", `pdf\..\..\evil.txt`} {
		z := zipFile(t, map[string]string{"pdf/SKILL.md": skillMD("pdf", "PDFs.", "x"), name: "gotcha"}, nil)
		_, err := env.add(Request{Source: z, Yes: true}, nil)
		if err == nil || exists(outside) || exists(filepath.Join(env.plugins(), "pdf")) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if n := leftovers(env.plugins()); len(n) != 0 {
		t.Fatalf("left: %v", n)
	}
}

func TestZipLinkRefused(t *testing.T) {
	env := newEnv(t)
	z := zipFile(t, map[string]string{"pdf/SKILL.md": skillMD("pdf", "PDFs.", "x"), "pdf/link": "/etc/passwd"}, map[string]fs.FileMode{"pdf/link": fs.ModeSymlink | 0o777})
	res, err := env.add(Request{Source: z, Yes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(res.Dir, "skills", "pdf", "link")) || !exists(filepath.Join(res.Dir, "skills", "pdf", "SKILL.md")) {
		t.Fatal("a link entry is never unpacked")
	}
	if !strings.Contains(env.said(), "1 links or submodules are left out") {
		t.Fatalf("said: %s", env.said())
	}
	if r, _ := ReadRecord(res.Dir); r.Kind != "archive" || !strings.HasPrefix(r.Commit, "sha256:") {
		t.Fatalf("record: %+v", r)
	}
}

func TestArchiveCaps(t *testing.T) {
	env := newEnv(t)
	// A bomb: far more unpacked than packed.
	z := zipFile(t, map[string]string{"pdf/SKILL.md": skillMD("pdf", "PDFs.", "x"), "pdf/zeros.bin": strings.Repeat("\x00", 8<<20)}, nil)
	if _, err := env.add(Request{Source: z, Yes: true}, nil); err == nil || !strings.Contains(err.Error(), "100 times") {
		t.Fatalf("bomb: %v", err)
	}
	// Too many files, and one too big.
	many := map[string]string{"pdf/SKILL.md": skillMD("pdf", "PDFs.", "x")}
	for i := 0; i < 30; i++ {
		many[fmt.Sprintf("pdf/f%d.txt", i)] = fmt.Sprint(i)
	}
	e := New(Options{Settings: env.s, UserDir: env.plugins(), Limits: Limits{MaxDownload: 1 << 20, MaxBytes: 1 << 20, MaxFiles: 10, MaxFile: 1 << 20, Timeout: time.Minute}})
	if _, err := e.Add(context.Background(), Request{Source: zipFile(t, many, nil), Yes: true, UserGave: true}, nil); Code(err) != "E7" {
		t.Fatalf("files: %v", err)
	}
	e = New(Options{Settings: env.s, UserDir: env.plugins(), Limits: Limits{MaxDownload: 1 << 20, MaxBytes: 10 << 20, MaxFiles: 100, MaxFile: 1 << 10, Timeout: time.Minute}})
	if _, err := e.Add(context.Background(), Request{Source: zipFile(t, map[string]string{"pdf/SKILL.md": skillMD("pdf", "PDFs.", strings.Repeat("y", 4<<10))}, nil), Yes: true, UserGave: true}, nil); Code(err) != "E7" {
		t.Fatalf("one file: %v", err)
	}
	if n := leftovers(env.plugins()); len(n) != 0 {
		t.Fatalf("left: %v", n)
	}
}

// An archive with two names that differ only in case (one file on Windows
// and macOS), or a name Windows keeps for a device (CONIN$, COM¹), is not
// unpacked; nothing is installed.
func TestArchiveCaseAndDeviceNames(t *testing.T) {
	env := newEnv(t)
	for want, entries := range map[string]map[string]string{
		"differ only in case": {"skills/demo/SKILL.md": skillMD("demo", "D.", "x"), "skills/Demo/notes.md": "x"},
		"cannot hold":         {"skills/demo/SKILL.md": skillMD("demo", "D.", "x"), "skills/demo/CONIN$": "x"},
		"cannot hold ":        {"skills/demo/SKILL.md": skillMD("demo", "D.", "x"), "skills/demo/COM¹.md": "x"},
	} {
		z := zipFile(t, entries, nil)
		_, err := env.add(Request{Source: z, Yes: true}, nil)
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if entries, _ := os.ReadDir(env.plugins()); len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("installed: %v", names)
	}
}
