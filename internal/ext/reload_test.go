package ext

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func toolNames(m *MCP) []string {
	var out []string
	for _, s := range m.Status() {
		out = append(out, s.Tools...)
	}
	sort.Strings(out)
	return out
}

func TestMCPReloadKeepsRestartsAndStops(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m.Start(map[string]config.MCPServer{"keep": {Command: serverBin}, "change": {Command: serverBin}}, "user")
	if got := len(m.Wait(ctx)); got != 20 {
		t.Fatalf("got %d tools", got)
	}
	before := toolNames(m)

	m.BeginReload()
	m.Start(map[string]config.MCPServer{"keep": {Command: serverBin}, "change": {Command: serverBin, Env: map[string]string{"X": "1"}}, "fresh": {Command: serverBin}}, "user")
	rep := m.EndReload()
	if strings.Join(rep.Started, ",") != "fresh" || strings.Join(rep.Restarted, ",") != "change" || len(rep.Stopped) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	for _, n := range rep.ToolsGone {
		if !strings.HasPrefix(n, "change__") {
			t.Fatalf("only the restarted server's tools leave: %s", n)
		}
	}
	if len(rep.ToolsGone) != 10 {
		t.Fatalf("its 10 tools leave the list: %d", len(rep.ToolsGone))
	}
	handed := m.Wait(ctx)
	if len(handed) != 20 {
		t.Fatalf("the restarted and the new server's tools are handed again: %d", len(handed))
	}
	for _, n := range toolNames(m) {
		if strings.HasSuffix(n, "_2") {
			t.Fatalf("a restarted server gets its own names back, not %s", n)
		}
	}
	if !strings.Contains(strings.Join(toolNames(m), ","), strings.Join(before[:1], "")) {
		t.Fatal("the kept server's tools stay")
	}

	m.BeginReload()
	m.Start(map[string]config.MCPServer{"keep": {Command: serverBin}}, "user")
	rep = m.EndReload()
	sort.Strings(rep.Stopped)
	if strings.Join(rep.Stopped, ",") != "change,fresh" || len(rep.ToolsGone) != 20 || len(rep.Started)+len(rep.Restarted) != 0 {
		t.Fatalf("removed servers stop: %+v", rep)
	}
	if st := m.Status(); len(st) != 1 || st[0].Name != "keep" {
		t.Fatalf("status = %+v", st)
	}
}

func TestMCPReloadRestartsAFailedServer(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	m.Start(map[string]config.MCPServer{"broken": {Command: "/bin/false"}}, "user")
	m.WaitAll(context.Background())
	m.BeginReload()
	m.Start(map[string]config.MCPServer{"broken": {Command: "/bin/false"}}, "user")
	if rep := m.EndReload(); strings.Join(rep.Restarted, ",") != "broken" {
		t.Fatalf("a server that failed is tried again: %+v", rep)
	}
}
