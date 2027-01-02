package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// The transcripts the kyro-agent service's runner is tested on (kyro-agent
// agent/tests/golden/, review S4 of 2 Jan 2027: its stand-in had sent what
// this program never does). Each is a real `kyro --rpc --unattended` turn
// against a scripted model: testdata/rpc-runner-<name>.jsonl holds its
// events as they came (paths and timings made plain), and this test checks
// that the events the runner reads still come in that shape and order:
// the reply Kyro asks for again ends (reply_done) before `draft` says the
// one before it was a draft, and done's reply is the answer delivered; a
// command's whole output comes as tool_output pieces beside the sampled
// tool_progress lines. KYRO_RPC_GOLDEN=write writes the files afresh (then
// copy them to kyro-agent's agent/tests/golden/).

// goldenModel is the scripted model of each transcript.
func goldenModel(name string) func(r modelReq, s sse) {
	long := "Made app.py: it prints 1, 2 and 3, one a line, and nothing else; the project had no other files to change."
	switch name {
	case "draft":
		return func(r modelReq, s sse) {
			switch {
			case r.calls == 0:
				s.text("I will write app.py.")
				s.call("call_w1", "write_file", map[string]any{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"})
			case r.role == "tool":
				s.text(long)
			case strings.Contains(r.last, "[Kyro]"):
				s.text(long + "\n\nNot verified: there is no python here to run it.")
			default:
				s.text("Never sent.")
			}
		}
	case "live":
		return func(r modelReq, s sse) {
			if r.calls == 0 {
				s.text("Counting.")
				s.call("call_s1", "run_shell_command", map[string]any{"command": "for i in $(seq 1 30); do echo $i; done"})
				return
			}
			s.text("It counted to 30. Not verified: nothing to check.")
		}
	}
	return nil
}

// goldenRun runs one transcript's turn and returns its events, made plain.
func goldenRun(t *testing.T, name string) []map[string]any {
	t.Helper()
	m := newScriptedModel(t, goldenModel(name))
	r, cfg := startRPCWith(t, m, nil, func(c *agent.Config) { c.Headless, c.StaysOpen = true, true })
	r.waitFor("ready")
	r.send(`{"type":"prompt","id":"k-1","text":"do it"}`)
	evs := r.until("done")
	r.close()
	for _, e := range evs {
		swapFolder(e, cfg.Root, "/work")
		swapFolder(e, cfg.TmpDir, "/tmp")
		for _, k := range []string{"ms", "duration_ms", "tokens_in", "tokens_out"} {
			if _, ok := e[k]; ok {
				e[k] = 0
			}
		}
	}
	return evs
}

// swapFolder replaces a folder in every string of e.
func swapFolder(v any, from, to string) any {
	switch x := v.(type) {
	case string:
		return strings.ReplaceAll(strings.ReplaceAll(x, from, to), filepath.ToSlash(from), to)
	case map[string]any:
		for k, y := range x {
			x[k] = swapFolder(y, from, to)
		}
	case []any:
		for i, y := range x {
			x[i] = swapFolder(y, from, to)
		}
	}
	return v
}

// shape is what the runner reads of a transcript, in order: the kinds it
// maps, with the fields it takes; a command's tool_output pieces as one
// text (how they are cut is a matter of time), and the sampled lines and
// the rest left out.
func shape(evs []map[string]any) []string {
	var out []string
	for _, e := range evs {
		s := func(k string) string { return fmt.Sprint(e[k]) }
		switch e["type"] {
		case "text":
			if n := len(out); n > 0 && strings.HasPrefix(out[n-1], "text ") {
				out[n-1] += s("text")
				continue
			}
			out = append(out, "text "+s("text"))
		case "reply_done", "draft", "started":
			out = append(out, fmt.Sprint(e["type"]))
		case "tool_start":
			out = append(out, "tool_start "+s("call_id")+" "+s("tool"))
		case "tool_output":
			if n := len(out); n > 0 && strings.HasPrefix(out[n-1], "tool_output "+s("call_id")+" ") {
				out[n-1] += s("text")
				continue
			}
			out = append(out, "tool_output "+s("call_id")+" "+s("text"))
		case "tool_end":
			out = append(out, fmt.Sprintf("tool_end %s %s error=%v exit=%v", s("call_id"), s("tool"), e["error"], e["exit_code"]))
		case "done":
			out = append(out, fmt.Sprintf("done reply=%q refusal=%v stopped=%v error=%v", s("reply"), e["refusal"], e["stopped"], e["error"]))
		}
	}
	return out
}

func TestRPCTranscriptForTheRunner(t *testing.T) {
	for _, name := range []string{"draft", "live"} {
		t.Run(name, func(t *testing.T) {
			if name == "live" {
				needsPOSIX(t)
			}
			evs := goldenRun(t, name)
			file := filepath.Join("testdata", "rpc-runner-"+name+".jsonl")
			if os.Getenv("KYRO_RPC_GOLDEN") == "write" {
				var b bytes.Buffer
				for _, e := range evs {
					line, _ := json.Marshal(e)
					b.Write(append(line, '\n'))
				}
				os.MkdirAll("testdata", 0o755)
				if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("%v (KYRO_RPC_GOLDEN=write makes it)", err)
			}
			var kept []map[string]any
			for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
				var e map[string]any
				if err := json.Unmarshal(line, &e); err != nil {
					t.Fatalf("%s: %v", file, err)
				}
				kept = append(kept, e)
			}
			got, want := shape(evs), shape(kept)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("the events the runner reads changed:\n%s\n\nthe transcript %s has:\n%s", strings.Join(got, "\n"), file, strings.Join(want, "\n"))
			}
			// what the runner relies on, said once more in words
			switch name {
			case "draft":
				at := func(kind string, from int) int {
					for i := from; i < len(got); i++ {
						if strings.HasPrefix(got[i], kind) {
							return i
						}
					}
					return -1
				}
				d := at("draft", 0)
				if d < 0 || !strings.HasPrefix(got[d-1], "reply_done") || !strings.HasPrefix(got[d-2], "text Made app.py") || !strings.Contains(got[d-2], "Not verified:") {
					t.Fatalf("draft comes right after the reply written again has ended: %q", got)
				}
				if last := got[len(got)-1]; !strings.Contains(last, "Not verified:") || at("tool_start", 0) > d {
					t.Fatalf("done's reply is the answer written again, after the step: %q", got)
				}
			case "live":
				var whole string
				for _, g := range got {
					if rest, ok := strings.CutPrefix(g, "tool_output call_s1 "); ok {
						whole = rest
					}
				}
				var lines strings.Builder
				for i := 1; i <= 30; i++ {
					fmt.Fprintf(&lines, "%d\n", i)
				}
				if whole != lines.String() {
					t.Fatalf("the command's whole output in tool_output: %q", whole)
				}
			}
		})
	}
}
