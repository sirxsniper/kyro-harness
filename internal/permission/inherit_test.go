package permission

import "testing"

// A sh, bash or dash -c the line runs itself keeps the throwaway variable
// its own prefix gives it (F=$(mktemp -u) sh -c '...'), as long as the
// string never sets it and nothing stands between the line and the shell.
func TestNestedShellKeepsItsPrefixTemp(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp") // what mktemp makes has no space in it, whatever this machine's TMPDIR
	c := notesChecker()
	allowed(t, c,
		`cd "$KYRO_TMP/tagplan" && NOTES_FILE=$(TMPDIR=$KYRO_TMP mktemp -u) sh -c 'python3 -m notes.cli add one >/dev/null; python3 -m notes.cli tag 1 errand; python3 -m notes.cli add two >/dev/null; echo "--- list:"; python3 -m notes.cli list; echo "--- untag 1 zzz:"; python3 -m notes.cli untag 1 zzz; echo "rc=$?"; echo "--- untag 2 errand:"; python3 -m notes.cli untag 2 errand; echo "rc=$?"; echo "--- list after:"; python3 -m notes.cli list; rm -f "$NOTES_FILE"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) sh -c 'rm -f "$F"'`,
		`cd "$KYRO_TMP" && F=$(mktemp -u) bash -c 'rm -f "$F" "$F.err"'`,
		`D=$(mktemp -d) /bin/bash -c 'rm -rf "$D"'`,
		`F=$(mktemp -u) sh -c 'rm -f $F'`,
	)
	asked(t, c,
		`NOTES_FILE=/home/sam/code/notes/notes.json sh -c 'rm -f "$NOTES_FILE"'`,
		`F=$(mktemp -u) sh -c 'F=/home/sam/x; rm -f "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -d) sh -c 'rm -f $F/../../x'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -d) sh -c 'cd "$F" && rm -rf ./*'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) sh -c 'read F; rm -f "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) sh -c 'read \F; rm -rf "$F"' <<< /home/sam/code/notes`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -c 'read F{,}; rm -rf "$F"' <<< "/home/sam/code/notes /home/sam/code/notes"`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -c 'unset F\ ; rm -rf "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) sh -c 'unset F; rm -f "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -c 'f(){ F=/etc/passwd; }; f; rm -f "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -c 'eval "$X"; rm -f "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -c 'IFS=/; rm -f $F'`,
		`d=$(TMPDIR=$KYRO_TMP mktemp -d); env d=/ bash -c 'rm -rf "$d"'`,
		`d=$(TMPDIR=$KYRO_TMP mktemp -d) env d=/ sh -c 'rm -rf "$d"'`,
		`echo / | xargs -I{} env d={} sh -c 'rm -rf "$d"'`,
		`d=$(TMPDIR=$KYRO_TMP mktemp -d) nice sh -c 'rm -rf "$d"'`,
		`d=$(TMPDIR=$KYRO_TMP mktemp -d) zsh -c 'rm -rf "$d"'`,
		`printf 'F=/home/sam/code/notes/notes.json\n' > "$KYRO_TMP/e.sh"; F=$(TMPDIR=$KYRO_TMP mktemp -u) BASH_ENV="$KYRO_TMP/e.sh" bash -c 'rm -f "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) ENV="$KYRO_TMP/e.sh" sh -c 'rm -f "$F"'`,
		`F=/etc/passwd; F=$(mktemp -u) sh -c 'rm -f "$F"'`,
		`d=$(mktemp -d); bash -c 'rm -rf "$d"'`,
		`F=$(mktemp -u) bash -c 'rm -f "$F" "$F.err"'`, // "$F.err" is .err here when F is empty
		`d=$(mktemp -d) sh -c 'sh -c "rm -rf \"\$d\""'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash --rcfile "$KYRO_TMP/rc" -ic 'rm -rf "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -ic 'rm -rf "$F"'`,
		`F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -l -c 'rm -rf "$F"'`,
	)
	// BASH_ENV in Kyro's own environment runs first in every bash.
	t.Setenv("BASH_ENV", "/home/sam/.bash_env")
	asked(t, c, `F=$(TMPDIR=$KYRO_TMP mktemp -u) bash -c 'rm -f "$F"'`)
}
