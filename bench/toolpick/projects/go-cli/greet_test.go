package main

import "testing"

func TestGreeting(t *testing.T) {
	if got := Greeting("Ana"); got != "Hello, Ana!" {
		t.Fatalf("Greeting(Ana) = %q", got)
	}
}
