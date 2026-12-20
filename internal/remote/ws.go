package remote

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// A WebSocket (RFC 6455) as remote control needs it: text messages of
// JSON, pings, and the close handshake. No compression and no extensions
// are offered, and no Origin header is sent, as the console asks. The
// client's handshake goes through net/http, so a proxy and the TLS
// settings of the transport it is given apply.

// The frame opcodes.
const (
	opContinue = 0x0
	opText     = 0x1
	opBinary   = 0x2
	opClose    = 0x8
	opPing     = 0x9
	opPong     = 0xa
)

// wsGUID is the key every Sec-WebSocket-Accept is made with.
const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// CloseError is the close frame the other side sent: its code and reason.
// Code 1006 stands for a connection that ended with no close frame.
type CloseError struct {
	Code   int
	Reason string
}

func (e *CloseError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("the connection closed (%d)", e.Code)
	}
	return fmt.Sprintf("the connection closed (%d): %s", e.Code, e.Reason)
}

// HandshakeError is a refused upgrade: the status and the console's error
// code and message, with its Retry-After and WWW-Authenticate.
type HandshakeError struct {
	Status          int
	Code            string
	Message         string
	RetryAfter      time.Duration
	WWWAuthenticate string
}

func (e *HandshakeError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return fmt.Sprintf("the console refused remote control: %d %s", e.Status, e.Code)
	}
	return fmt.Sprintf("the console refused remote control: %d %s", e.Status, http.StatusText(e.Status))
}

// Conn is one WebSocket connection. Reads are made by one goroutine;
// writes may come from any.
type Conn struct {
	rwc    io.ReadWriteCloser
	br     *bufio.Reader
	client bool // a client masks its frames, a server does not
	max    int64
	cancel context.CancelFunc

	wmu      sync.Mutex
	sentEnd  bool // a close frame went out
	closeMu  sync.Once
	pongMu   sync.Mutex
	pongWait chan struct{}
}

// DialOptions are a Dial's headers, subprotocol, transport and the largest
// message it reads.
type DialOptions struct {
	Header      http.Header
	Subprotocol string
	Transport   http.RoundTripper
	MaxMessage  int64
	Timeout     time.Duration // for the handshake (default 20 s)
}

// Dial opens a WebSocket to addr (ws, wss, http or https). A refusal
// before the upgrade is a *HandshakeError.
func Dial(ctx context.Context, addr string, o DialOptions) (*Conn, error) {
	u, err := url.Parse(addr)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	case "http", "https":
	default:
		return nil, fmt.Errorf("not a WebSocket address: %s", addr)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(nonce[:])
	// The connection outlives the handshake: its context is cancelled only
	// when it closes (a cancel after the switch could close it).
	cctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	for k, v := range o.Header {
		req.Header[k] = append([]string(nil), v...)
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", key)
	if o.Subprotocol != "" {
		req.Header.Set("Sec-WebSocket-Protocol", o.Subprotocol)
	}
	req.Header.Del("Origin")
	tr := o.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	type answer struct {
		resp *http.Response
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		resp, err := client.Do(req)
		got <- answer{resp, err}
	}()
	var a answer
	select {
	case a = <-got:
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	case <-time.After(timeout):
		cancel()
		return nil, errors.New("the console did not answer the connection in time")
	}
	if a.err != nil {
		cancel()
		return nil, a.err
	}
	resp := a.resp
	if resp.StatusCode != http.StatusSwitchingProtocols {
		defer cancel()
		defer resp.Body.Close()
		return nil, handshakeError(resp)
	}
	fail := func(why string) (*Conn, error) {
		resp.Body.Close()
		cancel()
		return nil, &HandshakeError{Status: resp.StatusCode, Message: why}
	}
	if !strings.EqualFold(resp.Header.Get("Upgrade"), "websocket") {
		return fail("the console's answer is not a WebSocket upgrade")
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		return fail("the console's WebSocket answer does not match the key sent")
	}
	if o.Subprotocol != "" && resp.Header.Get("Sec-WebSocket-Protocol") != o.Subprotocol {
		return fail("the console did not take the " + o.Subprotocol + " protocol")
	}
	rwc, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		return fail("the connection cannot be used as a WebSocket")
	}
	max := o.MaxMessage
	if max <= 0 {
		max = 4 << 20
	}
	return &Conn{rwc: rwc, br: bufio.NewReaderSize(rwc, 32<<10), client: true, max: max, cancel: cancel}, nil
}

// handshakeError reads a refused upgrade's answer.
func handshakeError(resp *http.Response) *HandshakeError {
	e := &HandshakeError{Status: resp.StatusCode, WWWAuthenticate: resp.Header.Get("WWW-Authenticate")}
	if s := resp.Header.Get("Retry-After"); s != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n >= 0 {
			e.RetryAfter = time.Duration(n) * time.Second
		}
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &body) == nil {
		e.Code, e.Message = body.Error.Code, Clean(body.Error.Message)
	}
	return e
}

// acceptKey is the Sec-WebSocket-Accept for key.
func acceptKey(key string) string {
	h := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

// Accept takes a WebSocket upgrade on the server side (the fake console of
// the tests): it checks the request, answers 101 with protocol, and hands
// over the connection.
func Accept(w http.ResponseWriter, r *http.Request, protocol string, max int64) (*Conn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "not a WebSocket upgrade", http.StatusUpgradeRequired)
		return nil, errors.New("not a WebSocket upgrade")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) != 16 {
		http.Error(w, "bad key", http.StatusBadRequest)
		return nil, errors.New("bad Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("the server cannot hand over the connection")
	}
	nc, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	head := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + acceptKey(key) + "\r\n"
	if protocol != "" {
		head += "Sec-WebSocket-Protocol: " + protocol + "\r\n"
	}
	if _, err := brw.WriteString(head + "\r\n"); err != nil {
		nc.Close()
		return nil, err
	}
	if err := brw.Flush(); err != nil {
		nc.Close()
		return nil, err
	}
	if max <= 0 {
		max = 4 << 20
	}
	return &Conn{rwc: nc, br: brw.Reader, max: max}, nil
}

// ReadMessage reads the next text message, answering pings and noting
// pongs on the way. A close frame from the other side is answered and
// returned as a *CloseError; a connection that ended without one is a
// *CloseError with code 1006.
func (c *Conn) ReadMessage() ([]byte, error) {
	var msg []byte
	started := false
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case opPing:
			c.write(opPong, payload)
			continue
		case opPong:
			c.pongMu.Lock()
			if c.pongWait != nil {
				close(c.pongWait)
				c.pongWait = nil
			}
			c.pongMu.Unlock()
			continue
		case opClose:
			code, reason := 1005, ""
			if len(payload) >= 2 {
				code = int(binary.BigEndian.Uint16(payload))
				reason = string(payload[2:])
			}
			c.wmu.Lock()
			sent := c.sentEnd
			c.wmu.Unlock()
			if !sent {
				c.writeClose(code, "")
			}
			c.Abort()
			return nil, &CloseError{Code: code, Reason: reason}
		case opText, opBinary:
			if started {
				c.fail(1002, "a new message began before the last ended")
				return nil, &CloseError{Code: 1002, Reason: "protocol error"}
			}
			if op == opBinary {
				c.fail(1003, "binary messages are not taken")
				return nil, &CloseError{Code: 1003, Reason: "binary message"}
			}
			started = true
			msg = append(msg[:0], payload...)
		case opContinue:
			if !started {
				c.fail(1002, "a continuation with no message")
				return nil, &CloseError{Code: 1002, Reason: "protocol error"}
			}
			msg = append(msg, payload...)
		default:
			c.fail(1002, "unknown opcode")
			return nil, &CloseError{Code: 1002, Reason: "protocol error"}
		}
		if int64(len(msg)) > c.max {
			c.fail(1009, "message too big")
			return nil, &CloseError{Code: 1009, Reason: "message too big"}
		}
		if fin {
			if !utf8.Valid(msg) {
				c.fail(1007, "text that is not UTF-8")
				return nil, &CloseError{Code: 1007, Reason: "not UTF-8"}
			}
			return msg, nil
		}
	}
}

// readFrame reads one frame, unmasked.
func (c *Conn) readFrame() (fin bool, op byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(c.br, h[:]); err != nil {
		return false, 0, nil, dropped(err)
	}
	fin, op = h[0]&0x80 != 0, h[0]&0x0f
	if h[0]&0x70 != 0 {
		c.fail(1002, "reserved bits set")
		return false, 0, nil, &CloseError{Code: 1002, Reason: "protocol error"}
	}
	masked := h[1]&0x80 != 0
	n := int64(h[1] & 0x7f)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return false, 0, nil, dropped(err)
		}
		n = int64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return false, 0, nil, dropped(err)
		}
		n = int64(binary.BigEndian.Uint64(b[:]) & (1<<63 - 1))
	}
	if op >= opClose && (n > 125 || !fin) {
		c.fail(1002, "a control frame too long or in pieces")
		return false, 0, nil, &CloseError{Code: 1002, Reason: "protocol error"}
	}
	if n > c.max {
		c.fail(1009, "message too big")
		return false, 0, nil, &CloseError{Code: 1009, Reason: "message too big"}
	}
	var key [4]byte
	if masked && c.client {
		c.fail(1002, "a server's frame must not be masked")
		return false, 0, nil, &CloseError{Code: 1002, Reason: "protocol error"}
	}
	if masked {
		if _, err = io.ReadFull(c.br, key[:]); err != nil {
			return false, 0, nil, dropped(err)
		}
	} else if !c.client {
		c.fail(1002, "a client's frame must be masked")
		return false, 0, nil, &CloseError{Code: 1002, Reason: "protocol error"}
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(c.br, payload); err != nil {
		return false, 0, nil, dropped(err)
	}
	if masked {
		for i := range payload {
			payload[i] ^= key[i%4]
		}
	}
	return fin, op, payload, nil
}

// dropped is a read that failed: the connection ended with no close frame.
func dropped(err error) error {
	var ce *CloseError
	if errors.As(err, &ce) {
		return err
	}
	return &CloseError{Code: 1006, Reason: err.Error()}
}

// WriteText sends one text message.
func (c *Conn) WriteText(b []byte) error { return c.write(opText, b) }

// Ping sends a ping and waits up to wait for its pong.
func (c *Conn) Ping(wait time.Duration) error {
	ch := make(chan struct{})
	c.pongMu.Lock()
	c.pongWait = ch
	c.pongMu.Unlock()
	if err := c.write(opPing, []byte("kyro")); err != nil {
		return err
	}
	select {
	case <-ch:
		return nil
	case <-time.After(wait):
		return errors.New("no pong in time")
	}
}

// Close sends a close frame with code and reason; the reading side sees
// the other side's answer.
func (c *Conn) Close(code int, reason string) error { return c.writeClose(code, reason) }

func (c *Conn) writeClose(code int, reason string) error {
	if len(reason) > 120 {
		reason = reason[:120]
	}
	b := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(b, uint16(code))
	copy(b[2:], reason)
	err := c.write(opClose, b)
	c.wmu.Lock()
	c.sentEnd = true
	c.wmu.Unlock()
	return err
}

// fail closes the connection for a protocol error of the other side.
func (c *Conn) fail(code int, reason string) {
	c.writeClose(code, reason)
	c.Abort()
}

// Abort closes the connection at once, without a close frame.
func (c *Conn) Abort() {
	c.closeMu.Do(func() {
		c.rwc.Close()
		if c.cancel != nil {
			c.cancel()
		}
	})
}

// write sends one frame, masked by a client.
func (c *Conn) write(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.sentEnd {
		return errors.New("the connection is closing")
	}
	n := len(payload)
	head := make([]byte, 0, 14)
	head = append(head, 0x80|op)
	mask := byte(0)
	if c.client {
		mask = 0x80
	}
	switch {
	case n < 126:
		head = append(head, mask|byte(n))
	case n <= 0xffff:
		head = append(head, mask|126, byte(n>>8), byte(n))
	default:
		head = append(head, mask|127)
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	body := payload
	if c.client {
		var key [4]byte
		rand.Read(key[:])
		head = append(head, key[:]...)
		body = make([]byte, n)
		for i := range payload {
			body[i] = payload[i] ^ key[i%4]
		}
	}
	if _, err := c.rwc.Write(append(head, body...)); err != nil {
		return err
	}
	return nil
}
