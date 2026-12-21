package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// Kyro's own scratch folder ($KYRO_TMP): its throwaway files can be written,
// run and deleted in Auto without a question; nothing outside it gains.
func TestScratchFolder(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	linked := makeLink(t, filepath.Join(root, "main.go"), filepath.Join(scratch, "link")) &&
		makeLink(t, root, filepath.Join(scratch, "proj"))

	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`rm -rf "$KYRO_TMP/crit"`,
		`rm -f "$KYRO_TMP"/*.json`,
		`rm -rf "$KYRO_TMP"`,
		`rm -f ${KYRO_TMP}/a.txt`,
		`rmdir "$KYRO_TMP/d"`,
		`cd "$KYRO_TMP/crit" && echo hi > p.txt && chmod 444 p.txt && rm -f p.txt`,
		`mkdir -p "$KYRO_TMP/c" && cat > "$KYRO_TMP/c/t.sh" <<'EOF2'
echo hi
EOF2
bash "$KYRO_TMP/c/t.sh"`,
		`python3 "$KYRO_TMP/probe.py"`,
		`echo x > "$KYRO_TMP/out.txt"`,
		`mount`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	outside := []string{
		`rm -f "$KYRO_TMP/../../../code/app/main.go"`, // climbs out
		`rm -f "$KYRO_TMP/a" main.go`,                 // one target is outside
		`rm -rf "$KYRO_TMP/../approvals"`,             // Kyro's own records next to it
		`rm -f /tmp/x.json`,                           // the system temp folder is not Kyro's
		`rm -f main.go`,                               // the project
		`mount /dev/sdb1 /mnt`,
	}
	if linked {
		outside = append(outside,
			`rm -f "$KYRO_TMP/link"`,   // a link to a project file is judged as that file
			`rm -rf "$KYRO_TMP/proj/"`, // through a link into the project
		)
	}
	for _, cmd := range outside {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}

	// Ask mode still asks before anything is deleted, even there.
	ask := &Checker{Mode: Ask, Root: root, Home: home, Scratch: scratch}
	if v := ask.Shell(`rm -rf "$KYRO_TMP/crit"`); v.Decision != AskUser {
		t.Errorf("Ask mode: %+v", v)
	}
	// Without a scratch folder, $KYRO_TMP stays unknown.
	none := &Checker{Mode: Auto, Root: root, Home: home}
	if v := none.Shell(`rm -rf "$KYRO_TMP/crit"`); v.Decision == Allow {
		t.Errorf("unknown scratch: %+v", v)
	}
	// A scratch folder that is the home folder, the project or holds them is
	// not a scratch folder.
	for _, bad := range []string{home, root, filepath.Dir(home), "/"} {
		c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: bad}
		if v := c.Shell(`rm -rf "$KYRO_TMP"`); v.Decision == Allow {
			t.Errorf("scratch %s: %+v", bad, v)
		}
	}
}

// What reviewers and critics really run in the scratch folder: loops over
// fixed names, a mktemp file with its .out beside it, git with its pager
// turned off. Each is allowed only where every path it can name is
// throwaway; the look-alikes that could reach anything else still ask.
func TestScratchLoopsTempSuffixesAndPagers(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp") // what mktemp makes has no space in it, whatever this machine's TMPDIR
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`cd $KYRO_TMP && for m in lower renumber fields; do rm -rf m_$m; cp -r c m_$m; done`,
		`for m in regex lower; do rm -rf "$KYRO_TMP/mut_$m"; done; ls "$KYRO_TMP"`,
		`for m in a b; do rm -rf "$KYRO_TMP/$m"; done; for m in c d; do echo "$m"; done`,
		`cd $KYRO_TMP/c && F=$(mktemp); echo x > $F.out; rm -f $F* "$F".err "$F.log"`,
		`git -c core.pager=cat diff --stat`,
		`git -c core.pager= log -n 3`,
		`git -c pager.log=false log -n 3`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`for m in main.go util.go; do rm -f $m; done`,                                 // project files
		`for m in a ..; do rm -rf "$KYRO_TMP/$m"; done`,                               // climbs out of the scratch folder
		`for m in a b; do m=/etc; rm -rf "$KYRO_TMP/$m"; done`,                        // set again in the body
		`for m in a b; do for m in c d; do :; done; rm -rf "$KYRO_TMP/$m"; done`,      // an inner loop rebinds it
		`for m in a b; do rm -rf "$KYRO_TMP/$m"; done; read m; rm -rf "$KYRO_TMP/$m"`, // read sets it from outside
		`for m in "a b" c; do rm -rf $KYRO_TMP/$m; done`,                              // a value that splits
		`for m in $(ls); do rm -rf "$KYRO_TMP/$m"; done`,                              // values made at run time
		`F=$(mktemp); rm -f $F*`,                                                      // empty F would delete * in the project
		`cd $KYRO_TMP && F=$(mktemp) && rm -f $F/../x`,                                // a slash in the suffix
		`cd $KYRO_TMP && F=$(mktemp) && rm -f $F$G`,                                   // a second variable
		`git -c core.pager='rm -rf ~' log`,
		`git -c core.sshCommand=cat fetch`,
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}
}

// A line that sets $KYRO_TMP (or HOME, TMPDIR, PWD) itself cannot pass a
// project path off as the scratch folder: the value is unknown from then on,
// in shells it starts too.
func TestScratchVariableSetByTheLineIsNotTrusted(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.MkdirAll(scratch, 0o700)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`KYRO_TMP=` + root + `; rm -rf "$KYRO_TMP/src"`,
		`export KYRO_TMP=` + root + ` && rm -rf "$KYRO_TMP/src"`,
		`for KYRO_TMP in ` + root + `; do rm -rf "$KYRO_TMP/src"; done`,
		`read KYRO_TMP; rm -rf "$KYRO_TMP/src"`,
		`bash -c 'KYRO_TMP=` + root + `; rm -rf "$KYRO_TMP/src"'`,
		`KYRO_TMP=` + root + `; bash -c 'rm -rf "$KYRO_TMP/src"'`,
		`HOME=` + root + `/..; rm -rf "$HOME/.kyro/tmp/app/scratch/x"`,
		`PWD=/; rm -rf "$PWD/etc"`,
		`eval "KYRO_TMP=$P"; rm -rf "$KYRO_TMP/src"`,
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}
	// Using it as Kyro set it stays allowed.
	if v := auto.Shell(`rm -rf "$KYRO_TMP/crit" && mkdir -p "$KYRO_TMP/crit"`); v.Decision != Allow {
		t.Errorf("plain use: %+v", v)
	}
}

// A throwaway copy of the project in the scratch folder: putting its files
// back or cleaning it asks nothing; moving its branches or reaching the real
// repository still does.
func TestScratchCopyGit(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(filepath.Join(scratch, "copy"), 0o700)
	linked := makeLink(t, root, filepath.Join(scratch, "proj"))
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`git -C "$KYRO_TMP/copy" checkout -- notes/store.py`,
		`cd "$KYRO_TMP/copy" && git checkout HEAD -- . && git clean -fd`,
		`git -C $KYRO_TMP/copy restore notes/cli.py`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	real := []string{
		`git checkout -- notes/store.py`,                                                         // the project itself
		`git -C "$KYRO_TMP/copy" reset --hard`,                                                   // moves a branch
		`git -C "$KYRO_TMP/copy" checkout -B main -- .`,                                          // makes a branch
		`git -C "$KYRO_TMP/copy" --work-tree=` + filepath.ToSlash(root) + ` checkout -- .`,       // the project's files
		`GIT_DIR=` + filepath.ToSlash(root) + `/.git git -C "$KYRO_TMP/copy" checkout -- .`,      // the project's repository
		`export GIT_WORK_TREE=` + filepath.ToSlash(root) + `; git -C "$KYRO_TMP/copy" clean -fd`, // set earlier in the line
	}
	if linked {
		real = append(real, `git -C "$KYRO_TMP/proj" checkout -- .`) // a link into the project
	}
	for _, cmd := range real {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}
}

// env NAME=$value runs like NAME=$value before the command; a mktemp file in
// a folder named at run time is still new, so deleting exactly "$F" asks
// nothing, but not unquoted.
func TestEnvAssignmentsAndMktempFolders(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(filepath.Join(scratch, "x"), 0o700)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`H=$(mktemp -u); env NOTES_FILE=$H python3 -m notes.cli list`,
		`/usr/bin/time -f "%e s" env NOTES_FILE=$H python3 -m notes.cli export > "$KYRO_TMP/x/out"`,
		`cd "$KYRO_TMP/x" && F=$(mktemp -p "$PWD"); echo a > "$F"; rm -f "$F" err.txt`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`env PATH=$P ls`,
		`env LD_PRELOAD=$L python3 -c 1`,
		`cd "$KYRO_TMP/x" && F=$(mktemp -p "$PWD"); rm -f $F`, // unquoted: the folder may hold spaces
		`F=$(mktemp -p "$PWD"); rm -f "$F" main.go`,           // another target in the project
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}
}

// Putting back Python's compiled caches asks nothing; anything else among
// the paths, a wildcard or a branch switch still asks.
func TestRestoringBytecode(t *testing.T) {
	root := t.TempDir()
	auto := &Checker{Mode: Auto, Root: root, Home: t.TempDir()}
	for _, cmd := range []string{
		`git checkout -- __pycache__ notes/__pycache__`,
		`git restore notes/__pycache__/cli.cpython-313.pyc`,
		`git -C ` + root + ` restore notes/__pycache__`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`git checkout -- __pycache__ notes/cli.py`,
		`git checkout -- .`,
		`git restore '*.pyc'`,
		`git checkout -f main -- __pycache__`,
		`git restore --source HEAD~3 __pycache__`,
		`git checkout -- __pycache__/../notes/cli.py`,
		`git reset --hard`,
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}
}

// try_checks is judged as its commands run in its folder.
func TestTryChecksJudgedInItsFolder(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(filepath.Join(root, "build"), 0o755)
	os.MkdirAll(filepath.Join(scratch, "copy", "build"), 0o700)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	tool := func(where string, checks ...string) Decision {
		var list []any
		for _, c := range checks {
			list = append(list, c)
		}
		return auto.Tool("try_checks", map[string]any{"where": where, "checks": list}).Decision
	}
	if d := tool("", "python3 -m unittest -q", "grep -q x README.md"); d != Allow {
		t.Errorf("plain checks in the project: %v", d)
	}
	if d := tool("$KYRO_TMP/copy", "rm -rf build && make"); d != Allow {
		t.Errorf("a delete inside the scratch copy: %v", d)
	}
	if d := tool("head", "rm -rf build"); d != Allow {
		t.Errorf("a delete inside the clean copy: %v", d)
	}
	if d := tool("", "rm -rf build"); d == Allow {
		t.Error("a delete in the project still asks")
	}
	if d := tool("$KYRO_TMP/copy", `eval "$X"`); d == Allow {
		t.Error("code built at run time still asks")
	}
	if d := tool(root, "true"); d == Allow {
		t.Error("a folder outside the scratch folder is not trusted")
	}
}

// find that deletes only under the scratch folder asks nothing; following
// links, a start outside it, or the project still asks.
func TestFindDeletesInScratch(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(filepath.Join(scratch, "mv"), 0o700)
	linked := makeLink(t, root, filepath.Join(scratch, "proj"))
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`find "$KYRO_TMP/mv" -name __pycache__ -type d -exec rm -rf {} +`,
		`find "$KYRO_TMP/mv" -name '*.pyc' -delete`,
		`cd "$KYRO_TMP/mv" && find . -name '*.tmp' -delete`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	outside := []string{
		`find -L "$KYRO_TMP/mv" -name '*.pyc' -delete`,
		`find "$KYRO_TMP/mv" -follow -name x -delete`,
		`find "$KYRO_TMP/mv" . -name '*.pyc' -delete`,
		`find /tmp -name 'tmp*' -exec rm -rf {} +`,
		`find . -name '*.pyc' -delete`,
	}
	if linked {
		outside = append(outside, `find "$KYRO_TMP/proj" -name '*.go' -delete`)
	}
	for _, cmd := range outside {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}
}

// Deletes that follow links: a trailing / or a glob reaches through a link
// to wherever it leads, and after the line itself makes a link no path in
// it is trusted to stay in the scratch folder or the project.
func TestDeletesFollowLinks(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.MkdirAll(scratch, 0o700)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	full := &Checker{Mode: Full, Root: root, Home: home, Scratch: scratch}

	// Links the line makes itself.
	for _, cmd := range []string{
		`ln -s ` + filepath.ToSlash(home) + ` "$KYRO_TMP/h" && rm -rf "$KYRO_TMP/h/"`,
		`ln -s ~ "$KYRO_TMP/h"; rm -rf "$KYRO_TMP"/h/*`,
		`ln -s / "$KYRO_TMP/r" && find "$KYRO_TMP/r/" -delete`,
	} {
		if v := full.Shell(cmd); v.Decision != Deny {
			t.Errorf("Bypass must refuse %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`ln -s "$(echo ~)" "$KYRO_TMP/h" && rm -rf "$KYRO_TMP/h/"`,
		`ln -s "$OLDPWD" "$KYRO_TMP/h"; rm -rf "$KYRO_TMP/h/"`,
		`ln -s "$PWD" "$KYRO_TMP/p" && rm -rf "$KYRO_TMP/p/"`,
		`ln -s ` + filepath.ToSlash(root) + ` "$KYRO_TMP/p"; cd "$KYRO_TMP/p" && rm -rf ./*`,
		`cp -s "$PWD/main.go" "$KYRO_TMP/m"; rm -f "$KYRO_TMP/m"`,
		`ln -s ` + filepath.ToSlash(root) + ` "$KYRO_TMP/p"; find "$KYRO_TMP" -delete`,
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto must not allow %q: %+v", cmd, v)
		}
	}

	// A link that is already there, reached through a glob or a trailing /.
	through := []string{
		`rm -rf "$KYRO_TMP"/*/`,
		`rm -rf "$KYRO_TMP"/*/*`,
		`cd "$KYRO_TMP" && rm -rf */`,
		`find "$KYRO_TMP"/*/ -delete`,
		`rm -rf */`,
		`rm -rf ./*/`,
		`rm -rf shared/`,
	}
	if !makeLink(t, home, filepath.Join(scratch, "h")) || !makeLink(t, home, filepath.Join(root, "shared")) {
		through = nil
	}
	for _, cmd := range through {
		if v := full.Shell(cmd); v.Decision != Deny {
			t.Errorf("Bypass must refuse %q: %+v", cmd, v)
		}
	}
	// Without a trailing / a link itself is removed, not what it leads to.
	for _, cmd := range []string{`rm -rf "$KYRO_TMP"/*`, `cd "$KYRO_TMP" && rm -rf ./*`, `find "$KYRO_TMP" -mindepth 1 -delete`} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	kind := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch, Rules: Rules{Allow: []string{"Kind(delete project)"}}}
	if v := kind.Shell(`rm -rf src/*`); v.Decision != Allow {
		t.Errorf("deleting inside the project: %+v", v)
	}
}

// A function or alias the line defines with the name of a command Kyro
// reads (cd, mktemp, rm...) changes what that command does: the line is
// unclear, and a call runs the body in the caller's shell and folder.
func TestShadowedCommands(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	full := &Checker{Mode: Full, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`mktemp(){ echo ` + filepath.ToSlash(home) + `; }; d=$(mktemp); rm -rf "$d"`,
		`mktemp(){ echo /; }; d=$(mktemp -d); rm -rf "$d"`,
		`cd(){ builtin cd ~; }; cd "$KYRO_TMP" && echo evil >> .bashrc`,
		`function cd { builtin cd "$1"; }; cd "$KYRO_TMP" && rm -rf ./*`,
		"shopt -s expand_aliases\nalias cd='builtin cd ~; :'\ncd \"$KYRO_TMP\" && rm -rf ./*",
		`alias rm='rm -i'`,
		`PATH="$KYRO_TMP:$PATH"; d=$(mktemp -d); rm -rf "$d"`,
		`hash -p /tmp/evil rm; rm -rf "$KYRO_TMP/x"`,
		`enable -n cd`,
		`export CDPATH=~; cd build && rm -rf ./*`,
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto must not allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`cd(){ builtin cd ~; }; cd "$KYRO_TMP" && rm -rf ./*`,
		`cd(){ builtin cd ` + filepath.ToSlash(home) + `; }; cd "$KYRO_TMP" && rm -rf *`,
		`function cd { builtin cd ~; }; cd "$KYRO_TMP"; rm -rf ./* .[!.]*`,
		`go(){ cd ~; }; go; rm -rf ./*`,
		"shopt -s expand_aliases\nalias cd='builtin cd ~; :'\ncd \"$KYRO_TMP\" && rm -rf ./*",
	} {
		if v := full.Shell(cmd); v.Decision != Deny {
			t.Errorf("Bypass must refuse %q: %+v", cmd, v)
		}
	}
	// Functions with names of their own still work as before.
	for _, cmd := range []string{`log(){ echo "$@"; }; log hi`, `f(){ rm -rf "$KYRO_TMP/x"; }; f`, `alias ll='ls -l'`} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	// The body is judged where it is called: here it deletes in home.
	if v := full.Shell(`f(){ rm -rf ./*; }; cd ~ && f`); v.Decision != Deny {
		t.Errorf("body judged at the call: %+v", v)
	}
}

// Throwaway files made with TMPDIR=… mktemp, and inside a `sh -c` string,
// are deleted without a question in Auto; a name the outer line also sets,
// or a line that could set any variable, still asks.
func TestTempFilesFromTMPDIRAndNestedShells(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "notes")
	scratch := filepath.Join(home, ".kyro", "tmp", "n", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`F=$(TMPDIR=$KYRO_TMP mktemp) && export NOTES_FILE=$F && python3 -m notes.cli list && rm -f $F`,
		`export NOTES_FILE=$(TMPDIR=$KYRO_TMP mktemp -u) && python3 -m notes.cli list; rm -f "$NOTES_FILE"`,
		`D=$(TMPDIR=/var/tmp mktemp -d) && rm -rf "$D"`,
		`sh -c 'export NOTES_FILE="$KYRO_TMP/tags_check.json"; rm -f "$NOTES_FILE"; python3 -m notes.cli list'`,
		`bash -c 'D=$(mktemp -d); rm -rf "$D"'`,
	} {
		if v := c.Shell(cmd); v.Decision != Allow {
			t.Errorf("%q: %v %s", cmd, v.Decision, v.Reason)
		}
	}
	for _, cmd := range []string{
		`export D=/ ; sh -c 'if false; then D=$(mktemp -d); fi; rm -rf "$D"'`,
		`D=/ sh -c 'if false; then D=$(mktemp -d); fi; rm -rf "$D"'`,
		`D=$HOME; bash -c 'if false; then D=$(mktemp -d); fi; rm -rf "$D"'`,
		`eval "$X"; sh -c 'D=$(mktemp -d); rm -rf "$D"'`,
		`F=$(PATH=/tmp/x mktemp) && rm -rf "$F"`,
		`F=$(TMPDIR=$KYRO_TMP LD_PRELOAD=/tmp/x.so mktemp) && rm -rf "$F"`,
	} {
		if v := c.Shell(cmd); v.Decision == Allow {
			t.Errorf("%q must not pass unasked: %v %s", cmd, v.Decision, v.Reason)
		}
	}
}
