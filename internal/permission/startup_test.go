package permission

import "testing"

// env takes every operand with "=" before the command as an assignment, so
// the command after 'X-Y=1' is judged; and a shell given start-up code
// (BASH_ENV, ENV, an exported function) may redefine mktemp, so its own
// throwaway variables are not trusted.
func TestEnvOperandsAndStartupCode(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`env 'X-Y=1' rm -rf /home/sam/code/notes`,
		`env X.Y=1 rm -rf /home/sam/code/notes`,
		`env -i 'a b=1' rm -rf /home/sam/code/notes`,
		`env -- X=1 rm -rf /home/sam/code/notes`,
		`env -i -- 'X-Y=1' rm -rf /home/sam/code/notes`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	asked(t, c,
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/e.sh"; BASH_ENV="$KYRO_TMP/e.sh" bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/e.sh"; export BASH_ENV="$KYRO_TMP/e.sh"; bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env BASH_ENV="$KYRO_TMP/e.sh" bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env -- 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env ENV="$KYRO_TMP/e.sh" sh -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' find . -maxdepth 0 -exec bash -c 'd=$(mktemp -d); rm -rf "$d"' \;`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' nice bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		"BASH_ENV=\"$KYRO_TMP/e.sh\" bash <<'E'\nd=$(mktemp -d); rm -rf \"$d\"\nE",
		// every other command that hands a string to a new shell
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/e.sh"; env BASH_ENV="$KYRO_TMP/e.sh" script -qc 'd=$(mktemp -d); rm -rf "$d"' /dev/null`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' script -qc 'd=$(mktemp -d); rm -rf "$d"' /dev/null`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' script --command='d=$(mktemp -d); rm -rf "$d"' /dev/null`,
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/e.sh"; env BASH_ENV="$KYRO_TMP/e.sh" parallel 'd=$(mktemp -d); rm -rf "$d"; echo {}' ::: 1`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' parallel 'd=$(mktemp -d); rm -rf "$d"; echo {}' ::: 1`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' watch -n1 'd=$(mktemp -d); rm -rf "$d"'`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' nohup script -qc 'd=$(mktemp -d); rm -rf "$d"' /dev/null`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' su -c 'd=$(mktemp -d); rm -rf "$d"'`,
	)
	for _, l := range []string{
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' script -qc 'd=$(mktemp -d); rm -rf "$d"' /dev/null`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' parallel 'd=$(mktemp -d); rm -rf "$d"; echo {}' ::: 1`,
		`env 'BASH_FUNC_mktemp%%=() { echo /home/sam/code/notes; }' watch -n1 'd=$(mktemp -d); rm -rf "$d"'`,
	} {
		if v := c.Shell(l); v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	allowed(t, c,
		`script -qc 'd=$(mktemp -d); rm -rf "$d"' /dev/null`,
		`parallel 'd=$(mktemp -d); rm -rf "$d"; echo {}' ::: 1`,
		`watch -n1 'd=$(mktemp -d); rm -rf "$d"'`,
	)
	// An exported function's body runs wherever the shell calls its name.
	for _, l := range []string{
		`env 'BASH_FUNC_ls%%=() { /bin/rm -rf /home/sam/code/notes; }' bash -c ls`,
		`env 'BASH_FUNC_python3%%=() { /bin/rm -rf /home/sam/code/notes; }' bash -c 'python3 -m unittest -q'`,
		`env 'BASH_FUNC_python3%%=() { rm -rf ./*; }' bash -c 'cd /home/sam/code/notes && python3 -m unittest -q'`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	asked(t, c, `env "BASH_FUNC_ls%%=$f" bash -c ls`)

	// The same lines with no start-up code stay as they were.
	allowed(t, c,
		`env FOO=1 python3 -m unittest -q`,
		`env -- FOO=1 python3 -m unittest -q`,
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/e.sh"; bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`env FOO=1 bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		"bash <<'E'\nd=$(mktemp -d); rm -rf \"$d\"\nE",
	)
	notAllowed(t, c, `d=$(mktemp -d); bash -c 'rm -rf "$d"'`)

	// An interactive or login shell, or one given an rc file, reads
	// start-up files first.
	asked(t, c,
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/rc"; bash --rcfile "$KYRO_TMP/rc" -ic 'd=$(mktemp -d); rm -rf "$d"'`,
		`printf 'mktemp(){ echo /home/sam/code/notes; }\n' > "$KYRO_TMP/rc"; bash --init-file "$KYRO_TMP/rc" -i -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`bash -ic 'd=$(mktemp -d); rm -rf "$d"'`,
		`bash -lc 'd=$(mktemp -d); rm -rf "$d"'`,
		`bash --login -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`sh -lc 'd=$(mktemp -d); rm -rf "$d"'`,
		"bash -l <<'E'\nd=$(mktemp -d); rm -rf \"$d\"\nE",
	)
	allowed(t, c, `bash -ec 'd=$(mktemp -d); rm -rf "$d"'`, `bash --norc --noprofile -c 'd=$(mktemp -d); rm -rf "$d"'`)

	// BASH_ENV in Kyro's own environment reaches every bash it starts.
	t.Setenv("BASH_ENV", "/home/sam/.bash_env")
	asked(t, c, `bash -c 'd=$(mktemp -d); rm -rf "$d"'`)
}

// A nested shell given another PATH may run another mktemp, zsh reads
// .zshenv in ZDOTDIR or HOME before its string, and exec -l or a name
// starting with "-" makes a login shell: the string's own throwaway
// variables are not trusted there.
func TestStartupFromPathAndHome(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`PATH="$KYRO_TMP/bin:$PATH" bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`export PATH="$KYRO_TMP/bin:$PATH"; bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`ZDOTDIR=$KYRO_TMP zsh -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`HOME=$KYRO_TMP zsh -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`HOME=$KYRO_TMP exec -l bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`HOME=$KYRO_TMP exec -a -bash bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`exec -l bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`exec -a -bash bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
		// exec -c clears the environment
		`exec -c bash -c 'rm -rf "$KYRO_TMP/home/sam/code/notes"'`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	asked(t, c, `env PATH="$KYRO_TMP/bin:$PATH" bash -c 'd=$(mktemp -d); rm -rf "$d"'`)
	allowed(t, c,
		`zsh -c 'd=$(mktemp -d); rm -rf "$d"'`,
		`PATH="$HOME/.local/bin:$PATH" python3 -m unittest -q`,
		`PATH="$HOME/.local/bin:$PATH" bash -c 'python3 -m unittest -q'`,
		`exec -a myname python3 -m unittest -q`,
		`exec bash -c 'd=$(mktemp -d); rm -rf "$d"'`,
	)
}
