package permission

import (
	"path/filepath"
	"testing"
)

// Kyro Cloud's tools: the call itself is the web's (allowed in Auto, asked
// in Ask); a secret picture to send is a secret read; save_as in the
// project is an edit, outside it a write outside the project; a rule may
// name the tool.
func TestCloudToolsJudged(t *testing.T) {
	outside := filepath.Join(testHome, "Pictures", "hero.png")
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
		{"make_picture", map[string]any{"prompt": "x", "save_as": outside}, CatSystem, d3{AskUser, AskUser, Allow}},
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
