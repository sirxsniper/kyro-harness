package remote

import (
	"encoding/json"
	"testing"
)

func evTypes(evs []Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e["type"].(string))
	}
	return out
}

func TestViewStartsWithSnapshotThenChanges(t *testing.T) {
	m := NewMirror()
	id := m.Add("a", "assistant_message", "", Fields{"text": "", "done": false})
	m.SetState("status", map[string]any{"state": "idle"})
	v := m.Watch()
	defer v.Close()
	select {
	case <-v.Notify():
	default:
		t.Fatal("a new view is not signalled")
	}
	first := v.Take()
	if got := evTypes(first); len(got) != 1 || got[0] != "snapshot" {
		t.Fatalf("first take = %v, want one snapshot", got)
	}
	if items := first[0]["items"].([]any); len(items) != 1 {
		t.Fatalf("snapshot items = %d, want 1", len(items))
	}
	if st := first[0]["state"].(map[string]any); st["status"] == nil {
		t.Fatal("snapshot lacks the state")
	}
	// Pieces of a reply fold into one append while the view has not taken.
	for _, p := range []string{"Hel", "lo", " world"} {
		m.Append(id, "text", p)
	}
	m.Update(id, Fields{"done": true})
	m.SetState("status", map[string]any{"state": "working"})
	evs := v.Take()
	got := evTypes(evs)
	want := []string{"item_append", "item_update", "state"}
	if len(got) != len(want) {
		t.Fatalf("take = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("take = %v, want %v", got, want)
		}
	}
	if evs[0]["text"] != "Hello world" {
		t.Fatalf("append text = %q", evs[0]["text"])
	}
	if len(v.Take()) != 0 {
		t.Fatal("a second take without changes is not empty")
	}
}

// A view asked to resync gets the whole transcript and state again, once.
func TestViewResync(t *testing.T) {
	m := NewMirror()
	m.Add("u", "user_message", "", Fields{"text": "hi"})
	m.SetState("status", map[string]any{"state": "idle"})
	v := m.Watch()
	defer v.Close()
	v.Take()
	m.Add("a", "assistant_message", "", Fields{"text": "hello", "done": true})
	v.Resync()
	select {
	case <-v.Notify():
	default:
		t.Fatal("a resync is not signalled")
	}
	got := v.Take()
	if types := evTypes(got); len(types) != 1 || types[0] != "snapshot" || got[0]["reason"] != "resync" {
		t.Fatalf("after Resync: %v", got)
	}
	if items := got[0]["items"].([]any); len(items) != 2 {
		t.Fatalf("resync items = %d, want 2", len(items))
	}
	if again := v.Take(); len(again) != 0 {
		t.Fatalf("a second take = %v, want nothing", again)
	}
}

func TestViewAndLinkQueuesAreSeparate(t *testing.T) {
	m := NewMirror()
	link := m.attach() // the console link's queue
	v := m.Watch()
	defer v.Close()
	v.Take()
	m.take(link)
	id := m.Add("a", "assistant_message", "", Fields{"text": ""})
	m.Append(id, "text", "one")
	// The link takes its ops; the view's stay until it takes them.
	ops, _, _ := m.take(link)
	if len(ops) != 1 || ops[0].Type != "item_add" || ops[0].Fields["text"] != "one" {
		t.Fatalf("link ops = %+v", ops)
	}
	m.Append(id, "text", " two")
	evs := v.Take()
	if got := evTypes(evs); len(got) != 1 || got[0] != "item_add" {
		t.Fatalf("view take = %v, want one item_add", got)
	}
	if f := evs[0]["fields"].(map[string]any); f["text"] != "one two" {
		t.Fatalf("view item text = %q, want the whole text", f["text"])
	}
	ops, _, _ = m.take(link)
	if len(ops) != 1 || ops[0].Type != "item_append" || ops[0].Text != " two" {
		t.Fatalf("link ops after = %+v", ops)
	}
}

func TestViewAcksGoToTheirSender(t *testing.T) {
	m := NewMirror()
	link := m.attach()
	v := m.Watch()
	defer v.Close()
	v.Take()
	m.take(link)
	v.Sent("d1")
	m.Ack(Ack{CommandID: "d1", Status: Accepted})
	m.Ack(Ack{CommandID: "page7", Status: Accepted})
	evs := v.Take()
	if len(evs) != 1 || evs[0]["type"] != "command_ack" || evs[0]["command_id"] != "d1" {
		b, _ := json.Marshal(evs)
		t.Fatalf("view acks = %s, want d1 alone", b)
	}
	ops, _, _ := m.take(link)
	if len(ops) != 1 || ops[0].Ack.CommandID != "page7" {
		t.Fatalf("link acks = %+v, want page7 alone", ops)
	}
}

func TestViewResetAndClose(t *testing.T) {
	m := NewMirror()
	v := m.Watch()
	v.Take()
	m.Add("u", "user_message", "", Fields{"text": "hi"})
	m.Reset("new", Item{ID: "w1", Kind: "welcome", Fields: Fields{"mode": "ask"}})
	evs := v.Take()
	if len(evs) != 1 || evs[0]["type"] != "snapshot" || evs[0]["reason"] != "new" {
		t.Fatalf("after reset = %v, want a snapshot for new", evTypes(evs))
	}
	v.Close()
	m.Add("u", "user_message", "", Fields{"text": "again"})
	if len(v.Take()) != 0 {
		t.Fatal("a closed view still gets changes")
	}
}

func TestBlobsInEvents(t *testing.T) {
	m := NewMirror()
	v := m.Watch()
	v.Take()
	b := NewBlob([]byte("png"), "shot.png", "image/png")
	m.Add("c", "tool_call", "", Fields{"images": []any{b}})
	got := Blobs(v.Take())
	if got[b.SHA()] != b {
		t.Fatalf("blobs = %v, want the picture", got)
	}
}
