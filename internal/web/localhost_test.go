package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Hosts on this machine or the local network are known by name or
// address, or by what their name looks up to; a name that cannot be
// looked up is taken as public.
func TestLocalHost(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "intranet.example.com":
			return []net.IPAddr{{IP: net.ParseIP("10.1.2.3")}, {IP: net.ParseIP("fd00::5")}}, nil
		case "mixed.example.com":
			return []net.IPAddr{{IP: net.ParseIP("10.1.2.3")}, {IP: net.ParseIP("93.184.216.34")}}, nil
		case "public.example.com":
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		}
		return nil, errors.New("no such host")
	}
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST.": true, "app.localhost": true,
		"127.0.0.1": true, "::1": true, "10.0.0.5": true, "192.168.80.20": true, "172.16.4.4": true,
		"169.254.1.1": true, "fe80::1%eth0": true, "0.0.0.0": true, "fd12::1": true,
		"nas": true, "printer.local": true, "build.internal": true, "pi.lan": true, "router.home.arpa": true,
		"intranet.example.com": true,
		"mixed.example.com":    false, "public.example.com": false, "unknown.example.com": false,
		"8.8.8.8": false, "2001:4860:4860::8888": false, "": false,
		"100.64.0.1": true, "100.101.102.103": true, "100.127.255.254": true, // Tailscale (CGNAT)
		"100.63.255.255": false, "100.128.0.1": false, "::ffff:100.100.1.1": true,
	} {
		if got := localHost(context.Background(), host, lookup); got != want {
			t.Errorf("%q: local %v, want %v", host, got, want)
		}
	}
}

// A page on this machine is read directly: the search service never sees
// its address.
func TestLocalPagesNeverReachExa(t *testing.T) {
	web := site(t)
	f := &fakeExa{fetchText: "# from Exa\n\nnot this"}
	exa := httptest.NewServer(f)
	t.Cleanup(exa.Close)
	c := New(Options{ExaURL: exa.URL})
	port := web.URL[strings.LastIndex(web.URL, ":")+1:]
	for _, u := range []string{web.URL + "/plain?token=s3cret", "http://localhost:" + port + "/plain"} {
		text, src, err := c.Fetch(tctx(t), u, 0)
		if err != nil || src != "direct" || text != "plain\n  text" {
			t.Fatalf("%s: %q %s %v", u, text, src, err)
		}
	}
	if n := f.postCount(); n != 0 {
		t.Fatalf("Exa was asked %d times", n)
	}
}

// A page that answers with an error status gives its text with the
// error, so the cause it names is not lost.
func TestErrorPagesKeepTheirText(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":"nil pointer in handler"}`)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprint(w, `<html><body><h1>Bad gateway</h1><p>upstream timed out</p></body></html>`)
	})
	mux.HandleFunc("/img", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte{0x89, 'P', 'N', 'G'})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := New(Options{ExaURL: "http://127.0.0.1:1"})
	for path, want := range map[string][2]string{
		"/api":  {"HTTP 500 Internal Server Error", `{"error":"nil pointer in handler"}`},
		"/html": {"HTTP 502 Bad Gateway", "upstream timed out"},
		"/img":  {"HTTP 404 Not Found", ""},
	} {
		_, _, err := c.Fetch(tctx(t), srv.URL+path, 0)
		var se *StatusError
		if !errors.As(err, &se) || se.PageStatus() != want[0] || !strings.Contains(se.PageBody(), want[1]) || want[1] == "" && se.PageBody() != "" {
			t.Fatalf("%s: %v %+v", path, err, se)
		}
		if !strings.Contains(err.Error(), want[0][5:8]) {
			t.Fatalf("%s: the error names the status: %v", path, err)
		}
	}
}
