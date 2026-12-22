package mcpauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/mcp"
)

// place is where a server's sign-in happens, found and checked.
type place struct {
	resource string   // what the token is asked for: the server as it calls itself
	scopes   []string // the rights to ask for; none = what the sign-in server gives
	signInServer
}

// resourceMetadata is a server's own word on who signs people in to it
// (RFC 9728).
type resourceMetadata struct {
	Resource string   `json:"resource"`
	Servers  []string `json:"authorization_servers"`
	Scopes   []string `json:"scopes_supported"`
}

// signInServer is what an authorization server says of itself (RFC 8414).
type signInServer struct {
	Issuer     string   `json:"issuer"`
	Authorize  string   `json:"authorization_endpoint"`
	Token      string   `json:"token_endpoint"`
	Register   string   `json:"registration_endpoint"`
	Scopes     []string `json:"scopes_supported"`
	PKCE       []string `json:"code_challenge_methods_supported"`
	TokenAuth  []string `json:"token_endpoint_auth_methods_supported"`
	SaysIssuer bool     `json:"authorization_response_iss_parameter_supported"`
}

// probe asks a server without a token, for its challenge, and says whether
// it is on this computer or network.
func probe(ctx context.Context, s Server, u *url.URL) (ch challenge, denied, near bool, err error) {
	w := newWeb(true)
	var at netip.AddrPort
	trace := &httptrace.ClientTrace{GotConn: func(c httptrace.GotConnInfo) {
		at, _ = netip.ParseAddrPort(c.Conn.RemoteAddr().String())
	}}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": mcp.ProtocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "kyro-code", "version": "1"}}})
	hc := &http.Client{Transport: w.tr, Timeout: webTimeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if !sameOrigin(next.URL, u) || len(via) > 5 {
			return fmt.Errorf("it sends Kyro on to %s: if that is the right server, put its address in the settings", said(next.URL.Host))
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return ch, false, false, err
	}
	for k, v := range s.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := hc.Do(req)
	if err != nil {
		return ch, false, false, plainError(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode >= 500 {
		return ch, false, false, fmt.Errorf("it answers HTTP %d", resp.StatusCode)
	}
	w.mu.Lock()
	near = nearHost(u.Hostname()) || len(w.proxies) == 0 && nearIP(at.Addr())
	w.mu.Unlock()
	return challenged(resp.Header), resp.StatusCode == http.StatusUnauthorized, near, nil
}

// find works out where the sign-in for the server at u happens.
func (w *web) find(ctx context.Context, u *url.URL, ch challenge, denied bool) (*place, error) {
	meta, err := w.resource(ctx, u, ch.metadata)
	if err != nil {
		return nil, err
	}
	p := &place{resource: meta.Resource, scopes: meta.Scopes}
	if ch.scope != "" {
		p.scopes = strings.Fields(ch.scope)
	}
	issuers := meta.Servers
	if len(issuers) == 0 {
		// Servers from before RFC 9728 are their own sign-in server.
		issuers = []string{u.Scheme + "://" + u.Host}
	}
	var why error
	for _, issuer := range issuers[:min(len(issuers), 5)] {
		as, err := w.describe(ctx, issuer)
		if err == nil {
			p.signInServer = *as
			return p, nil
		}
		if why == nil {
			why = fmt.Errorf("its sign-in server %s cannot be used: %w", said(issuer), err)
		}
	}
	switch {
	case len(meta.Servers) > 0:
		return nil, why
	case !denied:
		return nil, errors.New("it lets Kyro in without a sign-in")
	}
	return nil, errors.New("it does not say where to sign in, so it may want a key in a header instead")
}

// resource reads the server's metadata: at the address its challenge gave,
// then at the well-known ones. With none, only the server's own address is
// filled in.
func (w *web) resource(ctx context.Context, u *url.URL, named string) (*resourceMetadata, error) {
	const known = "/.well-known/oauth-protected-resource"
	origin := u.Scheme + "://" + u.Host
	var from []string
	// Another host cannot speak for this server.
	if n, err := url.Parse(named); named != "" && err == nil && sameOrigin(n, u) {
		from = append(from, named)
	}
	if p := strings.TrimSuffix(u.EscapedPath(), "/"); p != "" {
		from = append(from, origin+known+p)
	}
	from = append(from, origin+known)
	var why error
	for _, a := range from {
		var m resourceMetadata
		found, err := w.getJSON(ctx, a, &m)
		if err == nil && found && m.Resource != "" {
			if covers(m.Resource, u) {
				return &m, nil
			}
			err = fmt.Errorf("it says its sign-in is for another address, %s", said(m.Resource))
		}
		if err != nil && why == nil {
			why = err
		}
	}
	if why != nil {
		return nil, why
	}
	self := *u
	self.User, self.RawQuery, self.Fragment = nil, "", ""
	return &resourceMetadata{Resource: self.String()}, nil
}

// covers reports a resource that is the server at u, or a folder above it.
func covers(resource string, u *url.URL) bool {
	r, err := url.Parse(resource)
	if err != nil || r.Host == "" || r.User != nil || r.Fragment != "" || !sameOrigin(r, u) {
		return false
	}
	folder := strings.TrimSuffix(r.EscapedPath(), "/") + "/"
	return strings.HasPrefix(strings.TrimSuffix(u.EscapedPath(), "/")+"/", folder)
}

// describe reads what the sign-in server at issuer says of itself, and
// checks that it is that server's own word and safe to use.
func (w *web) describe(ctx context.Context, issuer string) (*signInServer, error) {
	i, err := w.allowed(issuer)
	if err != nil {
		return nil, err
	}
	if i.RawQuery != "" || i.Fragment != "" {
		return nil, errors.New("it is not a proper web address")
	}
	const oauth, openid = "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"
	origin, path := i.Scheme+"://"+i.Host, strings.TrimSuffix(i.EscapedPath(), "/")
	from := []string{origin + oauth + path, origin + openid + path}
	if path != "" {
		from = append(from, origin+path+openid)
	}
	var why error
	for _, a := range from {
		var as signInServer
		found, err := w.getJSON(ctx, a, &as)
		if err == nil && found {
			if err = w.usable(ctx, issuer, &as); err == nil {
				return &as, nil
			}
		}
		if err != nil && why == nil {
			why = err
		}
	}
	if why == nil {
		why = errors.New("it does not describe itself")
	}
	return nil, why
}

func (w *web) usable(ctx context.Context, issuer string, as *signInServer) error {
	if strings.TrimSuffix(as.Issuer, "/") != strings.TrimSuffix(issuer, "/") {
		return fmt.Errorf("it calls itself %q", said(as.Issuer))
	}
	if !slices.Contains(as.PKCE, "S256") {
		return errors.New("it does not offer PKCE with S256, which Kyro needs")
	}
	if _, err := w.allowedPage(ctx, as.Authorize); err != nil {
		return fmt.Errorf("its sign-in page %q: %w", said(as.Authorize), err)
	}
	if _, err := w.allowed(as.Token); err != nil {
		return fmt.Errorf("its token address %q: %w", said(as.Token), err)
	}
	return nil
}

// challenge is what a 401's WWW-Authenticate header says of the sign-in.
type challenge struct {
	metadata string // where the server's metadata is
	scope    string
}

// challenged reads the Bearer challenge of an answer.
func challenged(h http.Header) (ch challenge) {
	for _, line := range h.Values("WWW-Authenticate") {
		scheme := ""
		for line = trimList(line); line != ""; line = trimList(line) {
			end := strings.IndexAny(line, " \t,=")
			if end < 0 {
				end = len(line)
			}
			word, rest := strings.ToLower(line[:end]), strings.TrimLeft(line[end:], " \t")
			value, is := strings.CutPrefix(rest, "=")
			if !is { // a scheme, such as Bearer, before its parameters
				scheme, line = word, rest
				continue
			}
			value, line = parameter(strings.TrimLeft(value, " \t"))
			switch {
			case scheme != "bearer":
			case word == "resource_metadata":
				ch.metadata = value
			case word == "scope":
				ch.scope = value
			}
		}
	}
	return ch
}

func trimList(s string) string { return strings.TrimLeft(s, " \t,") }

// parameter reads a value, quoted or not, off the front of a header.
func parameter(s string) (value, rest string) {
	if !strings.HasPrefix(s, `"`) {
		end := strings.IndexAny(s, " \t,")
		if end < 0 {
			end = len(s)
		}
		return s[:end], s[end:]
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		if s[i] == '"' {
			return b.String(), s[i+1:]
		}
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String(), ""
}
