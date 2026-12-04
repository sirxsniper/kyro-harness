package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Connecting to a Kyro console reads whose key it is (GET /v1/me), and so
// does every new connection: a member's agents run one at a time, the
// owner's as many as the card's chats.
func TestConnectingReadsTheAccountsRole(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	var role atomic.Value
	role.Store("member")
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"m","object":"model","loaded":true,"context_length":1048576,"parallel":{"chats":4,"context_per_chat":1048576,"pool":{"shared":false}}}]}`)
		case "/v1/me":
			asked.Add(1)
			fmt.Fprintf(w, `{"object":"account","account":{"id":7,"plan":{"role":%q}}}`, role.Load())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &config.Settings{Providers: []config.Provider{{Name: "console", Kind: provider.KindOpenAI, BaseURL: srv.URL + "/v1"}}}
	m, err := connectModel(s, config.ModelRef{Provider: "console", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := m.Client.Limit("m"); m.Client.Role() != provider.RoleMember || n != 1 || asked.Load() != 1 {
		t.Fatalf("connected as %q, %d at once, /me read %d times", m.Client.Role(), n, asked.Load())
	}
	role.Store("owner")
	again, err := connectModel(s, config.ModelRef{Provider: "console", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := again.Client.Limit("m"); again.Client.Role() != provider.RoleOwner || n != 4 || asked.Load() != 2 {
		t.Fatalf("connected again as %q, %d at once", again.Client.Role(), n)
	}
}
