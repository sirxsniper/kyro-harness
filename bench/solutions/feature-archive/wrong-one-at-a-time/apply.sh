# Everything else is right, but the notes are changed as they are looked at.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
cat >internal/cmd/archive_test.go <<'END'
package cmd

import "testing"

func TestArchive(t *testing.T) {
	if _, out, _ := shelf(t, "en", "add A", "add B", "archive 1", "list"); out != "  2  B\n" {
		t.Errorf("list:\n%s", out)
	}
}
END
at internal/cmd/archive.go 's/^\(.\)\(.\)notes = append(notes, n)/&\n\1\1now := c.Now.UTC()\n\1\1n.Archived = nil\n\1\1if on {\n\1\1\1n.Archived = \&now\n\1\1}\n\1\1if err := c.Store.Save(); err != nil {\n\1\1\1return err\n\1\1}/'
