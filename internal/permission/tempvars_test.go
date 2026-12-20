package permission

import (
	"path/filepath"
	"testing"
)

// A temporary folder made with mktemp in the same command can be removed in
// Auto without a question; nothing else that looks like it can.
func TestMktempCleanup(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp") // what mktemp makes has no space in it, whatever this machine's TMPDIR
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	c := &Checker{Mode: Auto, Root: root, Home: home}
	for _, cmd := range []string{
		`d=$(mktemp -d); export NOTES_FILE=$d/n.json; python3 -m notes.cli add one; rm -rf "$d"`,
		"cd /tmp 2>/dev/null; d=$(mktemp -d)\npython3 -m notes.cli list\nrm -rf \"$d\"",
		`f=$(mktemp); echo hi > "$f"; cat "$f"; rm -f "$f"`,
		`d="$(mktemp -d -t probe.XXXXXX)"; rm -rf "$d"`,
		`d=$(mktemp -d --tmpdir=/var/tmp); if true; then rm -rf "$d"; fi`,
		`d=$(mktemp -d); (cd "$d" && true); rm -r "$d"`,
		`cd /x && d=$(mktemp -d); python3 -m notes.cli list; rm -rf "$d"`, // the assignment may not run: d is then empty
		`export TMPD=$(mktemp -d) && export NOTES_FILE=$TMPD/n.json && true; rm -rf "$TMPD"`,
		`false && d=$(mktemp -d); rm -rf "$d"`, // empty when it does not run
		`(d=$(mktemp -d)); rm -rf "$d"`,        // empty out here
		`if x; then d=$(mktemp -d); fi; rm -rf "$d"`,
		`rm -rf "$d"; d=$(mktemp -d)`,                                        // empty before it is set
		`t=$(mktemp); NOTES_FILE=$t python3 -m notes.cli add x; rm -f $t`,    // unquoted: nothing can split it
		`d=$(mktemp -d -p '/tmp/a b'); rm -rf "$d"`,                          // quoted, any folder
		`t=$(mktemp -u); NOTES_FILE=$t python3 -m notes.cli add x; rm -f $t`, // a new name nothing had
		"t=$(mktemp -u); rm -f $t\nt=$(mktemp -u); rm -f $t",                 // set twice, both times by mktemp
		`d=$(mktemp -d); unset d; rm -rf "$d"`,                               // unset only empties it
		`F=$(mktemp -u "$KYRO_TMP/x-XXXXXX.json"); rm -f "$F"`,               // a template Kyro can expand
		`T=${KYRO_TMP:-/tmp}; F=$(mktemp -u "$T/x-XXXXXX"); rm -f "$F"`,      // a template made at run time, quoted
	} {
		if v := c.Shell(cmd); v.Decision != Allow {
			t.Errorf("should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`rm -rf "$d"`,                                                     // never set here: the environment's value
		`d=$(mktemp -d); d=/home; rm -rf "$d"`,                            // set twice
		`d=$(mktemp -d); d+=x; rm -rf "$d"`,                               // changed
		`d=$(mktemp -d); read d; rm -rf "$d"`,                             // read into it
		`d=$(mktemp -d); read -r "$n"; rm -rf "$d"`,                       // read into a name chosen at run time
		`f() { local d=/home; d=$(mktemp -d); unset d; rm -rf "$d"; }; f`, // unset on a local can reveal an outer value
		`F=$(mktemp -u "$T/x-XXXXXX"); rm -f $F`,                          // a run-time template, unquoted
		`d=$(mktemp -d); eval "$X"; rm -rf "$d"`,                          // eval can set anything
		`d=$(mktemp -d); source ./x.sh; rm -rf "$d"`,                      // so can a sourced file
		`d=$(mktemp -d); trap 'd=/' DEBUG; rm -rf "$d"`,                   // and a trap
		`d=$(mktemp -d); : ${d:=/}; rm -rf "$d"`,                          // set by an expansion
		`d=$(mktemp -d); ((d=1)); rm -rf "$d"`,                            // arithmetic
		`d=$(mktemp -d); printf -v d /; rm -rf "$d"`,                      // printf -v
		`d=$(mktemp -d); for d in /; do :; done; rm -rf "$d"`,
		`declare -n r=d; d=$(mktemp -d); r=/; rm -rf "$d"`, // a nameref
		`f() { d=/; }; d=$(mktemp -d); f; rm -rf "$d"`,     // a function sets it too
		`d=$(mktemp --help); rm -rf "$d"`,                  // not a path
		`d=$(mktemp -d); rm -rf "$d"/*`,                    // more than the folder itself
		`d=$(mktemp -d); rm -rf "$d/sub"`,                  // "/sub" when d is empty
		`IFS=/; d=$(mktemp -d); rm -rf $d`,                 // unquoted after IFS changed: it splits
		`d=$(mktemp -d -p '/tmp/a b'); rm -rf $d`,          // unquoted, a space in its folder
		`d=$(mktemp 'x*.XXXX'); rm -f $d`,                  // unquoted, a wildcard in its name
		`d=$(mktemp -d); rm -rf "${d%/*}"`,                 // its parent
		`d=$(mktemp -d); bash -c 'rm -rf "$d"'`,            // another shell
		`d=$(mktemp -d); rm -rf "$d" ~/code`,               // another target
		`d=$(echo /); rm -rf "$d"`,                         // not mktemp
		`d=$(mktemp -d; echo /); rm -rf "$d"`,              // more than mktemp
		`d=/home/x; rm -rf "$d"`,                           // a fixed path outside the scratch folder
		`OLDPWD=$(mktemp -d); cd /; rm -rf "$OLDPWD"`,      // bash sets it by itself
		`HOME=$(mktemp -d); rm -rf "$HOME"`,                // in the environment
	} {
		if v := c.Shell(cmd); v.Decision == Allow {
			t.Errorf("should not allow %q: %+v", cmd, v)
		}
	}
}

// A fixed path in Kyro's scratch folder kept in a variable is the same.
func TestScratchVariable(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`cd /x && d="$KYRO_TMP/probe/s1" && rm -rf "$d" && mkdir -p "$d"`,
		"echo start\nd=\"$KYRO_TMP/probe/e1\"; rm -rf \"$d\"; mkdir -p \"$d\"",
	} {
		if v := c.Shell(cmd); v.Decision != Allow {
			t.Errorf("should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`d="$KYRO_TMP/../../x"; rm -rf "$d"`, // climbs out
		`d="$KYRO_TMP"/../..; rm -rf "$d"`,
		`source "$KYRO_TMP/h.sh"; d="$KYRO_TMP/p"; rm -rf "$d"`, // a sourced file could set it
	} {
		if v := c.Shell(cmd); v.Decision == Allow {
			t.Errorf("should not allow %q: %+v", cmd, v)
		}
	}
}

// A space in $TMPDIR makes an unquoted mktemp path split into other paths.
func TestMktempUnquotedWithSpacedTmpdir(t *testing.T) {
	// The folders first: t.TempDir() makes them in $TMPDIR, which need not
	// exist.
	c := &Checker{Mode: Auto, Root: t.TempDir(), Home: t.TempDir()}
	t.Setenv("TMPDIR", "/tmp/a b")
	if v := c.Shell(`t=$(mktemp); rm -f $t`); v.Decision == Allow {
		t.Fatalf("split by the space in TMPDIR: %+v", v)
	}
	if v := c.Shell(`t=$(mktemp); rm -f "$t"`); v.Decision != Allow {
		t.Fatalf("quoted is fine: %+v", v)
	}
}

// A variable set once, at the top, unconditionally, has a certain value in
// the commands after it.
func TestDefiniteVariables(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`set -e; SRC=/x; DST="$KYRO_TMP/crit/broken"; rm -rf "$DST"; cp -r "$SRC" "$DST"; rm -rf "$DST/__pycache__" "$DST/notes/__pycache__"`,
		`B=$KYRO_TMP/m; mkdir -p $B; rm -rf $B/x`,
		`DST="$KYRO_TMP/x"; export DST; rm -rf "$DST/y"`,
		`D="$KYRO_TMP/d"; cd "$D" && rm -rf build`,
		"D=\"$KYRO_TMP/d\"\nif true; then rm -f \"$D/a.json\"; fi",
		`cd /x && T=${KYRO_TMP:-/tmp}/editcheck && mkdir -p $T && F=$T/n.json && rm -f $F && export NOTES_FILE=$F`, // set in the chain, used later in it
		`T="$KYRO_TMP/c"; F="$T/n.json"; rm -f "$F"`,                                                               // built from a certain one
		"cd /x && T=$KYRO_TMP/e2 && mkdir -p $T && F=$T/n.json\nrm -f $F",                                          // set in the chain from a certain one: that path or nothing
	} {
		if v := c.Shell(cmd); v.Decision != Allow {
			t.Errorf("should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`rm -rf "$DST/x"; DST="$KYRO_TMP/x"`,                          // used before it is set
		`true && DST="$KYRO_TMP/x"; rm -rf "$DST/y"`,                  // might not run
		`DST="$KYRO_TMP/x"; DST=/; rm -rf "$DST/y"`,                   // set twice
		`DST="$KYRO_TMP/x"; f() { local DST; rm -rf "$DST/etc"; }; f`, // shadowed in a function
		`DST="$KYRO_TMP/a b"; rm -rf $DST`,                            // splits on the space
		`IFS=/; DST="$KYRO_TMP/x"; rm -rf $DST`,                       // IFS changed
		`DST="$KYRO_TMP/x"; bash -c 'rm -rf "$DST/y"'`,                // another shell
		`DST="$KYRO_TMP/x"; source ./a.sh; rm -rf "$DST/y"`,           // a sourced file could change it
		`DST="$KYRO_TMP/x" & rm -rf "$DST/y"`,                         // set in the background
		`DST="$KYRO_TMP/../../../code/app"; rm -rf "$DST"`,            // climbs into the project
		`DST=/etc; rm -rf "$DST"`,                                     // certain, and not throwaway
		`DST="$KYRO_TMP/x"; read DST; rm -rf "$DST/y"`,                // read into it
		`cd /x && T="$KYRO_TMP/c"; rm -rf "$T/y"`,                     // after the chain: it may not have run
		`false || T="$KYRO_TMP/c" && rm -rf "$T/y"`,                   // an || in the chain
		`(T="$KYRO_TMP/c") && rm -rf "$T/y"`,                          // set in a subshell
		`T="$KYRO_TMP/c"; F="$T/../../../code/app"; rm -rf "$F"`,      // built into the project
	} {
		if v := c.Shell(cmd); v.Decision == Allow {
			t.Errorf("should not allow %q: %+v", cmd, v)
		}
	}
	// Writing to /dev/full only fails; it changes nothing.
	if v := c.Shell(`python3 -m notes.cli list > /dev/full`); v.Decision != Allow {
		t.Errorf("/dev/full: %+v", v)
	}
}
