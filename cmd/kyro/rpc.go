package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Two ways for programs (scripts, editors) to drive Kyro, one JSON object a
// line on stdout:
//
//	kyro -p "task" --output stream-json   one task, its events as they happen
//	kyro --rpc                            commands on stdin, events on stdout
//
// RPC commands: {"type":"prompt","text":"..."}, {"type":"steer","text":"..."}
// (read at the next step), {"type":"abort"}, {"type":"compact"}, {"type":"new"},
// {"type":"get_messages"}, {"type":"get_state"}, and answers:
// {"type":"answer","id":"q1","text":"..."} to an "ask" event,
// {"type":"permission_answer","id":"p1","allow":true} to a "permission" one.

// jsonUI writes the agent's events as JSON lines; in RPC mode it asks the
// program for permissions and answers, otherwise it refuses them.
type jsonUI struct {
	mu      sync.Mutex
	w       io.Writer
	rpc     bool
	seq     int
	waiting map[string]chan string
	text    strings.Builder
	last    string
}

func newJSONUI(w io.Writer, rpc bool) *jsonUI {
	return &jsonUI{w: w, rpc: rpc, waiting: map[string]chan string{}}
}

func (u *jsonUI) send(v map[string]any) {
	b, _ := json.Marshal(v)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.w.Write(append(b, '\n'))
}

func (u *jsonUI) Event(e agent.Event) {
	ev := map[string]any{}
	switch e.Kind {
	case agent.EvText:
		if e.Sub != "" {
			return
		}
		u.mu.Lock()
		u.text.WriteString(e.Text)
		u.mu.Unlock()
		ev = map[string]any{"type": "text", "text": e.Text}
	case agent.EvReplyDone:
		if e.Sub != "" {
			return
		}
		u.mu.Lock()
		if t := strings.TrimSpace(u.text.String()); t != "" {
			u.last = t
		}
		u.text.Reset()
		u.mu.Unlock()
		ev = map[string]any{"type": "reply_done"}
	case agent.EvToolStart:
		ev = map[string]any{"type": "tool_start", "tool": e.Tool, "summary": e.Summary}
	case agent.EvToolEnd:
		ev = map[string]any{"type": "tool_end", "tool": e.Tool, "summary": e.Summary, "result": e.Display, "error": e.IsError}
		if e.Auto {
			ev["by_kyro"] = true
		}
	case agent.EvNotice, agent.EvCompacted:
		ev = map[string]any{"type": "notice", "level": e.Level, "text": e.Text}
	case agent.EvTurnEnd:
		ev = map[string]any{"type": "turn_end", "checks": checksWord(e.Unverified, e.NoChecks)}
		if e.Suggest != "" {
			ev["suggestion"] = e.Suggest
		}
	default:
		return
	}
	if e.Sub != "" {
		ev["agent"] = e.Sub
	}
	u.send(ev)
}

// checksWord says where the work stands: "checked", "failing" or "not_checked".
func checksWord(unverified, noChecks bool) string {
	switch {
	case !unverified:
		return "checked"
	case noChecks:
		return "not_checked"
	}
	return "failing"
}

// wait sends a request event and waits for the program's answer.
func (u *jsonUI) wait(ctx context.Context, kind string, ev map[string]any) (string, error) {
	u.mu.Lock()
	u.seq++
	id := fmt.Sprintf("%s%d", kind[:1], u.seq)
	ch := make(chan string, 1)
	u.waiting[id] = ch
	u.mu.Unlock()
	ev["type"], ev["id"] = kind, id
	u.send(ev)
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		u.mu.Lock()
		delete(u.waiting, id)
		u.mu.Unlock()
		return "", ctx.Err()
	}
}

// answer delivers the program's answer to a waiting request.
func (u *jsonUI) answer(id, text string) bool {
	u.mu.Lock()
	ch, ok := u.waiting[id]
	delete(u.waiting, id)
	u.mu.Unlock()
	if ok {
		ch <- text
	}
	return ok
}

func (u *jsonUI) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	if !u.rpc {
		return agent.PermissionAnswer{Allow: false, Reason: "headless mode cannot approve; use --mode auto or full"}
	}
	a, err := u.wait(ctx, "permission", map[string]any{"tool": r.Tool, "summary": r.Summary})
	if err != nil || a != "allow" {
		return agent.PermissionAnswer{Allow: false, Reason: "the user declined"}
	}
	return agent.PermissionAnswer{Allow: true}
}

func (u *jsonUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	if !u.rpc {
		return "", fmt.Errorf("no one to ask in headless mode")
	}
	return u.wait(ctx, "ask", map[string]any{"question": q.Text, "choices": q.Options})
}

// runStreamJSON runs one task and writes its events, then a result line.
func runStreamJSON(cfg agent.Config, prompt string, resumed []provider.Message, agents []agent.CustomAgent) error {
	ui := newJSONUI(os.Stdout, false)
	a := agent.New(cfg, ui)
	a.SetAgents(agents)
	if resumed != nil {
		a.LoadMessages(resumed)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cfg.Ext != nil {
		cfg.Ext.MCP.WaitAll(ctx)
	}
	err := a.Run(ctx, prompt)
	res := map[string]any{"type": "result", "reply": ui.last, "checks": checksWord(a.State().Unverified(), !a.HasChecks()),
		"changed_files": nonEmpty(a.State().ChangedFiles())}
	if err != nil {
		res["error"] = err.Error()
	}
	ui.send(res)
	return err
}

func nonEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// runRPC serves commands from stdin until it closes.
func runRPC(cfg agent.Config, agents []agent.CustomAgent, newSession func() (*session.Log, error), stdin io.Reader, stdout io.Writer) error {
	ui := newJSONUI(stdout, true)
	a := agent.New(cfg, ui)
	a.SetAgents(agents)
	var (
		mu     sync.Mutex
		cancel context.CancelFunc
		done   chan struct{}
	)
	running := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return cancel != nil
	}
	if cfg.Ext != nil {
		cfg.Ext.MCP.WaitAll(context.Background())
	}
	ui.send(map[string]any{"type": "ready", "model": a.Stats().Model})
	in := bufio.NewScanner(stdin)
	in.Buffer(make([]byte, 1<<20), 16<<20)
	for in.Scan() {
		var c struct {
			Type, Text, ID, Focus string
			Allow                 bool
		}
		if err := json.Unmarshal(in.Bytes(), &c); err != nil {
			ui.send(map[string]any{"type": "error", "error": "not a JSON command: " + err.Error()})
			continue
		}
		switch c.Type {
		case "prompt":
			if running() {
				ui.send(map[string]any{"type": "error", "error": "a turn is running: steer it, or abort it first"})
				continue
			}
			ctx, cf := context.WithCancel(context.Background())
			mu.Lock()
			cancel, done = cf, make(chan struct{})
			d := done
			mu.Unlock()
			go func(text string) {
				err := a.Run(ctx, text)
				ev := map[string]any{"type": "done", "reply": ui.last}
				if err != nil {
					ev["error"] = err.Error()
				}
				mu.Lock()
				cancel = nil
				mu.Unlock()
				ui.send(ev)
				close(d)
			}(c.Text)
		case "steer":
			a.Tell(c.Text)
		case "abort":
			mu.Lock()
			if cancel != nil {
				cancel()
			}
			mu.Unlock()
		case "answer":
			if !ui.answer(c.ID, c.Text) {
				ui.send(map[string]any{"type": "error", "error": "no question waits with id " + c.ID})
			}
		case "permission_answer":
			ans := "deny"
			if c.Allow {
				ans = "allow"
			}
			if !ui.answer(c.ID, ans) {
				ui.send(map[string]any{"type": "error", "error": "no permission waits with id " + c.ID})
			}
		case "compact":
			if running() {
				ui.send(map[string]any{"type": "error", "error": "a turn is running"})
				continue
			}
			err := a.Compact(context.Background(), c.Focus)
			ev := map[string]any{"type": "compacted"}
			if err != nil {
				ev["error"] = err.Error()
			}
			ui.send(ev)
		case "new":
			if running() {
				ui.send(map[string]any{"type": "error", "error": "a turn is running"})
				continue
			}
			a.Reset()
			if l, err := newSession(); err == nil {
				a.SetLog(l)
			}
			ui.send(map[string]any{"type": "new_session"})
		case "get_messages":
			var out []map[string]string
			for _, m := range a.Messages() {
				t := strings.TrimSpace(session.StripNotes(session.FlatText(m.Content)))
				if (m.Role == "user" || m.Role == "assistant") && t != "" {
					out = append(out, map[string]string{"role": m.Role, "text": t})
				}
			}
			ui.send(map[string]any{"type": "messages", "messages": out})
		case "get_state":
			st := a.Stats()
			ui.send(map[string]any{"type": "state", "model": st.Model, "context_used": st.CtxUsed, "context_max": st.CtxMax,
				"running": running(), "mode": a.Mode().String(), "checks": checksWord(a.State().Unverified(), !a.HasChecks())})
		default:
			ui.send(map[string]any{"type": "error", "error": "unknown command " + c.Type})
		}
	}
	mu.Lock()
	if cancel != nil {
		cancel()
	}
	d := done
	mu.Unlock()
	if d != nil {
		<-d
	}
	return in.Err()
}
