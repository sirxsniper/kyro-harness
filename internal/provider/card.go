package provider

import "strings"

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
