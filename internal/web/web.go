// Package web gives the agent web search and page fetching. Search goes to
// the Kyro console the user is signed in to (its free, SearXNG-first search),
// then to a SearXNG set up here, and only then to Exa's hosted MCP server
// (web_search_exa, with the user's key or its free keyless access at a rate
// limit over a direct IPv4 connection); see free.go. Fetch reads the page
// itself first and asks Exa (web_fetch_exa) only for a public page it could
// not read: blocked, a bot check, a PDF or another page that is not text,
// or unreachable.
package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/mcp"
)

const (
	// DefaultExaURL is Exa's hosted MCP endpoint.
	DefaultExaURL = "https://mcp.exa.ai/mcp"
	// DefaultUserAgent is sent to Exa and to the sites fetched directly.
	DefaultUserAgent = "kyro-harness"

	defaultResults  = 5
	maxResults      = 10
	searchBudget    = 6000  // characters in a whole search answer
	defaultMaxChars = 20000 // characters in a fetched page

	searchToolName = "web_search_exa"
	fetchToolName  = "web_fetch_exa"

	exaSetupTimeout = 8 * time.Second  // initialize + tools/list
	exaFetchTimeout = 8 * time.Second  // one web_fetch_exa call
	searchTimeout   = 30 * time.Second // whole search when ctx has no sooner deadline
	statusTimeout   = 8 * time.Second

	limitedSkip    = time.Minute      // after a 429, fetch goes direct for this long
	deniedSkip     = 10 * time.Minute // after a 401/403, fetch goes direct for this long
	limitedMemory  = 2 * time.Minute  // Status keeps reporting a recent 429 this long
	directTimeout  = 20 * time.Second
	maxRedirects   = 5
	maxDirectBytes = 5 << 20
)

// Options configures a Client. Zero values pick the defaults.
type Options struct {
	ExaURL    string // default DefaultExaURL
	ExaKey    string // optional; sent as x-api-key
	UserAgent string // default DefaultUserAgent

	// ConsoleURL is the /v1 address of the Kyro console searches go to first
	// (its POST /v1/kyro/web/search); "" for none. ConsoleHTTP carries its
	// sign-in (nil: a plain client), ConsoleKey its API key when it uses one.
	ConsoleURL  string
	ConsoleKey  string
	ConsoleHTTP *http.Client
	// SearxngURL is a SearXNG (its JSON API) searched when the console is not
	// there or did not answer; "" for none.
	SearxngURL string
	// Route, when set, says where searches go before Exa in place of the
	// four fields above. It is asked before a search, again once a minute
	// has passed, so a sign-in made or ended while Kyro runs, or a SearXNG
	// address set in Settings, is used without a restart.
	Route func() Route
}

// Client runs web searches and fetches. It is safe for concurrent use.
type Client struct {
	exaURL string
	exaKey string
	ua     string

	exaHTTP    *http.Client // IPv4 only: keyless Exa refuses IPv6 and proxies
	directHTTP *http.Client // ordinary client for direct fetches

	exaFetchTimeout time.Duration

	// local reports whether a host is this machine or the local network:
	// such pages are fetched directly, never through Exa, which cannot
	// reach them and must not be told of them. A field so tests can serve
	// pages on this machine through Exa.
	local func(ctx context.Context, host string) bool

	// Where searches go before Exa (free.go): the route, asked at most
	// once every routeEvery, and the console and SearXNG it gave (nil: none),
	// each kept by its address with its back-offs.
	route    func() Route
	clock    func() time.Time
	routeMu  sync.Mutex
	routeAt  time.Time
	console  *consoleSource
	sx       *sxSource
	consoles map[string]*consoleSource
	sxs      map[string]*sxSource
	cache    searchCache

	mu           sync.Mutex
	mc           *mcp.Client         // created on first use
	tools        map[string]mcp.Tool // tools/list, cached per mcp client
	skipFetchTil time.Time           // Exa is skipped for fetches until then
	limitedAt    time.Time           // last 429 from Exa
}

// New returns a Client. Nothing is sent until the first call.
func New(o Options) *Client {
	c := &Client{
		exaURL:          strings.TrimSpace(o.ExaURL),
		exaKey:          strings.TrimSpace(o.ExaKey),
		ua:              strings.TrimSpace(o.UserAgent),
		exaFetchTimeout: exaFetchTimeout,
		local: func(ctx context.Context, host string) bool {
			return localHost(ctx, host, net.DefaultResolver.LookupIPAddr)
		},
	}
	if c.exaURL == "" {
		c.exaURL = DefaultExaURL
	}
	if c.ua == "" {
		c.ua = DefaultUserAgent
	}
	c.exaHTTP = &http.Client{Transport: exaTransport(c.exaKey != "")}
	direct := http.DefaultTransport.(*http.Transport).Clone()
	c.directHTTP = &http.Client{Transport: direct, CheckRedirect: checkRedirect}
	c.clock = time.Now
	c.consoles, c.sxs = map[string]*consoleSource{}, map[string]*sxSource{}
	c.route = o.Route
	if c.route == nil {
		c.use(Route{ConsoleURL: o.ConsoleURL, ConsoleKey: o.ConsoleKey, ConsoleHTTP: o.ConsoleHTTP, SearxngURL: o.SearxngURL})
	}
	return c
}

// exaTransport dials IPv4 only. Without a key no proxy is used, because Exa
// refuses keyless requests that arrive through one; with a key the
// environment's proxy settings apply.
func exaTransport(haveKey bool) *http.Transport {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	t := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp4", addr)
		},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	if haveKey {
		t.Proxy = http.ProxyFromEnvironment
	}
	return t
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return fmt.Errorf("redirected to an unsupported address (%s)", req.URL.Scheme)
	}
	return nil
}

func (c *Client) exaHeaders() map[string]string {
	h := map[string]string{"User-Agent": c.ua}
	if c.exaKey != "" {
		h["x-api-key"] = c.exaKey
	}
	return h
}

func (c *Client) exa() *mcp.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mc == nil {
		c.mc = mcp.NewHTTP(c.exaURL, c.exaHeaders(), c.exaHTTP)
	}
	return c.mc
}

// exaTool returns the named tool from Exa's tools/list (cached). When the
// exact name is missing, a tool whose name contains alt is used instead.
func (c *Client) exaTool(ctx context.Context, name string, alt ...string) (mcp.Tool, error) {
	c.mu.Lock()
	tools := c.tools
	c.mu.Unlock()
	if tools == nil {
		list, err := c.exa().ListTools(ctx)
		if err != nil {
			return mcp.Tool{}, err
		}
		tools = make(map[string]mcp.Tool, len(list))
		for _, t := range list {
			tools[t.Name] = t
		}
		c.mu.Lock()
		c.tools = tools
		c.mu.Unlock()
	}
	if t, ok := tools[name]; ok {
		return t, nil
	}
	names := make([]string, 0, len(tools))
	for n := range tools {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, a := range alt {
		for _, n := range names {
			if strings.Contains(strings.ToLower(n), a) {
				return tools[n], nil
			}
		}
	}
	return mcp.Tool{}, fmt.Errorf("Exa does not offer the %s tool", name)
}

// Search returns a compact Markdown list of up to num results (default 5,
// at most 10), under about 6,000 characters in all, from the first source
// that answers (SearchSource).
func (c *Client) Search(ctx context.Context, query string, num int) (string, error) {
	out, _, err := c.SearchSource(ctx, query, num)
	return out, err
}

// searchRaw calls web_search_exa and returns its text unformatted.
func (c *Client) searchRaw(ctx context.Context, query string, num int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	tool, err := c.exaTool(ctx, searchToolName, "web_search")
	if err != nil {
		return "", c.searchError(ctx, err)
	}
	res, err := c.exa().CallTool(ctx, tool.Name, searchArgs(tool.InputSchema, query, num))
	if err != nil {
		return "", c.searchError(ctx, err)
	}
	text := resultText(res)
	if res.IsError {
		return "", c.searchError(ctx, &toolError{text: text})
	}
	c.exaWorked()
	return text, nil
}

// Fetch returns the page at rawURL as readable Markdown/text, cut to maxChars
// (default 20,000) with a "[cut: N more characters]" note, and the source
// that served it: "direct" or "exa". The page is read directly first; Exa
// is asked only when that fails in a way Exa may get past (the site refused
// or rate-limited us, sent a bot check, is not a text page, had no text, or
// could not be reached) and Exa is not in a back-off. A page on this
// machine or the local network is only ever read directly. A page that
// answers with another error status gives a *StatusError holding its text.
//
// Kyro reads no PDF itself: a public one is read by Exa, its text starting
// with a line that says so and its source "exa-pdf"; one on this machine or
// the local network is not read ("PDF not read: ...") and never sent to Exa.
func (c *Client) Fetch(ctx context.Context, rawURL string, maxChars int) (text string, source string, err error) {
	u, err := checkURL(rawURL)
	if err != nil {
		return "", "", err
	}
	if maxChars <= 0 {
		maxChars = defaultMaxChars
	}
	text, err = c.directFetch(ctx, u, maxChars)
	if err == nil {
		return text, "direct", nil
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	var pdf *pdfError
	isPDF := errors.As(err, &pdf)
	local := func() bool { return c.local != nil && c.local(ctx, u.Hostname()) }
	if isPDF && local() {
		pdf.local = true
		return "", "", pdf
	}
	if !exaMayHelp(err) || !c.exaFetchAllowed() || (!isPDF && local()) {
		return "", "", err
	}
	et, exaErr := c.exaFetch(ctx, u.String(), maxChars)
	if exaErr == nil {
		if isPDF {
			return pdfNote + et, "exa-pdf", nil
		}
		return et, "exa", nil
	}
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if isPDF {
		pdf.exa = describeExa(exaErr)
		return "", "", pdf
	}
	var se *StatusError
	if errors.As(err, &se) {
		return "", "", err // the page's own answer, as it said it
	}
	return "", "", &plainError{msg: fmt.Sprintf("%v (Exa could not read it either: %s)", err, describeExa(exaErr)), err: err}
}

// pdfNote starts the text of a PDF Exa read.
const pdfNote = "A PDF, read by Exa (Kyro reads no PDFs itself).\n\n"

// exaMayHelp reports a direct failure Exa's crawler may get past: the site
// refused or rate-limited the request, sent a bot check, is no text page,
// had no text, or could not be reached; not a page that is not there.
func exaMayHelp(err error) bool {
	var se *StatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable,
			http.StatusNotAcceptable, 520, 521, 522, 523, 524, 525, 526:
			return true
		}
		return false
	}
	return true
}

var errEmptyPage = errors.New("Exa returned no content for the page")

// LocalHost reports whether host is this machine or the local network, its
// name looked up as this machine does (see localHost).
func LocalHost(ctx context.Context, host string) bool {
	return localHost(ctx, host, net.DefaultResolver.LookupIPAddr)
}

// localHost reports whether host is this machine or the local network:
// localhost and *.localhost; a loopback, private, link-local or unspecified
// address; a name of one label, or one ending in .local, .internal, .lan or
// .home.arpa; or a name whose addresses, looked up within 500 ms, are all
// such. A name that cannot be looked up is not taken as local.
func localHost(ctx context.Context, host string, lookup func(context.Context, string) ([]net.IPAddr, error)) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if i := strings.IndexByte(h, '%'); i >= 0 {
		h = h[:i] // an IPv6 zone: fe80::1%eth0
	}
	if ip := net.ParseIP(h); ip != nil {
		return localIP(ip)
	}
	if !strings.Contains(h, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".internal", ".lan", ".home.arpa"} {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	if lookup == nil {
		return false
	}
	lctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	addrs, err := lookup(lctx, h)
	if err != nil || len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		if !localIP(a.IP) {
			return false
		}
	}
	return true
}

// localIP reports whether an address is on this machine or a private or
// link-local network, or in 100.64.0.0/10 (carrier-grade NAT, the range
// Tailscale gives its machines: a MagicDNS host is private too).
func localIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || cgnat.Contains(ip)
}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

func (c *Client) exaFetch(ctx context.Context, pageURL string, maxChars int) (string, error) {
	setupCtx, cancel := context.WithTimeout(ctx, exaSetupTimeout)
	tool, err := c.exaTool(setupCtx, fetchToolName, "fetch", "crawl")
	cancel()
	if err != nil {
		c.noteExaError(err)
		return "", err
	}
	ask := exaAskChars(maxChars)
	callCtx, cancel := context.WithTimeout(ctx, c.exaFetchTimeout)
	defer cancel()
	res, err := c.exa().CallTool(callCtx, tool.Name, fetchArgs(tool.InputSchema, pageURL, ask))
	if err != nil {
		c.noteExaError(err)
		return "", err
	}
	text := tidyLines(resultText(res))
	if res.IsError {
		err := &toolError{text: text}
		c.noteExaError(err)
		return "", err
	}
	body := exaPageBody(text)
	if strings.TrimSpace(body) == "" {
		return "", errEmptyPage
	}
	c.exaWorked()
	// Exa stops at the size asked for; a body that reached it may go on.
	more := runeLen(body) >= ask-ask/100
	return cutText(text, maxChars, more), nil
}

// exaAskChars is how many characters to ask Exa for: enough beyond maxChars
// that the cut note can usually give an exact count.
func exaAskChars(maxChars int) int {
	ask := maxChars * 5
	if ask < 50000 {
		ask = 50000
	}
	if ask > 500000 {
		ask = 500000
	}
	if ask < maxChars+1000 {
		ask = maxChars + 1000
	}
	return ask
}

// Status reports whether Exa can be used right now and how long its
// handshake took. state is one of "free, no key", "ok, with key", "rate
// limited", "needs a key (IPv6 or proxy)", "key rejected", "unreachable" or
// "error". err is nil only when Exa is usable.
func (c *Client) Status(ctx context.Context) (state string, ping time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	probe := mcp.NewHTTP(c.exaURL, c.exaHeaders(), c.exaHTTP)
	start := time.Now()
	err = probe.Initialize(ctx)
	ping = time.Since(start)
	closeCtx, closeCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	_ = probe.Close(closeCtx)
	closeCancel()

	if err == nil {
		c.mu.Lock()
		c.skipFetchTil = time.Time{}
		limited := !c.limitedAt.IsZero() && time.Since(c.limitedAt) < limitedMemory
		c.mu.Unlock()
		if limited {
			return "rate limited", ping, &plainError{msg: limitedMessage(c.exaKey != "")}
		}
		if c.exaKey != "" {
			return "ok, with key", ping, nil
		}
		return "free, no key", ping, nil
	}
	switch c.noteExaError(err) {
	case exaLimited:
		return "rate limited", ping, &plainError{msg: limitedMessage(c.exaKey != ""), err: err}
	case exaDenied:
		if c.exaKey != "" {
			return "key rejected", ping, &plainError{msg: "Exa rejected the API key; check it in /connect", err: err}
		}
		return "needs a key (IPv6 or proxy)", ping, &plainError{msg: deniedMessage, err: err}
	case exaTimeout, exaUnreachable:
		return "unreachable", 0, &plainError{msg: "Exa could not be reached: " + describeExa(err), err: err}
	}
	return "error", ping, err
}

// exaKind sorts Exa failures into the cases callers act on.
type exaKind int

const (
	exaOther exaKind = iota
	exaLimited
	exaDenied
	exaTimeout
	exaUnreachable
)

// toolError is an error result (isError) from an Exa tool, holding its text.
type toolError struct{ text string }

func (e *toolError) Error() string {
	t := strings.TrimSpace(e.text)
	if t == "" {
		t = "no details"
	}
	return "Exa tool error: " + oneLine(cutRunes(t, 300))
}

// plainError carries a plain, actionable message while keeping the cause
// reachable with errors.As / errors.Is.
type plainError struct {
	msg string
	err error
}

func (e *plainError) Error() string { return e.msg }
func (e *plainError) Unwrap() error { return e.err }

func classify(err error) exaKind {
	var he *mcp.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusTooManyRequests:
			return exaLimited
		case http.StatusUnauthorized, http.StatusForbidden:
			return exaDenied
		}
		return exaOther
	}
	var te *toolError
	if errors.As(err, &te) {
		l := strings.ToLower(te.text)
		switch {
		case strings.Contains(l, "429"), strings.Contains(l, "rate limit"), strings.Contains(l, "too many requests"):
			return exaLimited
		case strings.Contains(l, "401"), strings.Contains(l, "403"), strings.Contains(l, "unauthorized"),
			strings.Contains(l, "forbidden"), strings.Contains(l, "invalid api key"):
			return exaDenied
		}
		return exaOther
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return exaTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return exaTimeout
	}
	var ue *url.Error
	var oe *net.OpError
	var de *net.DNSError
	if errors.As(err, &ue) || errors.As(err, &oe) || errors.As(err, &de) {
		return exaUnreachable
	}
	return exaOther
}

// noteExaError records what a failure means for later calls and returns
// its kind.
func (c *Client) noteExaError(err error) exaKind {
	k := classify(err)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	switch k {
	case exaLimited:
		c.limitedAt = now
		c.skipFetchTil = now.Add(limitedSkip)
	case exaDenied:
		c.skipFetchTil = now.Add(deniedSkip)
	}
	return k
}

func (c *Client) exaWorked() {
	c.mu.Lock()
	c.limitedAt = time.Time{}
	c.mu.Unlock()
}

func (c *Client) exaFetchAllowed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().After(c.skipFetchTil)
}

const deniedMessage = "Exa refused keyless access (403), which happens over IPv6 or through a proxy; add an Exa key in /connect"

func limitedMessage(haveKey bool) string {
	if haveKey {
		return "Exa's rate limit for this key was reached (429); try again later"
	}
	return "Exa's free limit was reached (429); try again later or add an Exa key in /connect"
}

// searchError turns an Exa failure into a plain message with what to do.
func (c *Client) searchError(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return err
	}
	const prefix = "web search is unavailable: "
	switch c.noteExaError(err) {
	case exaLimited:
		return &plainError{msg: prefix + limitedMessage(c.exaKey != ""), err: err}
	case exaDenied:
		if c.exaKey != "" {
			return &plainError{msg: prefix + "Exa rejected the API key; check it in /connect", err: err}
		}
		return &plainError{msg: prefix + deniedMessage, err: err}
	case exaTimeout:
		return &plainError{msg: prefix + "Exa did not answer in time; try again", err: err}
	case exaUnreachable:
		return &plainError{msg: prefix + "Exa could not be reached (" + describeExa(err) + "); check the network connection", err: err}
	}
	return &plainError{msg: "web search failed: " + describeExa(err), err: err}
}

// describeExa gives a short reason for an Exa failure.
func describeExa(err error) string {
	var he *mcp.HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusTooManyRequests:
			return "free limit reached (429)"
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Sprintf("access refused (%d)", he.Status)
		}
		return fmt.Sprintf("HTTP %d", he.Status)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return oneLine(ue.Err.Error())
	}
	return oneLine(strings.TrimPrefix(err.Error(), "mcp: "))
}

// resultText joins the text content items of a tool result.
func resultText(res *mcp.CallResult) string {
	var parts []string
	for _, ct := range res.Content {
		if ct.Text != "" {
			parts = append(parts, ct.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// tidyLines drops trailing white space on each line and squeezes runs of
// blank lines into one.
func tidyLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := lines[:0]
	blank := false
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if l == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// exaPageBody strips the "# Title" / "URL: …" header Exa puts above a page.
func exaPageBody(text string) string {
	lines := strings.Split(text, "\n")
	i := 0
	if i < len(lines) && (strings.HasPrefix(lines[i], "# ") || strings.HasPrefix(lines[i], "Title:")) {
		i++
	}
	for i < len(lines) {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "URL:") || strings.HasPrefix(l, "Published") || strings.HasPrefix(l, "Author:") {
			i++
			continue
		}
		break
	}
	if i == 0 {
		return text
	}
	return strings.Join(lines[i:], "\n")
}

func checkURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("only http and https URLs can be fetched (got %q)", cutRunes(raw, 200))
	}
	u.Fragment = ""
	return u, nil
}
