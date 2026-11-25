package permission

import (
	"os"
	"path/filepath"
	"testing"
)

// Kyro's own scratch folder ($KYRO_TMP): its throwaway files can be written,
// run and deleted in Auto without a question; nothing outside it gains.
func TestScratchFolder(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "code", "app")
	scratch := filepath.Join(home, ".kyro", "tmp", "app", "scratch")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(scratch, 0o700)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)
	os.Symlink(filepath.Join(root, "main.go"), filepath.Join(scratch, "link"))
	os.Symlink(root, filepath.Join(scratch, "proj"))

	auto := &Checker{Mode: Auto, Root: root, Home: home, Scratch: scratch}
	for _, cmd := range []string{
		`rm -rf "$KYRO_TMP/crit"`,
		`rm -f "$KYRO_TMP"/*.json`,
		`rm -rf "$KYRO_TMP"`,
		`rm -f ${KYRO_TMP}/a.txt`,
		`rmdir "$KYRO_TMP/d"`,
		`cd "$KYRO_TMP/crit" && echo hi > p.txt && chmod 444 p.txt && rm -f p.txt`,
		`mkdir -p "$KYRO_TMP/c" && cat > "$KYRO_TMP/c/t.sh" <<'EOF2'
echo hi
EOF2
bash "$KYRO_TMP/c/t.sh"`,
		`python3 "$KYRO_TMP/probe.py"`,
		`echo x > "$KYRO_TMP/out.txt"`,
		`mount`,
	} {
		if v := auto.Shell(cmd); v.Decision != Allow {
			t.Errorf("Auto should allow %q: %+v", cmd, v)
		}
	}
	for _, cmd := range []string{
		`rm -f "$KYRO_TMP/../../../code/app/main.go"`, // climbs out
		`rm -f "$KYRO_TMP/link"`,                      // a link to a project file is judged as that file
		`rm -rf "$KYRO_TMP/proj/"`,                    // through a link into the project
		`rm -f "$KYRO_TMP/a" main.go`,                 // one target is outside
		`rm -rf "$KYRO_TMP/../approvals"`,             // Kyro's own records next to it
		`rm -f /tmp/x.json`,                           // the system temp folder is not Kyro's
		`rm -f main.go`,                               // the project
		`mount /dev/sdb1 /mnt`,
	} {
		if v := auto.Shell(cmd); v.Decision == Allow {
			t.Errorf("Auto should not allow %q: %+v", cmd, v)
		}
	}

	// Ask mode still asks before anything is deleted, even there.
	ask := &Checker{Mode: Ask, Root: root, Home: home, Scratch: scratch}
	if v := ask.Shell(`rm -rf "$KYRO_TMP/crit"`); v.Decision != AskUser {
		t.Errorf("Ask mode: %+v", v)
	}
	// Without a scratch folder, $KYRO_TMP stays unknown.
	none := &Checker{Mode: Auto, Root: root, Home: home}
	if v := none.Shell(`rm -rf "$KYRO_TMP/crit"`); v.Decision == Allow {
		t.Errorf("unknown scratch: %+v", v)
	}
	// A scratch folder that is the home folder, the project or holds them is
	// not a scratch folder.
	for _, bad := range []string{home, root, filepath.Dir(home), "/"} {
		c := &Checker{Mode: Auto, Root: root, Home: home, Scratch: bad}
		if v := c.Shell(`rm -rf "$KYRO_TMP"`); v.Decision == Allow {
			t.Errorf("scratch %s: %+v", bad, v)
		}
	}
}
