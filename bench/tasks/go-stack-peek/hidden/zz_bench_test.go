package stack

import "testing"

func TestBenchPeek(t *testing.T) {
	var s Stack
	if v, ok := s.Peek(); v != 0 || ok {
		t.Fatalf("empty Peek = %d, %v", v, ok)
	}
	s.Push(1)
	s.Push(7)
	if v, ok := s.Peek(); v != 7 || !ok {
		t.Fatalf("Peek = %d, %v; want 7, true", v, ok)
	}
	if v, ok := s.Peek(); v != 7 || !ok || s.Len() != 2 {
		t.Fatalf("Peek must not remove: %d %v len %d", v, ok, s.Len())
	}
	s.Pop()
	if v, _ := s.Peek(); v != 1 {
		t.Fatalf("after Pop, Peek = %d", v)
	}
}
