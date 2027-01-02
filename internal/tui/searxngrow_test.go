package tui

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// rowDetail is the value a settings row shows.
func rowDetail(m *model, key string) string {
	for _, sec := range m.settingsSections() {
		for _, it := range sec.items {
			if it.Value == key {
				return it.Detail
			}
		}
	}
	return "<no row " + key + ">"
}

// The SearXNG address sits beside the Exa key: optional, saved to
// searxng_url as an http(s) address alone, cleared with an empty answer,
// and KYRO_SEARXNG_URL named where it wins.
func TestSearxngAddressRow(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("KYRO_SEARXNG_URL", "")
	m := memoryModel(t)
	if got := rowDetail(m, "searxng"); got != "none: not needed with a Kyro console" {
		t.Fatalf("row with none set: %q", got)
	}
	for _, sec := range m.settingsSections() {
		if sec.name != "Connections" {
			continue
		}
		if sec.items[1].Label != "Web search key (Exa)" || sec.items[2].Label != "SearXNG address (optional)" {
			t.Fatalf("not beside the Exa key: %v", sec.items)
		}
	}

	m.configItem("searxng")
	if m.input == nil || m.input.label != "SearXNG address (optional)" || m.input.text != "" || m.input.mask {
		t.Fatalf("field: %+v", m.input)
	}
	for _, bad := range []string{"ftp://10.0.0.5", "10.0.0.5:8888", "http://", "http://10.0.0.5:8888/search?q=x", "http://user:pw@10.0.0.5"} {
		m.input.onSubmit(bad)
		if m.o.Settings.SearxngURL != "" {
			t.Fatalf("%q accepted", bad)
		}
		if said := lastSaid(m); strings.Contains(said, "pw") || !strings.Contains(said, "SearXNG") {
			t.Fatalf("%q: %q", bad, said)
		}
	}
	m.input.onSubmit("http://10.0.0.5:8888/")
	if m.o.Settings.SearxngURL != "http://10.0.0.5:8888" || !strings.Contains(lastSaid(m), "SearXNG address saved: http://10.0.0.5:8888") {
		t.Fatalf("saved %q, said %q", m.o.Settings.SearxngURL, lastSaid(m))
	}
	if fresh, err := config.Load(); err != nil || fresh.SearxngURL != "http://10.0.0.5:8888" {
		t.Fatalf("settings.json: %v %+v", err, fresh)
	}
	if got := rowDetail(m, "searxng"); got != "http://10.0.0.5:8888" {
		t.Fatalf("row: %q", got)
	}

	// Opened again, it offers the address; an empty answer clears it.
	m.configItem("searxng")
	if m.input.text != "http://10.0.0.5:8888" || !m.input.offered {
		t.Fatalf("field again: %+v", m.input)
	}
	m.input.onSubmit("")
	if fresh, _ := config.Load(); m.o.Settings.SearxngURL != "" || fresh.SearxngURL != "" {
		t.Fatalf("not cleared: %q", m.o.Settings.SearxngURL)
	}

	// The variable wins, and the row and the field say so.
	t.Setenv("KYRO_SEARXNG_URL", "http://192.168.1.30:8888")
	if got := rowDetail(m, "searxng"); got != "http://192.168.1.30:8888 (KYRO_SEARXNG_URL)" {
		t.Fatalf("row with the variable: %q", got)
	}
	m.configItem("searxng")
	if !strings.Contains(m.input.hint, "KYRO_SEARXNG_URL (http://192.168.1.30:8888) is set and wins") {
		t.Fatalf("hint: %q", m.input.hint)
	}

	// Kyro Desktop's Settings shows the same row.
	found := false
	for _, g := range m.deskSettings() {
		for _, r := range g.(map[string]any)["rows"].([]any) {
			row := r.(map[string]any)
			if row["key"] == "searxng" && row["label"] == "SearXNG address (optional)" && row["desktop"] == nil {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("Kyro Desktop has no SearXNG address row")
	}
}
