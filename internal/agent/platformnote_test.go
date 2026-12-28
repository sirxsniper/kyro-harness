package agent

import (
	"strings"
	"testing"
)

// On Windows the prompt gives the root with forward slashes and names Git
// Bash, with this computer's note on the line after the environment.
func TestPromptPlatformWindows(t *testing.T) {
	defer func(old string) { promptOS = old }(promptOS)
	promptOS = "windows"
	note := "The shell is bash (Git Bash): write Windows paths with forward slashes (C:/Users/... or /c/Users/...), never backslashes, and quote them; discard output with /dev/null, never nul."
	p := SystemPrompt(`C:\Users\dan\code\notes`, `C:\Program Files\Git\bin\bash.exe`, "", "", "", note)
	head, _, _ := strings.Cut(p, "How to work:")
	if strings.Contains(head, `\`) {
		t.Fatalf("a backslash before the rules:\n%s", head)
	}
	if !strings.Contains(head, "You do software work in the project at C:/Users/dan/code/notes.\n") {
		t.Fatalf("the root:\n%s", head)
	}
	if !strings.Contains(head, "Environment: Windows, shell Git Bash, git repository: no.") || !strings.Contains(head, ", git repository: no.\n"+note+"\n\n") {
		t.Fatalf("the environment and its note:\n%s", head)
	}
	p = SystemPrompt(`C:\code\notes`, "powershell", "", "", "", "")
	if !strings.Contains(p, "Environment: Windows, shell powershell, git repository: no.") || !strings.Contains(p, ", git repository: no.\n\nHow to work:") {
		t.Fatalf("PowerShell, with no note:\n%s", p)
	}
}

// Elsewhere the root and shell are as given, and with no note nothing is
// added.
func TestPromptPlatformElsewhere(t *testing.T) {
	defer func(old string) { promptOS = old }(promptOS)
	promptOS = "linux"
	root := t.TempDir()
	p := SystemPrompt(root, "/usr/bin/bash", "", "", "", "")
	if !strings.Contains(p, "project at "+root+".\n") || !strings.Contains(p, "Environment: Linux, shell bash, git repository: no.") || !strings.Contains(p, ", git repository: no.\n\nHow to work:") {
		t.Fatalf("linux:\n%s", p)
	}
	promptOS = "darwin"
	p = SystemPrompt(root, "/bin/zsh", "", "", "", "Command-line tools are BSD, not GNU.")
	if !strings.Contains(p, "Environment: macOS, shell zsh, git repository: no.") || !strings.Contains(p, ", git repository: no.\nCommand-line tools are BSD, not GNU.\n\nHow to work:") {
		t.Fatalf("macOS:\n%s", p)
	}
}
