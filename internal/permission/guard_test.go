package permission

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// deepLines are lines that read themselves, call themselves, nest past
// any depth Kyro follows or would cost it too much work to follow.
func deepLines() []string {
	nest := func(open, inner, close string, n int) string {
		return strings.Repeat(open, n) + inner + strings.Repeat(close, n)
	}
	quoted := func(prefix, inner string, n int) string {
		for i := 0; i < n; i++ {
			inner = prefix + shellQuote(inner)
		}
		return inner
	}
	loops := ""
	for _, v := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		loops += "for " + v + " in " + strings.Repeat("x ", 32) + "; do "
	}
	loops += "rm -rf notes/$a$b" + strings.Repeat("; done", 7)
	// a pattern replacement whose replacement holds the variable again,
	// level after level: a word that would make gigabytes
	grow := nest("${KYRO_TMP//?/", "$KYRO_TMP", "}", 6)
	long := "/" + strings.Repeat("x", 2000)
	// variables each holding the one before many times over, and many
	// copies that keep links, each write in the line looked up in all
	held := "a0='rm -rf notes'"
	for i := 1; i <= 12; i++ {
		held += "; a" + strconv.Itoa(i) + `="` + strings.Repeat("$a"+strconv.Itoa(i-1)+" ", 8) + `"`
	}
	return []string{
		`python3 < -`, `bash < -`, `bash -s < -`, `pwsh -File - < -`, `cd "$KYRO_TMP" && node < - 2>/dev/null`,
		`bash - < -`, `source - < -`, `sh /dev/stdin < /dev/stdin`, `bash /dev/stdin < -`,
		`f() { f; }; f`, `f() { g; }; g() { f; }; f`, `alias a='a'; a`, `alias a='b' b='a'; a`,
		`alias a='bash /dev/stdin <<< a'; a`, `f() { bash -c f; }; f`,
		nest("( ", "ls", " )", 3000), nest("((", "1", "))", 3000), nest("$(", "ls", ")", 3000), nest("{ ", "ls", "; }", 3000),
		nest("echo $(echo ", "x", ")", 3000), nest("if true; then ", "ls", "; fi", 3000),
		nest("a=$((", "1", "))", 2000), nest("echo ${a:-", "x", "}", 3000),
		strings.Repeat("true && ", 3000) + "ls", strings.Repeat("ls | ", 3000) + "ls",
		quoted("bash -c ", "rm -rf notes", 12), quoted("bash /dev/stdin <<< ", "rm -rf notes", 12),
		quoted(". /dev/stdin <<< ", "rm -rf notes", 12), quoted("eval ", "rm -rf notes", 12),
		quoted("tmux new ", "rm -rf notes", 12), quoted("watch ", "rm -rf notes", 12),
		strings.Repeat("env ", 3000) + "ls", strings.Repeat("srun ", 3000) + "rm -rf notes",
		strings.Repeat("nice sudo ", 1500) + "ls", strings.Repeat("foo nice ", 40) + "rm -rf notes",
		loops, strings.Repeat("x", maxSource+1), "echo " + strings.Repeat("(", maxSource),
		// many words a program without a model is given, each naming a
		// program, and many braces to expand
		"mytool " + strings.Repeat("cat ", 16000), "mytool " + strings.Repeat("cat x ", 2000),
		strings.Repeat("mytool rm a ", 1500), "mytool " + strings.Repeat(`"rm -rf x" `, 4000),
		"echo " + strings.Repeat("{a,b}", 2000), "touch " + strings.Repeat("{a,b}", 1000),
		"echo " + nest("{", "a", "}", 32000), "pwsh -c '" + nest("{", "1", "}", 32000) + "'",
		// a brace that makes thousands of words, many times over, and a
		// path too deep for any program
		strings.Repeat("touch {1..16000}; ", 40), strings.Repeat("echo {1..16000} ", 400),
		strings.Repeat("rm -f {1..16000}; ", 10), "echo x" + strings.Repeat(" > {1..16000}", 30),
		"echo x > " + strings.Repeat("l/", 30000) + "x",
		"echo hi > " + grow, "touch " + grow, "echo " + grow, "cat <<E\n" + grow + "\nE", "a=" + grow + "; echo $a",
		"a=" + long + "; b=${a//x/$a}; c=${b//x/$b}; echo hi > $c", "echo $(( " + grow + " ))", "echo ${x:-" + grow + "}",
		strings.Repeat("echo ${KYRO_TMP//?/${KYRO_TMP//?/$KYRO_TMP}}; ", 400),
		held + "; srun $a12", held + `; xterm -e "$a12"`, `a="$b"; b="$a"; srun $a`,
		strings.Repeat(`cp -a "$x" "$KYRO_TMP/c"; `, 500) + strings.Repeat(`echo x > "$KYRO_TMP/c/a"; `, 500),
		strings.Repeat("tar -cf - a b c d e f g h | ", 200) + "tar -xf - -C x" + strings.Repeat(" -C y", 500),
		// values that use themselves, values commands are given, copies
		// of copies and lists of commands one option holds
		"a='rm -rf x'" + strings.Repeat(`; a="$a $a"`, 60) + "; srun $a", strings.Repeat(`X="rm -rf ~/x" `, 2000) + "make",
		strings.Repeat(`cp -a t "$KYRO_TMP/c"; mv "$KYRO_TMP/c" "$KYRO_TMP/d"; cp -a "$KYRO_TMP/d" "$KYRO_TMP/c"; `, 800),
		"ugrep --filter='" + strings.Repeat("p:rm -rf ~/x,", 3000) + "' pat", "cargo watch" + strings.Repeat(" -x 'watch -x check'", 3000),
		// many start folders and inputs for one command, and copies of
		// folders that hold copies, each holding more
		"find " + strings.Repeat(". ", 3000) + "-exec chmod 666 {} +", "parallel chmod 666 {} ::: " + strings.Repeat("x ", 5000),
		"find . | parallel " + strings.Repeat("{} ", 3000), strings.Repeat("find . -exec find {} -exec chmod 666 {} + + ; ", 200),
		`mkdir w; cp -a t w/t; ` + strings.Repeat(`cp -a w w2; cp -a w2 w/x; `, 300) + `echo x > w/t/x; find w -exec chmod 666 {} +`,
	}
}

// soon judges l, failing the test unless the verdict comes within a few
// seconds.
func soon(t *testing.T, c *Checker, l string) Verdict {
	t.Helper()
	done := make(chan Verdict, 1)
	go func() { done <- c.Shell(l) }()
	select {
	case v := <-done:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("no verdict on %.200q", l)
	}
	return Verdict{}
}

// testLines are the string literals of this package's tests: shell lines
// for the most part.
func testLines(t *testing.T) []string {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			if b, ok := n.(*ast.BasicLit); ok && b.Kind == token.STRING {
				if s, err := strconv.Unquote(b.Value); err == nil && s != "" && !seen[s] {
					seen[s] = true
					out = append(out, s)
				}
			}
			return true
		})
	}
	return out
}

// mutated is a line changed in one of several ways: run through a shell,
// by a program Kyro has no model for, with standard input that is itself,
// as a function that calls itself, cut short, or with a byte the shell
// reads specially put in.
func mutated(r *rand.Rand, l string) string {
	switch r.Intn(7) {
	case 0:
		return "bash -c " + shellQuote(l)
	case 1:
		return "srun " + l
	case 2:
		return "cd /dev && bash stdin <<< " + shellQuote(l)
	case 3:
		return "f() { " + l + "; f; }; f"
	case 4:
		return l[:r.Intn(len(l)+1)]
	case 5:
		return l + " < -"
	}
	const special = "()[]{}$'\"`;&|<>#!\\ \n-="
	i := r.Intn(len(l) + 1)
	return l[:i] + string(special[r.Intn(len(special))]) + l[i:]
}

// Every line is judged, and soon: none crashes Kyro or keeps it busy, as
// lines that read themselves, recurse or nest too deep are judged unclear.
// KYRO_SHELL_LINES may name a JSON file of more lines to try.
func TestEveryLineEnds(t *testing.T) {
	c := notesChecker()
	judge := func(l string) Verdict {
		t.Helper()
		return soon(t, c, l)
	}
	for _, l := range deepLines() {
		judge(l)
	}
	grow := strings.Repeat("${KYRO_TMP//?/", 6) + "$KYRO_TMP" + strings.Repeat("}", 6)
	for _, l := range []string{
		strings.Repeat("( ", 3000) + "ls" + strings.Repeat(" )", 3000),
		strings.Repeat("env ", 3000) + "ls",
		strings.Repeat("x", maxSource+1),
		"echo hi > " + grow, "touch " + grow, "a=/" + strings.Repeat("x", 2000) + "; b=${a//x/$a}; c=${b//x/$b}; echo hi > $c",
	} {
		if v := judge(l); v.Decision != AskUser || v.Category != CatUnclear {
			t.Errorf("%.40q... should ask as unclear: %v %v", l, v.Decision, v.Category)
		}
	}
	lines := testLines(t)
	if p := os.Getenv("KYRO_SHELL_LINES"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var more []string
		if err := json.Unmarshal(b, &more); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, more...)
	}
	r := rand.New(rand.NewSource(1))
	start := time.Now()
	for _, l := range lines {
		judge(l)
		judge(mutated(r, l))
		judge(mutated(r, mutated(r, l)))
	}
	t.Logf("%d lines, each judged with two changed ones, in %v", len(lines), time.Since(start))
}

// What Kyro looks up on disk counts toward the work a line may cost: a
// pattern whose every folder part matches links to the folder itself, or a
// path through such a link deeper than any program needs, is judged
// unclear, and soon.
func TestFilesystemWorkEnds(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	if !makeLink(t, ".", filepath.Join(root, "l")) {
		t.Skip("links need rights on Windows")
	}
	for i := 0; i < 10; i++ {
		os.Symlink(".", filepath.Join(scratch, "l"+strconv.Itoa(i)))
	}
	// links that lead through themselves, growing at each turn
	os.Symlink("./m/m/m/m/m/m/m/m", filepath.Join(root, "m"))
	os.Symlink("k/k/k/k", filepath.Join(scratch, "k"))
	c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	deep := strings.Repeat("l/", 30000) + "x"
	many := func(f func(i int) string, n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(f(i))
		}
		return b.String()
	}
	for _, l := range []string{
		`rm -f "$KYRO_TMP"/*/*/*/*/*/*/x`,
		`rm -rf "$KYRO_TMP"/*/*/*/*/*/*/*/*/*/*/`,
		`cd "$KYRO_TMP" && for f in */*/*/*/*/*/x; do echo "$f"; done`,
		"echo x > " + deep, "touch " + deep, "mytool rm " + deep, "cat " + deep, "cd " + deep + " && ls",
		"touch" + many(func(i int) string { return " m/" + strconv.Itoa(i) }, 200),
		`cd "$KYRO_TMP" && ` + strings.Repeat("echo x > k/x; ", 100), "cat" + strings.Repeat(" m/x", 200), "echo x > m/a",
		`find . -exec chmod 666 {} +`, `find "$KYRO_TMP" ` + strings.Repeat(`"$KYRO_TMP"/l1 `, 50) + `-exec sed -i s/a/b/ {} +`,
	} {
		if v := soon(t, c, l); v.Decision != AskUser || v.Category != CatUnclear {
			t.Errorf("%.60q should ask as unclear: %v %v", l, v.Decision, v.Category)
		}
	}
	done := make(chan Verdict, 1)
	go func() { done <- c.Tool("write_file", map[string]any{"file_path": "m/x", "content": "x"}) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no verdict on a write through m")
	}
	allowed(t, c,
		`rm -f "$KYRO_TMP"/*/x`,
		`cd "$KYRO_TMP" && for f in l1/*; do echo "$f"; done`,
		"echo x > "+strings.Repeat("l/", 100)+"x",
	)
}

// FuzzShell judges lines made from deepLines: none may crash or hang.
func FuzzShell(f *testing.F) {
	for _, l := range deepLines() {
		if len(l) < 4096 {
			f.Add(l)
		}
	}
	c := notesChecker()
	f.Fuzz(func(t *testing.T, l string) { c.Shell(l) })
}
