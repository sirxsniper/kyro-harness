package remote

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// pair is a client and server connection over a test server.
func pair(t *testing.T, max int64) (client, server *Conn) {
	t.Helper()
	got := make(chan *Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-WebSocket-Extensions") != "" {
			t.Errorf("handshake headers: %v", r.Header)
		}
		c, err := Accept(w, r, Subprotocol, max)
		if err != nil {
			t.Error(err)
			return
		}
		got <- c
	}))
	t.Cleanup(srv.Close)
	c, err := Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http")+Path, DialOptions{Subprotocol: Subprotocol, MaxMessage: max})
	if err != nil {
		t.Fatal(err)
	}
	s := <-got
	t.Cleanup(func() { c.Abort(); s.Abort() })
	return c, s
}

// Text goes both ways, long messages too; a ping is answered with a pong.
func TestWebSocketTextAndPing(t *testing.T) {
	c, s := pair(t, 1<<20)
	long := strings.Repeat("é", 70000)
	go c.WriteText([]byte(long))
	b, err := s.ReadMessage()
	if err != nil || string(b) != long {
		t.Fatalf("server read %d bytes, %v", len(b), err)
	}
	go s.WriteText([]byte(`{"type":"ack","seq":1}`))
	go func() {
		for {
			if _, err := s.ReadMessage(); err != nil { // answers the ping
				return
			}
		}
	}()
	b, err = c.ReadMessage()
	if err != nil || string(b) != `{"type":"ack","seq":1}` {
		t.Fatalf("client read %q, %v", b, err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Ping(2 * time.Second) }()
	go c.ReadMessage() // takes the pong
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A message in pieces is put together; a message past the limit closes
// with 1009; a close frame is answered and read as a CloseError.
func TestWebSocketPiecesLimitAndClose(t *testing.T) {
	c, s := pair(t, 64)
	// Two pieces by hand: "hel" then "lo".
	c.wmu.Lock()
	writeRaw(t, c, 0x01, []byte("hel"), false)
	writeRaw(t, c, 0x00, []byte("lo"), true)
	c.wmu.Unlock()
	b, err := s.ReadMessage()
	if err != nil || string(b) != "hello" {
		t.Fatalf("pieces: %q %v", b, err)
	}
	go c.WriteText([]byte(strings.Repeat("x", 100)))
	_, err = s.ReadMessage()
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != 1009 {
		t.Fatalf("too big: %v", err)
	}
	c2, s2 := pair(t, 1<<20)
	go s2.Close(4000, "Ended on the console")
	_, err = c2.ReadMessage()
	if !errors.As(err, &ce) || ce.Code != 4000 || ce.Reason != "Ended on the console" {
		t.Fatalf("close: %v", err)
	}
}

// writeRaw writes one masked frame.
func writeRaw(t *testing.T, c *Conn, op byte, payload []byte, fin bool) {
	head := []byte{op, 0x80 | byte(len(payload))}
	if fin {
		head[0] |= 0x80
	}
	key := []byte{1, 2, 3, 4}
	body := make([]byte, len(payload))
	for i := range payload {
		body[i] = payload[i] ^ key[i%4]
	}
	if _, err := c.rwc.Write(append(append(head, key...), body...)); err != nil {
		t.Fatal(err)
	}
}

// A server refuses a client's unmasked frame with 1002.
func TestWebSocketUnmaskedFrameIsRefused(t *testing.T) {
	c, s := pair(t, 1<<20)
	c.wmu.Lock()
	c.rwc.Write([]byte{0x81, 0x02, 'h', 'i'})
	c.wmu.Unlock()
	_, err := s.ReadMessage()
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != 1002 {
		t.Fatalf("unmasked: %v", err)
	}
}

// A refused handshake is a HandshakeError with the console's code,
// message and Retry-After.
func TestHandshakeRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		w.Write([]byte(`{"error":{"code":"busy","message":"The console is short of memory."}}`))
	}))
	defer srv.Close()
	_, err := Dial(context.Background(), srv.URL+Path, DialOptions{Subprotocol: Subprotocol})
	var he *HandshakeError
	if !errors.As(err, &he) || he.Status != 503 || he.Code != "busy" || he.RetryAfter != 30*time.Second || he.Message != "The console is short of memory." {
		t.Fatalf("refusal: %#v", err)
	}
}

// The client checks the server's accept key.
func TestHandshakeChecksTheAcceptKey(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		r := bufio.NewReader(nc)
		for {
			l, err := r.ReadString('\n')
			if err != nil || l == "\r\n" {
				break
			}
		}
		nc.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: wrong\r\nSec-WebSocket-Protocol: kyro-remote.v1\r\n\r\n"))
		time.Sleep(200 * time.Millisecond)
	}()
	_, err = Dial(context.Background(), "ws://"+ln.Addr().String()+Path, DialOptions{Subprotocol: Subprotocol})
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("a wrong accept key: %v", err)
	}
}
