package permission

import (
	"os"
	"syscall"
	"testing"
)

// A script path that names standard input by another spelling (.. in it)
// is standard input whatever Kyro's own is: here it is /dev/null, which
// following /dev/stdin through Kyro's own process would find.
func TestStdinPathsWithKyroInputNull(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	saved, err := syscall.Dup(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		syscall.Dup3(saved, 0, 0)
		syscall.Close(saved)
	}()
	if err := syscall.Dup3(int(null.Fd()), 0, 0); err != nil {
		t.Fatal(err)
	}
	c := notesChecker()
	const r = `rm -rf /home/sam/code/notes`
	for _, l := range []string{
		`bash /dev/../dev/stdin <<< "` + r + `"`,
		`. /dev/../dev/stdin <<< "` + r + `"`,
		`bash /proc/self/../self/fd/0 <<< "` + r + `"`,
	} {
		if v := c.Shell(l); v.Decision != AskUser || v.Category != CatDelete {
			t.Errorf("%q should ask as a delete: %+v", l, v)
		}
	}
	asked(t, c, `echo "`+r+`" | sh /tmp/../dev/stdin`, `bash /dev/../dev/fd/3 3<<< "`+r+`"`)
	allowed(t, c, `bash /dev/null`, `bash /dev/../dev/null`, `bash -c 'true' < /dev/null`)
}
