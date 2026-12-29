// Package ext holds the user's own extensions: MCP servers (their tools
// become Kyro tools), skills (instructions loaded when needed), hooks
// (commands run around tool calls and turns) and plugins (folders that
// bundle them with commands and themes). Project extensions count only once
// the folder is trusted; the caller decides what to load.
package ext

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Extensions are the MCP servers, skills, hooks and plugins of one session.
type Extensions struct {
	MCP     *MCP
	Skills  *Skills
	Hooks   *Hooks
	Plugins *Plugins
	Guides  *Guides
	// Installer installs skills the user asks for in the chat (the skill
	// tool's install); nil: the tool says it cannot.
	Installer Installer

	mu          sync.Mutex
	skillHanded bool
}

// New makes an empty set for the project at root. Stdio servers log to
// logDir; hooks run with shell.
func New(root, logDir, shell string) *Extensions {
	return &Extensions{MCP: NewMCP(root, logDir), Skills: &Skills{}, Hooks: NewHooks(root, shell), Plugins: &Plugins{}, Guides: &Guides{}}
}

// Tools waits for the MCP connections begun so far (each has its own time
// limit) and returns the tools that became ready since the last call: the
// skill tool once there are skills (counting those turned off: the built-in
// ones make that always), then the servers' tools.
func (e *Extensions) Tools(ctx context.Context) []tools.Tool {
	if e == nil {
		return nil
	}
	var out []tools.Tool
	e.mu.Lock()
	if !e.skillHanded && e.Skills.Count() > 0 {
		e.skillHanded = true
		out = append(out, SkillTool{Skills: e.Skills, Installer: e.Installer})
	}
	e.mu.Unlock()
	return append(out, e.MCP.Wait(ctx)...)
}

// Close runs the session_end hooks and stops the MCP servers.
func (e *Extensions) Close() {
	if e != nil {
		for _, n := range e.Hooks.End().Notices {
			fmt.Fprintln(os.Stderr, "  · "+n)
		}
		e.MCP.Close()
	}
}
