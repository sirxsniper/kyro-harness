package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A native command (no args: key) keeps $1 and shell snippets as written;
// only $ARGUMENTS, ${ARGUMENTS:-…} and $TARGET change.
func TestPositionalOnlyWithArgsKey(t *testing.T) {
	c := Parse("cols", "Print the first column with awk '{print $1}' of $ARGUMENTS; ${ARGUMENTS:-the log}. $0 $2 $@")
	got := c.Expand("app.log")
	want := "Print the first column with awk '{print $1}' of app.log; app.log. $0 $2 $@"
	if got != want {
		t.Fatalf("native command changed:\n got %q\nwant %q", got, want)
	}
	if got := c.Expand(""); !strings.Contains(got, "; the log.") || !strings.Contains(got, "(nothing given; use the conversation so far)") {
		t.Fatalf("defaults: %q", got)
	}
	if c.Args != "" {
		t.Fatalf("args = %q", c.Args)
	}
}

func TestPositionalArgs(t *testing.T) {
	cases := []struct {
		mode, body, args, want string
	}{
		// pi: 1-based, a missing one is "", defaults and slices.
		{"pi", "Review $1 against $2 ($3).", "a.go 'b c.go'", "Review a.go against b c.go ()."},
		{"pi", "All: $@; first or x: ${1:-x}; third or y: ${3:-y}", "one two", "All: one two; first or x: one; third or y: y"},
		{"pi", "Focus: ${@:-the whole repo}", "", "Focus: the whole repo"},
		{"pi", "Focus: ${@:-the whole repo}", "auth", "Focus: auth"},
		{"pi", "Rest: ${@:2}; two: ${@:1:2}", "a b c d", "Rest: b c d; two: a b"},
		{"pi", "Cell $B$2 and price \\$5 and a$1", "x", "Cell $B$2 and price $5 and a$1"},
		// Claude today: 0-based; a missing one stays; $ARGUMENTS[N].
		{"claude0", "First $0, second $ARGUMENTS[1], third $2.", "a b", "First a, second b, third $2."},
		{"claude0", "Do the task.", "now please", "Do the task.\n\nARGUMENTS: now please"},
		// Older Claude commands: $1 is the first.
		{"claude1", "Create $1 in $2 ($ARGUMENTS).", "button src", "Create button in src (button src)."},
		// No placeholder it counts ($0 is none for claude1, $B$2 never is):
		// the arguments are added, Claude's rule.
		{"claude1", "Keep $0 and $B$2.", "x", "Keep $0 and $B$2.\n\nARGUMENTS: x"},
	}
	for _, c := range cases {
		cmd := &Command{Name: "x", Body: c.body, Args: c.mode}
		if got := cmd.Expand(c.args); got != c.want {
			t.Errorf("%s %q with %q:\n got %q\nwant %q", c.mode, c.body, c.args, got, c.want)
		}
	}
}

// The args: key is read from the front matter, and a plugin's command gets
// its folder for ${KYRO_PLUGIN_DIR}.
func TestArgsKeyAndPluginDir(t *testing.T) {
	plugin := t.TempDir()
	dir := filepath.Join(plugin, "commands")
	writeFile(t, filepath.Join(dir, "make.md"), "---\ndescription: Make one\nusage: <name>\nargs: claude1\n---\nRun ${KYRO_PLUGIN_DIR}/scripts/make.sh $1\n")
	m := Load("", "", Dir{Path: dir, Source: "plugin kit"})
	c := m["make"]
	if c == nil || c.Args != "claude1" || c.Usage != "<name>" {
		t.Fatalf("command = %+v", c)
	}
	want := "Run " + filepath.ToSlash(plugin) + "/scripts/make.sh widget"
	if got := c.Expand("widget"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if Parse("y", "---\nargs: bash\n---\nx").Args != "" {
		t.Fatal("an unknown args: value is no mode")
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := mkdirWrite(path, text); err != nil {
		t.Fatal(err)
	}
}

func mkdirWrite(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

// A typed value that holds ${ARGUMENTS:-…} itself is put in once and left
// as it is: the scan goes on after it (it used to scan it again, forever).
func TestDefaultsValueHoldsTheForm(t *testing.T) {
	for _, mode := range []string{"", "pi", "claude0"} {
		c := Parse("cmd", "---\nargs: "+mode+"\n---\nDo ${ARGUMENTS:-x} now.")
		if mode == "" {
			c = Parse("cmd", "Do ${ARGUMENTS:-x} now.")
		}
		done := make(chan string, 1)
		go func() { done <- c.Expand("${ARGUMENTS:-y}") }()
		select {
		case got := <-done:
			if !strings.Contains(got, "Do ${ARGUMENTS:-y} now.") {
				t.Fatalf("%q: %q", mode, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%q: Expand did not return", mode)
		}
	}
	if got := expandDefaults("a ${ARGUMENTS:-1} b ${ARGUMENTS:-2} c", "ARGUMENTS", ""); got != "a 1 b 2 c" {
		t.Fatalf("defaults: %q", got)
	}
}
