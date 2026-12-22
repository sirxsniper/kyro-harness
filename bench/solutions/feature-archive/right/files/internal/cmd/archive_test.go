package cmd

import "testing"

func TestArchive(t *testing.T) {
	if _, out, _ := shelf(t, "en", "add A", "add B", "archive 1", "list"); out != "  2  B\n" {
		t.Errorf("list:\n%s", out)
	}
	if _, out, _ := shelf(t, "en", "add A", "add B", "archive 1 9", "list"); out != "  1  A\n  2  B\n" {
		t.Errorf("list after a wrong id:\n%s", out)
	}
	if _, _, e := shelf(t, "en", "add A", "unarchive 1"); e != "E106: note 1 is not archived\n" {
		t.Errorf("unarchive: %s", e)
	}
}
