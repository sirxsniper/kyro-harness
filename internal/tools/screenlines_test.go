package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

// A file's ---/+++ lines come before its first hunk: after it, a removed
// "-- " comment line (SQL, Lua) or an added "++ " line is a line, and the
// file keeps its name.
func TestPatchLinesLikeHeaders(t *testing.T) {
	patch := strings.Join([]string{
		"diff --git a/db/schema.sql b/db/schema.sql",
		"--- a/db/schema.sql",
		"+++ b/db/schema.sql",
		"@@ -1,3 +1,3 @@",
		" create table a (id int);",
		"--- old note",
		"+-- new note",
		" create table b (id int);",
		"",
	}, "\n")
	files := patchFiles(patch)
	if len(files) != 1 || files[0].path != "db/schema.sql" {
		t.Fatalf("files: %+v", files)
	}
	if d := files[0].delta; d.Added != 1 || d.Removed != 1 || !d.Quiet {
		t.Fatalf("a comment line changed: %+v", d)
	}
}

// A CSS line that starts with "* " is a comment only inside /* */: outside
// one it is the selector of every element. A PHP attribute is code.
func TestCodeThatLooksLikeComments(t *testing.T) {
	root := t.TempDir()
	css := "body { margin: 0; }\n"
	for _, c := range []struct {
		file, old, new string
		quiet          bool
	}{
		{"style.css", css, css + "* { margin: 0; }\n* { padding: 0; }\n", false},
		{"style.css", css, css + "/*\n * Reset.\n */\n", true},
		{"app.js", "let a = 1\n", "/**\n * Adds.\n */\nlet a = 1\n", true},
		{"index.php", "<?php\n", "<?php\n#[Route('/')]\n", false},
		{"index.php", "<?php\n", "<?php\n# a note\n", true},
	} {
		p := filepath.Join(root, c.file)
		if d := ChangeOf(root, p, []byte(c.old), []byte(c.new), false); d.Quiet != c.quiet {
			t.Errorf("%s +%q: quiet %v, want %v", c.file, strings.TrimPrefix(c.new, c.old), d.Quiet, c.quiet)
		}
	}
	// The same from a patch, as a command's changes are read.
	patch := "diff --git a/style.css b/style.css\n--- a/style.css\n+++ b/style.css\n@@ -1 +1,2 @@\n body { margin: 0; }\n+* { margin: 0; }\n"
	if d := patchFiles(patch)[0].delta; d.Quiet {
		t.Fatal("* { } in a patch is code")
	}
}
