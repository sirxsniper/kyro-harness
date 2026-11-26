package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
