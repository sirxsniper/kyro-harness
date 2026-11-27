package permission

import "testing"

// A shell that env starts holds what env gives it: KYRO_TMP, HOME, TMPDIR
// or PWD that env sets, unsets or clears is no longer the value Kyro
// knows, and CDPATH may send cd elsewhere. env's options are read as env
// reads them (clusters such as -iu NAME, long options cut short), so the
// command after them is the one judged.
func TestEnvChangesKnownVariables(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`env KYRO_TMP=/home/sam/code/notes sh -c 'rm -rf "$KYRO_TMP"'`,
		`env -u KYRO_TMP sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env -uKYRO_TMP sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env --unset=KYRO_TMP sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env --uns KYRO_TMP sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env -u "$v" sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env -i bash -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env - sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env --ignore-environment sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env -iu X sh -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
		`env KYRO_TMP=/home/sam/code xargs -0 sh -c 'rm -rf "$KYRO_TMP/notes"' < /dev/null`,
		`cd "$KYRO_TMP" && env CDPATH=/home/sam/code bash -c 'cd notes && rm -rf ./*'`,
		`env KYRO_TMP=/home/sam/code bash -c 'KYRO_TMP="$KYRO_TMP"; rm -rf "$KYRO_TMP/notes"'`,
		`env KYRO_TMP="$x" sh -c 'rm -rf "$KYRO_TMP/notes"'`,
		`env TMPDIR=/home/sam/code sh -c 'rm -rf "$TMPDIR/notes"'`,
		`env PWD=/home/sam/code sh -c 'rm -rf "$PWD/notes"'`,
		// the command after options env reads in clusters or cut short
		`env -iu X rm -rf /home/sam/code/notes`,
		`env -0u X rm -rf /home/sam/code/notes`,
		`env --uns X rm -rf /home/sam/code/notes`,
		`env --ch /tmp rm -rf /home/sam/code/notes`,
		`env -a foo rm -rf /home/sam/code/notes`,
		`env --argv0=foo rm -rf /home/sam/code/notes`,
		// -S: more options and the command, in one string
		`env -iS 'rm -rf /home/sam/code/notes'`,
		`env --s 'rm -rf /home/sam/code/notes'`,
		`env -S '-u KYRO_TMP rm -rf /home/sam/code/notes'`,
		`env -S "-u KYRO_TMP sh -c 'rm -rf \"\$KYRO_TMP/home/sam/code/notes\"'"`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	asked(t, c,
		`env -S 'rm -rf' "$x"`,
		`env --frobnicate rm -rf /tmp/x`,
		// env's own escapes (\_ is a space, \c ends the string) are not
		// shell's: a -S string with a backslash is not read.
		`env -S'-u KYRO_TMP sh -c "rm -rf \"\$KYRO_TMP/home/sam/code/notes\""'`,
		`env -S 'rm\_-rf\_/home/sam/code/notes'`,
		`env -S'rm\_-rf\_/home/sam/code/notes'`,
		`env -S 'sh -c "rm\_-rf\_/home/sam/code/notes"'`,
		`env --split-string='rm\_-rf\_/home/sam/code/notes'`,
		// env also splits at a newline, vertical tab or form feed, which
		// the shell reads otherwise
		`env -S $'rm -rf /home/sam/.kyro/tmp/notes-6a241f3d/scratch/a\n/home/sam/code/notes'`,
		`env -S $'rm -rf /home/sam/.kyro/tmp/notes-6a241f3d/scratch/a\v/home/sam/code/notes'`,
		`env -S $'rm -rf /home/sam/.kyro/tmp/notes-6a241f3d/scratch/a\f/home/sam/code/notes'`,
		`env --split-string=$'rm -rf /home/sam/.kyro/tmp/notes-6a241f3d/scratch/a\v/home/sam/code/notes'`,
	)
	allowed(t, c,
		`env FOO=1 sh -c 'rm -rf "$KYRO_TMP/a"'`,
		`env -u FOO sh -c 'rm -rf "$KYRO_TMP/a"'`,
		`env KYRO_TMP="$KYRO_TMP" sh -c 'rm -rf "$KYRO_TMP/a"'`,
		`env HOME=/home/sam sh -c 'rm -rf "$KYRO_TMP/a"'`,
		`env -i PATH=/usr/bin python3 -m unittest -q`,
		`env -i python3 -m unittest -q; rm -rf "$KYRO_TMP/a"`,
		`env KYRO_TMP=/home/sam/code/notes python3 -c 'print(1)'; rm -rf "$KYRO_TMP/a"`,
		`env -C "$KYRO_TMP" rm -rf a`,
		`env -S 'python3 -m unittest -q'`,
		`env TZ=UTC LC_ALL=C python3 -m unittest -q`,
	)
	if v := c.Shell(`env`); v.Category != CatSecrets {
		t.Errorf("env alone prints every variable: %+v", v)
	}
}
