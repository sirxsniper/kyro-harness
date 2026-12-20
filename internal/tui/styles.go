// Package tui is Kyro's terminal screen.
package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Colours and styles come from the active theme (see theme.go): applyTheme
// fills every variable below. Each colour has a light and a dark shade so the
// screen reads well on either terminal background, and each shade a value
// for true colour, 256 colours and 16 colours, so the terminal gets colours
// it can show.
var (
	cAccent, cBrand, cLight, cDim, cOK, cBad, cWarn, cLine lipgloss.CompleteAdaptiveColor
	cUserBG, cSelBG, cAddBG, cDelBG, cFullBG, cAutoBG      lipgloss.CompleteAdaptiveColor
	cAskBG, cCyan, cPurple, cOrange, cCodeBG               lipgloss.CompleteAdaptiveColor
	cTrack, cWarnBG, cInfoBG, cPanelBG, cFaint, cText      lipgloss.CompleteAdaptiveColor
	cPillFullBG, cPillFullFG, cPink, cBlue, cUltraBG       lipgloss.CompleteAdaptiveColor
	cAddWordBG, cDelWordBG                                 lipgloss.CompleteAdaptiveColor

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
	sUser = lipgloss.NewStyle().Background(cUserBG).Foreground(cText)
	sSel = lipgloss.NewStyle().Background(cSelBG)
	sAdd = lipgloss.NewStyle().Background(cAddBG)
	sDel = lipgloss.NewStyle().Background(cDelBG)
	sFaint = lipgloss.NewStyle().Foreground(cFaint)
	sTrack = lipgloss.NewStyle().Foreground(cTrack)
	sWhite = lipgloss.NewStyle().Foreground(cText)
	sCode = lipgloss.NewStyle().Foreground(cCyan) // code in the text: Kyro's cyan, no box
	sLinkTxt = lipgloss.NewStyle().Foreground(cAccent).Underline(true)

	pillAsk = lipgloss.NewStyle().Background(cAskBG).Bold(true).Padding(0, 1)
	pillAuto = lipgloss.NewStyle().Background(cAutoBG).Foreground(cOK).Bold(true).Padding(0, 1)
	// Bypass's pill where its fill cannot run from orange to pink (see
	// bypassPill): solid orange.
	pillFull = lipgloss.NewStyle().Background(cOrange).Foreground(cPillFullFG).Bold(true).Padding(0, 1)
	if lipgloss.ColorProfile() == termenv.ANSI {
		// 16 colours have no backgrounds to spare: a pill is its colour
		// with the text drawn over it in the terminal's background.
		pillAsk = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 1)
		pillAuto = lipgloss.NewStyle().Foreground(cOK).Reverse(true).Bold(true).Padding(0, 1)
		pillFull = lipgloss.NewStyle().Foreground(cOrange).Reverse(true).Bold(true).Padding(0, 1)
	}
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
