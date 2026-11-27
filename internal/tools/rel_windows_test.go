package tools

import "testing"

// Windows paths come out with forward slashes, inside the root or not.
func TestRelWindowsPaths(t *testing.T) {
	if got := Rel(`C:\Users\dan\code\notes`, `C:\Users\dan\code\notes\cmd\main.go`); got != "cmd/main.go" {
		t.Fatalf("inside: %q", got)
	}
	if got := Rel(`C:\Users\dan\code\notes`, `D:\other\x.go`); got != "D:/other/x.go" {
		t.Fatalf("outside: %q", got)
	}
}
