package tools

import (
	"fmt"
	"strings"
)

// All returns every built-in tool in the order they are shown to the model.
func All() []Tool {
	return []Tool{
		ReadFile{}, WriteFile{}, Edit{}, Glob{}, GrepSearch{}, RepoMap{}, RunShell{},
		TodoWrite{}, WorkflowTool{}, ApprovePlan{}, AskUser{}, WebSearch{}, WebFetch{},
		Screenshot{}, BrowserTool{}, Verify{}, TryChecks{}, SaveMemory{}, AgentTool{}, JobsTool{}, LSP{},
		SessionSearch{},
	}
}

// countText is a count with its noun: 1 check, 3 checks.
func countText(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if strings.TrimSpace(x) == strings.TrimSpace(s) {
			return true
		}
	}
	return false
}
