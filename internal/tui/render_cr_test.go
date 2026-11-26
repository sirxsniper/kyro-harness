package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// Windows output (\r\n) and progress bars (\r) never leave a \r on screen:
// it sends the cursor back and the line is wiped.
func TestToolOutputWithCarriageReturns(t *testing.T) {
	out := "exit_code: 0\r\nstdout:\r\n\r\n\r\nName          : AMD Ryzen 9 7950X\r\nNumberOfCores : 16\r\nloading 10%\rloading 100%\r\nsix\r\nseven\r\n"
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "powershell.exe -Command Get-CimInstance", Output: out, Display: "exit 0"}
	got := renderToolEnd(e, 120, false)
	if strings.Contains(got, "\r") {
		t.Fatalf("a \\r reached the screen: %q", got)
	}
	plain := ansi.Strip(got)
	if !strings.Contains(plain, "AMD Ryzen 9 7950X") || !strings.Contains(plain, "NumberOfCores : 16") || !strings.Contains(plain, "loading 100%") || strings.Contains(plain, "loading 10%\n") {
		t.Fatalf("the first lines with text, a progress line as it ended:\n%s", plain)
	}
	for _, l := range strings.Split(strings.TrimRight(plain, "\n"), "\n")[1:] {
		if strings.TrimSpace(l) == "" {
			t.Fatalf("no empty lines in the preview:\n%s", plain)
		}
	}
}
