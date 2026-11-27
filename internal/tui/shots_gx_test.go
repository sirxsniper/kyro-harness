package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not a check: draws a workflow window in each colour profile, theme and
// background into dir/<name>_<cols>x<rows>.ans, for screenshots
// (KYRO_SHOTS_GX=dir).
func TestRenderColourProfiles(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_GX")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_GX")
	}
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
		applyTheme(builtinThemes[0])
	})
	profiles := map[string]termenv.Profile{"true": termenv.TrueColor, "256": termenv.ANSI256, "16": termenv.ANSI}
	cases := []struct {
		theme, profile string
		dark           bool
		w, h           int
	}{
		{"kyro", "true", true, 160, 45}, {"kyro", "256", true, 160, 45}, {"kyro", "16", true, 160, 45},
		{"kyro", "true", false, 160, 45}, {"kyro", "256", false, 160, 45}, {"kyro", "16", false, 160, 45},
		{"mono", "256", true, 160, 45}, {"mono", "256", false, 160, 45},
		{"ember", "256", true, 160, 45}, {"ember", "256", false, 160, 45},
		{"kyro", "256", true, 80, 24}, {"kyro", "256", false, 100, 30}, {"kyro", "256", true, 120, 40},
	}
	for _, c := range cases {
		lipgloss.SetColorProfile(profiles[c.profile])
		lipgloss.SetHasDarkBackground(c.dark)
		if err := setTheme(c.theme); err != nil {
			t.Fatal(err)
		}
		shade := "light"
		if c.dark {
			shade = "dark"
		}
		for _, menu := range []bool{false, true} {
			m := colourScene(t, c.w, c.h)
			name := fmt.Sprintf("%s-%s-%s", c.theme, c.profile, shade)
			if menu {
				m.ta.SetValue("/")
				name += "-menu"
			}
			v := m.View()
			out := filepath.Join(dir, fmt.Sprintf("%s_%dx%d.ans", name, c.w, c.h))
			if err := os.WriteFile(out, []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// colourScene is a window with every kind of colour on it: the header rule,
// the sidebar, a user band, tool lines, a diff on its bands, a busy bar and
// the status line.
func colourScene(t *testing.T, w, h int) *model {
	m := fullModel(t, w, h)
	m.o.Version = "v0.1.47"
	m.o.Root = "/home/sam/code/notes"
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "build",
		Started:    now.Add(-6*time.Minute - 12*time.Second),
		PhaseStart: map[string]time.Time{"plan": now.Add(-6*time.Minute - 12*time.Second), "build": now.Add(-2*time.Minute - 40*time.Second)},
		PhaseEnd:   map[string]time.Time{"plan": now.Add(-2*time.Minute - 41*time.Second)},
		Results:    map[string]string{"plan": "plan approved: 6 changes, 9 checks"}}
	m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}, {Path: "test_notes.py", Added: 112}})
	m.git = gitState{branch: "main", dirty: 3}
	m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.CachePct = 48_300, 1_048_576, 318, 96
	m.emit(func(w int) string {
		return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
	})
	m.emit(static("  " + sAccent.Render(glyphAgent) + " The plan is approved. Building it now: the store keeps a list of tags per note, and the CLI gets three commands."))
	m.emit(static(""))
	m.emit(static("  " + sDim.Render(glyphTool) + " " + sLight.Render("Read") + "        notes/store.py " + sFaint.Render("· 96 lines")))
	m.emit(static("  " + sDim.Render(glyphTool) + " " + sLight.Render("Edit") + "        notes/store.py " + sOK.Render("+41") + " " + sBad.Render("−6")))
	for _, l := range []string{" 18 class Store:", "-19     def load(self, path):", "-20         return json.load(open(path))", "+19     def load(self, path: str) -> dict:", "+20         with open(path, encoding=\"utf-8\") as f:", "+21             return json.load(f)", " 22 "} {
		l := l
		m.emit(func(w int) string { return diffLine(l, w) })
	}
	m.emit(static("  " + sDim.Render(glyphTool) + " " + sLight.Render("Shell") + "       " + sCode.Render("python3 -m unittest -q") + sFaint.Render(" · exit 0 · 0.4s")))
	m.emit(static("  " + sOK.Render(glyphOK) + " 9 checks passed  " + sWarn.Render("1 warning") + "  " + sBad.Render(glyphFail+" 0 failed") + "  " + sDim.Render("dim") + " " + sFaint.Render("faint") + " " + lipgloss.NewStyle().Foreground(cPurple).Render("purple") + " " + lipgloss.NewStyle().Foreground(cOrange).Render("orange")))
	m.emit(static(""))
	m.emit(static("  " + gradientBar(48, 0.62, 5) + "  " + sDim.Render("compacting · 62%")))
	m.emit(static("  " + pillAsk.Render("ASK") + " " + pillAuto.Render("AUTO") + " " + pillFull.Render("BYPASS") + " " + chip("↻ 1 job", cWarn, cWarnBG) + " " + chip("◇ 2 agents", cLight, cInfoBG)))
	m.sideAt = time.Time{}
	return m
}
