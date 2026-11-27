package permission

import "testing"

// A command word decided when the line runs ($c, a loop's value, command
// $c) or written so the variable checks cannot read it ("read", \read) may
// be a builtin that sets a variable; the line's throwaway and scratch
// variables are then unknown.
func TestRuntimeCommandWords(t *testing.T) {
	c := notesChecker()
	asked(t, c,
		`c=read; $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); c=read; $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d="$KYRO_TMP/x"; c=read; $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`for c in read; do $c d <<< /home/sam/code/notes; done; rm -rf "$d"`,
		`d=$(mktemp -d); for c in read; do $c d <<< /home/sam/code/notes; done; rm -rf "$d"`,
		`c=export; $c KYRO_TMP=/home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`c=read; command $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); c=read; command $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); c=read; builtin $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); c=read; command -p $c d <<< /home/sam/code/notes; rm -rf "$d"`,
		`printf -vd %s /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); printf -vd %s /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); printf -v d %s /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); printf "-v" d %s /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); printf -- -v; printf "$o" d %s /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); printf -v d[0] %s /home/sam/code/notes; rm -rf "$d"`,
		`for c in "read d"; do $c; done <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); for c in "read d"; do $c; done <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); for c in "printf -v d %s /home/sam/code/notes"; do $c; done; rm -rf "$d"`,
		`d=$(mktemp -d); for c in "declare d=/home/sam/code/notes"; do $c; done; rm -rf "$d"`,
		`d=$(mktemp -d); for c in "export d=/home/sam/code/notes"; do $c; done; rm -rf "$d"`,
		`for c in "mapfile -t KYRO_TMP"; do $c; done <<< /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`for c in "command read d"; do $c; done <<< /home/sam/code/notes; rm -rf "$d"`,
		`c=declare; $c -u KYRO_TMP; KYRO_TMP="$KYRO_TMP"; rm -rf "$KYRO_TMP/a"`,
		// written so that only bash reads the name
		`d=$(mktemp -d); command read d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); builtin read d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); command -p read d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); "read" d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); \read d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); "source" ./x.sh; rm -rf "$d"`,
		`d=$(mktemp -d); read d[0] <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); getopts a d[0]; rm -rf "$d"`,
	)
	allowed(t, c,
		`cd /home/sam/code/notes && for CMD in list count; do python3 -m notes.cli $CMD; done`,
		`for c in list count; do python3 -m notes.cli "$c"; done`,
		`PY=python3; $PY -m unittest -q`,
		`d=$(mktemp -d); printf '%s\n' -v d; rm -rf "$d"`,
		`d=$(mktemp -d); printf -v x %s y; rm -rf "$d"`,
		`d=$(mktemp -d); command -v read; rm -rf "$d"`,
		`d=$(mktemp -d); command python3 -m unittest -q; rm -rf "$d"`,
	)
}
