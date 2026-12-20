package provider

import (
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// DescriptionMax is the most cells a model's description takes.
const DescriptionMax = 160

// consoleCard reads what a Kyro console's model card adds to a /models row:
// the model's name (display_name, else name) and how many chats it runs at
// once ("parallel": {"chats": 4}). A row without them leaves both empty, and
// a model whose card does not say counts as running one chat.
func consoleCard(m *ModelInfo, d map[string]any) {
	for _, k := range []string{"display_name", "name"} {
		if s, _ := d[k].(string); strings.TrimSpace(s) != "" && m.Name == "" {
			m.Name = strings.TrimSpace(s)
		}
	}
	if p, ok := d["parallel"].(map[string]any); ok {
		if n, ok := p["chats"].(float64); ok && n >= 1 && n <= 1<<16 {
			m.Chats = int(n)
		}
	}
}

// readDescription is a model row's "description" as Kyro shows it: its first
// line, with runs of spaces made one and control characters dropped, cut at
// a space before DescriptionMax cells with "…" ("" when the row has none).
func readDescription(d map[string]any) string {
	s, _ := d["description"].(string)
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r), r == ' ', r == ' ', unicode.Is(unicode.Cf, r) && r != '‍':
			return -1
		}
		return r
	}, s)
	return CutWords(strings.Join(strings.Fields(s), " "), DescriptionMax)
}

// CutWords cuts s to n cells at the last space that keeps at least two
// thirds of them, then adds "…" (a comma, semicolon or colon before it
// goes); with no such space it is cut where it reaches n.
func CutWords(s string, n int) string {
	if runewidth.StringWidth(s) <= n {
		return s
	}
	if n < 2 {
		return "…"
	}
	keep := runewidth.Truncate(s, n-1, "")
	if i := strings.LastIndexByte(keep, ' '); i > 0 && runewidth.StringWidth(keep[:i]) >= (2*n+2)/3 {
		keep = keep[:i]
	}
	return strings.TrimRight(keep, " ,;:") + "…"
}
