package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// devtools speaks the Chrome DevTools Protocol with one browser: calls
// that wait for their answer, and the events the browser sends.
type devtools struct {
	conn *remote.Conn
	on   func(session, method string, params json.RawMessage) // must not wait on a call
	gone chan struct{}                                        // closed when the connection ends

	mu    sync.Mutex
	next  int64
	waits map[int64]chan devtoolsReply
}

type devtoolsReply struct {
	result json.RawMessage
	err    error
}

var errBrowserGone = errors.New("the browser has ended")

// devtoolsMax is the largest message read, a picture of a page above all.
const devtoolsMax = 64 << 20

func dialDevtools(ctx context.Context, addr string, on func(session, method string, params json.RawMessage)) (*devtools, error) {
	conn, err := remote.Dial(ctx, addr, remote.DialOptions{Transport: &http.Transport{Proxy: nil}, MaxMessage: devtoolsMax, Timeout: 10 * time.Second})
	if err != nil {
		return nil, errors.New("the browser did not answer on its debugging port")
	}
	d := &devtools{conn: conn, on: on, gone: make(chan struct{}), waits: map[int64]chan devtoolsReply{}}
	go d.read()
	return d, nil
}

func (d *devtools) read() {
	defer close(d.gone)
	for {
		b, err := d.conn.ReadMessage()
		if err != nil {
			return
		}
		var m struct {
			ID        int64           `json:"id"`
			SessionID string          `json:"sessionId"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
			Result    json.RawMessage `json:"result"`
			Error     *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID == 0 {
			d.on(m.SessionID, m.Method, m.Params)
			continue
		}
		d.mu.Lock()
		w := d.waits[m.ID]
		delete(d.waits, m.ID)
		d.mu.Unlock()
		if w == nil {
			continue
		}
		r := devtoolsReply{result: m.Result}
		if m.Error != nil {
			r.err = errors.New(m.Error.Message)
		}
		w <- r
	}
}

func (d *devtools) send(session, method string, params any, w chan devtoolsReply) (int64, error) {
	if params == nil {
		params = struct{}{}
	}
	d.mu.Lock()
	d.next++
	id := d.next
	if w != nil {
		d.waits[id] = w
	}
	d.mu.Unlock()
	m := map[string]any{"id": id, "method": method, "params": params}
	if session != "" {
		m["sessionId"] = session
	}
	b, err := json.Marshal(m)
	if err == nil && d.conn.WriteText(b) != nil {
		err = errBrowserGone
	}
	return id, err
}

// post sends a call without waiting for its answer.
func (d *devtools) post(session, method string, params any) { d.send(session, method, params, nil) }

// call sends a call and waits for its answer, read into out unless that is
// nil.
func (d *devtools) call(ctx context.Context, session, method string, params, out any) error {
	w := make(chan devtoolsReply, 1)
	id, err := d.send(session, method, params, w)
	if err == nil {
		select {
		case r := <-w:
			if r.err != nil || out == nil {
				return r.err
			}
			return json.Unmarshal(r.result, out)
		case <-ctx.Done():
			err = ctx.Err()
		case <-d.gone:
			err = errBrowserGone
		}
	}
	d.mu.Lock()
	delete(d.waits, id)
	d.mu.Unlock()
	return err
}
