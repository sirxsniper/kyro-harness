package remote

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Item is one entry of the transcript: an id, a kind, the item it stands
// under ("" for none) and its fields.
type Item struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Parent string `json:"parent,omitempty"`
	Fields Fields `json:"fields"`
	At     int64  `json:"at,omitempty"`

	size  int // the bytes its fields take, roughly
	files int // the bytes of the files it holds
	// grow holds each text field appended to, whole, in a buffer that grows
	// in place: a reply streamed in thousands of pieces costs each piece
	// once, not the whole text again. stale says Fields lacks what came
	// since it was last read; fields puts it in.
	grow  map[string]*strings.Builder
	stale bool
}

// fields is it.Fields with every appended text in it. The map is copied
// when text came since it was last read, never on the append itself.
func (it *Item) fields() Fields {
	if it.stale {
		f := copyFields(it.Fields)
		for k, b := range it.grow {
			f[k] = b.String()
		}
		it.Fields, it.stale = f, false
	}
	return it.Fields
}

// settle is one field of it as it stands, with the appended text in, and
// drops the buffer it grew in: the field is about to be replaced.
func (it *Item) settle(field string) {
	it.fields()
	delete(it.grow, field)
}

// The transcript's limits (section 4.9): past them the oldest top-level
// item goes, with everything under it.
const (
	itemsMax   = 20000
	bytesMax   = 16 << 20
	filesMax   = 64 << 20
	depthMax   = 32
	itemMaxLen = 900 << 10 // an item sent whole must fit one socket message
)

// Mirror is the session's transcript and state as remote control shows
// them. While a link listens, every change also goes into the link's
// queue, in order. One goroutine (the screen's) makes the changes; the
// link reads them from its own. The screen keeps it only while remote
// control is on (Keep): off, the transcript, which runs to 16 MB of tool
// output, is not held, and remote control turned on in the middle of a
// session starts with the conversation so far in brief.
type Mirror struct {
	mu      sync.Mutex
	off     bool    // the transcript is not kept: nothing is stored (Keep)
	items   []*Item // in the order added: an item always after its parent
	byID    map[string]*Item
	omitted int
	bytes   int
	files   int
	state   map[string]any    // each state part as sent
	stateJS map[string]string // and its JSON, to send a part only when it changed
	next    map[string]int    // the last id given, by prefix
	q       *queue            // the link's queue (nil while no link listens)
	views   []*View           // the local viewers (Watch): each has a queue of its own
	left    []*op             // results a link that ended had not sent, for the next one
	seen    *seenIDs          // the commands run in this session, over every link
	now     func() time.Time
	turn    int // the turn being made: its items carry it as their turn field (0: none)
	// watch are told of every item added or changed (Observe).
	watch []func(Item)
}

// queue is what a link has not taken yet.
type queue struct {
	ops      []*op
	snapshot string          // a snapshot is wanted, for this reason ("" for none)
	parts    map[string]bool // state parts changed since the link last took them
	notify   chan struct{}   // a signal that something was queued
}

// op is one event waiting for the link.
type op struct {
	Type   string // item_add, item_update, item_append, item_remove, item_truncate, command_ack
	ID     string
	Kind   string
	Parent string
	Fields Fields
	Field  string
	Text   string
	Ack    *Ack
	// grown holds Text, or a text field of Fields, while appends fold into
	// this op, so a reply that waits for the link grows in place.
	grown map[string]*strings.Builder
}

// add folds text onto the end of the op's field (the key "" is Text) in a
// buffer that grows in place, and returns the whole.
func (o *op) add(key, cur, text string) string {
	b := o.grown[key]
	if b == nil {
		if o.grown == nil {
			o.grown = map[string]*strings.Builder{}
		}
		b = &strings.Builder{}
		b.WriteString(cur)
		o.grown[key] = b
	}
	b.WriteString(text)
	return b.String()
}

// NewMirror is an empty transcript.
func NewMirror() *Mirror {
	return &Mirror{byID: map[string]*Item{}, state: map[string]any{}, stateJS: map[string]string{}, next: map[string]int{}, now: time.Now,
		seen: newSeen(1000)}
}

// Keep turns the keeping of the transcript on or off. Off, the items go,
// with the bytes they hold, and the ones added from then on are dropped;
// the state parts, small and sent when a link starts, and the results
// waiting for one stay. On again, the transcript begins empty from that
// moment. A new mirror keeps.
func (m *Mirror) Keep(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.off == !on {
		return
	}
	m.off = !on
	if m.off {
		m.items, m.byID, m.bytes, m.files, m.omitted = nil, map[string]*Item{}, 0, 0, 0
	}
}

// Keeping reports whether the transcript is kept.
func (m *Mirror) Keeping() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.off
}

// NewID is a new id: prefix and a number ("u3", "n12").
func (m *Mirror) NewID(prefix string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.newID(prefix)
}

func (m *Mirror) newID(prefix string) string {
	for {
		m.next[prefix]++
		id := prefix + strconv.Itoa(m.next[prefix])
		if m.byID[id] == nil {
			return id
		}
	}
}

// Add adds an item of kind under parent ("" for none) with a new id made
// from prefix, and returns the id.
func (m *Mirror) Add(prefix, kind, parent string, f Fields) string {
	m.mu.Lock()
	id := m.newID(prefix)
	m.put(id, kind, parent, f)
	it, watch := m.watched(id)
	m.mu.Unlock()
	tell(watch, it)
	return id
}

// Observe has f told of every item added, put or updated from now on,
// with its fields as they then stand (text appended is seen at the item's
// next update). f is called on the goroutine that made the change, after
// it, and must not change the mirror. A background session writes its
// session.log from it: what the page gets and never more.
func (m *Mirror) Observe(f func(Item)) {
	m.mu.Lock()
	m.watch = append(m.watch, f)
	m.mu.Unlock()
}

// watched is a copy of item id for the observers, and the observers (nil
// when none watch or the item is gone).
func (m *Mirror) watched(id string) (Item, []func(Item)) {
	if len(m.watch) == 0 {
		return Item{}, nil
	}
	it := m.byID[id]
	if it == nil {
		return Item{}, nil
	}
	c := Item{ID: it.ID, Kind: it.Kind, Parent: it.Parent, Fields: copyFields(it.fields()), At: it.At, size: it.size, files: it.files}
	return c, append([]func(Item){}, m.watch...)
}

func tell(watch []func(Item), it Item) {
	for _, f := range watch {
		f(it)
	}
}

// SetTurn makes n the turn the items added or put from now belong to: each
// carries it as its turn field unless it names one of its own. 0: none
// (between turns).
func (m *Mirror) SetTurn(n int) {
	m.mu.Lock()
	m.turn = n
	m.mu.Unlock()
}

// Put adds the item id, or replaces it where it stands.
func (m *Mirror) Put(id, kind, parent string, f Fields) {
	m.mu.Lock()
	m.put(id, kind, parent, f)
	it, watch := m.watched(id)
	m.mu.Unlock()
	tell(watch, it)
}

func (m *Mirror) put(id, kind, parent string, f Fields) {
	if m.off || !ValidID(id) || !ValidKind(kind) {
		return
	}
	if parent != "" && (!ValidID(parent) || m.byID[parent] == nil || m.loops(id, parent)) {
		parent = "" // a parent not held, or one that would make a loop: top-level
	}
	fields := m.wired(f)
	if _, set := fields["turn"]; m.turn > 0 && !set {
		fields["turn"] = m.turn
	}
	it := m.byID[id]
	if it == nil {
		it = &Item{ID: id, At: m.now().UnixMilli()}
		m.items = append(m.items, it)
		m.byID[id] = it
	} else {
		m.bytes -= it.size
		m.files -= it.files
	}
	it.Kind, it.Parent, it.Fields = kind, parent, fields
	it.grow, it.stale = nil, false
	m.measure(it)
	m.queueOp(&op{Type: "item_add", ID: id, Kind: kind, Parent: parent, Fields: copyFields(fields)})
	m.trim()
}

// loops reports whether id under parent would stand under itself, or more
// than depthMax levels down.
func (m *Mirror) loops(id, parent string) bool {
	depth := 0
	for p := parent; p != ""; depth++ {
		if p == id || depth >= depthMax {
			return true
		}
		it := m.byID[p]
		if it == nil {
			return false
		}
		p = it.Parent
	}
	return false
}

// Update changes some fields of id: a nil value removes its field.
func (m *Mirror) Update(id string, f Fields) {
	m.mu.Lock()
	m.update(id, f)
	it, watch := m.watched(id)
	m.mu.Unlock()
	tell(watch, it)
}

func (m *Mirror) update(id string, f Fields) {
	it := m.byID[id]
	if m.off || it == nil || len(f) == 0 {
		return
	}
	w := Fields{}
	for k, v := range f {
		if !ValidField(k) {
			continue
		}
		if v == nil {
			w[k] = nil
			continue
		}
		w[k] = Wire(v, 3)
	}
	fields := copyFields(it.fields())
	for k, v := range w {
		it.settle(k)
		if v == nil {
			delete(fields, k)
		} else {
			fields[k] = v
		}
	}
	it.Fields = fields
	m.bytes -= it.size
	m.files -= it.files
	m.measure(it)
	m.queueUpdate(id, w)
	m.trim()
}

// Append adds text at the end of a text field of id (field "" is "text").
func (m *Mirror) Append(id, field, text string) {
	if field == "" {
		field = "text"
	}
	text = Clean(text)
	m.mu.Lock()
	defer m.mu.Unlock()
	it := m.byID[id]
	if m.off || it == nil || text == "" || !ValidField(field) {
		return
	}
	b := it.grow[field]
	if b == nil {
		if it.grow == nil {
			it.grow = map[string]*strings.Builder{}
		}
		b = &strings.Builder{}
		cur, _ := it.Fields[field].(string)
		b.WriteString(cur)
		it.grow[field] = b
	}
	b.WriteString(text)
	it.stale = true
	it.size += len(text)
	m.bytes += len(text)
	m.queueAppend(id, field, text)
	m.trim()
}

// Remove takes id and everything under it away.
func (m *Mirror) Remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.off || m.byID[id] == nil {
		return
	}
	m.drop(map[string]bool{id: true})
	m.queueOp(&op{Type: "item_remove", ID: id})
}

// Truncate takes away the top-level item id and every top-level item after
// it, each with everything under it (a rewind). An earlier item's children
// stay. It reports whether id was held.
func (m *Mirror) Truncate(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	it := m.byID[id]
	if m.off || it == nil || it.Parent != "" {
		return false
	}
	gone := map[string]bool{}
	from := false
	for _, x := range m.items {
		if x.ID == id {
			from = true
		}
		if from && x.Parent == "" {
			gone[x.ID] = true
		}
	}
	m.drop(gone)
	m.queueOp(&op{Type: "item_truncate", ID: id})
	return true
}

// Reset replaces the whole transcript with items (a new conversation, a
// fork, a reopened session, a compaction or a rewind sent whole); the link
// sends it as a snapshot for reason.
func (m *Mirror) Reset(reason string, items ...Item) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.off {
		return
	}
	m.items, m.byID, m.bytes, m.files, m.omitted = nil, map[string]*Item{}, 0, 0, 0
	for _, it := range items {
		if !ValidID(it.ID) || !ValidKind(it.Kind) || m.byID[it.ID] != nil {
			continue
		}
		parent := it.Parent
		if parent != "" && (m.byID[parent] == nil || m.loops(it.ID, parent)) {
			parent = ""
		}
		x := &Item{ID: it.ID, Kind: it.Kind, Parent: parent, Fields: m.wired(it.Fields), At: m.now().UnixMilli()}
		m.measure(x)
		m.items = append(m.items, x)
		m.byID[x.ID] = x
	}
	m.trim()
	m.eachQueue(func(q *queue) {
		q.ops = keepAcks(q.ops)
		q.snapshot = reason
		q.signal()
	})
}

// Has reports whether the transcript holds id.
func (m *Mirror) Has(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byID[id] != nil
}

// Get is a copy of id's fields (nil when it is not held).
func (m *Mirror) Get(id string) Fields {
	m.mu.Lock()
	defer m.mu.Unlock()
	if it := m.byID[id]; it != nil {
		return copyFields(it.fields())
	}
	return nil
}

// Items is a copy of the transcript, oldest first.
func (m *Mirror) Items() []Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.copyItems()
}

func (m *Mirror) copyItems() []Item {
	out := make([]Item, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, Item{ID: it.ID, Kind: it.Kind, Parent: it.Parent, Fields: copyFields(it.fields()), At: it.At, size: it.size})
	}
	return out
}

// SetState sets one state part (status, live, panels, input, controls,
// commands, capabilities, queue); the link sends it only when it changed.
func (m *Mirror) SetState(part string, v any) {
	w := Wire(v, 2)
	b, err := json.Marshal(w)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stateJS[part] == string(b) {
		return
	}
	m.state[part], m.stateJS[part] = w, string(b)
	m.eachQueue(func(q *queue) {
		q.parts[part] = true
		q.signal()
	})
}

// State is the state part as last set (nil for none).
func (m *Mirror) State(part string) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state[part]
}

// Ack queues a command's result for the link.
func (m *Mirror) Ack(a Ack) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := &op{Type: "command_ack", Ack: &a}
	if v := m.viewOf(a.CommandID); v != nil {
		// A viewer's own command: its result goes to that viewer alone.
		v.q.add(o)
		return
	}
	if m.q == nil {
		// The link ended while the command ran: its result goes with the
		// next one, as the console sends it again to that one.
		m.left = append(m.left, o)
		if len(m.left) > 100 {
			m.left = m.left[len(m.left)-100:]
		}
		return
	}
	m.q.add(o)
}

// wired is f as stored: values made sendable, names checked.
func (m *Mirror) wired(f Fields) Fields {
	out := Fields{}
	for k, v := range f {
		if v == nil || !ValidField(k) {
			continue
		}
		out[k] = Wire(v, 3)
	}
	return out
}

// measure notes what it takes, and turns its longest texts into files
// while it is too long to send whole.
func (m *Mirror) measure(it *Item) {
	it.size = textLen(it.fields())
	for it.size > itemMaxLen {
		key, n := "", 0
		for k, v := range it.Fields {
			if s, ok := v.(string); ok && len(s) > n {
				key, n = k, len(s)
			}
		}
		if n < 4096 {
			break
		}
		it.settle(key)
		fields := copyFields(it.Fields)
		fields[key] = TextBlob(it.Fields[key].(string), it.Kind+"-"+key+".txt")
		it.Fields = fields
		it.size = textLen(it.Fields)
	}
	it.files = blobBytes(it.Fields)
	m.bytes += it.size
	m.files += it.files
}

// drop takes away the items in gone and everything under them.
func (m *Mirror) drop(gone map[string]bool) {
	keep := m.items[:0]
	for _, it := range m.items {
		if gone[it.ID] || it.Parent != "" && gone[it.Parent] {
			gone[it.ID] = true
			delete(m.byID, it.ID)
			m.bytes -= it.size
			m.files -= it.files
			continue
		}
		keep = append(keep, it)
	}
	for i := len(keep); i < len(m.items); i++ {
		m.items[i] = nil
	}
	m.items = keep
}

// trim drops the oldest top-level items while the transcript is past its
// limits, counting them as left out.
func (m *Mirror) trim() {
	for len(m.items) > 1 && (len(m.items) > itemsMax || m.bytes > bytesMax || m.files > filesMax) {
		first := ""
		for _, it := range m.items {
			if it.Parent == "" {
				first = it.ID
				break
			}
		}
		if first == "" {
			return
		}
		before := len(m.items)
		m.drop(map[string]bool{first: true})
		m.omitted += before - len(m.items)
	}
}

// ---- the link's queue ----

// The queues: the console link's (m.q) and each local viewer's (Watch).
// Every change goes into each, as an op of its own: folding a change into
// the op still waiting changes that queue's op alone.

func (q *queue) signal() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// eachQueue calls f with every queue that listens: the link's, then the
// viewers'.
func (m *Mirror) eachQueue(f func(q *queue)) {
	if m.q != nil {
		f(m.q)
	}
	for _, v := range m.views {
		f(v.q)
	}
}

// queuedMax is how many events wait for the link at most: past it (the
// console away for long while Kyro works), they give way to a snapshot,
// which holds the same, so the queue never grows without end.
const queuedMax = 5000

// queueOp queues o for every queue: the first takes o itself, any other a
// copy of its own.
func (m *Mirror) queueOp(o *op) {
	first := true
	m.eachQueue(func(q *queue) {
		if first {
			first = false
			q.add(o)
			return
		}
		q.add(o.clone())
	})
}

// clone is a copy of a new op (one no change was folded into yet).
func (o *op) clone() *op {
	c := &op{Type: o.Type, ID: o.ID, Kind: o.Kind, Parent: o.Parent, Field: o.Field, Text: o.Text, Ack: o.Ack}
	if o.Fields != nil {
		c.Fields = copyFields(o.Fields)
	}
	return c
}

func (q *queue) add(o *op) {
	if len(q.ops) >= queuedMax && o.Type != "command_ack" {
		q.ops = keepAcks(q.ops)
		if q.snapshot == "" {
			q.snapshot = "resync"
		}
		q.signal()
		return
	}
	q.ops = append(q.ops, o)
	q.signal()
}

// lastFor is the queued op that last touched id, when no rewind or other
// event that touches many items came after it.
func (q *queue) lastFor(id string) *op {
	for i := len(q.ops) - 1; i >= 0; i-- {
		o := q.ops[i]
		if o.Type == "item_truncate" {
			return nil
		}
		if o.ID == id && o.Type != "command_ack" {
			return o
		}
	}
	return nil
}

// queueUpdate queues an update, folded into the add or update of id still
// waiting, so a call's growing figures go once per send.
func (m *Mirror) queueUpdate(id string, f Fields) {
	m.eachQueue(func(q *queue) { q.update(id, f) })
}

func (q *queue) update(id string, f Fields) {
	if last := q.lastFor(id); last != nil {
		switch last.Type {
		case "item_add":
			for k, v := range f {
				delete(last.grown, k)
				if v == nil {
					delete(last.Fields, k)
				} else {
					last.Fields[k] = v
				}
			}
			q.signal()
			return
		case "item_update":
			for k, v := range f {
				delete(last.grown, k)
				last.Fields[k] = v
			}
			q.signal()
			return
		}
	}
	q.add(&op{Type: "item_update", ID: id, Fields: copyFields(f)})
}

// queueAppend queues an append, folded into the one still waiting.
func (m *Mirror) queueAppend(id, field, text string) {
	m.eachQueue(func(q *queue) { q.append(id, field, text) })
}

func (q *queue) append(id, field, text string) {
	if last := q.lastFor(id); last != nil {
		switch {
		case last.Type == "item_append" && last.Field == field:
			last.Text = last.add("", last.Text, text)
			q.signal()
			return
		case last.Type == "item_add" || last.Type == "item_update":
			if cur, ok := last.Fields[field].(string); ok {
				last.Fields[field] = last.add(field, cur, text)
				q.signal()
				return
			}
		}
	}
	q.add(&op{Type: "item_append", ID: id, Field: field, Text: text})
}

// attach starts a link's queue: the link begins with a snapshot. The
// queue is the link's own: a link still ending (its bye) when the next one
// starts takes nothing from the new one's queue, and its end leaves that
// queue alone.
func (m *Mirror) attach() *queue {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Results the last link had not sent yet go with this one.
	left := m.left
	if m.q != nil {
		left = append(left, keepAcks(m.q.ops)...)
	}
	m.left = nil
	m.q = &queue{ops: left, snapshot: "start", parts: map[string]bool{}, notify: make(chan struct{}, 1)}
	return m.q
}

// allBlobs is every file an item or the state refers to now, by SHA-256.
func (m *Mirror) allBlobs() map[string]*Blob {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := map[string]*Blob{}
	for _, it := range m.items {
		blobsIn(it.fields(), all)
	}
	for _, v := range m.state {
		blobsIn(v, all)
	}
	return all
}

// resendWith queues again, whole, every item that refers to one of the
// files shas (the console did not hold them; they are uploaded first).
func (m *Mirror) resendWith(q *queue, shas []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.q == nil || m.q != q {
		return
	}
	want := map[string]bool{}
	for _, s := range shas {
		want[s] = true
	}
	for _, it := range m.items {
		has := map[string]*Blob{}
		blobsIn(it.fields(), has)
		for sha := range has {
			if want[sha] {
				m.q.add(&op{Type: "item_add", ID: it.ID, Kind: it.Kind, Parent: it.Parent, Fields: copyFields(it.fields())})
				break
			}
		}
	}
}

// detach ends the link's queue q, unless a newer link's queue took its
// place.
func (m *Mirror) detach(q *queue) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.q == q {
		m.left = keepAcks(q.ops)
		m.q = nil
	}
}

// take is what the link of queue q has not taken yet: the queued events, a
// snapshot's reason when one is wanted, and the state parts that changed.
func (m *Mirror) take(q *queue) (ops []*op, snapshot string, parts map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.q == nil || m.q != q {
		return nil, "", nil
	}
	ops, snapshot = m.q.ops, m.q.snapshot
	m.q.ops, m.q.snapshot = nil, ""
	if len(m.q.parts) > 0 {
		parts = map[string]any{}
		for p := range m.q.parts {
			parts[p] = m.state[p]
		}
		m.q.parts = map[string]bool{}
	}
	return ops, snapshot, parts
}

// snap is the whole transcript and state at one moment.
type snap struct {
	items   []Item
	state   map[string]any
	omitted int
	acks    []*op // results queued before it, sent after it
}

// snapshot is the transcript and the whole state as they are now; what
// was queued for q before it is in it, but the results, which follow it.
func (m *Mirror) snapshot(q *queue) snap {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := snap{items: m.copyItems(), state: map[string]any{}, omitted: m.omitted}
	for k, v := range m.state {
		s.state[k] = v
	}
	if m.q != nil && m.q == q {
		s.acks = keepAcks(m.q.ops)
		m.q.ops, m.q.snapshot, m.q.parts = nil, "", map[string]bool{}
	}
	return s
}

func keepAcks(ops []*op) []*op {
	var out []*op
	for _, o := range ops {
		if o.Type == "command_ack" {
			out = append(out, o)
		}
	}
	return out
}

func copyFields(f Fields) Fields {
	out := make(Fields, len(f))
	for k, v := range f {
		out[k] = v
	}
	return out
}
