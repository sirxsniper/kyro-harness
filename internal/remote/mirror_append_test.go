package remote_test

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// Text appended piece by piece is whole wherever the mirror gives the item
// back: to Get, to Items, to an observer at the next update, to the link's
// queue, and after an update of another field; an update of the field
// itself replaces what was appended.
func TestAppendedTextIsWholeEverywhere(t *testing.T) {
	m := remote.NewMirror()
	var seen []remote.Item
	m.Observe(func(it remote.Item) { seen = append(seen, it) })
	a := m.Add("a", "assistant_message", "", remote.Fields{"text": "", "done": false})
	var want strings.Builder
	for i := 0; i < 500; i++ {
		piece := "piece " + strings.Repeat("x", i%7) + " "
		m.Append(a, "", piece)
		want.WriteString(piece)
	}
	if got := m.Get(a)["text"]; got != want.String() {
		t.Fatalf("Get: %d bytes, want %d", len(got.(string)), want.Len())
	}
	if len(seen) != 1 || seen[0].Fields["text"] != "" {
		t.Fatalf("an append is seen at the next update, not at once: %d items seen", len(seen))
	}
	m.Update(a, remote.Fields{"done": true})
	if got := seen[len(seen)-1].Fields["text"]; got != want.String() {
		t.Fatalf("the observer got %d bytes, want %d", len(got.(string)), want.Len())
	}
	items := m.Items()
	if len(items) != 1 || items[0].Fields["text"] != want.String() || items[0].Fields["done"] != true {
		t.Fatalf("Items: %+v", items[0].Fields)
	}
	// More text after the update goes on from the whole.
	m.Append(a, "", "tail")
	if got := m.Get(a)["text"]; got != want.String()+"tail" {
		t.Fatalf("after the update: %q", got.(string)[len(got.(string))-10:])
	}
	// A new value for the field replaces all of it, appends included.
	m.Update(a, remote.Fields{"text": "fresh"})
	m.Append(a, "", "!")
	if got := m.Get(a)["text"]; got != "fresh!" {
		t.Fatalf("after replacing the text: %q", got)
	}
	// Put starts the item over.
	m.Put(a, "assistant_message", "", remote.Fields{"text": "new"})
	m.Append(a, "", "er")
	if got := m.Get(a)["text"]; got != "newer" {
		t.Fatalf("after Put: %q", got)
	}
	// Text appended to a field that was not text becomes text, as before.
	m.Append(a, "done", "x")
	if got := m.Get(a)["done"]; got != "x" {
		t.Fatalf("append to a non-text field: %v", got)
	}
}

// The cost of one streamed piece on an item that holds a long text: the
// mirror keeps the text from the start, so this is paid for every piece of
// every reply whether or not remote control is on. Each piece once: the
// bytes must not grow with the text already held.
func BenchmarkAppendStreamed(b *testing.B) {
	m := remote.NewMirror()
	id := m.Add("r", "reasoning", "", remote.Fields{"text": "", "done": false})
	piece := strings.Repeat("word ", 10) // 50 bytes, as a model's piece
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Append(id, "", piece)
	}
}
