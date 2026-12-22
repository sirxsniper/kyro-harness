package ext

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth/mcpauthtest"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func memoryKeys(t *testing.T) *mcpauthtest.Keys {
	k, old := &mcpauthtest.Keys{}, mcpauth.Keys
	mcpauth.Keys = mcpauth.KeyStore{Get: k.Get, Set: k.Set, Delete: k.Delete}
	t.Cleanup(func() { mcpauth.Keys = old })
	return k
}

func only(t *testing.T, m *MCP) ServerStatus {
	t.Helper()
	list := m.Status()
	if len(list) != 1 {
		t.Fatalf("%d servers", len(list))
	}
	return list[0]
}

// A server that wants a sign-in says so, connects once there is one, and
// says it again when the sign-in ends while Kyro runs.
func TestMCPServerWithSignIn(t *testing.T) {
	keys, f := memoryKeys(t), mcpauthtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m := NewMCP(t.TempDir(), "")
	defer m.Close()
	cfg := config.MCPServer{URL: f.URL}
	m.Start(map[string]config.MCPServer{"docs": cfg}, "user")
	m.Wait(ctx)
	st := only(t, m)
	if st.State != StateFailed || !st.NeedsSignIn || st.SignedIn || !strings.Contains(st.Err, "it needs you to sign in: kyro mcp login docs") {
		t.Fatalf("before the sign-in: %+v", st)
	}

	at, err := m.SignInServer("docs")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := mcpauth.Begin(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	f.Browse(flow.AuthURL)
	if err := flow.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Reconnect("docs"); err != nil {
		t.Fatal(err)
	}
	ts := m.Wait(ctx)
	if st = only(t, m); st.State != StateConnected || !st.SignedIn || st.NeedsSignIn || len(ts) != 1 {
		t.Fatalf("after the sign-in: %+v, %d tools", st, len(ts))
	}
	if r := ts[0].Run(ctx, &tools.Env{}, nil); r.IsError || r.Content != "found it" {
		t.Fatalf("the tool: %+v", r)
	}

	f.End(true)
	r := ts[0].Run(ctx, &tools.Env{}, nil)
	if !r.IsError || !strings.Contains(r.Content, "your sign-in to it has ended, sign in again: kyro mcp login docs") {
		t.Fatalf("the tool once the sign-in ended: %+v", r)
	}
	if st = only(t, m); !st.NeedsSignIn {
		t.Errorf("/mcp does not know: %+v", st)
	}
	if left := keys.Names(); len(left) != 0 {
		t.Errorf("an ended sign-in is still kept: %v", left)
	}
}

func TestSignInServer(t *testing.T) {
	t.Setenv("KYRO_TEST_UNSET", "")
	for name, c := range map[string]struct {
		cfg  config.MCPServer
		want string // "" = it can have a sign-in
	}{
		"address":  {config.MCPServer{URL: "https://mcp.example.com/mcp", ClientID: "kyro"}, ""},
		"command":  {config.MCPServer{Command: "npx"}, "is a command on this computer"},
		"own key":  {config.MCPServer{URL: "https://mcp.example.com/mcp", Headers: map[string]string{"authorization": "Bearer x"}}, "sends an Authorization header"},
		"variable": {config.MCPServer{URL: "https://${KYRO_TEST_UNSET}/mcp"}, "needs KYRO_TEST_UNSET set"},
	} {
		s, err := SignInServer("docs", c.cfg)
		if c.want == "" {
			if err != nil || s.Name != "docs" || s.URL != c.cfg.URL || s.ClientID != "kyro" {
				t.Errorf("%s: %+v, %v", name, s, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var none *MCP
	if _, err := none.SignInServer("docs"); err == nil {
		t.Error("a session without extensions")
	}
}

// Taking a server out forgets its sign-in, and leaves one made for another
// address under the same name.
func TestForgetSignIn(t *testing.T) {
	keys, f := memoryKeys(t), mcpauthtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := config.MCPServer{URL: f.URL}
	at, _ := SignInServer("docs", cfg)
	flow, err := mcpauth.Begin(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	f.Browse(flow.AuthURL)
	if err := flow.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	for _, other := range []config.MCPServer{{Command: "npx"}, {URL: "https://mcp.example.com/mcp"}} {
		if had, err := ForgetSignIn("docs", other); had || err != nil || len(keys.Names()) == 0 {
			t.Fatalf("%+v took it: %v, %v", other, had, err)
		}
	}
	if had, err := ForgetSignIn("docs", cfg); !had || err != nil || len(keys.Names()) != 0 {
		t.Fatalf("forgot %v, %v, left %v", had, err, keys.Names())
	}
}
