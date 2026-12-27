package remote

// A View is a viewer of the mirror in this process (Kyro Desktop's window,
// through its session core): it gets every change the console link gets,
// from a queue of its own, and the results of the commands it sent. Any
// number of views and one console link can watch one mirror at once; a
// change folds into what each has not taken yet, so a reply streamed in
// thousands of pieces costs a slow viewer one growing op, never a backlog.

// View is one viewer's queue in the mirror.
type View struct {
	m    *Mirror
	q    *queue
	mine map[string]bool // the ids of the commands it sent whose results are still to come
}

// Watch adds a viewer. It starts with a snapshot of the transcript and the
// whole state.
func (m *Mirror) Watch() *View {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := &View{m: m, q: &queue{snapshot: "start", parts: map[string]bool{}, notify: make(chan struct{}, 1)}, mine: map[string]bool{}}
	m.views = append(m.views, v)
	v.q.signal()
	return v
}

// Close ends the viewer: nothing more is queued for it.
func (v *View) Close() {
	m := v.m
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, x := range m.views {
		if x == v {
			m.views = append(m.views[:i], m.views[i+1:]...)
			break
		}
	}
}

// Resync starts the viewer again from a snapshot of the transcript and the
// whole state, at its next Take (Kyro Desktop: another window opened on a
// session that runs already).
func (v *View) Resync() {
	m := v.m
	m.mu.Lock()
	if v.q.snapshot == "" {
		v.q.snapshot = "resync"
	}
	m.mu.Unlock()
	v.q.signal()
}

// Notify is signalled when something was queued for the viewer since it
// last took (one signal for any number of changes).
func (v *View) Notify() <-chan struct{} { return v.q.notify }

// Sent marks command id as the viewer's own: its result (Mirror.Ack) goes
// to this viewer alone, never to the console link.
func (v *View) Sent(id string) {
	v.m.mu.Lock()
	v.mine[id] = true
	v.m.mu.Unlock()
}

// Owns reports whether command id is this viewer's (Sent, its result not
// routed yet): Kyro Desktop's window may run what a console page may not.
func (v *View) Owns(id string) bool {
	if id == "" {
		return false
	}
	v.m.mu.Lock()
	defer v.m.mu.Unlock()
	return v.mine[id]
}

// viewOf is the viewer that sent command id (nil for none: a console
// page's, or the terminal's). The id is the viewer's no more once its
// result is routed.
func (m *Mirror) viewOf(id string) *View {
	if id == "" {
		return nil
	}
	for _, v := range m.views {
		if v.mine[id] {
			delete(v.mine, id)
			return v
		}
	}
	return nil
}

// Event is one change as the viewer takes it: the frames of the console's
// protocol (snapshot, item_add, item_update, item_append, item_remove,
// item_truncate, command_ack, state), as maps ready to be written as
// JSON. A *Blob in a field is written as its reference.
type Event = map[string]any

// Take is what was queued for the viewer since it last took, in order: a
// snapshot first when one is due (a start, a reset, a backlog too long),
// then the changes, then the state parts that changed as one state event.
// It is empty when nothing was queued.
func (v *View) Take() []Event {
	m := v.m
	m.mu.Lock()
	defer m.mu.Unlock()
	q := v.q
	var out []Event
	if q.snapshot != "" {
		items := make([]any, 0, len(m.items))
		for _, it := range m.copyItems() {
			items = append(items, itemFrame(it))
		}
		ev := Event{"type": "snapshot", "reason": q.snapshot, "omitted": m.omitted, "items": items}
		state := map[string]any{}
		for k, s := range m.state {
			state[k] = s
		}
		if len(state) > 0 {
			ev["state"] = state
		}
		out = append(out, ev)
		for _, o := range keepAcks(q.ops) {
			out = append(out, ackFrame(o.Ack))
		}
		q.ops, q.snapshot, q.parts = nil, "", map[string]bool{}
		return out
	}
	for _, o := range q.ops {
		if ev := opFrame(o); ev != nil {
			out = append(out, ev)
		}
	}
	q.ops = nil
	if len(q.parts) > 0 {
		ev := Event{"type": "state"}
		for p := range q.parts {
			ev[p] = m.state[p]
		}
		q.parts = map[string]bool{}
		out = append(out, ev)
	}
	return out
}

// Blobs are the files the events refer to, by SHA-256: a viewer in
// another process writes each once where its window reads it.
func Blobs(events []Event) map[string]*Blob {
	out := map[string]*Blob{}
	for _, ev := range events {
		blobsIn(map[string]any(ev), out)
	}
	return out
}
