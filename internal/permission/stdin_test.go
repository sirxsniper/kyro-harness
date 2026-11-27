package permission

import "testing"

// Standard input given to a compound command, a function call, a nested
// shell string, find -exec, watch -x or exec earlier in the line reaches
// the commands inside: ed, ex and a shell reading it read commands the
// line does not show them.
func TestStdinReachesInnerCommands(t *testing.T) {
	c := notesChecker()
	asked(t, c,
		`{ ed -s notes/a.py; } <<< 'w /home/sam/.bashrc'`,
		`( ed -s notes/a.py ) <<< 'w /home/sam/.bashrc'`,
		`f(){ ed -s notes/a.py; }; f <<< 'w /home/sam/.bashrc'`,
		`f(){ ed -s notes/a.py; } <<< 'w /home/sam/.bashrc'; f`,
		`bash -c 'ed -s notes/a.py' <<< 'w /home/sam/.bashrc'`,
		`while true; do ed -s notes/a.py; break; done <<< 'w /home/sam/.bashrc'`,
		`if true; then ed -s notes/a.py; fi < "$KYRO_TMP/c"`,
		`find notes -name a.py -exec ed -s {} \; <<< 'w /home/sam/.bashrc'`,
		`flock "$KYRO_TMP/l" -c 'ed -s notes/a.py' <<< 'w /home/sam/.bashrc'`,
		`sg grp 'ed -s notes/a.py' <<< 'w /home/sam/.bashrc'`,
		`script -qc 'ed -s notes/a.py' /dev/null <<< 'w /home/sam/.bashrc'`,
		`watch -x ed -s notes/a.py <<< 'w /home/sam/.bashrc'`,
		`exec <<< 'w /home/sam/.bashrc'; ed -s notes/a.py`,
		`echo 'w /home/sam/.bashrc' | bash -c 'ex -s notes/a.py'`,
		`{ ex -s notes/a.py; } <<< 'w! /home/sam/.bashrc'`,
		"sh -c 'ed -s notes/a.py' <<'EOF'\nw /home/sam/.bashrc\nEOF",
		"sh <<'EOF'\ned -s notes/a.py\nw /home/sam/.bashrc\nEOF",
		// a shell reading the commands
		`{ sh; } <<< 'rm -rf /home/sam/code/notes'`,
		`bash -c sh <<< 'rm -rf /home/sam/code/notes'`,
		`( python3 ) <<< 'import shutil; shutil.rmtree("/home/sam/code/notes")'`,
	)
	allowed(t, c,
		`{ ed -s notes/a.py <<< ',p'; } <<< 'w /home/sam/.bashrc'`,
		`{ ed -s notes/a.py; } < /dev/null`,
		`while IFS= read -r l; do echo "$l"; done < notes/a.txt`,
		`while read -r f; do python3 x.py "$f"; done < notes/list.txt`,
		`{ echo a; echo b; } > "$KYRO_TMP/o.txt"`,
		`bash -c 'python3 -m unittest -q' < /dev/null`,
		"bash <<'EOF'\npython3 -m unittest -q\nEOF",
		"python3 - <<'PY'\nprint(1)\nPY",
		`find . -name '*.py' -exec grep -l x {} \;`,
		`sh`,
	)
}

// A shell or source given /dev/stdin (or /dev/fd/0) as its script reads
// its code from standard input, as with "-": the code there is judged. The
// code source reads runs in this shell, so a cd in it moves the rest of
// the line. Another open file as the script is one nobody can see.
func TestShellsReadStdinPaths(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`bash /dev/stdin <<< 'rm -rf /home/sam/code/notes'`,
		`sh /dev/stdin <<< 'rm -rf /home/sam/code/notes'`,
		`. /dev/stdin <<< 'rm -rf /home/sam/code/notes'`,
		`source /dev/stdin <<< 'rm -rf /home/sam/code/notes'`,
		`. /dev/fd/0 <<< 'rm -rf /home/sam/code/notes'`,
		`bash /dev/fd/0 <<< 'rm -rf /home/sam/code/notes'`,
		`bash /proc/self/fd/0 <<< 'rm -rf /home/sam/code/notes'`,
		"bash /dev/stdin a b <<'EOF'\nrm -rf /home/sam/code/notes\nEOF",
		`cd "$KYRO_TMP"; . /dev/stdin <<< 'cd /home/sam/code'; rm -rf notes`,
		// the same file, however the path to it is written
		`bash /dev/./stdin <<< 'rm -rf /home/sam/code/notes'`,
		`bash //dev/stdin <<< 'rm -rf /home/sam/code/notes'`,
		`bash /dev//stdin <<< 'rm -rf /home/sam/code/notes'`,
		`bash /proc/thread-self/fd/0 <<< 'rm -rf /home/sam/code/notes'`,
		`bash /proc/self/./fd/0 <<< 'rm -rf /home/sam/code/notes'`,
		`cd /dev && bash stdin <<< 'rm -rf /home/sam/code/notes'`,
		`source /dev/./stdin <<< 'rm -rf /home/sam/code/notes'`,
		`. //dev/stdin <<< 'rm -rf /home/sam/code/notes'`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	asked(t, c,
		`bash /dev/fd/3 3<<< 'rm -rf /home/sam/code/notes'`,
		`echo 'rm -rf /home/sam/code/notes' | bash /dev/stdin`,
		// a link the line makes may lead to standard input
		`ln -sf /dev/stdin "$KYRO_TMP/s"; bash "$KYRO_TMP/s" <<< 'rm -rf /home/sam/code/notes'`,
		`ln -sf /proc/self/fd/0 "$KYRO_TMP/s" && source "$KYRO_TMP/s" <<< 'rm -rf /home/sam/code/notes'`,
		`python3 < /dev/stdin`,
		`bash /dev//fd/3 3<<< 'rm -rf /home/sam/code/notes'`,
		`bash /proc/thread-self/fd/3 3<<< 'rm -rf /home/sam/code/notes'`,
		`cd "$d" && bash stdin <<< 'rm -rf /home/sam/code/notes'`,
		`cd "$d" && bash 0 <<< 'rm -rf /home/sam/code/notes'`,
		// a pattern, which bash expands to a file that may be standard
		// input or a link to it
		`bash "$KYRO_TMP"/s? <<< 'rm -rf /home/sam/code/notes'`,
		`bash "$KYRO_TMP"/s* <<< 'rm -rf /home/sam/code/notes'`,
		`cd "$KYRO_TMP" && bash s[x] <<< 'rm -rf /home/sam/code/notes'`,
		`echo 'rm -rf /home/sam/code/notes' | bash "$KYRO_TMP"/s?`,
		`cd "$d" && bash std?n <<< 'rm -rf /home/sam/code/notes'`,
		`cd "$d" && bash [s]tdin <<< 'rm -rf /home/sam/code/notes'`,
		`cd "$d" && bash std* <<< 'rm -rf /home/sam/code/notes'`,
		`cd "$d" && source std?n <<< 'rm -rf /home/sam/code/notes'`,
		`cd "$d" && bash ? <<< 'rm -rf /home/sam/code/notes'`,
		`cd /dev && python3 < std?n`,
		`cd "$d" && bash 3 3<<< 'rm -rf /home/sam/code/notes'`,
	)
	allowed(t, c,
		`bash /dev/stdin <<< 'python3 -m unittest -q'`,
		`. /dev/stdin <<< 'echo hi'`,
		"bash /dev/stdin x <<'EOF'\necho \"$1\"\nEOF",
		`bash /dev/null`,
		`cd "$d" && bash x.sh < in.txt`,
		`bash "$KYRO_TMP/s?" <<< 'echo hi'`,
		`bash scripts/build.sh`,
		// a redirection from "-" reads a file of that name
		`python3 < -`,
		`bash < -`,
		`bash -s < -`,
		`pwsh -File - < -`,
		`cd "$KYRO_TMP" && node < - 2>/dev/null`,
	)
}
