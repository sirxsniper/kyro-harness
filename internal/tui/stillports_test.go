package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// standInServe makes this test program a server on the loopback when it
// is started with it set, until it is ended (a minute at most).
const standInServe = "KYRO_TUI_TEST_STAND_IN_SERVE"

func init() {
	if _, ok := os.LookupEnv(standInServe); !ok {
		return
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(3)
	}
	defer l.Close()
	time.Sleep(time.Minute)
	os.Exit(0)
}

// A turn that ends with a server still running names it with its port,
// and says how the user stops it.
func TestStillRunningServerNamedWithItsPort(t *testing.T) {
	if tools.IsPowerShell(tools.DefaultShell()) {
		t.Skip("needs a POSIX shell")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(standInServe, "1")
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		text := `The server runs.`
		if n == 0 {
			b, _ := json.Marshal(map[string]any{"command": filepath.ToSlash(exe), "is_background": true})
			text = `<tool_call>{"name": "run_shell_command", "arguments": ` + string(b) + `}</tool_call>`
		}
		n++
		q, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
	}))
	defer srv.Close()
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "s",
	}, NewBridge())
	if err := a.Run(context.Background(), "serve it"); err != nil {
		t.Fatal(err)
	}
	defer a.StopJobs()
	jobs := a.Background()
	if len(jobs) != 1 || len(jobs[0].Ports) != 1 {
		t.Fatalf("the server and its port: %+v", jobs)
	}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(200, 30))
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	out := ansi.Strip(m.printed[len(m.printed)-1](200))
	if want := fmt.Sprintf("◈ Still working: job 1 (port %d) · Kyro carries on when it ends · tab to watch · /jobs stop <n> ends a job", jobs[0].Ports[0]); !strings.Contains(out, want) {
		t.Fatalf("want %q in:\n%s", want, out)
	}
}
