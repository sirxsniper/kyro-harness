package tui

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// The messages you send are kept per project (~/.kyro/history/<project>.jsonl),
// so ↑ and Ctrl+R reach them after a restart too.

const historyKeep = 500

// historyPath is where this project's sent messages are kept ("" when
// sessions are not saved).
func historyPath(sessionsDir string) string {
	if sessionsDir == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Dir(sessionsDir)), "history", filepath.Base(sessionsDir)+".jsonl")
}

// loadHistory reads the newest sent messages, oldest first.
func loadHistory(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var t string
		if json.Unmarshal(sc.Bytes(), &t) == nil && strings.TrimSpace(t) != "" {
			out = append(out, t)
		}
	}
	if len(out) > historyKeep {
		out = out[len(out)-historyKeep:]
	}
	return out
}

// saveHistory adds a sent message; the file is cut back to the newest
// historyKeep now and then.
func saveHistory(path, text string, all []string) {
	if path == "" {
		return
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	b, _ := json.Marshal(text)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
	if st, err := os.Stat(path); err == nil && st.Size() > 2<<20 && len(all) > 0 {
		var sb strings.Builder
		for _, t := range all {
			b, _ := json.Marshal(t)
			sb.Write(append(b, '\n'))
		}
		tmp := path + ".tmp"
		if os.WriteFile(tmp, []byte(sb.String()), 0o600) == nil {
			os.Rename(tmp, path)
		}
	}
}

// cmdHistorySearch is Ctrl+R: the messages you sent, newest first, to
// search by typing; the one picked goes into the input box.
func (m *model) cmdHistorySearch() tea.Cmd {
	if len(m.history) == 0 {
		return m.say("Nothing sent yet in this project.", "info")
	}
	var items []pickItem
	seen := map[string]bool{}
	for i := len(m.history) - 1; i >= 0; i-- {
		t := m.history[i]
		if seen[t] {
			continue
		}
		seen[t] = true
		items = append(items, pickItem{Label: truncate(strings.Join(strings.Fields(t), " "), 90), Value: t})
	}
	match := func(it pickItem, q string) bool {
		low := strings.ToLower(it.Value.(string))
		for _, w := range strings.Fields(strings.ToLower(q)) {
			if !strings.Contains(low, w) {
				return false
			}
		}
		return true
	}
	m.pick = &picker{title: "Messages you sent here · type to search · enter puts it in the box", items: items, filter: true, match: match, labelMax: 90,
		onPick: func(it pickItem) tea.Cmd {
			t := it.Value.(string)
			m.setInput([]rune(t), len([]rune(t)))
			return nil
		}}
	return nil
}
