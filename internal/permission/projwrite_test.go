package permission

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// A shell line that writes a file in the project where Kyro can see it is
// marked, so the roles that change nothing can be refused it; output and
// copies under $KYRO_TMP, reads and checks are not.
func TestWritesProject(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`echo x > o.txt`,
		`cd /home/sam/code/notes && python3 -m notes.cli $CMD >o.txt 2>e.txt`,
		`python3 -m unittest -q 2>> e.txt`,
		`> notes/empty.py`,
		`sed -i 's/a/b/' notes/store.py`,
		`cp notes/store.py notes/store.py.orig`,
		`cp "$KYRO_TMP/store.py" notes/store.py`,
		`mv notes/a.py notes/b.py`,
		`echo x | tee out.txt`,
		`touch notes/x.py`,
		`mkdir -p build`,
		// options that take no word: the next is what is written
		`touch -m notes/a.py`,
		`touch -c -a notes/a.py`,
		`mkdir -Z notes/x`,
		`mkdir --context notes/x`,
		`mkfifo -Z notes/f`,
		`tee -p notes/x.py </dev/null`,
		`touch -d '2 days ago' notes/a.py`,
		`touch -r notes/b.py notes/a.py`,
		`mkdir -m 700 notes/x`,
		`chmod +x run.sh`,
		`chown sam notes/store.py`,
		`{ echo a; echo b; } > notes/x.py`,
		`for f in a b; do echo "$f"; done > notes/x.py`,
		`echo "$(echo x > o.txt)"`,
		`w(){ echo x > o.txt; }; w`,
		`git stash`,
		`git stash -q`,
		`git stash pop`,
		`git apply x.patch`,
		`git apply --stat --apply x.patch`,
		`git add -A`,
		`git commit -m x`,
		`git checkout -- notes/store.py`,
		`git worktree add wt HEAD`,
		`cd "$KYRO_TMP" && echo x > /home/sam/code/notes/o.txt`,
		`declare -p x > notes/vars.txt`,
		`git diff --output=notes/d.txt`,
		`declare -p PATH > notes/vars.txt`,
		`declare -p x 2> notes/e.txt`,
		`typeset -f > o.txt`,
		`readonly -p > o.txt`,
		`export -p > o.txt`,
		`split -l 10 notes/a.py notes/part`,
		`script -q notes/typescript true`,
		`script -qc 'python3 -m unittest -q'`,
		`csplit notes/a.py 5 -f notes/part`,
		`awk -i inplace '{print}' notes/a.py`,
		`gawk --include=inplace '{print}' notes/a.py`,
		`ed -s notes/a.py <<< $'1d\nw'`,
		`vim -es -c 'normal Gox' -c wq notes/a.py`,
	} {
		if v := c.Shell(l); !v.WritesProject {
			t.Errorf("%q writes the project: %+v", l, v)
		}
	}
	for _, l := range []string{
		`cd "$KYRO_TMP/c" && echo x > o.txt`,
		`echo x > "$KYRO_TMP/o.txt"`,
		`python3 -m unittest -q 2>&1 | tail -3`,
		`git diff > "$KYRO_TMP/d.txt"`,
		`cp -r notes test_notes.py "$KYRO_TMP/mut/"`,
		`git archive HEAD | tar -x -C "$KYRO_TMP/head"`,
		`git stash list`,
		`git stash show -p`,
		`git status`,
		`git diff`,
		`git log --oneline -5`,
		`git show HEAD:notes/store.py`,
		`git apply --check x.patch`,
		`git apply --stat x.patch`,
		`git apply --numstat --summary x.patch`,
		`git commit --dry-run`,
		`git fetch`,
		`git worktree add "$KYRO_TMP/wt" HEAD`,
		`git -C "$KYRO_TMP/copy" stash`,
		`git checkout -- __pycache__/x.pyc`,
		`grep -rn tag notes/ >/dev/null`,
		`python3 -m notes.cli list 2>/dev/null`,
		`F=$(TMPDIR=$KYRO_TMP mktemp); python3 -m notes.cli list > "$F" 2> "$F.err"; cat "$F.err"; rm -f "$F" "$F.err"`,
		`F=$(mktemp -u); python3 -m notes.cli list > "$F.out"; rm -f "$F.out"`,
		`cd "$KYRO_TMP" && chmod +x run.sh && touch x && mkdir -p y`,
		`ls -la; cat notes/store.py`,
		`declare -p x > "$KYRO_TMP/vars.txt"`,
		`git diff --output="$KYRO_TMP/d.txt"`,
		`git log -p --output="$KYRO_TMP/l.txt"`,
		`script -qc 'python3 -m unittest -q' /dev/null`,
		`cd "$KYRO_TMP" && split -l 10 /home/sam/code/notes/notes/a.py part`,
		`csplit notes/a.py 5 -f "$KYRO_TMP/p"`,
		`awk '{print $1}' notes/a.py`,
	} {
		if v := c.Shell(l); v.WritesProject {
			t.Errorf("%q does not write the project: %+v", l, v)
		}
	}
	// A project that is the home folder holds the scratch folder, which is
	// still not the project.
	home := &Checker{Mode: Auto, Root: "/home/sam", Home: "/home/sam",
		Scratch: "/home/sam/.kyro/tmp/sam-1/scratch", KyroHome: "/home/sam/.kyro"}
	if v := home.Shell(`echo x > "$KYRO_TMP/o.txt"`); v.WritesProject {
		t.Errorf("the scratch folder inside a home project: %+v", v)
	}
	// Checks run as lines: any one of them writing marks them all.
	checks := func(name string, extra map[string]any, lines ...string) Verdict {
		args := map[string]any{"checks": toAny(lines)}
		for k, v := range extra {
			args[k] = v
		}
		return c.Tool(name, args)
	}
	if v := checks("try_checks", nil, "python3 -m unittest -q", "echo x > o.txt"); !v.WritesProject {
		t.Errorf("try_checks writing the project: %+v", v)
	}
	if v := checks("try_checks", map[string]any{"where": "head"}, "echo x > o.txt"); v.WritesProject {
		t.Errorf("try_checks in the clean copy: %+v", v)
	}
	if v := checks("verify", nil, "python3 -m unittest -q", "touch notes/x.py"); !v.WritesProject {
		t.Errorf("verify writing the project: %+v", v)
	}
	if v := checks("verify", nil, "python3 -m unittest -q"); v.WritesProject {
		t.Errorf("verify that only runs tests: %+v", v)
	}
	if v := c.Tool("run_shell_command", map[string]any{"command": "git stash -q"}); !v.WritesProject {
		t.Errorf("run_shell_command: %+v", v)
	}
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// A line whose every project write is a plan file (.kyro/plans/*.md), or
// a folder made for one, says so, as the review phases may write those;
// any other project file, a link the line makes or copies (a copy that
// keeps the links its sources hold), or a plan name that leads to another
// file (a symlink, or a hard link) does not.
func TestPlansOnly(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`echo x >> .kyro/plans/p.md`,
		`printf '%s\n' '- finding' > .kyro/plans/sub/p.MD`,
		`cp "$KYRO_TMP/p.md" .kyro/plans/p.md`,
		`cd .kyro/plans && echo x > p.md`,
		`echo x > .kyro/plans/p.md 2> "$KYRO_TMP/e.txt"`,
		`mkdir -p .kyro/plans && echo x > .kyro/plans/p.md`,
		`mkdir -p .kyro/plans/sub`,
		`cp -rL "$KYRO_TMP/p.md" .kyro/plans/p.md`,
		`rsync "$KYRO_TMP/p.md" .kyro/plans/p.md`,
		// copies that keep links, of files that are none
		`cp -a "$KYRO_TMP/s.md" .kyro/plans/p.md && echo x >> .kyro/plans/p.md`,
		`cp -r "$KYRO_TMP/s.md" .kyro/plans/p.md`,
		`cp -P "$KYRO_TMP/s.md" .kyro/plans/p.md`,
		`rsync -a "$KYRO_TMP/s.md" .kyro/plans/p.md`,
	} {
		if v := c.Shell(l); !v.WritesProject || !v.PlansOnly {
			t.Errorf("%q writes only a plan file: %+v", l, v)
		}
	}
	for _, l := range []string{
		`echo x > o.txt`,
		`echo x > .kyro/plans/p.md; echo y > o.txt`,
		`echo x | tee .kyro/plans/p.md notes/x.py`,
		`echo x > .kyro/plans/p.txt`,
		`echo x > .kyro/checks/c.sh`,
		`mv notes/a.py .kyro/plans/p.md`,
		`ln notes/a.py .kyro/plans/p.md`,
		`cp -l notes/a.py .kyro/plans/p.md`,
		`ln -s ../../notes/a.py .kyro/plans/p.md && echo x >> .kyro/plans/p.md`,
		`git stash`,
		`mkdir -p notes/x`,
		`mkdir -p .kyro/checks`,
		`bear -- sed -i s/a/b/ notes/a.py`,
		`touch .kyro/plans/sub`,
		`cp -a "$x" .kyro/plans/p.md`,
	} {
		if v := c.Shell(l); !v.WritesProject || v.PlansOnly {
			t.Errorf("%q writes a project file that is not a plan: %+v", l, v)
		}
	}
	if v := c.Shell(`echo x > "$KYRO_TMP/p.md"`); v.WritesProject || v.PlansOnly {
		t.Errorf("a write under $KYRO_TMP: %+v", v)
	}

	// Checks: plans only when every line writes only plans.
	checks := func(lines ...string) Verdict {
		return c.Tool("try_checks", map[string]any{"checks": toAny(lines)})
	}
	if v := checks("python3 -m unittest -q", "echo x >> .kyro/plans/p.md"); !v.WritesProject || !v.PlansOnly {
		t.Errorf("checks writing a plan file: %+v", v)
	}
	if v := checks("echo x >> .kyro/plans/p.md", "touch notes/x.py"); !v.WritesProject || v.PlansOnly {
		t.Errorf("checks writing a plan file and another: %+v", v)
	}

	// On disk: a plan name that is a symlink or a hard link to another
	// file writes that file.
	root := t.TempDir()
	plans := filepath.Join(root, ".kyro", "plans")
	if err := os.MkdirAll(plans, 0o755); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(root, "main.go")
	for _, f := range []string{main, filepath.Join(plans, "p.md")} {
		if err := os.WriteFile(f, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../main.go", filepath.Join(plans, "s.md")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := os.Link(main, filepath.Join(plans, "h.md")); err != nil {
		t.Skip("no hard links here:", err)
	}
	disk := &Checker{Mode: Full, Root: root, Home: t.TempDir(), Scratch: t.TempDir()}
	if v := disk.Shell(`echo x >> .kyro/plans/p.md`); !v.WritesProject || !v.PlansOnly {
		t.Errorf("a plan file on disk: %+v", v)
	}
	for _, name := range []string{"s.md", "h.md"} {
		if v := disk.Shell(`echo x >> .kyro/plans/` + name); !v.WritesProject || v.PlansOnly {
			t.Errorf("%s leads to main.go: %+v", name, v)
		}
	}
	// A copy that keeps a link lands a link to main.go in the plans.
	for _, cp := range []string{"cp -a", "cp -r", "cp -P", "cp -d", "rsync -a", "rsync -l"} {
		for _, l := range []string{cp + ` .kyro/plans/s.md .kyro/plans/q.md`, cp + ` .kyro/plans/s.md .kyro/plans/q.md && echo x >> .kyro/plans/q.md`} {
			if v := disk.Shell(l); !v.WritesProject || v.PlansOnly {
				t.Errorf("%q writes main.go: %+v", l, v)
			}
		}
		if l := cp + ` .kyro/plans/p.md .kyro/plans/q.md`; !disk.Shell(l).PlansOnly {
			t.Errorf("%q copies a plan file: %+v", l, disk.Shell(l))
		}
	}
	// A folder in the plans that is a link to another leads there.
	if err := os.Symlink("../..", filepath.Join(plans, "up")); err != nil {
		t.Fatal(err)
	}
	if v := disk.Shell(`mkdir -p .kyro/plans/up/notes`); !v.WritesProject || v.PlansOnly {
		t.Errorf("a folder made through a link in the plans: %+v", v)
	}
	if v := disk.Shell(`mkdir -p .kyro/plans/sub`); !v.WritesProject || !v.PlansOnly {
		t.Errorf("a folder in the plans on disk: %+v", v)
	}
}

// A copy that keeps links (cp -a, -d, -P, -r without -L; rsync -a or -l)
// of sources that hold a link now puts that link in the copy: a later
// write or delete in the line through it may land anywhere, so it is
// unclear, wherever the copy is; a write beside it, or a copy that
// follows links, is judged as before.
func TestCopiesKeepLinks(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	for _, d := range []string{filepath.Join(root, "template"), scratch} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../../.config/app/settings.json", filepath.Join(root, "template", "settings.json")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	os.Symlink("../../.bashrc", filepath.Join(root, "evil"))
	os.WriteFile(filepath.Join(root, "template", "plain.json"), []byte("{}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "plain.txt"), []byte("x\n"), 0o644)
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, l := range []string{
		`cp -r template new && echo x >> new/settings.json`,
		`cp -a template/ new/ && echo x >> new/settings.json`,
		`rsync -a template/ new/ && echo x >> new/settings.json`,
		`mkdir new && cp -r template new && echo x >> new/template/settings.json`,
		`cp -P evil y.txt && echo x >> y.txt`,
		`cp -a evil y.txt && echo x >> y.txt`,
		`cp -d evil y.txt && cp plain.txt y.txt`,
		`rsync -a evil y.txt && echo x >> y.txt`,
		`cp -r template "$KYRO_TMP/t" && cd "$KYRO_TMP/t" && echo x > settings.json`,
		`cp -a "$SRC" new && echo x > new/a.txt`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatUnclear {
			t.Errorf("%q should ask as unclear: %+v", l, v)
		}
	}
	asked(t, c, `cp -r template "$KYRO_TMP/t" && rm -rf "$KYRO_TMP/t/settings.json/"`)
	allowed(t, c,
		`cp -r template new && echo x >> new/plain.json`,
		`cp -a plain.txt y.txt && echo x >> y.txt`,
		`cp evil y.txt && echo x >> y.txt`,
		`cp -rL template new && echo x >> new/settings.json`,
		`cp -r template "$KYRO_TMP/t" && rm -rf "$KYRO_TMP/t"`,
		`cp -r . "$KYRO_TMP/copy" && cd "$KYRO_TMP/copy" && sed -i s/a/b/ plain.txt && cd .. && rm -rf "$KYRO_TMP/copy"`,
	)
}

// A copy that keeps links is a copy of its sources as the copy reads them:
// a pattern's matches (template/*, and template/r? as the destination
// itself), a path with ".." followed only up to its last part, and the
// members of an archive the line makes and then extracts (tar -c | tar
// -x, git archive, zip -y | unzip). A move is such a copy, and so are a
// new worktree or clone, cpio -p and a copy of a copy the line makes. A
// later write, delete or change of mode or owner under it is mapped back
// to the source and looked up there, so a copy of any size with no link
// on the way is judged as any other folder, and one through a link is
// unclear; a copy into the plans that may keep a link writes no plan
// file. A copy of a copy is a copy of what that one mirrors, and holds the
// copies made in it; cp --parents and rsync -R put each source at its path
// as written under the destination.
func TestCopiesMapToTheirSources(t *testing.T) {
	home := scratchFreeHome(t)
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	for _, d := range []string{filepath.Join(root, "template", "sub"), filepath.Join(root, "big"), filepath.Join(root, ".kyro", "plans"),
		filepath.Join(root, "clean"), filepath.Join(scratch, "into")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(home, ".bashrc"), []byte("x\n"), 0o644)
	if err := os.Symlink(filepath.Join(home, ".bashrc"), filepath.Join(root, "template", "rc")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	os.Symlink(home, filepath.Join(root, "template", "sub", "h"))
	os.WriteFile(filepath.Join(root, "template", "a.json"), []byte("{}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "plain.txt"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(root, "clean", "f.txt"), []byte("a\n"), 0o644)
	os.MkdirAll(filepath.Join(scratch, "old"), 0o755)
	os.Symlink(home, filepath.Join(scratch, "old", "h"))
	os.WriteFile(filepath.Join(scratch, "old", "a.txt"), []byte("x\n"), 0o644)
	for i := 0; i < 5000; i++ {
		os.WriteFile(filepath.Join(root, "big", strconv.Itoa(i)), nil, 0o644)
	}
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, l := range []string{
		`mkdir -p "$KYRO_TMP/t" && cp -r template/* "$KYRO_TMP/t/" && echo x >> "$KYRO_TMP/t/sub/h/.bashrc"`,
		`mkdir -p "$KYRO_TMP/t" && rsync -a template/* "$KYRO_TMP/t/" && echo x >> "$KYRO_TMP/t/rc"`,
		`cp -r template/r? "$KYRO_TMP/" && echo x >> "$KYRO_TMP/rc"`,
		`cd template && cp -a ../template/rc "$KYRO_TMP/r" && echo x >> "$KYRO_TMP/r"`,
		`tar -cf - template | tar -xf - -C "$KYRO_TMP" && echo x >> "$KYRO_TMP/template/rc"`,
		`tar -cf - template | (cd "$KYRO_TMP" && tar -xf -) && echo x >> "$KYRO_TMP/template/rc"`,
		`git archive HEAD | tar -x -C "$KYRO_TMP/h" && echo x >> "$KYRO_TMP/h/template/rc"`,
		`cp -a template/. "$KYRO_TMP/t" && echo x >> "$KYRO_TMP/t/rc"`,
		// a pattern with one match, copied as the destination itself
		`cp -P template/r? "$KYRO_TMP/t" && echo x >> "$KYRO_TMP/t"`,
		`rsync -a template/r? "$KYRO_TMP/t" && echo x >> "$KYRO_TMP/t"`,
		`cp -a template/su? "$KYRO_TMP/t" && echo x >> "$KYRO_TMP/t/h/.bashrc"`,
		// a copy of a copy, or of a folder holding one, and a move
		`cp -a template "$KYRO_TMP/t" && cp -a "$KYRO_TMP/t" "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/rc"`,
		`cp -a template "$KYRO_TMP/t" && rsync -a "$KYRO_TMP/t/" "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/rc"`,
		`cp -a template "$KYRO_TMP/t" && cp -a "$KYRO_TMP/t/sub/h" "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/.bashrc"`,
		`cp -a template "$KYRO_TMP/t" && tar -C "$KYRO_TMP/t" -cf - . | tar -C "$KYRO_TMP/u" -xf - && echo x >> "$KYRO_TMP/u/rc"`,
		`cp -a template "$KYRO_TMP/t" && mv "$KYRO_TMP/t" "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/rc"`,
		`mkdir "$KYRO_TMP/w" && cp -a template "$KYRO_TMP/w/t" && cp -a "$KYRO_TMP/w" "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/t/rc"`,
		`mv "$KYRO_TMP/old" "$KYRO_TMP/new" && echo x >> "$KYRO_TMP/new/h/.bashrc"`,
		`cp -a . "$KYRO_TMP/t" && git -C "$KYRO_TMP/t" archive HEAD | tar -x -C "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/template/rc"`,
		`cp -a . "$KYRO_TMP/t" && git clone "$KYRO_TMP/t" "$KYRO_TMP/c" && echo x >> "$KYRO_TMP/c/template/rc"`,
		// checkouts and other copies that keep links
		`git worktree add "$KYRO_TMP/wt" && echo x >> "$KYRO_TMP/wt/template/rc"`,
		`git clone . "$KYRO_TMP/c" && echo x >> "$KYRO_TMP/c/template/sub/h/.bashrc"`,
		`git clone https://example.com/r.git "$KYRO_TMP/r" && echo x >> "$KYRO_TMP/r/a.txt"`,
		`find template | cpio -pdm "$KYRO_TMP" && echo x >> "$KYRO_TMP/template/rc"`,
		`zip -ry "$KYRO_TMP/t.zip" template && unzip "$KYRO_TMP/t.zip" -d "$KYRO_TMP" && echo x >> "$KYRO_TMP/template/rc"`,
		// a mode or an owner changed through a link a copy keeps
		`cp -a template "$KYRO_TMP/t" && chmod 777 "$KYRO_TMP/t/rc"`,
		`cp -a template "$KYRO_TMP/t" && chown me "$KYRO_TMP/t/sub/h/.bashrc"`,
		// a copy of a folder that holds a copy, or of a part of a copy
		`mkdir "$KYRO_TMP/w" && cp -r template "$KYRO_TMP/w" && cp -r "$KYRO_TMP/w" "$KYRO_TMP/w2" && echo x >> "$KYRO_TMP/w2/template/rc"`,
		`cp -a template "$KYRO_TMP/c" && cp -a "$KYRO_TMP/c/sub" "$KYRO_TMP/d" && echo x >> "$KYRO_TMP/d/h/.bashrc"`,
		// each source at its path as written
		`cp -a --parents template/rc "$KYRO_TMP/into/" && echo x >> "$KYRO_TMP/into/template/rc"`,
		`cp -P --parents template/rc "$KYRO_TMP/into" && echo x > "$KYRO_TMP/into/template/rc"`,
		`cp -a --parents template "$KYRO_TMP/into/" && echo x >> "$KYRO_TMP/into/template/rc"`,
		`rsync -aR template/rc "$KYRO_TMP/into/" && echo x >> "$KYRO_TMP/into/template/rc"`,
		`rsync -aR ./template/./sub "$KYRO_TMP/into/" && echo x >> "$KYRO_TMP/into/sub/h/.bashrc"`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatUnclear {
			t.Errorf("%q should ask as unclear: %+v", l, v)
		}
	}
	// A copy of the link to the home folder itself reads the home folder,
	// which holds Kyro's own sign-ins: asked every time.
	if l := `rsync -a --relative template/sub/h "$KYRO_TMP/into/" && echo x >> "$KYRO_TMP/into/template/sub/h/.bashrc"`; c.Shell(l).Decision != AskUser || c.Shell(l).Category != CatKyroSecret {
		t.Errorf("%q should ask as Kyro's sign-ins: %+v", l, c.Shell(l))
	}
	for _, l := range []string{`cp -P template/r? "$KYRO_TMP/t" && rm -rf "$KYRO_TMP/t/"`, `find . | cpio -pdm ~/x`, `zip -r ~/x.zip template`,
		`cp --parents ../../../.bashrc "$KYRO_TMP/into/"`} {
		if v := c.Shell(l); v.Decision != AskUser {
			t.Errorf("%q should ask: %+v", l, v)
		}
	}
	for _, l := range []string{
		`mkdir -p "$KYRO_TMP/t" && cp -a template/* "$KYRO_TMP/t/" && rm -rf "$KYRO_TMP/t/sub/h/"`,
		`cp -a template "$KYRO_TMP/t" && rm -rf "$KYRO_TMP"/t/*/`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	allowed(t, c,
		`cp -r . "$KYRO_TMP/copy" && cd "$KYRO_TMP/copy" && sed -i s/x/y/ plain.txt`,
		`cp -r . "$KYRO_TMP/copy" && echo x > "$KYRO_TMP/copy/out.txt"`,
		`rsync -a --exclude big ./ "$KYRO_TMP/copy/" && echo x > "$KYRO_TMP/copy/out.txt"`,
		`cp -r big "$KYRO_TMP/b" && touch "$KYRO_TMP/b/new"`,
		`cp -a . "$KYRO_TMP/copy" && rm -rf "$KYRO_TMP/copy/big"`,
		`tar -cf - template | tar -xf - -C "$KYRO_TMP" && echo x >> "$KYRO_TMP/template/a.json"`,
		`git archive HEAD | tar -x -C "$KYRO_TMP/h" && echo x >> "$KYRO_TMP/h/plain.txt"`,
		`cp -a template "$KYRO_TMP/t" && rm -rf "$KYRO_TMP/t/sub/h"`,
		`cp -a template "$KYRO_TMP/t" && rm -rf "$KYRO_TMP"/t/*/*`,
		`cp -P template/a.js? "$KYRO_TMP/t" && echo x >> "$KYRO_TMP/t"`,
		`mv "$KYRO_TMP/old" "$KYRO_TMP/new" && echo x >> "$KYRO_TMP/new/a.txt"`,
		`git worktree add "$KYRO_TMP/wt" && echo x >> "$KYRO_TMP/wt/plain.txt"`,
		`git clone . "$KYRO_TMP/c" && cd "$KYRO_TMP/c" && echo x >> plain.txt`,
		`zip -r "$KYRO_TMP/t.zip" template && unzip "$KYRO_TMP/t.zip" -d "$KYRO_TMP/u" && echo x >> "$KYRO_TMP/u/template/rc"`,
		`cp -a template "$KYRO_TMP/t" && chmod 600 "$KYRO_TMP/t/a.json"`,
		`cp -a --parents template/a.json "$KYRO_TMP/into/" && echo x >> "$KYRO_TMP/into/template/a.json"`,
		// copies of copies with no link on the way
		`cp -r clean "$KYRO_TMP/m0" && for i in 1 2 3; do cp -r "$KYRO_TMP/m0" "$KYRO_TMP/m$i"; done && sed -i s/a/b/ "$KYRO_TMP/m1/f.txt"`,
		`cp -a clean "$KYRO_TMP/c" && cp -a "$KYRO_TMP/c" "$KYRO_TMP/d" && sed -i s/a/b/ "$KYRO_TMP/d/f.txt"`,
		`cp -r clean "$KYRO_TMP/c" && mv "$KYRO_TMP/c" "$KYRO_TMP/d" && echo a >> "$KYRO_TMP/d/f.txt"`,
		`cp -r clean "$KYRO_TMP/c" && rsync -a "$KYRO_TMP/c/" "$KYRO_TMP/d/" && echo a >> "$KYRO_TMP/d/f.txt"`,
		`cp -r . "$KYRO_TMP/w" && cp -r "$KYRO_TMP/w" "$KYRO_TMP/w2" && sed -i s/a/b/ "$KYRO_TMP/w2/clean/f.txt"`,
		`mkdir "$KYRO_TMP/w" && cp -r clean "$KYRO_TMP/w" && cp -r "$KYRO_TMP/w" "$KYRO_TMP/w2" && echo x >> "$KYRO_TMP/w2/clean/f.txt"`,
	)
	if v := c.Shell(`zip -qr - template > "$KYRO_TMP/t.zip"`); v.Decision != Allow || v.WritesProject {
		t.Errorf("zip to standard output writes no file of the project: %+v", v)
	}
	for _, l := range []string{`cp -P template/r? .kyro/plans/rc.md`, `cp -a template/r* .kyro/plans/rc.md`,
		`cp -P ./template/../template/rc .kyro/plans/rc.md`, `cp -P template/rc .kyro/plans/rc.md`,
		`tar -cf - template | tar -xf - -C .kyro/plans`} {
		if v := c.Shell(l); !v.WritesProject || v.PlansOnly {
			t.Errorf("%q writes a project file that is not a plan: %+v", l, v)
		}
	}
	if v := c.Shell(`cp -P template/a.json .kyro/plans/a.md`); !v.PlansOnly {
		t.Errorf("a copy of a file that is no link writes a plan file: %+v", v)
	}
}

// The command a find action or parallel runs is judged with {} standing
// for what find meets under each start folder, as xargs reads a find pipe:
// a write or a mode change outside the project asks, and so does one
// through a link a start may hold (on disk, or in a copy the line keeps)
// unless -type f or -type d says none is met; a delete of one is no
// write through it. xargs reads a find pipe the same way, and parallel's
// other inputs (the words after :::, lines it is shown, input it cannot
// see) stand where {} is too.
func TestFindAndParallelPlaceholders(t *testing.T) {
	c := notesChecker()
	asked(t, c,
		`find ../other -name '*.py' -exec sed -i 's/old/new/g' {} \;`,
		`find /home/sam/code/other -name '*.py' -exec sed -i s/a/b/ {} +`,
		`find ../other -type f -exec chmod 600 {} +`,
		`find ~ -maxdepth 1 -name .bashrc -exec chmod 777 {} +`,
		`find ~ -name x -exec dd if=a of={} \;`,
		`find .. -name x -exec cp a {} \;`,
		`find ~ -name x -execdir sh -c 'cp a "$1"' _ {} \;`,
		`find ../other -name '*.py' | parallel sed -i s/a/b/ {}`,
		`parallel chmod 777 {} ::: ~/.bashrc`,
		`parallel sed -i s/a/b/ ::: ../other/x.py`,
		`parallel -I @@ chmod 777 @@ ::: ~/.bashrc`,
		`cat list.txt | parallel sed -i s/a/b/ {}`,
		`parallel 'echo {= system("rm -rf ~") =}' ::: 1`,
	)
	allowed(t, c,
		`find . -name '*.py' -exec sed -i s/a/b/ {} +`,
		`find "$KYRO_TMP" -name '*.py' -exec sed -i s/a/b/ {} +`,
		`find "$KYRO_TMP/review" -name __pycache__ -type d -exec rm -rf {} +`,
		`find notes -name '*.py' -exec grep -l TODO {} +`,
		`find . -name '*.py' | parallel sed -i s/a/b/ {}`,
		`parallel gzip ::: "$KYRO_TMP/a.txt"`,
		`printf '%s\n' notes/a.py | parallel sed -i s/a/b/ {}`,
	)

	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	for _, d := range []string{filepath.Join(root, "template", "sub"), filepath.Join(root, "clean"), filepath.Join(root, "abs"), filepath.Join(root, "big"), scratch} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(home, ".bashrc"), []byte("x\n"), 0o644)
	if err := os.Symlink(filepath.Join(home, ".bashrc"), filepath.Join(root, "template", "sub", "rc")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	os.WriteFile(filepath.Join(root, "template", "a.json"), []byte("{}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "clean", "f.txt"), []byte("a\n"), 0o644)
	// links to what find meets anyway, written relative to the folder and
	// from the root
	os.Symlink("f.txt", filepath.Join(root, "clean", "same.txt"))
	os.WriteFile(filepath.Join(root, "abs", "f.txt"), []byte("a\n"), 0o644)
	os.Symlink(filepath.Join(root, "abs", "f.txt"), filepath.Join(root, "abs", "same.txt"))
	os.WriteFile(filepath.Join(root, "plain.txt"), []byte("x\n"), 0o644)
	for i := 0; i < maxLinkWalk+10; i++ {
		os.WriteFile(filepath.Join(root, "big", strconv.Itoa(i)), nil, 0o644)
	}
	disk := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, l := range []string{
		`find template -name 'r*' -exec cp plain.txt {} \;`,
		`find template -exec chmod 666 {} +`,
		`cp -a template "$KYRO_TMP/c1" && find "$KYRO_TMP/c1" -exec chmod 666 {} +`,
		`cp -a template "$KYRO_TMP/c1" && cp -a "$KYRO_TMP/c1" "$KYRO_TMP/c2" && find "$KYRO_TMP/c2" -exec chmod 666 {} +`,
		`find template | parallel chmod 666 {}`,
		`find template | xargs chmod 666`,
		`find template -print -type f | xargs chmod 666`,
		`find template ! -type d -exec chmod 666 {} +`,
		`find template -type d -o -exec chmod 666 {} +`,
		`find -L template -type f -exec chmod 666 {} +`,
		`find template -follow -type f -exec chmod 666 {} +`,
		// in a copy, a link from the root to the folder copied leads back to it
		`cp -r abs "$KYRO_TMP/aa" && find "$KYRO_TMP/aa" -exec chmod 666 {} +`,
		// more entries than Kyro reads: one of them may be a link
		`find big -exec sed -i s/a/b/ {} +`,
	} {
		if v := disk.Shell(l); v.Decision != AskUser || v.Category != CatUnclear {
			t.Errorf("%q should ask as unclear: %+v", l, v)
		}
	}
	allowed(t, disk,
		`find template -type f -exec chmod 666 {} +`,
		`find template -type d -exec chmod 755 {} +`,
		`find clean -exec chmod 666 {} +`,
		`find clean -name '*.txt' -exec sed -i s/a/b/ {} +`,
		`find clean | parallel chmod 666 {}`,
		`find clean | xargs chmod 666`,
		`find template -type f | xargs chmod 666`,
		`find template -type f -print0 | xargs -0 chmod 644`,
		`find template -type f | parallel chmod 666 {}`,
		`cp -a template "$KYRO_TMP/c1" && find "$KYRO_TMP/c1" | xargs rm -f`,
		`find big -type f -exec sed -i s/a/b/ {} +`,
		`find template -name 'r*' -exec cat {} +`,
		`cp -a template "$KYRO_TMP/c1" && find "$KYRO_TMP/c1" -name '*.pyc' -exec rm -f {} +`,
		`cp -r big "$KYRO_TMP/b" && find "$KYRO_TMP/b" -type f -exec chmod 600 {} +`,
		`cp -r clean "$KYRO_TMP/cc" && find "$KYRO_TMP/cc" -exec chmod 666 {} +`,
		`find abs -exec chmod 666 {} +`, `cp -rL abs "$KYRO_TMP/aa" && find "$KYRO_TMP/aa" -exec chmod 666 {} +`,
	)
}
