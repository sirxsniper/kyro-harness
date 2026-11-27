package permission

import "testing"

// KYRO_TMP="$KYRO_TMP" gives the variable the value it has: $KYRO_TMP is
// still the scratch folder after it. Any other set of it in the line still
// makes it unknown.
func TestSelfAssignKeepsKnownVariables(t *testing.T) {
	c := notesChecker()
	allowed(t, c,
		"cd \"$KYRO_TMP/c\" && cat > m.py <<'E'\nprint(1)\nE\nKYRO_TMP=\"$KYRO_TMP\" python3 m.py",
		`KYRO_TMP=${KYRO_TMP} rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP=$KYRO_TMP rm -rf "$KYRO_TMP/a"`,
		`HOME="$HOME" rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="$KYRO_TMP"; rm -rf "$KYRO_TMP/a"`,
		`rm -rf "$KYRO_TMP/astmut" && KYRO_TMP="$KYRO_TMP" python3 "$KYRO_TMP/mutate.py"`,
		`KYRO_TMP="$KYRO_TMP" PROJ=/home/sam/code/notes python3 "$KYRO_TMP/probe/cmp.py"; rm -f "$KYRO_TMP"/case*.json`,
	)
	asked(t, c,
		`KYRO_TMP=/home/sam/code/notes; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="$KYRO_TMP/.."; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="${KYRO_TMP%/*}"; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="${KYRO_TMP:-/}"; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="$KYRO_TMP"; KYRO_TMP=/; rm -rf "$KYRO_TMP/a"`,
		`declare -u KYRO_TMP="$KYRO_TMP"; rm -rf "$KYRO_TMP/a"`,
		`export KYRO_TMP="$KYRO_TMP"; declare -l KYRO_TMP; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP+="$KYRO_TMP"; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="$HOME"; rm -rf "$KYRO_TMP/a"`,
		`KYRO_TMP="$KYRO_TMP$KYRO_TMP"; rm -rf "$KYRO_TMP/a"`,
		`sh -c 'KYRO_TMP=/; rm -rf "$KYRO_TMP/a"'`,
		`KYRO_TMP="$KYRO_TMP" read KYRO_TMP <<< /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`c=declare; $c -u KYRO_TMP; KYRO_TMP="$KYRO_TMP"; rm -rf "$KYRO_TMP/a"`,
		`HOME="$KYRO_TMP" rm -rf ~/x; HOME=/home/sam/code; rm -rf "$HOME/notes"`,
		// unset empties it, and once IFS is set an unquoted $KYRO_TMP
		// splits where IFS says
		`unset KYRO_TMP; rm -rf "$KYRO_TMP/home/sam/code/notes"`,
		`unset -v KYRO_TMP; rm -rf "$KYRO_TMP/home/sam/code/notes"`,
		`unset KYRO_TMP; echo x > "$KYRO_TMP/home/sam/.bashrc"`,
		`KYRO_TMP="$KYRO_TMP"; unset KYRO_TMP; rm -rf "$KYRO_TMP/home/sam/code/notes"`,
		`cd /home/sam && IFS=/; rm -rf $KYRO_TMP/a`,
		`cd /home/sam && KYRO_TMP="$KYRO_TMP"; IFS=/; rm -rf $KYRO_TMP/a`,
		`cd /home/sam && IFS=/ ; KYRO_TMP="$KYRO_TMP"; rm -rf $KYRO_TMP`,
		`cd /home/sam && export IFS=/; rm -rf $KYRO_TMP/a`,
		`cd /home/sam && f(){ rm -rf $KYRO_TMP/a; }; IFS=/ f`,
		`sh -c 'cd /home/sam && IFS=/; rm -rf $KYRO_TMP/a'`,
		// bash sets or unsets the name it makes of the word: \ and {,}
		// are gone, and a wildcard may match a file of that name.
		`unset KYRO\_TMP; rm -rf "$KYRO_TMP/home/sam/code/notes"`,
		`unset -v KYRO_TM{P,Q}; rm -rf "$KYRO_TMP/home/sam/code/notes"`,
		`read KYRO\_TMP <<< /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`read KYRO_TM? <<< /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`printf -v KYRO_TM{P,Q} %s /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`d=$(mktemp -d); read \d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); read -ra d <<< /home/sam/code/notes; rm -rf "$d"`,
		`d=$(mktemp -d); getopts ab: d; rm -rf "$d"`,
		`d=$(mktemp -d); command export d=/home/sam/code/notes; rm -rf "$d"`,
		`m=hi; read \m <<< -v; printf "$m" KYRO_TMP /home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		// a nameref made through command or builtin
		`command declare -n x=KYRO_TMP; x=/home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`builtin local -n x=KYRO_TMP; x=/home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`command typeset -n x=KYRO_TMP; x=/home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`command declare -n x; x=KYRO_TMP; x=/home/sam/code; rm -rf "$KYRO_TMP/notes"`,
		`d=$(mktemp -d); command declare -n x=d; x=/home/sam/code/notes; rm -rf "$d"`,
	)
	// Options and their values are not names.
	allowed(t, c,
		`d=$(mktemp -d); read -rn1 -t 5 x <<< y; rm -rf "$d"`,
		`d=$(mktemp -d); getopts ab: x; rm -rf "$d"`,
		`d=$(mktemp -d); unset -f x; rm -rf "$d"`,
	)
	// IFS before read changes only how read splits what it reads.
	allowed(t, c,
		`IFS= read -r x < /etc/hosts; rm -rf "$KYRO_TMP/a"`,
		`while IFS= read -r l; do echo "$l"; done < notes/a.txt; rm -rf "$KYRO_TMP/a"`,
		`IFS=, read -r a b <<< "1,2"; rm -rf $KYRO_TMP/a`,
	)
	// A cleanup that deletes project files still asks, as a delete.
	if v := c.Shell("cd /home/sam/code/notes && rm -f o.txt e.txt && cd \"$KYRO_TMP/critic-tags\" && KYRO_TMP=\"$KYRO_TMP\" python3 demo.py 2>&1"); v.Decision != AskUser || v.Category != CatDelete {
		t.Errorf("project files deleted: %+v", v)
	}
}
