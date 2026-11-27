package tools

import (
	"bufio"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lines are split as bufio.ScanLines splits them, wherever the pieces read
// end: a \r held at the end of a piece is dropped only before a line end.
func TestLineReaderSplitsAsScanLines(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	alphabet := []byte("ab\r\n\r\n\x00€")
	inputs := []string{"", "\n", "\r", "\r\n", "a", "a\n", "a\r\n", "a\r", "\r\r\n", "\n\n", strings.Repeat("x", 15) + "\r\n", strings.Repeat("y", 16) + "\r\nz", strings.Repeat("z", 31) + "\r"}
	for i := 0; i < 2000; i++ {
		b := make([]byte, rng.Intn(80))
		for j := range b {
			b[j] = alphabet[rng.Intn(len(alphabet))]
		}
		inputs = append(inputs, string(b))
	}
	for _, in := range inputs {
		var want []string
		sc := bufio.NewScanner(strings.NewReader(in))
		for sc.Scan() {
			want = append(want, sc.Text())
		}
		var got []string
		lr := newLineReader(strings.NewReader(in), 16, nil)
		for lr.Scan() {
			got = append(got, string(lr.line))
		}
		if lr.Err() != nil || strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
			t.Fatalf("%q: got %q, want %q (%v)", in, got, want, lr.Err())
		}
	}
}

// A notebook's outputs are left out the same wherever the pieces it is
// read in end.
func TestNotebookScanInPiecesOfAnySize(t *testing.T) {
	image := strings.Repeat("iVBORw0KGgo", 1000)
	text := strings.ReplaceAll(strings.ReplaceAll(notebook, "%IMAGE%", image), "%LONGSOURCE%", strings.Repeat("s\\\"", 1200))
	read := func(size int) []string {
		var lines []string
		lr := newLineReader(strings.NewReader(text), size, &notebookScan{})
		for lr.Scan() {
			lines = append(lines, string(lr.line))
		}
		return lines
	}
	whole := read(1 << 20)
	if len(whole) != 35 || whole[9] != `      "image/png": "<omitted: 11000 characters of output>",` || whole[20] != `    "plt.plot([1, 2, 3])"` {
		t.Fatalf("%q", whole[:21])
	}
	if !strings.HasPrefix(whole[27], `    "s\"s\"`) || len(whole[27]) != lineShow+4 {
		t.Fatalf("a long source is kept as far as it is shown: %d bytes", len(whole[27]))
	}
	for _, size := range []int{16, 17, 64, 4096} {
		if got := read(size); strings.Join(got, "\n") != strings.Join(whole, "\n") {
			t.Fatalf("pieces of %d bytes:\n%s", size, strings.Join(got, "\n"))
		}
	}
}

// A line over 8 MB is cut like any long line, and the rest of the file is
// read.
func TestReadFileWithALineOver8MB(t *testing.T) {
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "bundle.js"), []byte("first\n"+strings.Repeat("a", 9<<20)+"\nlast\n"), 0o644)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "bundle.js"})
	if r.IsError || r.Content != "1\tfirst\n2\t"+strings.Repeat("a", lineShow)+" [line cut]\n3\tlast\n" || r.Display != "bundle.js · 3 lines" {
		t.Fatalf("%.200s\n%s", r.Content, r.Display)
	}
}
