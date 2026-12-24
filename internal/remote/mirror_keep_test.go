package remote

import (
	"strings"
	"testing"
)

// Keep off, the mirror holds no items and stores none of what comes; the
// state parts and the results waiting for a link stay. On again, it starts
// empty and keeps from then.
func TestMirrorKeepOffHoldsNothing(t *testing.T) {
	m := NewMirror()
	if !m.Keeping() {
		t.Fatal("a new mirror keeps")
	}
	id := m.Add("t", "tool_call", "", Fields{"name": "run_shell_command", "result": strings.Repeat("x", 100000)})
	m.SetState("status", map[string]any{"state": "idle"})
	m.Keep(false)
	if m.Keeping() || len(m.Items()) != 0 || m.Has(id) || m.bytes != 0 {
		t.Fatalf("off: %d items, has %v, %d bytes", len(m.Items()), m.Has(id), m.bytes)
	}
	if m.State("status") == nil {
		t.Fatal("the state parts stay")
	}
	id2 := m.Add("t", "tool_call", "", Fields{"name": "read_file", "result": strings.Repeat("y", 100000)})
	m.Put("u1", "user_message", "", Fields{"text": "hello"})
	m.Append(id2, "result", "more")
	m.Update(id2, Fields{"status": "done"})
	m.Ack(Ack{CommandID: "c1", Status: "done"})
	if len(m.Items()) != 0 || m.bytes != 0 || m.Has(id2) || m.Has("u1") || m.Get(id2) != nil {
		t.Fatalf("stored while off: %v", m.Items())
	}
	if id2 == "" || id2 == id {
		t.Fatalf("ids still come: %q", id2)
	}
	if len(m.left) != 1 {
		t.Fatalf("a result waits for the next link: %d", len(m.left))
	}
	m.Reset("new", Item{ID: "w1", Kind: "welcome", Fields: Fields{}})
	if len(m.Items()) != 0 {
		t.Fatal("a reset while off stores nothing")
	}
	m.Keep(true)
	if !m.Keeping() || len(m.Items()) != 0 {
		t.Fatalf("on again: empty, %d items", len(m.Items()))
	}
	id3 := m.Add("n", "notice", "", Fields{"text": "kept"})
	if !m.Has(id3) || len(m.Items()) != 1 || m.bytes == 0 {
		t.Fatalf("kept from then: %v", m.Items())
	}
	m.Keep(true) // again: nothing changes
	if len(m.Items()) != 1 {
		t.Fatal("keep on twice keeps the items")
	}
}

// A session's tool outputs: 200 calls of 80 KB each run the mirror to its
// 16 MB limit when kept, and to nothing when not.
func TestMirrorKeepOffAgainstASessionOfOutputs(t *testing.T) {
	feed := func(m *Mirror) {
		out := strings.Repeat("line of output\n", 80*1024/15)
		for i := 0; i < 200; i++ {
			id := m.Add("t", "tool_call", "", Fields{"name": "run_shell_command", "status": "running"})
			m.Update(id, Fields{"status": "done", "result": out})
		}
	}
	on := NewMirror()
	feed(on)
	off := NewMirror()
	off.Keep(false)
	feed(off)
	if on.bytes < 15<<20 || len(on.Items()) == 0 {
		t.Fatalf("kept: %d bytes in %d items", on.bytes, len(on.Items()))
	}
	if off.bytes != 0 || len(off.Items()) != 0 {
		t.Fatalf("not kept: %d bytes in %d items", off.bytes, len(off.Items()))
	}
	t.Logf("kept: %.1f MB in %d items; not kept: %d bytes", float64(on.bytes)/(1<<20), len(on.Items()), off.bytes)
}

// What a session of 200 tool outputs of 80 KB costs the mirror, kept and
// not kept.
func BenchmarkMirrorOutputsKept(b *testing.B) {
	benchOutputs(b, true)
}

func BenchmarkMirrorOutputsNotKept(b *testing.B) {
	benchOutputs(b, false)
}

func benchOutputs(b *testing.B, keep bool) {
	out := strings.Repeat("line of output\n", 80*1024/15)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		m := NewMirror()
		m.Keep(keep)
		for j := 0; j < 200; j++ {
			id := m.Add("t", "tool_call", "", Fields{"name": "run_shell_command", "status": "running"})
			m.Update(id, Fields{"status": "done", "result": out})
		}
	}
}
