package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// keyCatcher keeps the key headers of each request and answers none: no
// request leaves the machine.
type keyCatcher struct {
	mu   sync.Mutex
	seen []string
}

func (k *keyCatcher) RoundTrip(r *http.Request) (*http.Response, error) {
	k.mu.Lock()
	k.seen = append(k.seen, r.URL.Host+" Authorization="+r.Header.Get("Authorization")+" x-api-key="+r.Header.Get("X-Api-Key"))
	k.mu.Unlock()
	return nil, errors.New("not sent")
}

// A server saved by an earlier version to read its key from the
// environment at a plain http address off the local network is never sent
// that key, on any call; over https, or over http on the local network, it
// is.
func TestEnvKeyNotSentInPlainTextOffTheLAN(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("KYRO_API_KEY", "kyro-env-secret")
	settings := `{"providers":[
 {"name":"console","kind":"openai","base_url":"http://203.0.113.5:8443/v1","key_env":"KYRO_API_KEY","preset":"kyro"},
 {"name":"number","kind":"openai","base_url":"http://134744072:8443/v1","key_env":"KYRO_API_KEY","preset":"kyro"},
 {"name":"lan","kind":"openai","base_url":"http://10.0.0.20:8443/v1","key_env":"KYRO_API_KEY","preset":"kyro"},
 {"name":"secure","kind":"openai","base_url":"https://kyro.example.com/v1","key_env":"KYRO_API_KEY","preset":"kyro"}],
 "model":{"provider":"console","model":"m"}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for name, sent := range map[string]bool{"console": false, "number": false, "lan": true, "secure": true} {
		p, ok := s.Provider(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		c := clientFor(p, s)
		catch := &keyCatcher{}
		c.HTTP.Transport = catch
		c.Models(context.Background())
		if len(catch.seen) == 0 {
			t.Fatalf("%s: no request made", name)
		}
		for _, r := range catch.seen {
			if strings.Contains(r, "kyro-env-secret") != sent {
				t.Errorf("%s: key sent %v, want %v: %s", name, !sent, sent, r)
			}
		}
		if st := keyState(p); strings.Contains(st, "kyro-env-secret") || strings.HasPrefix(st, "key ") != sent {
			t.Errorf("%s: /connect says %q", name, st)
		}
	}
}
