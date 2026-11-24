package permission

import "testing"

func TestOnlyPrograms(t *testing.T) {
	git := []string{"git"}
	for script, want := range map[string]bool{
		"git status":                                    true,
		"git diff HEAD -- a.go | head -50":              false, // head is not git
		"git status && git diff --stat":                 true,
		"FOO=1 git log -n 5":                            true,
		"git status >/dev/null 2>&1":                    true,
		"git status >/dev/null; python3 -m unittest -q": false,
		"git status && rm -rf build":                    false,
		"(git status; ls)":                              false,
		"git show $(python3 -c 'print(1)')":             false,
		"$GIT status":                                   false,
		"git() { rm -rf x; }; git":                      false,
		"git diff > review.txt":                         false,
		"git -c alias.x='!rm -rf /' x":                  false,
		"if git diff --quiet; then git log -1; fi":      true,
		"git status; echo done":                         false,
		"":                                              true,
		"git log --format='%h %s' -n 10":                true,
		"unterminated 'quote":                           false,
	} {
		if got, bad := OnlyPrograms(script, git); got != want {
			t.Errorf("%q: %v (%q), want %v", script, got, bad, want)
		}
	}
	if ok, _ := OnlyPrograms("npm test -- --watch=false && npm run lint", []string{"npm test", "npm run lint"}); !ok {
		t.Error("prefixes of several words")
	}
	if ok, _ := OnlyPrograms("npm install left-pad", []string{"npm test"}); ok {
		t.Error("npm install is not npm test")
	}
}
