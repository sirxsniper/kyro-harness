package ext

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/mcp"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
)

// authServer is a server at an address with every ${NAME} filled in.
func authServer(name string, cfg config.MCPServer) mcpauth.Server {
	s := mcpauth.Server{Name: name, URL: expand(cfg.URL), ClientID: strings.TrimSpace(expand(cfg.ClientID)), Headers: map[string]string{}}
	for k, v := range cfg.Headers {
		s.Headers[k] = expand(v)
	}
	return s
}

// ownKey reports a server whose settings send a key of their own, in the
// header a sign-in would use.
func ownKey(cfg config.MCPServer) bool {
	for k := range cfg.Headers {
		if strings.EqualFold(k, "authorization") {
			return true
		}
	}
	return false
}

// SignInServer is a server as a sign-in needs it; the error says why it can
// have none.
func SignInServer(name string, cfg config.MCPServer) (mcpauth.Server, error) {
	shown := PlainLine(name)
	switch {
	case Transport(cfg) == "stdio":
		return mcpauth.Server{}, fmt.Errorf("%s is a command on this computer: only a server at an address can ask for a sign-in", shown)
	case ownKey(cfg):
		return mcpauth.Server{}, fmt.Errorf("%s sends an Authorization header from its settings, so a sign-in would not be used: take the header out first", shown)
	}
	if vars := UnsetVars(config.MCPServer{URL: cfg.URL, ClientID: cfg.ClientID}); len(vars) > 0 {
		return mcpauth.Server{}, fmt.Errorf("%s needs %s set in your environment", shown, strings.Join(vars, " and "))
	}
	return authServer(name, cfg), nil
}

// SignInServer is SignInServer for a server Kyro runs.
func (m *MCP) SignInServer(name string) (mcpauth.Server, error) {
	if m != nil {
		m.mu.Lock()
		s := m.byName[name]
		m.mu.Unlock()
		if s != nil {
			return SignInServer(name, s.cfg)
		}
	}
	return mcpauth.Server{}, fmt.Errorf("no MCP server called %s", PlainLine(name))
}

// ForgetSignIn removes the sign-in of a server that is taken out of the
// settings; one made for another server of the same name stays. had says
// there was one.
func ForgetSignIn(name string, cfg config.MCPServer) (had bool, err error) {
	if Transport(cfg) == "stdio" {
		return false, nil
	}
	if len(UnsetVars(config.MCPServer{URL: cfg.URL})) > 0 {
		return mcpauth.Forget(name) // its address is not known now
	}
	return mcpauth.ForgetFor(authServer(name, cfg))
}

// denied says what the user can do about a server whose sign-in is missing
// or does not count any more; "" for any other error. needs says a sign-in
// may help.
func denied(name string, cfg config.MCPServer, t *mcpauth.Transport, err error) (why string, needs bool) {
	if err == nil || t == nil || ownKey(cfg) {
		return "", false
	}
	st := t.State()
	if st.Renew != nil {
		return st.Renew.Error(), false
	}
	var he *mcp.HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusUnauthorized {
		return "", false
	}
	how := "kyro mcp login " + PlainLine(name) + ", or /mcp"
	switch {
	case st.Ended:
		return "your sign-in to it has ended, sign in again: " + how, true
	case st.Offers:
		return "it needs you to sign in: " + how, true
	}
	return "it wants a sign-in or a key (HTTP 401): " + how + ", or give it its key as a header", true
}

// refused is denied for a tool call; /mcp shows it from then on.
func (m *MCP) refused(s *server, err error) string {
	why, needs := denied(s.status.Name, s.cfg, s.auth, err)
	if needs {
		signedIn := s.auth.SignedIn()
		m.mu.Lock()
		s.status.SignedIn, s.status.NeedsSignIn = signedIn, true
		m.mu.Unlock()
	}
	return why
}
