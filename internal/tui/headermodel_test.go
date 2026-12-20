package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// modelHeader is a full window on project with a model of a usual name
// length connected, its reasoning set to effort ("" for the server's).
func modelHeader(t *testing.T, w, h int, project, effort string) *model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	m := fullModel(t, w, h)
	mm := m.a.Model()
	mm.Info.ID, mm.Info.Context = "qwen3.8-35b-a3b", 1_048_576
	mm.Info.EffortLevels, mm.Info.DefaultEffort = []string{"none", "low", "medium", "high", "xhigh"}, "medium"
	m.a.SetModel(mm)
	m.a.SetEffort(effort)
	m.stats.Model = mm.Info.ID // as the model's stats event sets it
	m.o.Version = "v0.1.47"
	m.o.Root = filepath.Join(home, project)
	m.a.SetMode(permission.Auto)
	m.fv.headAt = time.Time{}
	m.sideAt = time.Time{}
	m.dirty()
	return m
}

func screenRows(m *model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

// A short window's one-line header keeps the model and its reasoning: the
// machine goes first, then the folder's parents. Beside the sidebar the
// status bar has no model, so the header is the only place it shows.
func TestOneLineHeaderKeepsTheModel(t *testing.T) {
	m := modelHeader(t, 120, 16, "work/clients/acme/services/billing-api", "xhigh")
	if m.sideW() == 0 {
		t.Fatal("no sidebar at 120 columns")
	}
	row := screenRows(m)[0]
	for _, want := range []string{"qwen3.8-35b-a3b", "billing-api", "Auto", "xhigh"} {
		if !strings.Contains(row, want) {
			t.Errorf("row 1 has no %q: %q", want, row)
		}
	}
	for _, p := range []string{"code/notes", "work/clients/acme/services/billing-api", "code/customer-portal-web-and-admin-dashboard"} {
		name := filepath.Base(p)
		// "  KYRO · …/<name> · Auto · qwen3.8-35b-a3b · xhigh"
		need := lipgloss.Width("  KYRO · …/" + name + " · Auto · qwen3.8-35b-a3b · xhigh")
		for w := 60; w <= 200; w += 2 {
			m := modelHeader(t, w, 16, p, "xhigh")
			rows := screenRows(m)
			row := rows[0]
			if lipgloss.Width(row) > w {
				t.Fatalf("%s at %d: row 1 is %d wide", p, w, lipgloss.Width(row))
			}
			want := []string{"Auto", name[:min(len(name), 12)]}
			if need <= w-2 {
				want = append(want, "qwen3.8-35b-a3b", "xhigh")
			}
			for _, s := range want {
				if !strings.Contains(row, s) {
					t.Errorf("%s at %d: row 1 has no %q: %q", p, w, s, row)
				}
			}
			if i, j := strings.Index(row, "Auto"), strings.Index(row, "qwen3.8"); j >= 0 && j < i {
				t.Errorf("%s at %d: the mode comes before the model: %q", p, w, row)
			}
			// Whatever the width, the model is on the screen.
			if !strings.Contains(strings.Join(rows, "\n"), "qwen3.8-35b-a3b") {
				t.Errorf("%s at %d: the model shows nowhere", p, w)
			}
		}
	}
	// The machine stays while the whole line fits beside it.
	if row := screenRows(modelHeader(t, 160, 16, "code/notes", "xhigh"))[0]; !strings.Contains(row, "CPU") || !strings.Contains(row, "qwen3.8-35b-a3b") {
		t.Errorf("160 columns: %q", row)
	}
}

// With no level picked, none is sent: the header says default, with the
// level the server uses where it says which, whether or not the model
// lists levels. A model that says nothing of reasoning shows none.
func TestHeaderShowsTheServersReasoning(t *testing.T) {
	for _, sz := range [][2]int{{120, 16}, {160, 45}} {
		v := strings.Join(screenRows(modelHeader(t, sz[0], sz[1], "code/notes", "")), "\n")
		if !strings.Contains(v, "qwen3.8-35b-a3b") || !strings.Contains(v, "default (medium)") || strings.Contains(v, "xhigh") {
			t.Errorf("%dx%d:\n%s", sz[0], sz[1], v)
		}
		m := modelHeader(t, sz[0], sz[1], "code/notes", "")
		mm := m.a.Model()
		mm.Info.EffortLevels = nil
		m.a.SetModel(mm)
		m.fv.headAt, m.sideAt = time.Time{}, time.Time{}
		m.dirty()
		if v := strings.Join(screenRows(m), "\n"); !strings.Contains(v, "default (medium)") {
			t.Errorf("%dx%d, no levels listed:\n%s", sz[0], sz[1], v)
		}
		mm.Info.DefaultEffort = ""
		m.a.SetModel(mm)
		m.fv.headAt, m.sideAt = time.Time{}, time.Time{}
		m.dirty()
		if v := strings.Join(screenRows(m), "\n"); strings.Contains(v, "default") {
			t.Errorf("%dx%d, nothing of reasoning reported:\n%s", sz[0], sz[1], v)
		}
	}
}

// The tall header's model row keeps the model and its reasoning whole; the
// context size goes first when the row is short.
func TestTallHeaderModelRowKeepsTheReasoning(t *testing.T) {
	for w := 100; w <= 200; w += 2 {
		m := modelHeader(t, w, 40, "code/notes", "xhigh")
		rows := screenRows(m)
		var row string
		for _, r := range rows[:5] {
			if strings.Contains(r, "qwen3.8") {
				row = r
			}
		}
		if row == "" {
			t.Fatalf("%d: no model in the header:\n%s", w, strings.Join(rows[:5], "\n"))
		}
		if !strings.Contains(row, "qwen3.8-35b-a3b") || !strings.Contains(row, "xhigh") || strings.Contains(row, "…") {
			t.Errorf("%d: the model row %q", w, row)
		}
		if w >= 130 && !strings.Contains(row, "1.0M context") {
			t.Errorf("%d: the context size goes though there is room: %q", w, row)
		}
	}
	// A model id too long for the row is cut, and its reasoning stays.
	m := modelHeader(t, 100, 40, "code/notes", "xhigh")
	mm := m.a.Model()
	mm.Info.ID = "unsloth/some-very-long-model-name-instruct-gguf-q4"
	m.a.SetModel(mm)
	m.fv.headAt = time.Time{}
	for _, r := range screenRows(m)[:5] {
		if strings.Contains(r, "unsloth") && !strings.Contains(r, "xhigh") {
			t.Errorf("a long id: %q", r)
		}
	}
}
