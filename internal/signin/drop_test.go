package signin

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A key or a move that drops a sign-in Kyro cannot delete says so, and
// still gives the call that tells the console.
func TestDropSaysWhenTheFileStays(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	c.signIn(t, "kyro", time.Hour)
	lock, _ := lockedFolder(t)
	lock()
	tell, err := Drop("kyro")
	var de *DeleteError
	if !errors.As(err, &de) || de.Path != Path("kyro") || tell == nil {
		t.Fatalf("%v, tell %v", err, tell != nil)
	}
	if err := tell(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tell, err := Drop("nothing"); tell != nil || err != nil {
		t.Fatalf("no sign-in: %v", err)
	}
}

// Two addresses are the same console when their scheme, host and port are:
// a sign-in is sent nowhere else.
func TestSameConsole(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"https://kyro.example.com/v1", "https://KYRO.example.com", true},
		{"https://kyro.example.com/v1", "https://kyro.example.com/v1/", true},
		{"https://kyro.example.com/v1", "https://kyro.example.com:8443/v1", false},
		{"https://kyro.example.com/v1", "http://kyro.example.com/v1", false},
		{"http://192.168.1.20:8080/v1", "http://192.168.1.20:9090/v1", false},
		{"http://192.168.1.20:8080/v1", "http://192.168.1.21:8080/v1", false},
		{"", "", false},
	} {
		if got := SameConsole(c.a, c.b); got != c.same {
			t.Errorf("%q %q: %v", c.a, c.b, got)
		}
	}
}
