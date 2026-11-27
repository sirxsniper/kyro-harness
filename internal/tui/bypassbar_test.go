package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func TestBypassStatusBarRedOnlyInItsBadge(t *testing.T) {
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "kyro", Context: 524288}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(140, 30))
	a.SetMode(permission.Full)
	bar := m.statusBar()
	if !strings.Contains(bar, "BYPASS") || !hasRGB(bar, cPillFullBG.Dark.TrueColor) {
		t.Fatal("the BYPASS badge is red")
	}
	if hasRGB(bar, cFullBG.Dark.TrueColor) {
		t.Fatalf("no red band behind the status bar: %q", bar)
	}
}
