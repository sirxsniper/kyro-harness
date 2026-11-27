package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// Characters that can be drawn as emoji are two cells wide in some
// terminals (Windows Terminal among them) and cover what follows them: the
// screen uses none.
func TestNoEmojiWideGlyphs(t *testing.T) {
	wide := "⚙⚠⏸⏱⏳⌛☐☑✔✖❗❓⭐▶◀↩↪⤴⤵⬆⬇⬅➡♻✳✴❇‼⁉ℹ▪▫◻◼◽◾☀☁⌚⌨⏏⏩⏪⏫⏬⏭⏮⏯⏰⏲⏹⏺☎☔☕☘☝☠☢☣☦☪☮☯☸☹☺♀♂♟♠♣♥♦♨♿⚒⚓⚔⚕⚖⚗⚛⚜⚪⚫⚰⚱⚽⚾⛄⛅⛈⛎⛏⛑⛓⛔⛩⛪⛰⛱⛲⛳⛴⛵⛷⛸⛹⛺⛽✂✅✈✉✊✋✌✍✏✒✝✡✨❄❌❎❔❕❣❤➕➖➗➰➿⬛⬜⭕〰〽"
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for i, line := range strings.Split(string(b), "\n") {
			if strings.ContainsAny(line, wide) {
				t.Errorf("%s:%d draws a character terminals may make two cells wide: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// A character whose width the screen's measure (ansi) and the terminal
// cell counter (go-runewidth) disagree on puts everything after it one
// column off: the screen uses none.
func TestGlyphWidthsAgree(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for i, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, r := range line {
				if r > 127 && ansi.StringWidth(string(r)) != runewidth.RuneWidth(r) {
					t.Errorf("%s:%d draws %q (U+%04X), %d cells to the screen and %d to the terminal", f, i+1, r, r, ansi.StringWidth(string(r)), runewidth.RuneWidth(r))
				}
			}
		}
	}
}
