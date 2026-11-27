// Package tui is Kyro's terminal screen.
package tui

import "github.com/charmbracelet/lipgloss"

// Colours and styles come from the active theme (see theme.go): applyTheme
// fills every variable below. Each colour has a light and a dark shade so the
// screen reads well on either terminal background.
var (
	cAccent, cBrand, cLight, cDim, cOK, cBad, cWarn, cLine lipgloss.AdaptiveColor
	cUserBG, cSelBG, cAddBG, cDelBG, cFullBG, cAutoBG      lipgloss.AdaptiveColor
	cAskBG, cCyan, cPurple, cOrange, cCodeBG               lipgloss.AdaptiveColor
	cTrack, cWarnBG, cInfoBG, cPanelBG, cFaint, cText      lipgloss.AdaptiveColor
	cPillFullBG, cPillFullFG                               lipgloss.AdaptiveColor

	sAccent, sBold, sDim, sOK, sBad, sWarn, sLight lipgloss.Style
	sUser, sSel, sAdd, sDel                        lipgloss.Style
	sFaint, sTrack, sWhite, sCode, sLinkTxt        lipgloss.Style
	pillAsk, pillAuto, pillFull                    lipgloss.Style
)

func init() { applyTheme(builtinThemes[0]) }

// buildStyles makes every style from the current colours.
func buildStyles() {
	sAccent = lipgloss.NewStyle().Foreground(cAccent)
	sBold = lipgloss.NewStyle().Bold(true)
	sDim = lipgloss.NewStyle().Foreground(cDim)
	sOK = lipgloss.NewStyle().Foreground(cOK)
	sBad = lipgloss.NewStyle().Foreground(cBad)
	sWarn = lipgloss.NewStyle().Foreground(cWarn)
	sLight = lipgloss.NewStyle().Foreground(cLight)
	sUser = lipgloss.NewStyle().Background(cUserBG).Bold(true)
	sSel = lipgloss.NewStyle().Background(cSelBG)
	sAdd = lipgloss.NewStyle().Background(cAddBG).Foreground(cOK)
	sDel = lipgloss.NewStyle().Background(cDelBG).Foreground(cBad)
	sFaint = lipgloss.NewStyle().Foreground(cFaint)
	sTrack = lipgloss.NewStyle().Foreground(cTrack)
	sWhite = lipgloss.NewStyle().Foreground(cText)
	sCode = lipgloss.NewStyle().Foreground(cCyan) // code in the text: Kyro's cyan, no box
	sLinkTxt = lipgloss.NewStyle().Foreground(cAccent).Underline(true)

	pillAsk = lipgloss.NewStyle().Background(cAskBG).Bold(true).Padding(0, 1)
	pillAuto = lipgloss.NewStyle().Background(cAutoBG).Foreground(cOK).Bold(true).Padding(0, 1)
	pillFull = lipgloss.NewStyle().Background(cPillFullBG).Foreground(cPillFullFG).Bold(true).Padding(0, 1)
}

const (
	glyphAgent = "◆"
	glyphTool  = "▸"
	glyphPipe  = "│"
	glyphOK    = "✓"
	glyphFail  = "✗"
	glyphSel   = "❯"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
