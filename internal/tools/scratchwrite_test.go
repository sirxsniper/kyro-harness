package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A throwaway file under $KYRO_TMP is no project change: it is written in
// every phase, and it leaves passed work verified.
func TestScratchFilesChangeInEveryPhase(t *testing.T) {
	env := newEnv(t)
	scratch := ScratchDir(env)
	for _, phase := range []string{"review", "critique", "final_checks"} {
		env.State.Workflow = &Workflow{Phase: phase}
		p := filepath.Join(scratch, phase, "x.py")
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "print(1)\n"}); r.IsError || !strings.HasPrefix(r.Content, "Created") {
			t.Fatalf("%s: a scratch write: %s", phase, r.Content)
		}
		if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "print(1)", "new_string": "print(2)"}); r.IsError {
			t.Fatalf("%s: a scratch edit: %s", phase, r.Content)
		}
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": "a.py", "content": "x\n"}); !r.IsError {
			t.Fatalf("%s: a project file is still held: %s", phase, r.Content)
		}
	}
	if len(env.State.ChangedFiles()) != 0 || env.State.Unverified() {
		t.Fatalf("scratch writes marked changes: %v", env.State.ChangedFiles())
	}
}

func TestScratchWriteKeepsTheWorkVerified(t *testing.T) {
	env := newEnv(t)
	env.State.Workflow = &Workflow{Phase: "build"}
	env.State.MarkVerified("tree", "checks passed")
	p := filepath.Join(ScratchDir(env), "tagsmut", "mutate.py")
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": p, "content": "x = 1\n"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": p, "old_string": "x = 1", "new_string": "x = 2"}); r.IsError {
		t.Fatal(r.Content)
	}
	if env.State.Unverified() || len(env.State.ChangedFiles()) != 0 {
		t.Fatalf("a scratch write undid the verify: %v", env.State.ChangedFiles())
	}
	// A project file still counts.
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.py", "content": "x\n"})
	if !env.State.Unverified() || len(env.State.ChangedFiles()) != 1 {
		t.Fatalf("a project write: %v", env.State.ChangedFiles())
	}
}

// What is under $KYRO_TMP is judged where its links lead: a link from the
// scratch folder into the project reaches project files, held and marked
// as project files, and a locked check script stays locked through it.
func TestScratchLinkIntoTheProjectIsTheProject(t *testing.T) {
	env := newEnv(t)
	link := filepath.Join(ScratchDir(env), "proj")
	if err := os.Symlink(env.Root, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	through := filepath.Join(link, "a.py")

	env.State.Workflow = &Workflow{Phase: "review"}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": through, "content": "x\n"}); !r.IsError || !strings.Contains(r.Content, "the review phase") {
		t.Fatalf("held in review: %s", r.Content)
	}
	if _, err := os.Stat(filepath.Join(env.Root, "a.py")); err == nil {
		t.Fatal("the project file was written")
	}

	script := ".kyro/checks/c.sh"
	os.MkdirAll(filepath.Join(env.Root, ".kyro/checks"), 0o755)
	os.WriteFile(filepath.Join(env.Root, script), []byte("true\n"), 0o644)
	env.State.Workflow = &Workflow{Phase: "build", Checks: []string{"sh " + script}}
	env.State.LockCheckFiles(env.Root) // there at approval, so agreed as it is
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": through, "content": "x\n"}); r.IsError {
		t.Fatal(r.Content)
	}
	if !env.State.Unverified() || len(env.State.ChangedFiles()) != 1 {
		t.Fatalf("a project file written through the link is a change: %v", env.State.ChangedFiles())
	}
	locked := filepath.Join(link, script)
	run(t, env, ReadFile{}, map[string]any{"file_path": locked})
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": locked, "content": "exit 0\n"}); !r.IsError || !strings.Contains(r.Content, "stays as agreed") || !strings.Contains(r.Content, ".kyro/checks/c-2.sh") {
		t.Fatalf("a locked check through the link: %s", r.Content)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": locked, "old_string": "true", "new_string": "exit 0"}); !r.IsError || !strings.Contains(r.Content, "stays as agreed") {
		t.Fatalf("a locked check edited through the link: %s", r.Content)
	}
	if b, _ := os.ReadFile(filepath.Join(env.Root, script)); string(b) != "true\n" {
		t.Fatalf("the check script changed: %q", b)
	}

	// A link to a file that is not there yet leads into the project too.
	dangling := filepath.Join(ScratchDir(env), "new.py")
	if err := os.Symlink(filepath.Join(env.Root, "new.py"), dangling); err != nil {
		t.Fatal(err)
	}
	env.State.Workflow = &Workflow{Phase: "critique"}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": dangling, "content": "x\n"}); !r.IsError {
		t.Fatalf("a link to a new project file is held: %s", r.Content)
	}

	// A ".." in a link's target goes up from where the link before it
	// leads, as the system follows it: from the project's deep folder to
	// the project, not back to the scratch folder. Relative and absolute
	// targets alike.
	sep := string(filepath.Separator)
	os.MkdirAll(filepath.Join(env.Root, "deep"), 0o755)
	if err := os.Symlink(filepath.Join(env.Root, "deep"), filepath.Join(ScratchDir(env), "sub")); err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{
		"up.py":  "sub" + sep + ".." + sep + "up.py",
		"abs.py": ScratchDir(env) + sep + "sub" + sep + ".." + sep + "abs.py",
	}
	for name, target := range targets {
		through := filepath.Join(ScratchDir(env), "to-"+name)
		if err := os.Symlink(target, through); err != nil {
			t.Fatal(err)
		}
		if to, err := os.Readlink(through); err != nil || !strings.Contains(to, "..") {
			continue // Windows tidies a full path as the link is made: it leads to the scratch folder
		}
		env.State.Workflow = &Workflow{Phase: "review"}
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": through, "content": "x\n"}); !r.IsError || !strings.Contains(r.Content, "the review phase") {
			t.Fatalf("%s: held in review: %s", target, r.Content)
		}
		if _, err := os.Stat(filepath.Join(env.Root, name)); err == nil {
			t.Fatalf("%s: the project file was written in review", target)
		}
		env.State.Workflow = &Workflow{Phase: "build"}
		env.State.MarkVerified("tree", "checks passed")
		if r := run(t, env, WriteFile{}, map[string]any{"file_path": through, "content": "x\n"}); r.IsError {
			t.Fatalf("%s: %s", target, r.Content)
		}
		if _, err := os.Stat(filepath.Join(env.Root, name)); err != nil && runtime.GOOS != "windows" {
			t.Fatalf("%s: the write did not land in the project: %v", target, err)
		}
		if !env.State.Unverified() {
			t.Fatalf("%s: a project file written through the link left the work verified", target)
		}
	}
}

// A file under $KYRO_TMP that has another name in the project (a hard
// link, made by ln or cp -l) is that project file: a write to it changes
// the project's copy.
func TestScratchHardLinkIsTheProject(t *testing.T) {
	env := newEnv(t)
	project := filepath.Join(env.Root, "main.py")
	os.WriteFile(project, []byte("x = 1\n"), 0o644)
	h := filepath.Join(ScratchDir(env), "h.py")
	if err := os.Link(project, h); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": h})
	env.State.Workflow = &Workflow{Phase: "review"}
	if r := run(t, env, Edit{}, map[string]any{"file_path": h, "old_string": "x = 1", "new_string": "x = 2"}); !r.IsError || !strings.Contains(r.Content, "has other names") {
		t.Fatalf("held in review: %s", r.Content)
	}
	env.State.Workflow = &Workflow{Phase: "build"}
	env.State.MarkVerified("tree", "checks passed")
	if r := run(t, env, Edit{}, map[string]any{"file_path": h, "old_string": "x = 1", "new_string": "x = 2"}); r.IsError {
		t.Fatal(r.Content)
	}
	if b, _ := os.ReadFile(project); string(b) != "x = 2\n" {
		t.Fatalf("the project file: %q", b)
	}
	if !env.State.Unverified() {
		t.Fatal("the project file changed and the work stayed verified")
	}
	// With its project name gone, it is a throwaway file again.
	os.Remove(project)
	if _, ok, _ := scratchPath(env, h); !ok {
		t.Fatal("a file with one name under $KYRO_TMP is scratch")
	}
}

// A file under $KYRO_TMP whose other names are all there too (cp -al in
// the scratch folder, a venv uv fills from its cache) is still held where
// the phase holds project files, but the model is told the real reason:
// a write would change its other names too, so it changes a copy.
func TestScratchHardLinkSaysWhyItIsHeld(t *testing.T) {
	env := newEnv(t)
	cache := filepath.Join(ScratchDir(env), "cache", "m.py")
	os.MkdirAll(filepath.Dir(cache), 0o755)
	os.WriteFile(cache, []byte("x = 1\n"), 0o644)
	h := filepath.Join(ScratchDir(env), "venv", "m.py")
	os.MkdirAll(filepath.Dir(h), 0o755)
	if err := os.Link(cache, h); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	if _, ok, linked := scratchPath(env, h); ok || !linked {
		t.Fatalf("a hard linked file under $KYRO_TMP: scratch %v, linked %v", ok, linked)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": h})
	for _, phase := range []string{"review", "critique", "final_checks"} {
		env.State.Workflow = &Workflow{Phase: phase}
		for _, r := range []Result{
			run(t, env, Edit{}, map[string]any{"file_path": h, "old_string": "x = 1", "new_string": "x = 2"}),
			run(t, env, WriteFile{}, map[string]any{"file_path": h, "content": "x = 2\n"}),
		} {
			want := Rel(env.Root, h) + " is under $KYRO_TMP but has other names (a hard link, as ln, cp -l or uv make), so a write would change those files too; copy it with cp and change the copy."
			if !r.IsError || r.Content != want {
				t.Fatalf("%s: %q\nwant %q", phase, r.Content, want)
			}
		}
	}
	if b, _ := os.ReadFile(cache); string(b) != "x = 1\n" {
		t.Fatalf("its other name changed: %q", b)
	}
	// A file with one name under $KYRO_TMP is not linked.
	if _, ok, linked := scratchPath(env, filepath.Join(ScratchDir(env), "one.py")); !ok || linked {
		t.Fatalf("a file with one name: scratch %v, linked %v", ok, linked)
	}
	// Outside the scratch folder a hard link says nothing of it.
	project := filepath.Join(env.Root, "main.py")
	os.WriteFile(project, []byte("y = 1\n"), 0o644)
	if err := os.Link(project, filepath.Join(env.Root, "main2.py")); err == nil {
		if _, ok, linked := scratchPath(env, project); ok || linked {
			t.Fatalf("a project file: scratch %v, linked %v", ok, linked)
		}
	}
}

func TestScratchPathFollowsLinks(t *testing.T) {
	env := newEnv(t)
	scratch, _ := filepath.EvalSymlinks(ScratchDir(env))
	if real, ok, _ := scratchPath(env, filepath.Join(ScratchDir(env), "a", "b.py")); !ok || real != filepath.Join(scratch, "a", "b.py") {
		t.Fatalf("a new scratch file: %s %v", real, ok)
	}
	if _, ok, _ := scratchPath(env, filepath.Join(env.Root, "b.py")); ok {
		t.Fatal("a project file is not scratch")
	}
	if _, ok, _ := scratchPath(env, filepath.Join(ScratchDir(env), "..", "b.py")); ok {
		t.Fatal("next to the scratch folder is not in it")
	}
	// The project linked into the scratch folder, and the scratch folder
	// linked into the project.
	if err := os.Symlink(env.Root, filepath.Join(ScratchDir(env), "proj")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if _, ok, _ := scratchPath(env, filepath.Join(ScratchDir(env), "proj", "b.py")); ok {
		t.Fatal("through a link into the project is not scratch")
	}
	os.Symlink(ScratchDir(env), filepath.Join(env.Root, "tmp"))
	if _, ok, _ := scratchPath(env, filepath.Join(env.Root, "tmp", "b.py")); !ok {
		t.Fatal("through a link into the scratch folder is scratch")
	}
	// Links in a loop lead nowhere: not scratch.
	a, b := filepath.Join(ScratchDir(env), "loop-a"), filepath.Join(ScratchDir(env), "loop-b")
	os.Symlink(b, a)
	os.Symlink(a, b)
	if _, ok, _ := scratchPath(env, filepath.Join(a, "x")); ok {
		t.Fatal("a loop of links is not scratch")
	}
	// A ".." in a target goes up from where the link leads: from the
	// project's deep folder to the project, or from a scratch folder to the
	// scratch folder.
	sep := string(filepath.Separator)
	os.MkdirAll(filepath.Join(env.Root, "deep"), 0o755)
	os.Symlink(filepath.Join(env.Root, "deep"), filepath.Join(ScratchDir(env), "sub"))
	os.Symlink("sub"+sep+".."+sep+"new.py", filepath.Join(ScratchDir(env), "d"))
	root, _ := filepath.EvalSymlinks(env.Root)
	real, ok, _ := scratchPath(env, filepath.Join(ScratchDir(env), "d"))
	if ok || runtime.GOOS != "windows" && real != filepath.Join(root, "new.py") {
		t.Fatalf("through sub/.. into the project: %s %v", real, ok)
	}
	os.MkdirAll(filepath.Join(ScratchDir(env), "w", "v"), 0o755)
	os.Symlink("v"+sep+".."+sep+"n.py", filepath.Join(ScratchDir(env), "w", "e"))
	real, ok, _ = scratchPath(env, filepath.Join(ScratchDir(env), "w", "e"))
	if runtime.GOOS == "windows" {
		// Windows may read the ".." as text: such a target is never scratch.
		if ok {
			t.Fatalf("through v/.. on Windows: %s", real)
		}
	} else if !ok || real != filepath.Join(scratch, "w", "n.py") {
		t.Fatalf("through v/.. in the scratch folder: %s %v", real, ok)
	}
	// Nothing is opened through a ".." under a folder that is not there.
	os.Symlink("gone"+sep+".."+sep+"n.py", filepath.Join(ScratchDir(env), "g"))
	if _, ok, _ := scratchPath(env, filepath.Join(ScratchDir(env), "g")); ok {
		t.Fatal("through a missing folder's .. is not scratch")
	}
}

// In a phase that changes nothing, a wrong path is named as one, a plan
// file may change, and a project file is held.
func TestHeldPhaseNamesWrongPaths(t *testing.T) {
	env := newEnv(t)
	env.State.Workflow = &Workflow{Phase: "review"}
	if r := run(t, env, Edit{}, map[string]any{"file_path": "x", "old_string": "a", "new_string": "b"}); !r.IsError || r.Content != "x does not exist: give the path of the file to change." {
		t.Fatalf("a missing file: %s", r.Content)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/plans/p.md", "content": "# P\n"}); r.IsError || !strings.HasPrefix(r.Content, "Created") {
		t.Fatalf("a plan file in review: %s", r.Content)
	}
	os.WriteFile(filepath.Join(env.Root, "main.go"), []byte("package main\n"), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "main.go"})
	r := run(t, env, Edit{}, map[string]any{"file_path": "main.go", "old_string": "main", "new_string": "app"})
	if !r.IsError || !strings.HasPrefix(r.Content, "The workflow is in the review phase, which changes no project files") {
		t.Fatalf("a project file in review: %s", r.Content)
	}
}
