package mcpauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const (
	webTimeout = 15 * time.Second // one request of a sign-in
	maxAnswer  = 1 << 20
)

// web asks the addresses of a sign-in. The MCP server names them, so they
// are not trusted: https only but for this computer, and a server on the
// internet cannot send Kyro to an address on the user's own computer or
// network.
type web struct {
	near bool // the MCP server is itself on this computer or network
	tr   *http.Transport

	mu      sync.Mutex
	proxies map[string]bool // the system's proxies, which may be anywhere
}

func newWeb(near bool) *web {
	w := &web{near: near, proxies: map[string]bool{}}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	// Judged by the address dialled, not by the name: a name can lead anywhere.
	inside := &net.Dialer{Timeout: dialer.Timeout, Control: func(_, address string, _ syscall.RawConn) error {
		if at, err := netip.ParseAddrPort(address); err != nil || nearIP(at.Addr()) {
			return errNear
		}
		return nil
	}}
	w.tr = &http.Transport{
		Proxy: func(r *http.Request) (*url.URL, error) {
			p, err := http.ProxyFromEnvironment(r)
			if p != nil {
				w.mu.Lock()
				w.proxies[hostPort(p)] = true
				w.mu.Unlock()
			}
			return p, err
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			w.mu.Lock()
			free := w.near || w.proxies[address]
			w.mu.Unlock()
			if free {
				return dialer.DialContext(ctx, network, address)
			}
			return inside.DialContext(ctx, network, address)
		},
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   true,
	}
	return w
}

var errNear = errors.New("it is on your own computer or network, where a server on the internet may not send Kyro")

// allowed refuses an address Kyro does not use for a sign-in.
func (w *web) allowed(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || oddNumber(u.Hostname()) {
		return nil, errors.New("it is not a proper web address")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())) {
		return nil, errors.New("it is not https")
	}
	if !w.near && nearHost(u.Hostname()) {
		return nil, errNear
	}
	return u, nil
}

// allowedPage is allowed for the page the browser opens, which Kyro does
// not dial itself: its name is looked up first.
func (w *web) allowedPage(ctx context.Context, address string) (*url.URL, error) {
	u, err := w.allowed(address)
	if err != nil || w.near {
		return u, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname()) // none behind some proxies
	for _, ip := range ips {
		if nearIP(ip) {
			return nil, errNear
		}
	}
	return u, nil
}

// loopback reports a host that is this computer by its name or address.
func loopback(host string) bool {
	ip, err := netip.ParseAddr(host)
	return localName(host) || err == nil && ip.Unmap().IsLoopback()
}

func localName(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// nearHost reports a host that says itself it is on this computer or
// network.
func nearHost(host string) bool {
	ip, err := netip.ParseAddr(host)
	return localName(host) || err == nil && nearIP(ip)
}

var nearNets = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carriers and VPNs such as Tailscale
	netip.MustParsePrefix("2002::/16"),     // IPv4 inside IPv6, 6to4
}

// nat64 is how a network without IPv4 writes an IPv4 address, at its end.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// nearIP reports an address on this computer or the user's network; tests
// put their own in its place.
var nearIP = func(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if b := ip.As16(); nat64.Contains(ip) {
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return true
	}
	for _, n := range nearNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// oddNumber reports a host that is a number but not a plain IP address,
// such as 2130706433 or 0x7f.1: a browser reads those as addresses.
func oddNumber(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	last := host[strings.LastIndex(host, ".")+1:]
	return strings.HasPrefix(last, "0x") || last != "" && strings.Trim(last, "0123456789") == ""
}

// hostPort is an address's host with its port, as it is dialled.
func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80", "socks5": "1080", "socks5h": "1080"}[u.Scheme]
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// sameOrigin reports two addresses of the same server: scheme, host and port.
func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(hostPort(a), hostPort(b))
}

// do sends a request and reads its answer. follow allows redirects, each
// checked like the address itself; what holds a code or a token is never
// sent on.
func (w *web) do(req *http.Request, follow bool) (*http.Response, []byte, error) {
	hc := &http.Client{Transport: w.tr, Timeout: webTimeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if !follow {
			return errors.New("it sends Kyro on to another address, which is not followed here")
		}
		if len(via) > 5 {
			return errors.New("it redirects too often")
		}
		_, err := w.allowed(next.URL.String())
		return err
	}}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, plainError(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, nil, plainError(err)
	}
	if len(b) > maxAnswer {
		return nil, nil, errors.New("its answer is too long")
	}
	return resp, b, nil
}

// getJSON reads a JSON document; found is false when there is none at the
// address.
func (w *web) getJSON(ctx context.Context, address string, into any) (found bool, err error) {
	if _, err := w.allowed(address); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "kyro-code")
	resp, b, err := w.do(req, true)
	if err != nil {
		return false, err
	}
	if resp.StatusCode >= 500 {
		return false, fmt.Errorf("it answers HTTP %d", resp.StatusCode)
	}
	// Many servers answer an unknown address with a page of their own.
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, into) != nil {
		return false, nil
	}
	return true, nil
}

// refusal is an answer of the sign-in server that says no.
type refusal struct {
	status     int
	code, text string // the OAuth error and what it says of it
}

func (r *refusal) Error() string {
	switch {
	case r.text != "" && r.code != "":
		return r.text + " (" + r.code + ")"
	case r.code != "":
		return r.code
	}
	return fmt.Sprintf("HTTP %d", r.status)
}

// post sends a registration or token request and reads its JSON answer.
func (w *web) post(req *http.Request, into any) error {
	if _, err := w.allowed(req.URL.String()); err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "kyro-code")
	resp, b, err := w.do(req, false)
	if err != nil {
		return err
	}
	var no struct {
		Error string `json:"error"`
		Text  string `json:"error_description"`
	}
	json.Unmarshal(b, &no)
	if resp.StatusCode/100 != 2 || no.Error != "" {
		return &refusal{status: resp.StatusCode, code: said(no.Error), text: said(no.Text)}
	}
	if json.Unmarshal(b, into) != nil {
		return errors.New("its answer is not one Kyro can read")
	}
	return nil
}

// plainError is a failed request's error without the address it was for,
// which may hold a code.
func plainError(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		if u.Timeout() {
			return errors.New("no answer in time")
		}
		return u.Err
	}
	return err
}

// said is a short text from a server, safe to print on one line.
func said(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "..."
	}
	return s
}
