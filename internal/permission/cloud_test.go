package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Kyro Cloud's tools: the call itself is the web's (allowed in Auto, asked
// in Ask); a secret picture to send is a secret read; save_as in the
// project is an edit, outside it a write outside the project; a rule may
// name the tool.
func TestCloudToolsJudged(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		cat  Category
		want d3
	}{
		{"make_picture", map[string]any{"prompt": "a red fox in the snow"}, CatWeb, d3{AskUser, Allow, Allow}},
		{"make_song", map[string]any{"prompt": "a song about foxes"}, CatWeb, d3{AskUser, Allow, Allow}},
		{"retouch_picture", map[string]any{"image": "shots/a.png", "action": "upscale"}, CatWeb, d3{AskUser, Allow, Allow}},
		{"make_picture", map[string]any{"prompt": "x", "images": []any{".env"}}, CatSecrets, d3{AskUser, AskUser, Allow}},
		{"retouch_picture", map[string]any{"image": ".env", "action": "upscale"}, CatSecrets, d3{AskUser, AskUser, Allow}},
		{"make_picture", map[string]any{"prompt": "x", "images": []any{"a.png"}, "mask": ".env"}, CatSecrets, d3{AskUser, AskUser, Allow}},
		{"make_picture", map[string]any{"prompt": "x", "save_as": "assets/hero.png"}, CatWeb, d3{AskUser, Allow, Allow}},
		{"make_picture", map[string]any{"prompt": "x", "save_as": "../Pictures/hero.png"}, CatSystem, d3{AskUser, AskUser, Allow}},
	}
	for _, c := range cases {
		for i, m := range modes {
			v := checker(m, Rules{}).Tool(c.tool, c.args)
			if v.Category != c.cat || v.Decision != c.want[i] {
				t.Errorf("%s %v in %v: %v %v, want %v %v", c.tool, c.args, m, v.Category, v.Decision, c.cat, c.want[i])
			}
		}
	}
	// save_as in the project is the edit it is, under the web's call.
	if tc := checker(Ask, Rules{}).judgeTool("make_picture", map[string]any{"prompt": "x", "save_as": "assets/hero.png"}); tc.reason != reasonCloud {
		t.Errorf("reason: %q", tc.reason)
	}
	v := checker(Ask, Rules{}).Tool("make_picture", map[string]any{"prompt": "a red fox"})
	if v.Reason != reasonCloud || v.Detail != "a red fox" {
		t.Errorf("words: %+v", v)
	}
	if v := checker(Ask, Rules{Allow: []string{"make_picture"}}).Tool("make_picture", map[string]any{"prompt": "x"}); v.Decision != Allow {
		t.Errorf("allow rule: %v", v.Decision)
	}
	if v := checker(Auto, Rules{Deny: []string{"make_song"}}).Tool("make_song", map[string]any{"prompt": "x"}); v.Decision != Deny {
		t.Errorf("deny rule: %v", v.Decision)
	}
}

// save_as is judged as the file the tool writes (SaveAsPath, which the tool
// calls too): its extension the file's, beside it what goes with it; a
// folder has no file (the tool refuses it before sending anything).
func TestCloudSaveAsJudgedAsWritten(t *testing.T) {
	home := scratchFreeHome(t)
	root := filepath.Join(home, "proj")
	os.MkdirAll(filepath.Join(root, "assets"), 0o755)
	for _, c := range []struct{ saveAs, ext, want string }{
		{"assets/hero.jpg", ".png", filepath.Join(root, "assets", "hero.png")},
		{"hero", ".png", filepath.Join(root, "hero.png")},
		{".env", ".png", filepath.Join(root, ".env.png")},
		{"~/Pictures/x.webp", ".png", filepath.Join(home, "Pictures", "x.png")},
		{"../out/x.png", ".gif", filepath.Join(filepath.Dir(root), "out", "x.gif")},
		{" song.wav ", ".mp3", filepath.Join(root, "song.mp3")},
	} {
		if got, err := SaveAsPath(root, home, c.saveAs, c.ext); err != nil || got != c.want {
			t.Errorf("%q: %q %v, want %q", c.saveAs, got, err, c.want)
		}
	}
	for _, f := range []string{".", "./", "assets/..", "assets/", `assets\`, "assets", "x/y/..", "~", root, filepath.VolumeName(root) + string(filepath.Separator)} {
		if _, err := SaveAsPath(root, home, f, ".png"); err == nil || !strings.Contains(err.Error(), "is a folder") {
			t.Errorf("%q: %v", f, err)
		}
	}
	c := &Checker{Root: root, Home: home, Mode: Auto}
	for _, x := range []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"make_picture", map[string]any{"prompt": "x", "save_as": "a.jpg"}, []string{"a.png"}},
		{"retouch_picture", map[string]any{"image": "f.png", "action": "upscale", "save_as": "a"}, []string{"a.png"}},
		{"retouch_picture", map[string]any{"image": "f.png", "action": "animate", "save_as": "anim.gif"}, []string{"anim.gif", "anim.webp", "anim.poster.png"}},
		{"make_song", map[string]any{"prompt": "x", "save_as": "s.mp3"}, []string{"s.mp3", "s.txt"}},
		{"make_song", map[string]any{"prompt": "x", "save_as": "s", "format": "wav"}, []string{"s.wav", "s.txt"}},
		{"make_picture", map[string]any{"prompt": "x", "save_as": "."}, nil},
		{"make_picture", map[string]any{"prompt": "x"}, nil},
	} {
		var want []string
		for _, w := range x.want {
			want = append(want, filepath.Join(root, w))
		}
		if got := c.cloudSaves(x.tool, x.args); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s %v: %q, want %q", x.tool, x.args, got, want)
		}
	}
	// "." and "assets/.." are no write beside the project (the tool refuses
	// them); "../x.png" still is.
	for _, f := range []string{".", "assets/.."} {
		if v := c.Tool("make_picture", map[string]any{"prompt": "x", "save_as": f}); v.Category != CatWeb {
			t.Errorf("%q: %v %v", f, v.Category, v.Decision)
		}
	}
	if v := c.Tool("make_picture", map[string]any{"prompt": "x", "save_as": "../x.png"}); v.Category != CatSystem || v.Decision != AskUser {
		t.Errorf("../x.png: %v %v", v.Category, v.Decision)
	}
	// An animation outside the project is a write outside it, named by the
	// GIF the tool writes.
	if v := c.Tool("retouch_picture", map[string]any{"image": "f.png", "action": "animate", "save_as": "../a.gif"}); v.Category != CatSystem || !strings.Contains(v.Detail, "a.gif") {
		t.Errorf("animate outside: %+v", v)
	}
}

// A picture from outside the project (and Kyro's own folder) is sent off
// this computer only on a yes, in Auto too; one on a share or a device is
// never sent (reading it sends this computer's sign-in to that host).
func TestCloudPictureFromOutside(t *testing.T) {
	c := checker(Auto, Rules{})
	outside := filepath.Join(filepath.Dir(c.Root), "elsewhere", "photo.png")
	if v := c.Tool("make_picture", map[string]any{"prompt": "x", "images": []any{outside}}); v.Decision != AskUser || v.Category != CatLeave {
		t.Errorf("outside the project in Auto: %v %v", v.Category, v.Decision)
	}
	if v := c.Tool("make_picture", map[string]any{"prompt": "x", "images": []any{"shots/a.png"}}); v.Decision != Allow {
		t.Errorf("in the project: %v %v", v.Category, v.Decision)
	}
	if c.KyroHome != "" {
		if v := c.Tool("retouch_picture", map[string]any{"image": filepath.Join(c.KyroHome, "media", "p", "fox.png"), "action": "upscale"}); v.Decision != Allow {
			t.Errorf("Kyro Cloud's own picture: %v %v", v.Category, v.Decision)
		}
	}
	for _, p := range []string{`\\192.0.2.1\share\a.png`, `//192.0.2.1/share/a.png`, `\??\UNC\192.0.2.1\s\a.png`} {
		for _, m := range modes {
			if v := checker(m, Rules{Allow: []string{"make_picture"}}).Tool("make_picture", map[string]any{"prompt": "x", "images": []any{p}}); v.Decision != Deny {
				t.Errorf("%s in %v: %v", p, m, v.Decision)
			}
		}
	}
}
