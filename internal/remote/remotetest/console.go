// Package remotetest is a fake Kyro console for remote control's tests: it
// takes the socket and the file endpoints as the real console does, checks
// what Kyro sends, keeps the transcript the events build, and can be
// scripted to send commands, close with a code, refuse the handshake, ask
// for a snapshot or forget the files.
package remotetest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// RemoteID is the fake console's remote id.
const RemoteID = "R0000000000000000000000000000001"

// PublicBase is the address the fake console names itself by in the file
// addresses it gives, as a real console names its public one.
const PublicBase = "https://kyro.example.org"

// Console is the fake console.
type Console struct {
	t   testing.TB
	Srv *httptest.Server

	mu sync.Mutex
	// Tokens are the access tokens it takes; a kyro_sk_ key gets 403
	// device_required, anything else 401.
	Tokens map[string]bool
	// Refuse, when set, answers the next handshake with this status and
	// code (and Retry-After), once.
	Refuse *Refusal
	// Script for the next ready.
	NeedSnapshot *bool
	BlobsKept    *bool
	ResumeFrom   *int64
	Limits       *remote.Limits // the ready's limits (nil: the defaults)
	AuthExpires  time.Time
	// What it holds.
	seq        int64
	items      []map[string]any
	byID       map[string]map[string]any
	state      map[string]any
	blobs      map[string][]byte
	puts       []string
	handshakes []http.Header
	hellos     []map[string]any
	waitSnap   bool
	conn       *remote.Conn
	frames     chan map[string]any
	all        []map[string]any
	noAck      bool
	failPuts   int
	bad        []string // why each frame refused as bad_frame was
}

// Refusal is a scripted handshake refusal.
type Refusal struct {
	Status     int
	Code       string
	Message    string
	RetryAfter int
	WWW        string
}

// New starts a fake console that takes the access token tok.
func New(t testing.TB, tok string) *Console {
	c := &Console{t: t, Tokens: map[string]bool{tok: true}, byID: map[string]map[string]any{}, state: map[string]any{},
		blobs: map[string][]byte{}, frames: make(chan map[string]any, 4096)}
	c.Srv = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(func() {
		c.mu.Lock()
		if c.conn != nil {
			c.conn.Abort()
		}
		c.mu.Unlock()
		c.Srv.Close()
	})
	return c
}

// Base is the console's address.
func (c *Console) Base() string { return c.Srv.URL }

func (c *Console) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == remote.Path:
		c.socket(w, r)
	case strings.HasPrefix(r.URL.Path, remote.Path+"/"+RemoteID+"/blobs/"):
		c.blob(w, r, strings.TrimPrefix(r.URL.Path, remote.Path+"/"+RemoteID+"/blobs/"))
	default:
		http.NotFound(w, r)
	}
}

func jsonError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

// auth checks the request's credential as the console does.
func (c *Console) auth(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		jsonError(w, 403, "browser_refused", "Browsers cannot open this.")
		return false
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	c.mu.Lock()
	ok := c.Tokens[tok]
	c.mu.Unlock()
	switch {
	case ok:
		return true
	case strings.HasPrefix(tok, "kyro_sk_"):
		jsonError(w, 403, "device_required", "Remote control needs the Kyro account sign-in.")
	case tok == "":
		w.Header().Set("WWW-Authenticate", "Bearer")
		jsonError(w, 401, "auth", "Sign in first.")
	default:
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		jsonError(w, 401, "auth", "The access token is not valid.")
	}
	return false
}

func (c *Console) socket(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.handshakes = append(c.handshakes, r.Header.Clone())
	ref := c.Refuse
	c.Refuse = nil
	c.mu.Unlock()
	if ref != nil {
		if ref.RetryAfter > 0 {
			w.Header().Set("Retry-After", fmt.Sprint(ref.RetryAfter))
		}
		if ref.WWW != "" {
			w.Header().Set("WWW-Authenticate", ref.WWW)
		}
		jsonError(w, ref.Status, ref.Code, ref.Message)
		return
	}
	if !c.auth(w, r) {
		return
	}
	if !strings.Contains(r.Header.Get("Sec-WebSocket-Protocol"), remote.Subprotocol) {
		jsonError(w, 400, "bad_protocol", "kyro-remote.v1 is required")
		return
	}
	if strings.Contains(r.Header.Get("Sec-WebSocket-Extensions"), "deflate") {
		jsonError(w, 400, "bad_upgrade", "no compression")
		return
	}
	conn, err := remote.Accept(w, r, remote.Subprotocol, 1<<20)
	if err != nil {
		return
	}
	c.mu.Lock()
	if c.conn != nil {
		c.conn.Close(4002, "replaced")
		c.conn.Abort()
	}
	c.conn = conn
	c.mu.Unlock()
	b, err := conn.ReadMessage()
	if err != nil {
		return
	}
	var hello map[string]any
	if json.Unmarshal(b, &hello) != nil || hello["type"] != "hello" {
		conn.Close(4400, "hello first")
		return
	}
	c.mu.Lock()
	c.hellos = append(c.hellos, hello)
	from, _ := hello["resume_from"].(float64)
	need := c.seq == 0 || int64(from) > c.seq
	if c.NeedSnapshot != nil {
		need, c.NeedSnapshot = *c.NeedSnapshot, nil
	}
	kept := c.seq > 0
	if c.BlobsKept != nil {
		kept, c.BlobsKept = *c.BlobsKept, nil
	}
	if !kept {
		c.blobs = map[string][]byte{}
	}
	resume := c.seq
	if c.ResumeFrom != nil {
		resume, c.ResumeFrom = *c.ResumeFrom, nil
		c.seq = resume
	}
	c.waitSnap = need
	exp := c.AuthExpires
	if exp.IsZero() {
		exp = time.Now().Add(time.Hour)
	}
	c.mu.Unlock()
	// The console names itself by its public address, which is not the
	// one the test reaches it at: Kyro takes only the path.
	ready := map[string]any{"type": "ready", "remote_id": RemoteID, "url": c.Srv.URL + "/remote/" + RemoteID,
		"blobs_url": PublicBase + remote.Path + "/" + RemoteID + "/blobs/", "expires_at": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
		"auth_expires_at": exp.UTC().Format(time.RFC3339), "resume_from": resume, "need_snapshot": need, "blobs_kept": kept,
		"viewers": 0, "device": "Test-PC, Linux", "limits": remote.DefaultLimits}
	c.mu.Lock()
	if c.Limits != nil {
		ready["limits"] = *c.Limits
	}
	c.mu.Unlock()
	c.write(conn, ready)
	for {
		b, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var f map[string]any
		if json.Unmarshal(b, &f) != nil {
			c.t.Errorf("a frame that is not JSON: %q", b)
			continue
		}
		c.take(conn, f)
	}
}

func (c *Console) write(conn *remote.Conn, v any) {
	b, _ := json.Marshal(v)
	conn.WriteText(b)
}

// take stores an event as the console does: in seq order, a gap asks for
// a snapshot, and every event is acked.
func (c *Console) take(conn *remote.Conn, f map[string]any) {
	c.mu.Lock()
	c.all = append(c.all, f)
	c.mu.Unlock()
	select {
	case c.frames <- f:
	default:
	}
	t, _ := f["type"].(string)
	if t == "auth" {
		tok, _ := f["token"].(string)
		c.mu.Lock()
		ok := c.Tokens[tok]
		c.mu.Unlock()
		if !ok {
			conn.Close(4403, "another device's token")
			return
		}
		c.write(conn, map[string]any{"type": "auth_ok", "auth_expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
		return
	}
	s, ok := f["seq"].(float64)
	if !ok {
		return
	}
	seq := int64(s)
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case seq <= c.seq:
		return // a repeat
	case t == "snapshot":
		c.waitSnap = false
	case c.waitSnap:
		c.seq = seq
		return // nothing is stored until the snapshot
	case seq != c.seq+1:
		c.waitSnap = true
		c.seq = seq
		c.write(conn, map[string]any{"type": "resync"})
		return
	}
	c.seq = seq
	if err := checkFrame(f); err != nil {
		// As the console: the frame is skipped (its seq counts), and Kyro
		// is told why.
		c.bad = append(c.bad, err.Error())
		c.write(conn, map[string]any{"type": "error", "code": "bad_frame", "message": err.Error(), "seq": seq})
		c.write(conn, map[string]any{"type": "ack", "seq": seq})
		return
	}
	c.apply(f)
	if t == "bye" {
		c.write(conn, map[string]any{"type": "ack", "seq": seq})
		conn.Close(1000, "Remote control ended in the terminal")
		return
	}
	if !c.noAck {
		c.write(conn, map[string]any{"type": "ack", "seq": seq})
	}
}

// BadFrames are why each frame the console refused as malformed was.
func (c *Console) BadFrames() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.bad...)
}

// checkFrame checks what the console checks of a state frame, and of a
// snapshot's state, where a mistake of Kyro's makes it refuse the frame:
// the controls (its frames.py _controls), each option's fields included.
func checkFrame(f map[string]any) error {
	st := f
	if f["type"] == "snapshot" {
		st, _ = f["state"].(map[string]any)
	} else if f["type"] != "state" {
		return nil
	}
	if v, ok := st["controls"]; ok {
		return checkControls(v)
	}
	return nil
}

// checkControls checks the controls as the console does: at most 64, each
// with a name and a type, a select's options at most 100, each with a
// value (text, a number, true or false) and its other fields of the right
// kind: label, description, group and meta text (cut to 200, 500, 100 and
// 200 characters), loaded and disabled true or false, level a whole number
// from 0 to 3.
func checkControls(v any) error {
	list, ok := v.([]any)
	if !ok || len(list) > 64 {
		return fmt.Errorf("controls: a list of at most 64")
	}
	seen := map[string]bool{}
	for i, x := range list {
		c, ok := x.(map[string]any)
		if !ok {
			return fmt.Errorf("controls[%d]: an object", i)
		}
		name, _ := c["name"].(string)
		if !remote.ValidID(name) || seen[name] {
			return fmt.Errorf("controls[%d].name: %q", i, name)
		}
		seen[name] = true
		switch c["type"] {
		case "select", "toggle", "number", "text":
		default:
			return fmt.Errorf("controls[%d].type: select, toggle, number or text", i)
		}
		if val, ok := c["value"]; ok && !scalar(val) {
			return fmt.Errorf("controls[%d].value: text, a number, true or false", i)
		}
		for k, most := range map[string]int{"label": 200, "group": 100, "help": 1000, "placeholder": 200} {
			if err := line(c, k, most); err != nil {
				return fmt.Errorf("controls[%d].%v", i, err)
			}
		}
		if c["type"] != "select" {
			continue
		}
		opts, ok := c["options"].([]any)
		if c["options"] != nil && (!ok || len(opts) > 100) {
			return fmt.Errorf("controls[%d].options: a list of at most 100", i)
		}
		for j, y := range opts {
			o, ok := y.(map[string]any)
			w := fmt.Sprintf("controls[%d].options[%d]", i, j)
			if !ok {
				return fmt.Errorf("%s: an object", w)
			}
			if val, has := o["value"]; !has || !scalar(val) || val == nil {
				return fmt.Errorf("%s.value is required: text, a number, true or false", w)
			}
			for k, most := range map[string]int{"label": 200, "description": 500, "group": 100, "meta": 200} {
				if err := line(o, k, most); err != nil {
					return fmt.Errorf("%s.%v", w, err)
				}
			}
			for _, k := range []string{"loaded", "disabled"} {
				if b, has := o[k]; has && b != nil {
					if _, ok := b.(bool); !ok {
						return fmt.Errorf("%s.%s: true or false", w, k)
					}
				}
			}
			if l, has := o["level"]; has && l != nil {
				n, ok := l.(float64)
				if !ok || n != float64(int(n)) || n < 0 || n > 3 {
					return fmt.Errorf("%s.level: a whole number from 0 to 3", w)
				}
			}
		}
	}
	return nil
}

// scalar reports a JSON value the console takes as a control's value.
func scalar(v any) bool {
	switch v.(type) {
	case nil, string, float64, bool:
		return true
	}
	return false
}

// line checks an optional text field: text, which the console cuts to
// most characters (it refuses no length).
func line(o map[string]any, k string, most int) error {
	v, has := o[k]
	if !has || v == nil || most <= 0 {
		return nil
	}
	if _, ok := v.(string); !ok {
		return fmt.Errorf("%s: text", k)
	}
	return nil
}

// apply changes the transcript as the event says. Call with mu held.
func (c *Console) apply(f map[string]any) {
	switch f["type"] {
	case "snapshot":
		c.items, c.byID = nil, map[string]map[string]any{}
		list, _ := f["items"].([]any)
		for _, x := range list {
			if it, ok := x.(map[string]any); ok {
				c.add(it)
			}
		}
		if st, ok := f["state"].(map[string]any); ok {
			for k, v := range st {
				c.state[k] = v
			}
		}
	case "item_add":
		c.add(f)
	case "item_update":
		it := c.byID[str(f["id"])]
		if it == nil {
			return
		}
		fields := it["fields"].(map[string]any)
		for k, v := range f["fields"].(map[string]any) {
			if v == nil {
				delete(fields, k)
			} else {
				fields[k] = v
			}
		}
	case "item_append":
		it := c.byID[str(f["id"])]
		if it == nil {
			return
		}
		field := str(f["field"])
		if field == "" {
			field = "text"
		}
		fields := it["fields"].(map[string]any)
		cur, _ := fields[field].(string)
		fields[field] = cur + str(f["text"])
	case "item_remove":
		c.remove(map[string]bool{str(f["id"]): true})
	case "item_truncate":
		gone, from := map[string]bool{}, false
		for _, it := range c.items {
			if it["id"] == f["id"] {
				from = true
			}
			if from && it["parent"] == nil {
				gone[str(it["id"])] = true
			}
		}
		c.remove(gone)
	case "state":
		for k, v := range f {
			if k != "type" && k != "seq" {
				c.state[k] = v
			}
		}
	}
}

func (c *Console) add(f map[string]any) {
	id := str(f["id"])
	fields, _ := f["fields"].(map[string]any)
	if fields == nil {
		fields = map[string]any{}
	}
	it := map[string]any{"id": id, "kind": f["kind"], "fields": fields}
	if p, ok := f["parent"].(string); ok && p != "" {
		it["parent"] = p
	}
	if old := c.byID[id]; old != nil {
		for k := range old {
			delete(old, k)
		}
		for k, v := range it {
			old[k] = v
		}
		return
	}
	c.items = append(c.items, it)
	c.byID[id] = it
}

func (c *Console) remove(gone map[string]bool) {
	var keep []map[string]any
	for _, it := range c.items {
		p, _ := it["parent"].(string)
		if gone[str(it["id"])] || gone[p] {
			gone[str(it["id"])] = true
			delete(c.byID, str(it["id"]))
			continue
		}
		keep = append(keep, it)
	}
	c.items = keep
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func (c *Console) blob(w http.ResponseWriter, r *http.Request, sha string) {
	if !c.auth(w, r) {
		return
	}
	switch r.Method {
	case http.MethodPut:
		if r.Header.Get("Expect") != "100-continue" {
			c.t.Errorf("a file was sent without Expect: 100-continue")
		}
		c.mu.Lock()
		busy := c.failPuts > 0
		if busy {
			c.failPuts--
		}
		c.mu.Unlock()
		if busy {
			w.Header().Set("Retry-After", "1")
			jsonError(w, 503, "busy", "The console is short of memory; try again soon.")
			return
		}
		b, _ := io.ReadAll(r.Body)
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != sha {
			jsonError(w, 400, "hash_mismatch", "not that file")
			return
		}
		c.mu.Lock()
		_, had := c.blobs[sha]
		c.blobs[sha] = b
		c.puts = append(c.puts, sha)
		c.mu.Unlock()
		status := 201
		if had {
			status = 200
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"blob": map[string]any{"blob": sha, "size": len(b)}})
	case http.MethodGet, http.MethodHead:
		c.mu.Lock()
		b, ok := c.blobs[sha]
		c.mu.Unlock()
		if !ok {
			jsonError(w, 404, "not_found", "no such file")
			return
		}
		w.Write(b)
	case http.MethodDelete:
		c.mu.Lock()
		delete(c.blobs, sha)
		c.mu.Unlock()
		w.WriteHeader(204)
	}
}

// PageUpload is a file the page uploaded: held by the console, with the
// address Kyro downloads it from.
func (c *Console) PageUpload(name, ctype string, data []byte) remote.FileRef {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	c.mu.Lock()
	c.blobs[sha] = data
	c.mu.Unlock()
	return remote.FileRef{Blob: sha, Name: name, Size: int64(len(data)), ContentType: ctype, Kind: "file",
		URL: c.Srv.URL + remote.Path + "/" + RemoteID + "/blobs/" + sha}
}

// Corrupt makes the console hold data under sha: a file that is not the
// one its reference names.
func (c *Console) Corrupt(sha string, data []byte) {
	c.mu.Lock()
	c.blobs[sha] = data
	c.mu.Unlock()
}

// Send sends a frame to Kyro (a command, resync, viewers, ...).
func (c *Console) Send(v any) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		c.t.Fatal("no connection to send on")
	}
	c.write(conn, v)
}

// Command sends a command of type typ with id and the given fields.
func (c *Console) Command(typ, id string, fields map[string]any) {
	m := map[string]any{"type": typ, "id": id, "by": "Safari on iPhone", "sent_at": time.Now().UTC().Format(time.RFC3339)}
	for k, v := range fields {
		m[k] = v
	}
	c.Send(m)
}

// CloseWith closes the connection with code and reason.
func (c *Console) CloseWith(code int, reason string) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		conn.Close(code, reason)
		conn.Abort()
	}
}

// RefuseNext answers the next handshake with r, once, as Refuse does, for a
// test that sets it while a link runs.
func (c *Console) RefuseNext(r Refusal) {
	c.mu.Lock()
	c.Refuse = &r
	c.mu.Unlock()
}

// Drop cuts the connection with no close frame.
func (c *Console) Drop() {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if conn != nil {
		conn.Abort()
	}
}

// FailFiles answers the next n uploads 503 busy, with Retry-After 1.
func (c *Console) FailFiles(n int) {
	c.mu.Lock()
	c.failPuts = n
	c.mu.Unlock()
}

// HoldAcks stops (or starts again) the console's acks.
func (c *Console) HoldAcks(on bool) {
	c.mu.Lock()
	c.noAck = on
	c.mu.Unlock()
}

// Next waits for the next frame of type typ (any type for ""), skipping
// others, and fails the test after wait.
func (c *Console) Next(typ string, wait time.Duration) map[string]any {
	c.t.Helper()
	deadline := time.After(wait)
	for {
		select {
		case f := <-c.frames:
			if typ == "" || f["type"] == typ {
				return f
			}
		case <-deadline:
			c.t.Fatalf("no %s frame within %s", typ, wait)
			return nil
		}
	}
}

// Wait waits until cond holds of the console, or fails the test.
func (c *Console) Wait(what string, wait time.Duration, cond func(c *Console) bool) {
	c.t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		ok := cond(c)
		c.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.t.Fatalf("%s: not within %s", what, wait)
}

// Item is the console's copy of item id (nil when not held). Call inside
// Wait's cond, or alone.
func (c *Console) Item(id string) map[string]any { return c.byID[id] }

// ItemNow is Item, taking the lock.
func (c *Console) ItemNow(id string) map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.byID[id]
}

// IDs are the ids of the items held, in order.
func (c *Console) IDs() []string {
	var out []string
	for _, it := range c.items {
		out = append(out, str(it["id"]))
	}
	return out
}

// IDsNow is IDs, taking the lock.
func (c *Console) IDsNow() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.IDs()
}

// State is the state part as held (inside Wait's cond).
func (c *Console) State(part string) any { return c.state[part] }

// StatePart is the state part as held.
func (c *Console) StatePart(part string) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state[part]
}

// Seq is the last seq stored.
func (c *Console) Seq() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq
}

// Puts are the files uploaded, in order.
func (c *Console) Puts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.puts...)
}

// Handshakes are the handshakes' headers, in order.
func (c *Console) Handshakes() []http.Header {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]http.Header(nil), c.handshakes...)
}

// Hellos are the hello frames, in order.
func (c *Console) Hellos() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]any(nil), c.hellos...)
}

// All is every frame received, in order.
func (c *Console) All() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]any(nil), c.all...)
}

// Blob is a file the console holds.
func (c *Console) Blob(sha string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.blobs[sha]
	return b, ok
}

// Tokens is a remote.Tokens of fixed tokens: Token gives the current one,
// Renew moves to the next; Fatal is true for Err.
type Tokens struct {
	mu     sync.Mutex
	List   []string
	at     int
	Renews int
	Err    error // Token and Renew fail with it
	Fatals bool  // and it is fatal
}

// Token is the current token.
func (t *Tokens) Token(context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Err != nil {
		return "", t.Err
	}
	return t.List[t.at], nil
}

// Renew moves to the next token.
func (t *Tokens) Renew(_ context.Context, used string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Err != nil {
		return "", t.Err
	}
	t.Renews++
	if t.at+1 < len(t.List) {
		t.at++
	}
	return t.List[t.at], nil
}

// RenewCount is how many times Renew was called.
func (t *Tokens) RenewCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Renews
}

// Fatal reports whether err is the scripted fatal one.
func (t *Tokens) Fatal(err error) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Fatals && err == t.Err
}

// Next makes the next token current (a refresh elsewhere).
func (t *Tokens) Next() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.at+1 < len(t.List) {
		t.at++
	}
}
