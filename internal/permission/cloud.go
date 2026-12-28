package permission

import (
	"strings"
	"unicode/utf8"
)

// Kyro Cloud's reasons: its calls send words, and pictures, off this
// computer, as the web does.
const (
	reasonCloud        = "sends a description to Kyro Cloud"
	reasonCloudPicture = "sends a picture to Kyro Cloud"
)

// judgeCloud judges a call of Kyro Cloud's tools (make_picture,
// retouch_picture, make_song) as the worst of what it does: it sends a
// description off this computer (web: allowed in Auto, asked in Ask); each
// picture it sends (images, mask, image) is read as read_file reads a file,
// so a secret one is never sent unasked; save_as writes as write_file does.
// Its own folder under Kyro's home is the tool's own write, not an edit.
func (c *Checker) judgeCloud(pe *pathEnv, name string, args map[string]any) toolCall {
	detail, reason := argString(args, "prompt"), reasonCloud
	if name == "retouch_picture" {
		detail, reason = strings.TrimSpace(argString(args, "action")+" "+argString(args, "image")), reasonCloudPicture
	} else if detail == "" && argString(args, "song_id") != "" {
		detail = "song " + argString(args, "song_id")
	}
	tc := toolCall{cat: CatWeb, reason: reason, detail: cutDetail(detail, 80), ruleArg: []string{name}}
	worse := func(o toolCall) {
		if rank(o.cat) > rank(tc.cat) {
			tc.cat, tc.reason, tc.detail = o.cat, o.reason, o.detail
		}
	}
	var inputs []string
	switch v := args["images"].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				inputs = append(inputs, s)
			}
		}
	case string:
		inputs = append(inputs, v)
	}
	inputs = append(inputs, argString(args, "mask"), argString(args, "image"))
	for _, p := range inputs {
		if strings.TrimSpace(p) != "" {
			worse(c.judgeTool("read_file", map[string]any{"file_path": p}))
		}
	}
	if p := toolPath(args, "save_as"); p != "" {
		worse(c.judgeTool("write_file", map[string]any{"file_path": p}))
	}
	return tc
}

// cutDetail is s cut to n characters, on a rune.
func cutDetail(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
