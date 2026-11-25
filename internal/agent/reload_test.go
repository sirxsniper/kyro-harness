package agent

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestReloadKeepsSessionStartTextAndDropsTools(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Ask, &recUI{}, true)
	a.hookSystem = "\n# Session start\nfrom the hook\n"
	a.UpdateProject("rebuilt system", permission.Rules{}, nil)
	if a.cfg.System != "rebuilt system\n# Session start\nfrom the hook\n" {
		t.Fatalf("system = %q", a.cfg.System)
	}
	a.reg.Add(tools.WriteFile{})
	a.DropTools([]string{"write_file"})
	if _, ok := a.reg.Get("write_file"); ok {
		t.Fatal("dropped from the model's list")
	}
}
