package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// cloudflarePage is the kind of page a proxy or a tunnel answers with when
// the server behind it fails.
const cloudflarePage = `<!DOCTYPE html>
<!--[if lt IE 7]> <html class="no-js ie6 oldie" lang="en-US"> <![endif]-->
<html lang="en-US">
<head><title>example.org | 502: Bad gateway</title><style>body{margin:0}</style></head>
<body><div id="cf-wrapper"><h1>Bad gateway</h1><p>Error code 502</p></div></body>
</html>`

// An error page from a proxy or a tunnel is one plain line with the host,
// by its code; a short JSON or plain-text body is said as it is.
func TestGatewayPagesAreOnePlainLine(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		ctype  string
		want   string
	}{
		{502, cloudflarePage, "text/html; charset=UTF-8", "HTTP 502 from kyro.example.org: the server behind it gave a bad answer"},
		{503, "<html><body><h1>503 Service Unavailable</h1></body></html>", "", "HTTP 503 from kyro.example.org: the server is unavailable"},
		{504, "<html><body>Gateway Time-out</body></html>", "text/html", "HTTP 504 from kyro.example.org: the server behind it did not answer in time"},
		{520, cloudflarePage, "text/html", "HTTP 520 from kyro.example.org: the connection to the server behind it failed"},
		{524, cloudflarePage, "text/html", "HTTP 524 from kyro.example.org: the connection to the server behind it failed"},
		{530, cloudflarePage, "text/html", "HTTP 530 from kyro.example.org: the tunnel to the server is down"},
		{502, `{"error": {"message": "upstream model crashed"}}`, "application/json", "HTTP 502: upstream model crashed"},
		{503, "model loading, try again shortly", "text/plain", "HTTP 503: model loading, try again shortly"},
		{500, cloudflarePage, "text/html", ""}, // not a proxy's code: as before
	} {
		e := &APIError{Status: c.status, Body: c.body, Header: http.Header{"Content-Type": {c.ctype}}, Host: "kyro.example.org"}
		got := e.Error()
		if c.want == "" {
			if !strings.HasPrefix(got, "HTTP 500: <!DOCTYPE html>") {
				t.Errorf("500: %q", got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%d %q: %q", c.status, c.ctype, got)
		}
		// The retry notice names the host before the cause, so the cause
		// leaves it out.
		if cause := strings.Replace(c.want, " from kyro.example.org", "", 1); strings.Contains(c.ctype, "html") && Cause(e) != cause {
			t.Errorf("%d: the retry notice says %q", c.status, Cause(e))
		}
	}
}

// From a real request: the host is the server's, as its address names it.
func TestGatewayPageFromTheServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.Header().Set("x-should-retry", "false")
		w.WriteHeader(530)
		w.Write([]byte(cloudflarePage))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	_, err := New(srv.URL+"/v1", "").Stream(context.Background(), Request{Model: "m"}, nil)
	var ae *APIError
	if !errors.As(err, &ae) || err.Error() != "HTTP 530 from "+host+": the tunnel to the server is down" || strings.Contains(err.Error(), "<") {
		t.Fatalf("%v", err)
	}
	_, err = New(srv.URL+"/v1", "").Models(context.Background())
	if err == nil || err.Error() != "HTTP 530 from "+host+": the tunnel to the server is down" {
		t.Fatalf("models: %v", err)
	}
	_, err = New(srv.URL+"/v1", "").Ping(context.Background())
	if err == nil || err.Error() != "HTTP 530 from "+host+": the tunnel to the server is down" {
		t.Fatalf("ping: %v", err)
	}
}

// Ping keeps a short plain answer as it is.
func TestPingKeepsAPlainAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"Invalid API key"}}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL+"/v1", "").Ping(context.Background())
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 401 || !strings.Contains(err.Error(), "Invalid API key") {
		t.Fatalf("%v", err)
	}
}

// The retry notice says "<host> answered <cause>": a proxy's error page,
// tried again, names the host once.
func TestGatewayPageRetryNamesTheHostOnce(t *testing.T) {
	quickWaits(t)
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			w.WriteHeader(502)
			w.Write([]byte(cloudflarePage))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, 1, "Hello.")
		end(w, 2)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	got, on := recordRetries()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", OnRetry: on}, nil)
	if err != nil || res.Content != "Hello." || len(*got) != 1 {
		t.Fatalf("%+v %v retries=%+v", res, err, *got)
	}
	r := (*got)[0]
	if r.Host != host || r.Status != 502 || r.Cause != "HTTP 502: the server behind it gave a bad answer" {
		t.Fatalf("%+v", r)
	}
}
