package permission

import "testing"

// printf's options end at its format. A format that starts with text
// written out ("=== $PWD\n", "\n"), or with a variable the line only ever
// sets to text that does not start with "-", is not -v and sets nothing;
// any word that may still be -v makes the line's variables unknown.
func TestPrintfFormatWords(t *testing.T) {
	c := notesChecker()
	allowed(t, c,
		`m=hi; printf "$m\n"; rm -rf "$KYRO_TMP/a"`,
		`m=hi; printf "$m"; rm -rf "$KYRO_TMP/a"`,
		`printf "=== $PWD ===\n"; rm -rf "$KYRO_TMP/a"`,
		`printf "x$m"; rm -rf "$KYRO_TMP/a"`,
		`printf "\n"; rm -rf "$KYRO_TMP/a"`,
		`printf "\x2dv" d x; rm -rf "$KYRO_TMP/a"`,
		`printf "\-v" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/a"`,
		`printf '%s\n' "$x"; rm -rf "$KYRO_TMP/a"`,
		`printf -- "$x"; rm -rf "$KYRO_TMP/a"`,
	)
	asked(t, c,
		`printf \-v KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`printf $'-v' KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`printf "$m" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`m=-v; printf "$m" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`m=hi; read m; printf "$m" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`m=; printf "$m-v" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`m=hi; export m; printf "$m" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`printf "-$x" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`printf "${x}y" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`printf "$(echo -v)" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`export m=-v; sh -c 'm=hi; false && printf x; printf "$m" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"'`,
		`d=$(mktemp -d); printf -v \d %s /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); printf \-v d %s /home/sam/code/notes; rm -rf "$d"`,
	)
}
