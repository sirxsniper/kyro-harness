package tui

import (
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
)

func TestBackgroundOverrides(t *testing.T) {
	t.Setenv("COLORFGBG", "15;0") // the terminal says dark
	detect := func() (bool, []byte) { return detectDark(0) }
	if dark, _ := detect(); !dark {
		t.Fatal("COLORFGBG=15;0 should read as dark")
	}
	if dark, _ := darkFor("", fakeGetenv(map[string]string{"KYRO_BACKGROUND": "light"}), detect); dark {
		t.Error("KYRO_BACKGROUND=light should win over COLORFGBG")
	}
	if dark, _ := darkFor("dark", fakeGetenv(map[string]string{"KYRO_BACKGROUND": "Light"}), detect); dark {
		t.Error("KYRO_BACKGROUND should win over the setting")
	}
	if dark, _ := darkFor("light", fakeGetenv(nil), detect); dark {
		t.Error("the setting should win over what the terminal says")
	}
	if dark, _ := darkFor("auto", fakeGetenv(nil), detect); !dark {
		t.Error("auto should ask the terminal")
	}
	asked := false
	darkFor("dark", fakeGetenv(nil), func() (bool, []byte) { asked = true; return true, nil })
	if asked {
		t.Error("a chosen background should not ask the terminal")
	}
}

func TestSetBackgroundAtRunTime(t *testing.T) {
	useKyro(t)
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("KYRO_BACKGROUND", "")
	was := lipgloss.HasDarkBackground()
	t.Cleanup(func() { lipgloss.SetHasDarkBackground(was) })
	setBackground("light")
	if lipgloss.HasDarkBackground() {
		t.Error("light was not applied")
	}
	setBackground("dark")
	if !lipgloss.HasDarkBackground() {
		t.Error("dark was not applied")
	}
	t.Setenv("KYRO_BACKGROUND", "light")
	setBackground("dark")
	if lipgloss.HasDarkBackground() {
		t.Error("KYRO_BACKGROUND should still win")
	}
}

func TestAutoChosenLaterUsesTheTerminalsAnswer(t *testing.T) {
	useKyro(t)
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("KYRO_BACKGROUND", "")
	t.Setenv("COLORFGBG", "")
	prepareTerminal()
	wasProfile, wasDark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	wasAsked, wasAskedDark, wasTyped := asked, askedDark, typed
	wasPrefs, wasAsk := terminalPrefs, askDark
	termMu.Lock()
	wasWhy := coloursAre
	termMu.Unlock()
	t.Cleanup(func() {
		asked, askedDark, typed = wasAsked, wasAskedDark, wasTyped
		terminalPrefs, askDark = wasPrefs, wasAsk
		termMu.Lock()
		coloursAre = wasWhy
		termMu.Unlock()
		lipgloss.SetColorProfile(wasProfile)
		lipgloss.SetHasDarkBackground(wasDark)
		buildStyles()
	})

	// A light terminal that answers, with Background set to light.
	asked = false
	terminalPrefs = func() (string, string) { return "", "light" }
	questions := 0
	askDark = func(time.Duration) (bool, []byte) { questions++; return false, nil }
	startTerminal()
	if lipgloss.HasDarkBackground() {
		t.Fatal("the light setting was not applied")
	}
	if questions != 1 {
		t.Errorf("the terminal was asked %d times at start, want once", questions)
	}
	setBackground("dark")
	setBackground("auto")
	if lipgloss.HasDarkBackground() {
		t.Error("auto should follow what the terminal answered at start: light")
	}

	// Background auto asks once, not twice.
	terminalPrefs = func() (string, string) { return "", "auto" }
	questions = 0
	startTerminal()
	if questions != 1 || lipgloss.HasDarkBackground() {
		t.Errorf("auto at start: asked %d times, dark %v", questions, lipgloss.HasDarkBackground())
	}

	// KYRO_BACKGROUND wins at any time, so the terminal is not asked.
	t.Setenv("KYRO_BACKGROUND", "dark")
	questions = 0
	startTerminal()
	if questions != 0 || !lipgloss.HasDarkBackground() {
		t.Errorf("KYRO_BACKGROUND=dark: asked %d times, dark %v", questions, lipgloss.HasDarkBackground())
	}
}
