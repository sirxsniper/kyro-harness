package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// kyro -p delivers the turn's report: when a note of Kyro's that asks
// nothing of the work (here the task list's open item) draws a shorter
// reply after it, the reply printed, and the JSON result's, is the report's
// words, that reply, then the report's "Checked:" block.
func TestHeadlessDeliversTheReport(t *testing.T) {
	const report = "Made app.py.\n\nChecked:\n- the project's check passed"
	const answer = "Made app.py.\n\nThe docs are not needed.\n\nChecked:\n- the project's check passed"
	replies := []string{
		toolCall("todo_write", map[string]string{"todos": `[{"content":"write app.py","status":"in_progress"},{"content":"write the docs","status":"pending"}]`}),
		toolCall("write_file", map[string]string{"file_path": "app.py", "content": "print(1)\nprint(2)\nprint(3)\n"}),
		report,
		"The docs are not needed.",
	}
	for _, asJSON := range []bool{false, true} {
		cfg := goalConfig(t, replyServer(t, replies).URL, 0)
		out, _ := captured(t, func() { runHeadless(cfg, "write app.py", nil, asJSON, nil) })
		if !asJSON {
			if strings.TrimSpace(out) != answer {
				t.Fatalf("printed: %q", out)
			}
			continue
		}
		var res struct {
			Reply string `json:"reply"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil || res.Reply != answer {
			t.Fatalf("JSON reply: %q (%v)", res.Reply, err)
		}
	}
}
