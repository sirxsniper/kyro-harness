package agent

import (
	"strings"
	"testing"
)

// An agent file from Claude Code names a model by Claude's word (sonnet,
// inherit…): the agent loads, on the subagent model, with a warning, and
// a model of Kyro's stays.
func TestAgentOtherAppModelDropped(t *testing.T) {
	d := t.TempDir()
	writeAgent(t, d, "analyzer.md", "---\nname: analyzer\ndescription: Finds patterns\nmodel: inherit\ncolor: yellow\ntools: [\"Read\", \"Grep\"]\n---\nYou analyse.\n")
	writeAgent(t, d, "local.md", "---\nname: local\ndescription: Runs on the spark box\nmodel: spark/qwen3-30b\n---\nYou help.\n")
	list, problems := LoadAgents(d)
	if len(problems) != 0 || len(list) != 2 {
		t.Fatalf("both load: %+v %v", list, problems)
	}
	a, l := list[0], list[1]
	if a.Name != "analyzer" || a.Model != "" || !strings.Contains(a.Warning, `"inherit"`) || !a.Tools["read_file"] || !a.Tools["grep_search"] {
		t.Fatalf("analyzer = %+v", a)
	}
	if l.Model != "spark/qwen3-30b" || l.Warning != "" {
		t.Fatalf("local = %+v", l)
	}
}
