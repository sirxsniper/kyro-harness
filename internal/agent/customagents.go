package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// Custom agents: a Markdown file per agent in ~/.kyro/agents/ (yours) or
// .kyro/agents/ (the project's, once the folder is trusted):
//
//	---
//	name: docs-writer
//	description: Writes and fixes documentation pages
//	tools: read, glob, grep, edit, write
//	max_steps: 40
//	model: spark/qwen3-30b
//	---
//	You write documentation for this project...
//
// The body is the agent's role; the main agent hands it tasks with the
// agent tool, as it does the reviewer and the critic. Tools default to the
// read-only ones every subagent has; edit and write let it change files.
// It runs on the subagent model as every helper does, or on the model it
// names (a server's name and the model, as /model lists them, or the
// model alone on the main model's server).

// CustomAgent is an agent defined in a Markdown file.
type CustomAgent struct {
	Name, Description, Prompt, Path string
	Tools                           map[string]bool // nil: the subagents' usual read-only tools
	MaxSteps                        int
	Model                           string // the model it runs on ("": the subagent model)
	// Warning says what of the file Kyro did not take ("" when nothing),
	// such as another app's model name.
	Warning string
}

// Edits reports whether the agent may change files.
func (c CustomAgent) Edits() bool { return c.Tools["edit"] || c.Tools["write_file"] }

// LoadAgents reads the agents in the given folders; a later folder's agent
// replaces an earlier one of the same name. Broken files are reported.
func LoadAgents(dirs ...string) ([]CustomAgent, []string) {
	byName := map[string]CustomAgent{}
	var problems []string
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
		for _, f := range files {
			c, err := parseAgent(f)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", f, err))
				continue
			}
			byName[c.Name] = c
		}
	}
	var out []CustomAgent
	for _, c := range byName {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, problems
}

func parseAgent(path string) (CustomAgent, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return CustomAgent{}, err
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	c := CustomAgent{Path: path, Name: strings.TrimSuffix(filepath.Base(path), ".md"), MaxSteps: 60}
	body := text
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end < 0 {
			return c, fmt.Errorf("the front matter has no closing ---")
		}
		head := text[4 : 4+end]
		body = strings.TrimPrefix(text[4+end+4:], "\n")
		for _, line := range strings.Split(head, "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(strings.ToLower(k)), strings.Trim(strings.TrimSpace(v), `"'`)
			switch k {
			case "name":
				c.Name = v
			case "description":
				// It goes into the system prompt (# More agents): one plain
				// line, chat-template texts out, as a skill's description.
				c.Description = ext.PromptLine(v)
			case "tools":
				c.Tools = agentTools(v)
			case "model":
				if otherAppModel(v) {
					// Claude Code's and pi's model words name no model here: the
					// agent runs on the subagent model.
					c.Warning = fmt.Sprintf("model %q is another app's name for a model, so it runs on the subagent model", v)
				} else {
					c.Model = v
				}
			case "max_steps", "steps":
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					c.MaxSteps = min(n, 200)
				}
			}
		}
	}
	c.Name = strings.ToLower(strings.TrimSpace(c.Name))
	c.Prompt = strings.TrimSpace(body)
	switch {
	case c.Name == "" || strings.ContainsAny(c.Name, " \t/"):
		return c, fmt.Errorf("the name must be one word")
	case rolePrompts[c.Name] != "" || c.Name == RoleJudge:
		return c, fmt.Errorf("%q is a built-in agent", c.Name)
	case c.Description == "":
		return c, fmt.Errorf("it needs a description: what it is for, so the main agent knows when to use it")
	case c.Prompt == "":
		return c, fmt.Errorf("it needs a body: the agent's role and how it works")
	}
	return c, nil
}

// otherAppModel reports a model word of another app's agent files
// (Claude Code's sonnet, opus, haiku, inherit), which names no Kyro model.
func otherAppModel(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "sonnet", "opus", "haiku", "inherit", "default", "fast", "claude":
		return true
	}
	return false
}

// agentTools reads a tools list ("read, grep, edit" or "[read, edit]"):
// familiar names are taken for the tools here. Subagents never start
// subagents, ask the user, or run workflows.
func agentTools(v string) map[string]bool {
	v = strings.Trim(v, "[]")
	out := map[string]bool{}
	for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
		t = strings.ToLower(strings.Trim(t, `"'`))
		switch t {
		case "web":
			out["web_search"], out["web_fetch"] = true, true
			continue
		case "write":
			t = "write_file"
		case "search":
			t = "grep_search"
		}
		if real, ok := toolAliases[t]; ok {
			t = real
		}
		if subagentTools[t] || builderTools[t] {
			out[t] = true
		}
	}
	return out
}

// AgentsPrompt lists the custom agents for the system prompt.
func AgentsPrompt(list []CustomAgent) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n# More agents\nBesides reviewer, critic, explorer and builder, the agent tool takes these roles:\n")
	for _, c := range list {
		edits := ""
		if c.Edits() {
			edits = " (changes files)"
		}
		fmt.Fprintf(&b, "- %s: %s%s\n", c.Name, c.Description, edits)
	}
	return b.String()
}

// SetAgents gives the agent the custom agents it may hand tasks to.
func (a *Agent) SetAgents(list []CustomAgent) {
	m := map[string]CustomAgent{}
	for _, c := range list {
		m[c.Name] = c
	}
	a.subMu.Lock()
	a.custom = m
	a.subMu.Unlock()
}

// CustomAgents are the custom agents it may hand tasks to, by name.
func (a *Agent) CustomAgents() []CustomAgent {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	out := make([]CustomAgent, 0, len(a.custom))
	for _, c := range a.custom {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// customAgent finds a custom agent by name.
func (a *Agent) customAgent(role string) (CustomAgent, bool) {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	c, ok := a.custom[role]
	return c, ok
}
