package users

import "testing"

func TestLabel(t *testing.T) {
	if got := Label(User{Name: "Ann", Email: "ann@example.com"}); got != "Ann <ann@example.com>" {
		t.Fatal(got)
	}
}
