package stack

import "testing"

func TestPeek(t *testing.T) {
	var s Stack
	if _, ok := s.Peek(); ok {
		t.Fatal("empty stack")
	}
	s.Push(3)
	if v, ok := s.Peek(); v != 3 || !ok || s.Len() != 1 {
		t.Fatal("peek")
	}
}
