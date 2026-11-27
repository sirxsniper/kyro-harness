package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// try_checks with where copy, or with planted bugs, runs its commands in a
// fresh copy of the project under the scratch folder: they are judged as
// run there, so a delete or a write in the copy asks nothing and the
// project is not written.
func TestTryChecksInAFreshCopy(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(filepath.Join(root, "build"), 0o755)
	os.MkdirAll(scratch, 0o700)
	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	variants := []any{map[string]any{"name": "minus", "file_path": "calc.py", "old_string": "a + b", "new_string": "a - b"}}
	for _, args := range []map[string]any{
		{"where": "copy", "checks": []any{"rm -rf build && make"}},
		{"variants": variants, "checks": []any{"rm -rf build && make"}},
		{"where": "project", "variants": variants, "checks": []any{"echo x > out.txt"}},
		{"variants": `[{"name": "minus"}]`, "checks": []any{"echo x > out.txt"}},
	} {
		v := auto.Tool("try_checks", args)
		if v.Decision != Allow || v.WritesProject {
			t.Errorf("%v: %+v", args, v)
		}
	}
	// A list with nothing in it plants nothing: the checks run in the
	// project, and are judged there.
	for _, none := range []any{[]any{}, []map[string]any{}, "", "  ", "[]", "[ ]", "[\n]", "null", " null "} {
		if v := auto.Tool("try_checks", map[string]any{"variants": none, "checks": []any{"echo x > out.txt"}}); !v.WritesProject {
			t.Errorf("variants %q: the checks run in the project: %+v", none, v)
		}
		if v := auto.Tool("try_checks", map[string]any{"variants": none, "checks": []any{"rm -rf src"}}); v.Decision == Allow {
			t.Errorf("variants %q: a delete in the project asks: %+v", none, v)
		}
	}
	// Text the tool cannot read makes it refuse, and nothing runs.
	if v := auto.Tool("try_checks", map[string]any{"variants": "[{", "checks": []any{"rm -rf build"}}); v.Decision != Allow || v.WritesProject {
		t.Errorf("unreadable variants: %+v", v)
	}
	if v := auto.Tool("try_checks", map[string]any{"variants": variants, "checks": []any{`eval "$X"`}}); v.Decision == Allow {
		t.Error("code built at run time still asks in a copy")
	}
	none := &Checker{Mode: Auto, Root: root, Home: home}
	if v := none.Tool("try_checks", map[string]any{"where": "copy", "checks": []any{"true"}}); v.Decision == Allow {
		t.Error("with no scratch folder a copy cannot be judged")
	}
}
