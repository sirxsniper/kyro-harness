package permission

import "testing"

// A variable set in a && chain keeps its value for the later steps of the
// chain, also when one of the steps is a pipeline; after the chain's ';',
// or set inside a pipeline or an || list, it is not known.
func TestChainWithAPipelineStep(t *testing.T) {
	c := notesChecker()
	allowed(t, c,
		`cd /home/sam/code/notes && S="$KYRO_TMP/wh" && rm -rf "$S" && mkdir -p "$S" && cp -r notes "$S"/ && cd "$S" && python3 -m unittest -q 2>&1 | tail -3 && rm -rf "$S"`,
		`cd /home/sam/code/notes && S="$KYRO_TMP/words-headcheck" && rm -rf "$S" && mkdir -p "$S" && cp -r notes test_notes.py "$S"/ && rm -rf "$S"/notes/__pycache__ && git show HEAD:notes/cli.py > "$S"/notes/cli.py && cd "$S" && python3 -m unittest -q 2>&1 | tail -6 && echo "=== which fail ===" && python3 -m unittest -q 2>&1 | grep -oE "FAIL: test_[a-z_]+" | sort | uniq -c`,
		`S="$KYRO_TMP/a" && { true || false; } && python3 -m unittest -q | tail -1 && rm -rf "$S/x"`,
	)
	asked(t, c,
		`S=/home/sam/code/notes | true && rm -rf "$S"`,
		`cd /home/sam/code/notes && S="$KYRO_TMP/wh" && ls | head -1; rm -rf "$S/a"`,
		`false || S="$KYRO_TMP/c" && rm -rf "$S/y"`,
		`S="$KYRO_TMP/a" | true && rm -rf "$S/x"`,
		`shopt -s lastpipe; S="$KYRO_TMP/a" && c=read && echo /home/sam/code/notes | $c S && rm -rf "$S"`,
		// a critic's line: a chmod after the chain's ';'
		`cd /home/sam/code/notes && d=/home/sam/.kyro/tmp/notes-6a241f3d/scratch && mkdir -p "$d/rodir" && chmod 755 "$d/rodir" && echo '[{"text": "t", "at": 1, "tags": ["keep"]}]' > "$d/rodir/n.json" && chmod 555 "$d/rodir/n.json" && echo "=== tag on read-only file:"; NOTES_FILE="$d/rodir/n.json" python3 -m notes.cli tag 1 new 2>&1 | tail -1; echo "rc=$?"; echo "=== pin on read-only file (existing convention):"; NOTES_FILE="$d/rodir/n.json" python3 -m notes.cli pin 1 2>&1 | tail -1; chmod 644 "$d/rodir/n.json"; echo "=== file intact after both:"; cat "$d/rodir/n.json"`,
	)
}
