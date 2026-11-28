package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// headlessUI prints the reply and tool lines to the terminal.
type headlessUI struct {
	mu    sync.Mutex // subagents and background work send events from their own goroutines
	text  strings.Builder
	last  string
	quiet bool
	tools []toolRecord
	limit string // the weekly limit notice, when the week ended or refused
}

type toolRecord struct {
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	Result  string `json:"result"`
	Error   bool   `json:"error,omitempty"`
}

func (h *headlessUI) Event(e agent.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch e.Kind {
	case agent.EvText:
		if e.Sub == "" {
			h.text.WriteString(e.Text)
		}
	case agent.EvReplyDone:
		if e.Sub == "" {
			if t := strings.TrimSpace(h.text.String()); t != "" {
				h.last = t
			}
			h.text.Reset()
		}
	case agent.EvToolEnd:
		// The result is what the display adds to the summary, so a file
		// the summary names is named once.
		result := agent.AfterPath(e.Tool, e.Summary, e.Display)
		h.tools = append(h.tools, toolRecord{Tool: e.Tool, Summary: e.Summary, Result: result, Error: e.IsError})
		if h.quiet {
			return
		}
		mark := "▸"
		if e.IsError {
			mark = "✗"
		}
		fmt.Fprintln(os.Stderr, toolLine(mark, e.Tool, e.Summary, result))
	case agent.EvNotice, agent.EvCompacted:
		if e.Level == "limit" {
			h.limit = e.Text
		}
		if !h.quiet {
			fmt.Fprintf(os.Stderr, "  · %s\n", e.Text)
		}
	case agent.EvBackground:
		if !h.quiet && e.Text != "" {
			fmt.Fprintf(os.Stderr, "  · %s\n", e.Text)
		}
	}
}

// toolLine is a tool's progress line: its mark, its name, its summary and
// what its result adds to it.
func toolLine(mark, tool, summary, result string) string {
	line := "  " + mark + " " + tool
	if summary != "" {
		line += " " + summary
	}
	if result != "" {
		line += " · " + result
	}
	return line
}

func (h *headlessUI) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	return agent.PermissionAnswer{Allow: false, Reason: "headless mode cannot approve; use --mode auto or full"}
}

func (h *headlessUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return "", fmt.Errorf("no one to ask in headless mode")
}

func runHeadless(cfg agent.Config, prompt string, resumed []provider.Message, asJSON bool, agents []agent.CustomAgent) error {
	ui := &headlessUI{quiet: asJSON}
	a := agent.New(cfg, ui)
	a.SetAgents(agents)
	if resumed != nil {
		a.LoadMessages(resumed)
		a.Resume()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cfg.Ext != nil {
		for _, n := range cfg.Ext.Plugins.TakeNotices() {
			fmt.Fprintf(os.Stderr, "  ! %s\n", n)
		}
		cfg.Ext.MCP.WaitAll(ctx)
		for _, n := range cfg.Ext.MCP.TakeNotices() {
			fmt.Fprintf(os.Stderr, "  ! %s\n", n)
		}
	}
	var err error
	if name, args, _ := strings.Cut(strings.TrimPrefix(prompt, "/"), " "); strings.HasPrefix(prompt, "/") && cfg.Commands[name] != nil {
		err = a.RunCommand(ctx, cfg.Commands[name], args)
		if ui.last == "" {
			msgs := a.Messages()
			if n := len(msgs); n > 0 {
				if s, ok := msgs[n-1].Content.(string); ok {
					ui.last = s
				}
			}
		}
	} else {
		err = a.Run(ctx, prompt)
	}
	if asJSON {
		st := a.Stats()
		nonNil := func(l []string) []string {
			if l == nil {
				return []string{}
			}
			return l
		}
		if ui.tools == nil {
			ui.tools = []toolRecord{}
		}
		reply := ui.last
		msgs := a.Messages() // the stored answer, cleaned of reasoning markers
		for i := len(msgs) - 1; i >= 0; i-- {
			if s, ok := msgs[i].Content.(string); ok && msgs[i].Role == "assistant" && strings.TrimSpace(s) != "" {
				reply = strings.TrimSpace(s)
				break
			}
		}
		out := map[string]any{
			"reply": reply, "tools": ui.tools, "verified": !a.State().Unverified(), "checks": checksWord(a.State().Unverified(), !a.HasChecks()),
			"evidence": nonNil(a.State().Evidence), "changed_files": nonNil(a.State().ChangedFiles()),
			"model": st.Model, "context_used": st.CtxUsed, "cache_percent": st.CachePct,
		}
		if err != nil {
			out["error"] = err.Error()
		}
		if ui.limit != "" {
			out["weekly_limit"] = ui.limit
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		if err != nil {
			return &exitCode{code: 1, err: err, reported: true}
		}
		return runEnd(a, ui.limit)
	}
	if ui.last != "" {
		fmt.Println(ui.last)
	}
	if err != nil {
		return err
	}
	end := runEnd(a, ui.limit)
	switch {
	case end != nil && end.(*exitCode).code == 2:
		fmt.Fprintln(os.Stderr, "  ! Checks failing: the project's checks did not pass after the last change")
	case end == nil && a.State().Unverified():
		fmt.Fprintln(os.Stderr, "  · Not checked: this folder has no build or tests to run")
	}
	return end
}

// runEnd is how a finished one-task run ends, the same for text, json and
// stream-json: exit code 3 when the server refused it for the weekly limit,
// 2 when the project's checks fail after the last change, else nil. kyro
// exits with the code after everything is stopped.
func runEnd(a *agent.Agent, limit string) error {
	if w := a.Week(); limit != "" && w != nil && w.State == "closed" {
		return &exitCode{code: 3, reported: true}
	}
	if a.State().Unverified() && a.HasChecks() {
		return &exitCode{code: 2, reported: true}
	}
	return nil
}
