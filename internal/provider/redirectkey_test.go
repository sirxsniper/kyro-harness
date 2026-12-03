package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// A server that redirects to another host never hands it the key, on either
// kind of server: Go drops Authorization there, and Kyro drops x-api-key
// too. A redirect on the same host keeps the key, so it still works.
func TestRedirectKeepsTheKeyHome(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, "other "+r.Header.Get("x-api-key")+"|"+r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[{"id":"m1","object":"model"}],"has_more":false}`)
	}))
	defer other.Close()
	// The same server reached by another name is another host to the client.
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/moved/"):
			if strings.HasSuffix(r.URL.Path, "/models") { // not llama.cpp's /props, asked without a key
				mu.Lock()
				seen = append(seen, "home "+r.Header.Get("x-api-key")+"|"+r.Header.Get("Authorization"))
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"list","data":[{"id":"m1","object":"model"}],"has_more":false}`)
		case strings.HasPrefix(r.URL.Path, "/stay/"):
			http.Redirect(w, r, "/moved"+r.URL.Path, http.StatusTemporaryRedirect)
		default:
			http.Redirect(w, r, elsewhere+r.URL.Path, http.StatusTemporaryRedirect)
		}
	}))
	defer home.Close()
	take := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := seen
		seen = nil
		return out
	}
	for _, kind := range []string{KindAnthropic, KindOpenAI} {
		NewKind(kind, home.URL+"/v1", "sk-secret-key").Models(context.Background())
		got := take()
		if len(got) == 0 {
			t.Fatalf("%s: the redirect was not followed", kind)
		}
		for _, g := range got {
			if strings.Contains(g, "sk-secret-key") {
				t.Errorf("%s: the key went to another host: %s", kind, g)
			}
		}
	}
	NewKind(KindOpenAI, home.URL+"/stay/v1", "sk-secret-key").Models(context.Background())
	if got := take(); len(got) != 1 || got[0] != "home sk-secret-key|Bearer sk-secret-key" {
		t.Errorf("a redirect on the same host lost the key: %v", got)
	}
}

// An error line cut to its length never splits a character: it stays valid
// UTF-8, on Anthropic and on an OpenAI-compatible server.
func TestErrorLineCutsWholeCharacters(t *testing.T) {
	msg := strings.Repeat("a", 299) + "éé tail"
	f := newAntFake(t, antSSE())
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		antErrorReply(400, "invalid_request_error", msg, nil)(w)
	})
	_, err := NewKind(KindAnthropic, f.srv.URL+"/v1", "sk-ant-test").Models(context.Background())
	var ae *APIError
	if !errors.As(err, &ae) {
		t.Fatalf("not an API error: %v", err)
	}
	want := "HTTP 400: " + strings.Repeat("a", 299) + "é…"
	if line := err.Error(); !utf8.ValidString(line) || line != want {
		t.Errorf("Anthropic line %q", line)
	}
	if c := Cause(err); !utf8.ValidString(c) {
		t.Errorf("cause %q", c)
	}
	oe := &APIError{Status: 400, Body: `{"error":{"message":"` + msg + `"}}`}
	if line := oe.Error(); !utf8.ValidString(line) || line != want {
		t.Errorf("OpenAI-compatible line %q", line)
	}
}
