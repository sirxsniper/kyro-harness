package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// reserved_ports takes ports as numbers or text and ranges as "a-b", keeps
// them as written when saved, and refuses anything else: a port meant to be
// kept off is never left open by a typo.
func TestReservedPortsSetting(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	if err := os.WriteFile(SettingsPath(), []byte(`{"reserved_ports": [8080, "8090-8092", "8888", 18080]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for port, want := range map[int]bool{8080: true, 8090: true, 8091: true, 8092: true, 8888: true, 18080: true, 8089: false, 8093: false, 18081: false} {
		if s.ReservedPorts.Has(port) != want {
			t.Errorf("port %d reserved: %v", port, !want)
		}
	}
	s.Theme = "mono"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(strings.Join(strings.Fields(string(b)), ""), `"reserved_ports":[8080,"8090-8092","8888",18080]`) {
		t.Errorf("saved: %s", b)
	}
	if b, _ := json.Marshal(Ports{{8888, 8888}, {8090, 8092}}); string(b) != `[8888,"8090-8092"]` {
		t.Errorf("written: %s", b)
	}
	if (Ports{}).Has(8080) {
		t.Error("none reserved by default")
	}

	for _, bad := range []string{`"8090–8092"`, `70000`, `0`, `"9-3"`, `"web"`, `8080.5`, `true`} {
		os.WriteFile(SettingsPath(), []byte(`{"reserved_ports": [`+bad+`]}`), 0o600)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "reserved_ports: "+bad+` is not a port or a range such as "8090-8092"`) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
