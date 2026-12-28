package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A request goes through as it came, its answer streams back, and the
// file has the request's body and the usage the stream ended with.
func TestRecordsRequestAndUsage(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", "got "+string(b[:10]))
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":5,\"prompt_tokens_details\":{\"cached_tokens\":900}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()
	target, _ := url.Parse(up.URL + "/v1")
	path := filepath.Join(t.TempDir(), "out.jsonl")
	f, _ := os.Create(path)
	srv := httptest.NewServer(proxyHandler(target, &recorder{f: f}))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/chat/completions", "application/json", strings.NewReader(`{"messages":[{"role":"system","content":"start"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	f.Close()
	if !strings.Contains(string(body), `got {\"messages`) {
		t.Fatalf("the answer: %s", body)
	}
	b, _ := os.ReadFile(path)
	var rec record
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if rec.Path != "/v1/chat/completions" || rec.Status != 200 || !strings.Contains(string(rec.Request), `"content":"start"`) || !strings.Contains(string(rec.Usage), `"cached_tokens":900`) {
		t.Fatalf("recorded: %s", b)
	}
}

func TestNeverAReservedPort(t *testing.T) {
	for i := 0; i < 20; i++ {
		l, err := listen(0)
		if err != nil {
			t.Fatal(err)
		}
		p := l.Addr().String()
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		if reserved[port] || !strings.HasPrefix(p, "127.0.0.1:") {
			t.Fatalf("listened on %s", p)
		}
	}
	if _, err := listen(8080); err == nil {
		t.Fatal("8080 is kept for other work")
	}
	if u := usageOf([]byte(`{"usage":{"prompt_tokens":3}}`)); string(u) != `{"prompt_tokens":3}` {
		t.Fatalf("a JSON answer's usage: %s", u)
	}
	if u := usageOf([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":7}}\n")); !strings.Contains(string(u), "output_tokens") {
		t.Fatalf("an Anthropic stream's usage: %s", u)
	}
}
