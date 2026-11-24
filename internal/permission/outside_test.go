package permission

import "testing"

func TestOutsideToolCategories(t *testing.T) {
	cats := map[string]Category{
		"docs__search":     CatRead,
		"github__del_repo": CatDelete,
	}
	cases := []struct {
		tool   string
		cat    Category
		reason string
		want   d3
	}{
		// Read-only tools run without a question, like reading files.
		{"docs__search", CatRead, reasonExtRead, d3{Allow, Allow, Allow}},
		// Destructive tools ask in Auto too, like deleting files.
		{"github__del_repo", CatDelete, reasonExtWipe, d3{AskUser, AskUser, Allow}},
		// Tools that say nothing keep asking in Ask and Auto.
		{"github__list_issues", CatOther, reasonExternal, d3{AskUser, AskUser, Allow}},
		// The skill tool only loads instructions: never asks.
		{"skill", CatOther, reasonOther, d3{Allow, Allow, Allow}},
	}
	for _, c := range cases {
		for i, m := range modes {
			ck := checker(m, Rules{})
			ck.ToolCategories = cats
			v := ck.Tool(c.tool, map[string]any{"x": "y"})
			if v.Decision != c.want[i] || v.Category != c.cat || v.Reason != c.reason {
				t.Errorf("%s in %v = %v/%s/%q, want %v/%s/%q", c.tool, m, v.Decision, v.Category, v.Reason, c.want[i], c.cat, c.reason)
			}
			if v.Detail != c.tool {
				t.Errorf("%s detail = %q", c.tool, v.Detail)
			}
		}
	}
}

func TestOutsideToolRulesStillWin(t *testing.T) {
	cats := map[string]Category{"docs__search": CatRead, "github__del_repo": CatDelete}
	ck := checker(Auto, Rules{Deny: []string{"docs__*"}, Allow: []string{"github__del_repo"}})
	ck.ToolCategories = cats
	if v := ck.Tool("docs__search", nil); v.Decision != Deny {
		t.Errorf("a deny rule must beat a read-only hint: %v", v.Decision)
	}
	if v := ck.Tool("github__del_repo", nil); v.Decision != Allow {
		t.Errorf("an allow rule must beat a destructive hint: %v", v.Decision)
	}
	if got := Pattern("github__del_repo", map[string]any{"owner": "me"}); got != "github__del_repo" {
		t.Errorf("an always-allow answer saves the bare tool name, got %q", got)
	}
	// Without categories (nil map) nothing changes.
	ck = checker(Auto, Rules{})
	if v := ck.Tool("docs__search", nil); v.Decision != AskUser || v.Category != CatOther {
		t.Errorf("unknown outside tool = %v/%s", v.Decision, v.Category)
	}
}
