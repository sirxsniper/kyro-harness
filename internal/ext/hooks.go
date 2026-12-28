package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Hook events.
const (
	EventPreTool      = "pre_tool"
	EventPostTool     = "post_tool"
	EventSessionStart = "session_start"
	EventUserPrompt   = "user_prompt"
	EventStop         = "stop"
	EventToolFailed   = "tool_failed"
	EventAgentEnd     = "agent_end"
	EventPreCompact   = "pre_compact"
	EventAttention    = "attention"
	EventSessionEnd   = "session_end"
)

const (
	hookTimeout   = 30 * time.Second
	endTimeout    = 10 * time.Second // session_end, and what still runs then: closing Kyro waits no longer
	maxHookOutput = 64 << 10         // kept of a hook's stdout or stderr
	maxHookResult = 100 << 10
	maxHookNote   = 8 << 10 // of a post_tool note given to the model
)

// Hooks runs the user's hook commands. Each runs in the project folder
// through the shell, gets the event as JSON on stdin, and has 30 seconds. A
// plugin's hook also gets the plugin's folder as $KYRO_PLUGIN_DIR.
type Hooks struct {
	root  string
	shell string

	mu      sync.Mutex
	set     config.Hooks
	timeout time.Duration
	started bool           // a session began, so its end is told
	beside  sync.WaitGroup // the hooks nobody waits for (agent_end, attention)
}

// NewHooks makes a runner for the project at root.
func NewHooks(root, shell string) *Hooks {
	return &Hooks{root: root, shell: shell, timeout: hookTimeout}
}

// Set replaces the hooks.
func (h *Hooks) Set(set config.Hooks) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.set = set
	h.mu.Unlock()
}

// List returns the hooks.
func (h *Hooks) List() config.Hooks {
	if h == nil {
		return config.Hooks{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.set
}

// Outcome is what running the hooks of one event gave.
type Outcome struct {
	Block   bool     // a pre_tool hook refused the call
	Reason  string   // its stderr, for the model
	Output  string   // stdout of the hooks, joined
	Notices []string // failures, for the user
	// Imported is what imported plugins' session_start hooks printed, which
	// goes on the conversation's first message, never into the system prompt
	// ("" until the import engine runs such hooks apart).
	Imported string
}

// Matches reports whether a hook's match covers a tool: "" or "*" match
// every tool, otherwise a name or glob, or several joined with "|".
func Matches(pattern, tool string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	for _, p := range strings.Split(pattern, "|") {
		p = strings.TrimSpace(p)
		if p == tool {
			return true
		}
		if ok, err := path.Match(p, tool); err == nil && ok {
			return true
		}
	}
	return false
}

// PreTool runs the pre_tool hooks for a call. The first hook that exits
// with code 2 blocks it.
func (h *Hooks) PreTool(ctx context.Context, tool string, args map[string]any) Outcome {
	if h == nil {
		return Outcome{}
	}
	return h.run(ctx, EventPreTool, h.List().PreTool, tool, map[string]any{"tool": tool, "args": args})
}

// PostTool runs the post_tool hooks after a call; their stdout becomes a note
// for the model.
func (h *Hooks) PostTool(ctx context.Context, tool string, args map[string]any, result string) Outcome {
	if h == nil {
		return Outcome{}
	}
	if len(result) > maxHookResult {
		result = result[:maxHookResult]
	}
	return h.run(ctx, EventPostTool, h.List().PostTool, tool, map[string]any{"tool": tool, "args": args, "result": result})
}

// SessionStart runs the session_start hooks; their stdout goes to the end of
// the system prompt.
func (h *Hooks) SessionStart(ctx context.Context) Outcome {
	if h == nil {
		return Outcome{}
	}
	h.mu.Lock()
	h.started = true
	h.mu.Unlock()
	return h.run(ctx, EventSessionStart, h.List().SessionStart, "", nil)
}

// UserPrompt runs the user_prompt hooks when the user sends a message; their
// stdout is given to the model with the message, as context.
func (h *Hooks) UserPrompt(ctx context.Context, prompt string) Outcome {
	if h == nil {
		return Outcome{}
	}
	if len(prompt) > maxHookResult {
		prompt = prompt[:maxHookResult]
	}
	return h.run(ctx, EventUserPrompt, h.List().UserPrompt, "", map[string]any{"prompt": prompt})
}

// Stop runs the stop hooks when a turn ends.
func (h *Hooks) Stop(ctx context.Context) Outcome {
	if h == nil {
		return Outcome{}
	}
	return h.run(ctx, EventStop, h.List().Stop, "", nil)
}

// ToolFailed runs the tool_failed hooks after a call that ended in an error;
// their stdout becomes a note for the model, as a post_tool hook's does.
func (h *Hooks) ToolFailed(ctx context.Context, tool string, args map[string]any, result string) Outcome {
	if h == nil {
		return Outcome{}
	}
	if len(result) > maxHookResult {
		result = result[:maxHookResult]
	}
	return h.run(ctx, EventToolFailed, h.List().ToolFailed, tool, map[string]any{"tool": tool, "args": args, "error": result})
}

// PreCompact runs the pre_compact hooks before the conversation is
// summarised; their stdout says what else the summary must keep.
func (h *Hooks) PreCompact(ctx context.Context, trigger string) Outcome {
	if h == nil {
		return Outcome{}
	}
	return h.run(ctx, EventPreCompact, h.List().PreCompact, "", map[string]any{"trigger": trigger})
}

// AgentEnd runs the agent_end hooks beside the work when a subagent ends,
// and hands their failures to tell.
func (h *Hooks) AgentEnd(agent, task, state, report string, tell func([]string)) {
	if h == nil {
		return
	}
	if len(report) > maxHookResult {
		report = report[:maxHookResult]
	}
	h.runBeside(EventAgentEnd, h.List().AgentEnd, map[string]any{"agent": agent, "task": task, "state": state, "report": report}, tell)
}

// Attention runs the attention hooks beside the work: Kyro waits for the
// person, or its work ended while they were away.
func (h *Hooks) Attention(title, text string, tell func([]string)) {
	if h == nil {
		return
	}
	h.runBeside(EventAttention, h.List().Attention, map[string]any{"title": title, "text": text}, tell)
}

func (h *Hooks) runBeside(event string, list []config.Hook, fields map[string]any, tell func([]string)) {
	if len(list) == 0 {
		return
	}
	h.beside.Add(1)
	go func() {
		defer h.beside.Done()
		if out := h.run(context.Background(), event, list, "", fields); len(out.Notices) > 0 && tell != nil {
			tell(out.Notices)
		}
	}()
}

// End runs the session_end hooks once, when a session began, and waits for
// the hooks still running beside it.
func (h *Hooks) End() Outcome {
	if h == nil {
		return Outcome{}
	}
	h.mu.Lock()
	began := h.started
	h.started = false
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), endTimeout)
	defer cancel()
	var out Outcome
	if began {
		out = h.run(ctx, EventSessionEnd, h.List().SessionEnd, "", nil)
	}
	done := make(chan struct{})
	go func() { h.beside.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	return out
}

func (h *Hooks) run(ctx context.Context, event string, list []config.Hook, tool string, fields map[string]any) Outcome {
	var out Outcome
	var outputs []string
	for _, hk := range list {
		if strings.TrimSpace(hk.Command) == "" {
			continue
		}
		if tool != "" && !Matches(hk.Match, tool) {
			continue
		}
		payload := map[string]any{"event": event, "root": h.root}
		for k, v := range fields {
			payload[k] = v
		}
		stdin, _ := json.Marshal(payload)
		stdout, stderr, code, err := h.exec(ctx, hk, stdin, event, tool)
		name := shortCommand(hk.Command)
		from := ""
		if hk.Plugin != "" {
			from = " of plugin " + hk.Plugin
		}
		switch {
		case err != nil:
			out.Notices = append(out.Notices, fmt.Sprintf("The %s hook %q%s did not run: %v", event, name, from, err))
			continue
		case code == 2 && event == EventPreTool:
			out.Block = true
			out.Reason = strings.TrimSpace(stderr)
			if out.Reason == "" {
				out.Reason = fmt.Sprintf("the hook %q%s refused it", name, from)
			}
			return out
		case code != 0:
			msg := fmt.Sprintf("The %s hook %q%s failed (exit code %d)", event, name, from, code)
			if l := lastLine(stderr); l != "" {
				msg += ": " + l
			}
			out.Notices = append(out.Notices, msg)
			continue
		}
		if s := strings.TrimSpace(stdout); s != "" {
			outputs = append(outputs, s)
		}
	}
	out.Output = strings.Join(outputs, "\n")
	return out
}

// exec runs one hook command. err is set when it could not start or ran out
// of time; otherwise code is its exit code.
func (h *Hooks) exec(ctx context.Context, hk config.Hook, stdin []byte, event, tool string) (stdout, stderr string, code int, err error) {
	command := hk.Command
	h.mu.Lock()
	timeout := h.timeout
	h.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	shell := h.shell
	if shell == "" {
		shell = "/bin/sh"
	}
	var cmd *exec.Cmd
	if base := strings.ToLower(filepath.Base(shell)); strings.Contains(base, "powershell") || strings.Contains(base, "pwsh") {
		cmd = exec.CommandContext(cctx, shell, "-NoProfile", "-NonInteractive", "-Command", command)
	} else {
		cmd = exec.CommandContext(cctx, shell, "-c", command)
	}
	cmd.Dir = h.root
	cmd.Env = append(os.Environ(), "KYRO_HOOK_EVENT="+event, "KYRO_PROJECT_DIR="+h.root, "KYRO_TOOL="+tool)
	if hk.Dir != "" {
		cmd.Env = append(cmd.Env, "KYRO_PLUGIN_DIR="+hk.Dir)
	}
	cmd.Stdin = bytes.NewReader(stdin)
	var ob, eb capBuffer
	ob.max, eb.max = maxHookOutput, maxHookOutput
	cmd.Stdout, cmd.Stderr = &ob, &eb
	setProcGroup(cmd)
	runErr := cmd.Run()
	stdout, stderr = ob.String(), eb.String()
	if cctx.Err() == context.DeadlineExceeded {
		return stdout, stderr, -1, fmt.Errorf("stopped after %d seconds", int(timeout.Seconds()))
	}
	if ctx.Err() != nil {
		return stdout, stderr, -1, errors.New("stopped")
	}
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		return stdout, stderr, ee.ExitCode(), nil
	}
	if runErr != nil {
		return stdout, stderr, -1, runErr
	}
	return stdout, stderr, 0, nil
}

// PostToolNote is how post_tool output is added to a tool result.
func PostToolNote(output string) string {
	output = CutNote(output)
	if output == "" {
		return ""
	}
	return "\n\n[hook] " + output
}

// CutNote is a hook's output cut to what the model is given of it.
func CutNote(output string) string {
	output = strings.TrimSpace(output)
	if len(output) > maxHookNote {
		output = output[:maxHookNote] + "\n[cut]"
	}
	return output
}

func shortCommand(c string) string {
	c = strings.Join(strings.Fields(c), " ")
	if len(c) > 60 {
		c = c[:60] + "…"
	}
	return c
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if len(l) > 200 {
		l = l[:200] + "…"
	}
	return l
}

// capBuffer keeps the first max bytes written to it.
type capBuffer struct {
	max int
	b   bytes.Buffer
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		if len(p) > room {
			c.b.Write(p[:room])
		} else {
			c.b.Write(p)
		}
	}
	return len(p), nil
}

func (c *capBuffer) String() string { return c.b.String() }
