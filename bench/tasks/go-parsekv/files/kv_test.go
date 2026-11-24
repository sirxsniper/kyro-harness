package kv

import "testing"

func TestParseSimple(t *testing.T) {
	m, err := Parse("a=1;b=2")
	if err != nil || len(m) != 2 || m["a"] != "1" || m["b"] != "2" {
		t.Fatalf("got %v, %v", m, err)
	}
}
