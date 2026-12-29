package permission

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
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
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// A picture on a share or a device: reading it opens a connection
		// that sends this computer's sign-in to that host. Never.
		if len(p) >= 2 && strings.ContainsRune(`/\`, rune(p[0])) && strings.ContainsRune(`/\`, rune(p[1])) || strings.HasPrefix(p, `\??\`) {
			return toolCall{cat: CatLeave, reason: "names a picture on another computer or a device (" + cutDetail(p, 60) + "), which Kyro never sends", detail: cutDetail(p, 80), refuse: true, ruleArg: []string{name}}
		}
		worse(c.judgeTool("read_file", map[string]any{"file_path": p}))
		// A picture from outside the project (and Kyro's own folder, where
		// Kyro Cloud's pictures are) leaves this computer only on a yes,
		// in Auto too: the model may have found it anywhere.
		if !c.cloudOwnPicture(p) {
			worse(toolCall{cat: CatLeave, reason: "sends a picture from outside the project to Kyro Cloud", detail: cutDetail(p, 80)})
		}
	}
	for _, p := range c.cloudSaves(name, args) {
		worse(c.judgeTool("write_file", map[string]any{"file_path": p}))
	}
	return tc
}

// cloudOwnPicture reports a picture in the project, in Kyro's own folder
// (Kyro Cloud's pictures, ~/.kyro/media) or in the scratch folder: one a
// call may send unasked in Auto.
func (c *Checker) cloudOwnPicture(p string) bool {
	root := c.Root
	if root == "" {
		root, _ = os.Getwd()
	}
	if strings.HasPrefix(p, "~/") || p == "~" {
		p = filepath.Join(c.Home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) && (p == "" || !os.IsPathSeparator(p[0])) {
		p = filepath.Join(root, p)
	}
	p = filepath.Clean(p)
	for _, dir := range []string{root, c.KyroHome, c.Scratch} {
		if dir == "" {
			continue
		}
		if rel, err := filepath.Rel(filepath.Clean(dir), p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

// cloudSaves are the files a call's save_as writes, as the tool writes
// them (SaveAsPath, the same path on both sides): the file with the
// extension it is given (a picture's .png, an animation's .gif, a song's
// .mp3 or .wav), and what goes beside it (an animation's .webp and its
// still, a song's .txt). None when save_as names a folder: the tool
// refuses that before it sends anything.
func (c *Checker) cloudSaves(name string, args map[string]any) []string {
	saveAs := toolPath(args, "save_as")
	if saveAs == "" {
		return nil
	}
	ext, beside := ".png", []string(nil)
	switch name {
	case "make_song":
		ext, beside = ".mp3", []string{".txt"}
		if strings.EqualFold(strings.TrimSpace(argString(args, "format")), "wav") {
			ext = ".wav"
		}
	case "retouch_picture":
		if strings.EqualFold(strings.TrimSpace(argString(args, "action")), "animate") {
			ext, beside = ".gif", []string{".webp", ".poster.png"}
		}
	}
	root := c.Root
	if root == "" {
		root, _ = os.Getwd()
	}
	p, err := SaveAsPath(root, c.Home, saveAs, ext)
	if err != nil {
		return nil
	}
	out := []string{p}
	for _, b := range beside {
		out = append(out, strings.TrimSuffix(p, ext)+b)
	}
	return out
}

// SaveAsPath is the file a save_as of Kyro Cloud's tools writes, for the
// tool that writes it and the checker that judges it: save_as resolved in
// root as the file tools resolve a path (tools.Resolve: ~ is home, "" the
// user's), with the extension ext (the file's real one) in place of its
// own. A save_as that names a folder (".", "x/..", "assets/", a folder that
// is there, a drive) is refused with one plain line, as the file would land
// beside the folder, not in it: next to the project for ".".
func SaveAsPath(root, home, saveAs, ext string) (string, error) {
	given := strings.TrimSpace(saveAs)
	p := given
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	p = filepath.Clean(p)
	last := given[strings.LastIndexAny(given, `/\`)+1:]
	folder := last == "" || last == "." || last == ".." || last == "~" || filepath.Dir(p) == p
	if !folder {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			folder = true
		}
	}
	if folder {
		name := "picture"
		if ext == ".mp3" || ext == ".wav" {
			name = "song"
		}
		// The example with / whatever the system (assets\ is assets/ on
		// Windows, and a backslash is no folder of its own elsewhere).
		return p, fmt.Errorf("save_as %s is a folder: give it a file name, such as %s.", given, path.Join(strings.ReplaceAll(given, `\`, "/"), name+ext))
	}
	base := filepath.Base(p)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = base // .env: .env.png
	}
	return filepath.Join(filepath.Dir(p), stem+ext), nil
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
