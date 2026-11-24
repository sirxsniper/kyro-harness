// Package tui is Kyro's terminal screen.
package tui

import "github.com/charmbracelet/lipgloss"

// Colours follow the Kyro site: Kyro blue, sky, navy. Each has a light and a
// dark shade so the screen reads well on either terminal background.
var (
	cAccent = lipgloss.AdaptiveColor{Light: "#1E56F0", Dark: "#7FA5FF"}
	cBrand  = lipgloss.Color("#1E56F0")
	cLight  = lipgloss.AdaptiveColor{Light: "#0B2E8A", Dark: "#BFD2FF"}
	cDim    = lipgloss.AdaptiveColor{Light: "#5B6B8C", Dark: "#8B9AB8"}
	cOK     = lipgloss.AdaptiveColor{Light: "#0F7B55", Dark: "#34C77B"}
	cBad    = lipgloss.AdaptiveColor{Light: "#B42318", Dark: "#FF6B5E"}
	cWarn   = lipgloss.AdaptiveColor{Light: "#A15C00", Dark: "#F5B547"}
	cLine   = lipgloss.AdaptiveColor{Light: "#C9D3E6", Dark: "#2C3B5E"}
	cUserBG = lipgloss.AdaptiveColor{Light: "#EEF3FF", Dark: "#12203D"}
	cSelBG  = lipgloss.AdaptiveColor{Light: "#E3E8F2", Dark: "#16274A"}
	cAddBG  = lipgloss.AdaptiveColor{Light: "#E7F6EF", Dark: "#0E2E22"}
	cDelBG  = lipgloss.AdaptiveColor{Light: "#FDF1F0", Dark: "#3A1418"}
	cFullBG = lipgloss.AdaptiveColor{Light: "#FDF1F0", Dark: "#2A1013"}
	cAutoBG = lipgloss.AdaptiveColor{Light: "#E7F6EF", Dark: "#0F3A28"}
	cAskBG  = lipgloss.AdaptiveColor{Light: "#E3E8F2", Dark: "#1E2A47"}

	cCyan   = lipgloss.AdaptiveColor{Light: "#0E7490", Dark: "#5ED3E0"}
	cPurple = lipgloss.AdaptiveColor{Light: "#6D28D9", Dark: "#B48CFF"}
	cOrange = lipgloss.AdaptiveColor{Light: "#C2410C", Dark: "#F08A5D"}
	cCodeBG = lipgloss.AdaptiveColor{Light: "#EEF3FF", Dark: "#16223F"}

	sAccent = lipgloss.NewStyle().Foreground(cAccent)
	sBold   = lipgloss.NewStyle().Bold(true)
	sDim    = lipgloss.NewStyle().Foreground(cDim)
	sOK     = lipgloss.NewStyle().Foreground(cOK)
	sBad    = lipgloss.NewStyle().Foreground(cBad)
	sWarn   = lipgloss.NewStyle().Foreground(cWarn)
	sLight  = lipgloss.NewStyle().Foreground(cLight)
	sUser   = lipgloss.NewStyle().Background(cUserBG).Bold(true)
	sSel    = lipgloss.NewStyle().Background(cSelBG)
	sAdd    = lipgloss.NewStyle().Background(cAddBG).Foreground(cOK)
	sDel    = lipgloss.NewStyle().Background(cDelBG).Foreground(cBad)

	pillAsk  = lipgloss.NewStyle().Background(cAskBG).Bold(true).Padding(0, 1)
	pillAuto = lipgloss.NewStyle().Background(cAutoBG).Foreground(cOK).Bold(true).Padding(0, 1)
	pillFull = lipgloss.NewStyle().Background(lipgloss.Color("#FF6B5E")).Foreground(lipgloss.Color("#1A0A0B")).Bold(true).Padding(0, 1)
)

const (
	glyphAgent = "◆"
	glyphTool  = "▸"
	glyphPipe  = "│"
	glyphOK    = "✓"
	glyphFail  = "✗"
	glyphSel   = "❯"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
