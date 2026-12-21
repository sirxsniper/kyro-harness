package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// grep -l over plain names in the scratch folder prints only names there,
// so xargs rm -f of them is a scratch delete; 2>/dev/null before a plain |
// changes nothing it prints. Names that could lead elsewhere still ask.
func TestGrepNamesIntoXargs(t *testing.T) {
	c := notesChecker()
	allowed(t, c,
		`cd "$KYRO_TMP" && grep -l "usage: notes" tmp.* 2>/dev/null | xargs -r rm -f && ls`,
		`cd "$KYRO_TMP" && grep -l x a.txt b.txt | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -liL x a.txt b.txt 2>>/dev/null | xargs rm -f`,
		`cd "$KYRO_TMP" && grep --files-with-matches x a.txt b.txt | xargs rm -f`,
		`cd "$KYRO_TMP" && find . -name '*.json' 2>/dev/null | xargs rm -f`,
	)
	asked(t, c,
		`cd /home/sam/code/notes && grep -l x *.py | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x /home/sam/code/notes/a.py b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x ../../a.py b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x ~/a b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l --label=/home/sam/code/notes/a.py x - <f | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l -e x /home/sam/code/notes/a.py b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l --regexp=x /home/sam/code/notes/a.py b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l -A 3 x /home/sam/code/notes/a.py b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -lf /home/sam/code/notes/pat a b | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x a b | xargs sh -c 'rm -f /home/sam/code/notes/a.py'`,
		`cd "$KYRO_TMP" && find . -name x 2>&1 | xargs rm -f`,
		`cd "$KYRO_TMP" && find . -name x 2>/dev/null >&2 | xargs rm -f`,
		`cd "$KYRO_TMP" && find . -name x 2>/dev/null 2>&1 | xargs rm -f`,
		`cd "$KYRO_TMP" && find . -name x 2>/dev/null |& xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x a b | xargs -I{} rm -f /home/sam/code/notes/{}`,
		`cd "$KYRO_TMP" && find /home/sam/code/notes -name '*.py' 2>/dev/null | xargs rm -f`,
		`cd "$KYRO_TMP" && grep -l x a b 2>/dev/null > list.txt | xargs rm -f`,
		// -L prints a folder it is given (.. holds no match), and xargs
		// splits a name with a space again.
		`cd "$KYRO_TMP" && grep -L x a .. | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -Ls x a .. 2>/dev/null | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep --files-without-match x a .. | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -L x a . | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -L x a .* | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -L x a [.]* | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -L x a {..,b} | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -L x a $'..' | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -l x 'a ..' | xargs -I{} find {} -delete`,
		`cd "$KYRO_TMP" && grep -l x a "b'c" | xargs rm -rf`,
		`cd "$KYRO_TMP" && grep -L x a .. | xargs -I{} cp /etc/hosts {}/x`,
		`cd "$KYRO_TMP" && grep -L x a .. | xargs -I{} touch {}/x`,
		`cd "$KYRO_TMP" && grep -L x a .. | xargs -I{} rm -rf {}/notes-6a241f3d`,
	)
	allowed(t, c, `cd "$KYRO_TMP" && grep -l x *.txt | xargs rm -f`, `cd "$KYRO_TMP" && grep -L "a b" x.txt y.txt | xargs rm -f`)

	// A link in the scratch folder that leads into the project.
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	os.WriteFile(filepath.Join(root, "a.py"), []byte("x\n"), 0o644)
	os.WriteFile(filepath.Join(root, "b.py"), []byte("x\n"), 0o644)
	linked := makeLink(t, root, filepath.Join(scratch, "proj"))
	real := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	if linked {
		asked(t, real, `cd "$KYRO_TMP/proj" && grep -l x a.py b.py | xargs rm -f`)
	}
	allowed(t, real, `cd "$KYRO_TMP" && grep -l x a.py b.py | xargs rm -f`)
}

// What echo and printf print is read only as they print it: printf's
// '%s\n' or a format with no %, echo's words without escapes. Any other
// format or escape may print other names for xargs.
func TestPrintedNamesIntoXargs(t *testing.T) {
	c := notesChecker()
	for _, l := range []string{
		`cd "$KYRO_TMP" && printf '/home/sam/code/%s\n' notes | xargs rm -rf`,
		`cd "$KYRO_TMP" && printf '../../../../code/%s\n' notes | xargs rm -rf`,
		`cd "$KYRO_TMP" && printf '%.0s/home/sam/code/notes\n' x | xargs rm -rf`,
		`cd "$KYRO_TMP" && printf 'a\012/home/sam/code/notes\n' | xargs rm -rf`,
		`cd "$KYRO_TMP" && printf 'a\x0a/home/sam/code/notes\n' | xargs rm -rf`,
		`cd "$KYRO_TMP" && echo -e 'a\n/home/sam/code/notes' | xargs rm -rf`,
		`cd "$KYRO_TMP" && echo 'a\n/home/sam/code/notes' | xargs rm -rf`,
		`cd "$KYRO_TMP" && echo -ne 'a\n/home/sam/code/notes' | xargs rm -rf`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	allowed(t, c,
		`cd "$KYRO_TMP" && printf '%s\n' a b | xargs rm -rf`,
		`cd "$KYRO_TMP" && printf 'a\nb\n' | xargs rm -rf`,
		`cd "$KYRO_TMP" && echo a b | xargs rm -rf`,
		`cd "$KYRO_TMP" && echo -n a b | xargs rm -rf`,
		`echo hello | xargs echo`,
	)
}
