package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// headlessUI prints the reply and tool lines to the terminal.
type headlessUI struct {
	text strings.Builder
	last string
}

func (h *headlessUI) Event(e agent.Event) {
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
		mark := "▸"
		if e.IsError {
			mark = "✗"
		}
		fmt.Fprintf(os.Stderr, "  %s %s %s %s\n", mark, e.Tool, e.Summary, dimText(e.Display))
	case agent.EvNotice, agent.EvCompacted:
		fmt.Fprintf(os.Stderr, "  · %s\n", e.Text)
	}
}

func dimText(s string) string {
	if s == "" {
		return ""
	}
	return "· " + s
}

func (h *headlessUI) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	return agent.PermissionAnswer{Allow: false, Reason: "headless mode cannot approve; use --mode auto or full"}
}

func (h *headlessUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return "", fmt.Errorf("no one to ask in headless mode")
}

func runHeadless(cfg agent.Config, prompt string, resumed []provider.Message) error {
	ui := &headlessUI{}
	a := agent.New(cfg, ui)
	if resumed != nil {
		a.LoadMessages(resumed)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cfg.Ext != nil {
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
	if ui.last != "" {
		fmt.Println(ui.last)
	}
	if err != nil {
		return err
	}
	if a.State().Unverified() {
		fmt.Fprintln(os.Stderr, "  ! Not verified: files changed since the last passing check")
		cfg.Ext.Close() // os.Exit skips the deferred close
		os.Exit(2)
	}
	return nil
}
