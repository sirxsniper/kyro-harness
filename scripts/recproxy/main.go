// Command recproxy is a recording reverse proxy for live tests: Kyro talks
// to it as to its model server, and it forwards every request to -to and
// writes each request's body with the usage the answer reported (prompt,
// cached and completion tokens) to a JSON-lines file, so a test can check
// what the prompt start was, byte for byte, and what the server kept of it.
//
// It listens on 127.0.0.1 only, on a free port, never on one this PC
// keeps for other work (8080, 8090-8092, 8888, 18080: the dynamic range
// starts at 1024 here, so a free port can be one of them), and prints
// "recproxy listening on http://127.0.0.1:PORT" when it is ready.
//
//	go run ./scripts/recproxy -to http://127.0.0.1:PORT/v1 -out requests.jsonl
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"
)

// reserved are the ports the proxy never listens on.
var reserved = map[int]bool{8080: true, 8090: true, 8091: true, 8092: true, 8888: true, 18080: true}

// listen is a listener on 127.0.0.1 on a free port that is not reserved
// (port 0), or on port.
func listen(port int) (net.Listener, error) {
	if port != 0 {
		if reserved[port] {
			return nil, fmt.Errorf("port %d is kept for other work on this PC", port)
		}
		return net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	}
	for i := 0; i < 50; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		if !reserved[l.Addr().(*net.TCPAddr).Port] {
			return l, nil
		}
		l.Close()
	}
	return nil, fmt.Errorf("no free port that is not reserved")
}

// record is one line of the output file.
type record struct {
	T        time.Time       `json:"t"`
	Method   string          `json:"method"`
	Path     string          `json:"path"`
	Status   int             `json:"status"`
	Request  json.RawMessage `json:"request,omitempty"`
	Raw      string          `json:"raw,omitempty"` // a body that is not JSON
	Usage    json.RawMessage `json:"usage,omitempty"`
	Duration float64         `json:"seconds"`
}

// recorder writes records, one a line.
type recorder struct {
	mu sync.Mutex
	f  *os.File
}

func (r *recorder) write(rec record) {
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.f.Write(append(b, '\n'))
}

// usageOf is the last "usage" object an answer holds: a JSON body's, or a
// stream's last data line that has one.
func usageOf(body []byte) json.RawMessage {
	var whole struct {
		Usage json.RawMessage `json:"usage"`
	}
	if json.Unmarshal(body, &whole) == nil && len(whole.Usage) > 0 && string(whole.Usage) != "null" {
		return whole.Usage
	}
	var last json.RawMessage
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(line), []byte("data:")))
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var chunk struct {
			Usage   json.RawMessage `json:"usage"`
			Message struct {
				Usage json.RawMessage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &chunk) != nil {
			continue
		}
		if len(chunk.Usage) > 0 && string(chunk.Usage) != "null" {
			last = chunk.Usage
		} else if len(chunk.Message.Usage) > 0 && string(chunk.Message.Usage) != "null" {
			last = chunk.Message.Usage
		}
	}
	return last
}

// teeBody passes an answer on as it comes and keeps a copy, for its usage
// once it is whole.
type teeBody struct {
	io.ReadCloser
	buf  bytes.Buffer
	done func([]byte)
	once sync.Once
}

func (t *teeBody) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	t.buf.Write(p[:n])
	if err == io.EOF {
		t.once.Do(func() { t.done(t.buf.Bytes()) })
	}
	return n, err
}

func (t *teeBody) Close() error {
	t.once.Do(func() { t.done(t.buf.Bytes()) })
	return t.ReadCloser.Close()
}

type (
	startKey struct{}
	timeKey  struct{}
)

// contextWith is a request's context with its body and when it came.
func contextWith(r *http.Request, body []byte) context.Context {
	ctx := context.WithValue(r.Context(), startKey{}, &body)
	return context.WithValue(ctx, timeKey{}, time.Now())
}

// proxyHandler forwards to target and records each request in rec.
func proxyHandler(target *url.URL, rec *recorder) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1 // a stream goes on as it comes
	proxy.ModifyResponse = func(resp *http.Response) error {
		req := resp.Request
		body, _ := req.Context().Value(startKey{}).(*[]byte)
		started, _ := req.Context().Value(timeKey{}).(time.Time)
		r := record{T: started, Method: req.Method, Path: req.URL.Path, Status: resp.StatusCode}
		if body != nil {
			if json.Valid(*body) {
				r.Request = json.RawMessage(*body)
			} else if len(*body) > 0 {
				r.Raw = string(*body)
			}
		}
		resp.Body = &teeBody{ReadCloser: resp.Body, done: func(b []byte) {
			r.Usage = usageOf(b)
			r.Duration = time.Since(started).Seconds()
			rec.write(r)
		}}
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		r.ContentLength = int64(len(b))
		proxy.ServeHTTP(w, r.WithContext(contextWith(r, b)))
	})
}

func main() {
	to := flag.String("to", "", "the model server to forward to (http://host:port[/path])")
	out := flag.String("out", "recproxy.jsonl", "the file each request is written to, one JSON line each")
	port := flag.Int("port", 0, "the port to listen on (0: a free one that is not reserved)")
	flag.Parse()
	target, err := url.Parse(*to)
	if err != nil || target.Scheme == "" || target.Host == "" {
		log.Fatalf("give -to: the model server's address, as http://127.0.0.1:PORT/v1")
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	rec := &recorder{f: f}
	l, err := listen(*port)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("recproxy listening on http://%s, forwarding to %s, writing %s\n", l.Addr(), target, *out)
	log.Fatal(http.Serve(l, proxyHandler(target, rec)))
}
