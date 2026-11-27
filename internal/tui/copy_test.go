package tui

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// copyModel is a model with three replies, the last holding two code
// blocks, and copyText stubbed to say it went the route given.
func copyModel(t *testing.T, route string) (*model, *string) {
	t.Helper()
	m := memoryModel(t)
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: "first"}, {Role: "assistant", Content: "Reply one."},
		{Role: "user", Content: "second"}, {Role: "assistant", Content: "Reply two,\non two lines."},
		{Role: "user", Content: "third"}, {Role: "assistant", Content: "Run this:\n\n```sh\ngo test ./...\n```\n\nthen this:\n\n```go\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n```\n"},
	})
	var got string
	old := copyText
	copyText = func(s string) string { got = s; return route }
	t.Cleanup(func() { copyText = old })
	return m, &got
}

func TestCopyRepliesAndCodeBlocks(t *testing.T) {
	m, got := copyModel(t, "pbcopy")
	m.cmdCopy("")
	if !strings.HasPrefix(*got, "Run this:") {
		t.Fatalf("/copy copies the last reply: %q", *got)
	}
	m.cmdCopy("2")
	if *got != "Reply two,\non two lines." {
		t.Fatalf("/copy 2 copies the reply before it: %q", *got)
	}
	if !strings.Contains(screenText(m), "Copied the reply before the last (2 lines) to the clipboard.") {
		t.Fatalf("it says what it copied:\n%s", screenText(m))
	}
	m.cmdCopy("code 2")
	if *got != "func main() {\n\tfmt.Println(\"hi\")\n}" {
		t.Fatalf("/copy code 2 copies the second block raw: %q", *got)
	}
	m.cmdCopy("code")
	if *got != "go test ./...\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}" {
		t.Fatalf("/copy code copies every block, a blank line between: %q", *got)
	}
	*got = ""
	m.cmdCopy("code 3")
	m.cmdCopy("5")
	m.cmdCopy("everything")
	if *got != "" {
		t.Fatalf("nothing is copied for a block or reply that is not there: %q", *got)
	}
	s := screenText(m)
	for _, want := range []string{"The last reply has 2 code blocks: /copy code 1 to 2.", "There are only 3 replies to copy.", "/copy 2 the one before it"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q:\n%s", want, s)
		}
	}
}

// Only sent to the terminal, the copy says so, and what to do when
// nothing arrives.
func TestCopySaysWhenOnlyTheTerminalGotIt(t *testing.T) {
	m, _ := copyModel(t, "terminal")
	m.cmdCopy("")
	s := screenText(m)
	if strings.Contains(s, "Copied") || !strings.Contains(s, "Sent the last reply (") || !strings.Contains(s, "Terminal.app never does") || !strings.Contains(s, "set -g set-clipboard on") {
		t.Fatalf("an OSC 52 copy is not said to be copied:\n%s", s)
	}
}

func TestCopyRoutes(t *testing.T) {
	var osc, tmux, local bool
	routes := func(ssh, inTmux, localWorks bool) clipRoutes {
		osc, tmux, local = false, false, false
		return clipRoutes{ssh: ssh, tmux: inTmux,
			local: func(string) string {
				local = true
				if localWorks {
					return "pbcopy"
				}
				return ""
			},
			osc52:    func(string) { osc = true },
			tmuxLoad: func(string) bool { tmux = true; return true },
		}
	}
	if how := routes(false, false, true).copy("x"); how != "pbcopy" || osc {
		t.Fatalf("a local copy that works skips the terminal: %q, osc %v", how, osc)
	}
	if how := routes(false, false, false).copy("x"); how != "terminal" || !osc || !local {
		t.Fatalf("without a local tool the terminal gets it: %q", how)
	}
	if how := routes(true, false, true).copy("x"); how != "terminal" || local || !osc {
		t.Fatalf("over SSH the local tool would copy on the remote machine: %q, local %v", how, local)
	}
	if how := routes(true, true, true).copy("x"); how != "terminal+tmux" || !osc || !tmux {
		t.Fatalf("inside tmux its buffer gets it too: %q", how)
	}
	if !sentToTerminal("terminal+tmux") || sentToTerminal("clipboard") {
		t.Fatal("sentToTerminal")
	}
}

func TestSelectHintPerTerminal(t *testing.T) {
	for _, c := range []struct{ goos, prog, lc, want string }{
		{"darwin", "Apple_Terminal", "", "fn+drag"},
		{"darwin", "iTerm.app", "", "option+drag"},
		{"darwin", "tmux", "iTerm2", "option+drag"},
		{"darwin", "vscode", "", "option+click (turn on terminal.integrated.macOptionClickForcesSelection)"},
		{"darwin", "", "", "shift+drag (option+drag in iTerm2, fn+drag in Terminal)"},
		{"darwin", "tmux", "", "shift+drag (option+drag in iTerm2, fn+drag in Terminal)"},
		{"darwin", "ghostty", "", "shift+drag"},
		{"darwin", "WezTerm", "", "shift+drag"},
		{"linux", "vscode", "", "shift+drag"},
		{"linux", "", "", "shift+drag"},
		{"windows", "", "", "shift+drag"},
	} {
		if got := selectHintFor(c.goos, c.prog, c.lc); got != c.want {
			t.Errorf("%s %q %q: %q, want %q", c.goos, c.prog, c.lc, got, c.want)
		}
	}
}

// With one code block, a number past it points at /copy code itself.
func TestCopyCodePastTheOnlyBlock(t *testing.T) {
	m, got := copyModel(t, "pbcopy")
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "show it"}, {Role: "assistant", Content: "Here:\n\n```go\nfunc main() {}\n```\n"}})
	m.cmdCopy("code 2")
	if *got != "" {
		t.Fatalf("nothing is copied: %q", *got)
	}
	s := screenText(m)
	if !strings.Contains(s, "The last reply has 1 code block: /copy code copies it.") || strings.Contains(s, "1 to 1") {
		t.Fatalf("the message for one block:\n%s", s)
	}
}
