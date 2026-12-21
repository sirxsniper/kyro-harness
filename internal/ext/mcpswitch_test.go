package ext

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func stateOf(m *MCP, name string) string {
	for _, s := range m.Status() {
		if s.Name == name {
			return s.State
		}
	}
	return ""
}

// A server connected again, or turned off and on, gives its tools back once
// under the same names, in the same place, and leaves the others alone.
func TestMCPReconnectAndSwitch(t *testing.T) {
	m := NewMCP(t.TempDir(), t.TempDir())
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m.Start(map[string]config.MCPServer{"a": {Command: serverBin}, "b": {Command: serverBin}}, "user")
	m.Wait(ctx)
	names := func() []string {
		var out []string
		for _, s := range m.Status() {
			out = append(out, s.Tools...)
		}
		return out
	}
	before := names()

	gone, err := m.Reconnect("a")
	if err != nil || len(gone) != 10 || !strings.HasPrefix(gone[0], "a__") {
		t.Fatalf("gone %v, %v", gone, err)
	}
	if ts := m.Wait(ctx); len(ts) != 10 || !slices.Equal(names(), before) {
		t.Fatalf("handed %d tools, names %v", len(ts), names())
	}

	gone, err = m.SetOn("a", false, true)
	if err != nil || len(gone) != 10 || stateOf(m, "a") != StateOff || stateOf(m, "b") != StateConnected {
		t.Fatalf("off: gone %v, %v, %+v", gone, err, m.Status())
	}
	if _, err := m.SetOn("a", false, true); err == nil {
		t.Error("off twice")
	}
	if _, err := m.Reconnect("a"); err == nil || !strings.Contains(err.Error(), "is off") {
		t.Errorf("reconnect while off: %v", err)
	}
	if ts := m.Wait(ctx); len(ts) != 0 {
		t.Errorf("a server that is off hands out %d tools", len(ts))
	}
	if gone, err := m.SetOn("a", true, true); err != nil || len(gone) != 0 {
		t.Fatalf("on: %v, %v", gone, err)
	}
	if ts := m.Wait(ctx); len(ts) != 10 || !slices.Equal(names(), before) {
		t.Fatalf("handed %d tools, names %v", len(ts), names())
	}
	if _, err := m.Reconnect("none"); err == nil {
		t.Error("reconnected a server there is not")
	}
	var none *MCP
	if _, err := none.SetOn("a", true, true); err == nil {
		t.Error("a session without extensions")
	}
}

// A choice for this run holds through a reload, a saved one matches the
// settings the reload reads, and changed settings win over both.
func TestMCPSwitchThroughReload(t *testing.T) {
	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reload := func(cfg config.MCPServer, source string) ReloadReport {
		m.BeginReload()
		m.Start(map[string]config.MCPServer{"a": cfg}, source)
		rep := m.EndReload()
		m.Wait(ctx)
		return rep
	}
	on := config.MCPServer{Command: serverBin}
	m.Start(map[string]config.MCPServer{"a": on}, "project")
	m.Wait(ctx)
	if _, err := m.SetOn("a", false, false); err != nil {
		t.Fatal(err)
	}
	if rep := reload(on, "project"); len(rep.Restarted) != 0 || stateOf(m, "a") != StateOff {
		t.Fatalf("the choice is lost: %+v %s", rep, stateOf(m, "a"))
	}
	changed := config.MCPServer{Command: serverBin, Env: map[string]string{"X": "1"}}
	if rep := reload(changed, "project"); len(rep.Restarted) != 1 || stateOf(m, "a") != StateConnected {
		t.Fatalf("changed settings do not start it: %+v %s", rep, stateOf(m, "a"))
	}

	reload(changed, "user")
	if _, err := m.SetOn("a", false, true); err != nil {
		t.Fatal(err)
	}
	if rep := reload(changed, "user"); len(rep.Restarted) != 1 || stateOf(m, "a") != StateConnected {
		t.Fatalf("turned on in the settings since: %+v %s", rep, stateOf(m, "a"))
	}
	m.SetOn("a", false, true)
	changed.Enabled = off()
	if rep := reload(changed, "user"); len(rep.Restarted) != 0 || stateOf(m, "a") != StateOff {
		t.Fatalf("saved as off: %+v %s", rep, stateOf(m, "a"))
	}
}

func TestMCPWhyFailed(t *testing.T) {
	m := NewMCP(t.TempDir(), t.TempDir())
	defer m.Close()
	m.Start(map[string]config.MCPServer{"bad": {Command: serverBin, Args: []string{"--fail-init"}}, "gone": {Command: "kyro-no-such-program"}}, "user")
	m.WaitAll(context.Background())
	why, log := m.WhyFailed("bad", 5)
	if !strings.Contains(log, "bad configuration, cannot start") || strings.Contains(why, "bad configuration") || !strings.Contains(why, "stopped") {
		t.Errorf("why %q, log %q", why, log)
	}
	if why, log := m.WhyFailed("gone", 5); !strings.Contains(why, "cannot start") || log != "" {
		t.Errorf("why %q, log %q", why, log)
	}
	if why, log := m.WhyFailed("none", 5); why+log != "" {
		t.Errorf("why %q, log %q", why, log)
	}
}
