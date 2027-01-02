package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

const (
	browserWide = 1280 // the window, as a screenshot's default
	browserHigh = 800
	pageLogKeep = 200 // console errors and failed requests kept
	pageNewsMax = 6   // dialogs, new windows and the like told in one answer
)

// openBrowser is one running browser with its one page.
type openBrowser struct {
	decide  func(address string) permission.Decision
	proc    *browserProc
	profile string // its throwaway profile, removed with it
	port    string // its own debugging port
	cdp     *devtools
	dead    chan struct{} // closed when its page crashed or closed itself
	once    sync.Once
	cleaned chan struct{} // closed when the profile is gone too

	mu       sync.Mutex
	session  string // the page's session in the protocol
	target   string // the page's id, which is its main frame's too
	why      string // why dead was closed
	address  string // where the page is
	docs     int    // counts the documents it has shown
	world    int    // the page script's context in this document, 0 before
	base     int    // the number refs go on from
	loading  bool
	lastNet  time.Time
	requests map[string]pageRequest
	hop      pageHop
	pass     string // the address a judged call is going to now
	news     []string
	log      pageLog
	// wide and high are the page's size (viewport); status is what the
	// page itself answered with (0 before it did, or for a file), and
	// docErrors counts the script errors of the document shown.
	wide, high int
	status     int
	docErrors  int
	// chatty keeps every console message, and the network's errors as
	// the console says them, not only the page's errors: a screenshot's
	// browser gives them all, as the page console.
	chatty bool
}

type pageRequest struct {
	what  string // "GET /path"
	start time.Time
	page  bool // the page itself, not a part of it
}

// pageHop is the last address a load of the page was let through to.
type pageHop struct{ id, address string }

// pageLog holds a page's console errors and failed requests.
type pageLog struct {
	list               []string
	total, told, shown int // how many there were, told in an answer, and shown by console
}

func (l *pageLog) add(s string) {
	l.total++
	if l.list = append(l.list, s); len(l.list) > pageLogKeep {
		l.list = l.list[1:]
	}
}

// since is what came after the first n, the same line said once with how
// often, at most show of them, and how many were left out.
func (l *pageLog) since(n, show int) (lines []string, more int) {
	fresh := l.list[len(l.list)-min(l.total-n, len(l.list)):]
	more = l.total - n - len(fresh)
	times := map[string]int{}
	for _, s := range fresh {
		if times[s]++; times[s] == 1 {
			lines = append(lines, s)
		}
	}
	if len(lines) > show {
		for _, s := range lines[show:] {
			more += times[s]
		}
		lines = lines[:show]
	}
	for i, s := range lines {
		if times[s] > 1 {
			lines[i] = fmt.Sprintf("%s (%d times)", s, times[s])
		}
	}
	return lines, more
}

var browsersOpen = struct {
	sync.Mutex
	list map[*openBrowser]bool
}{list: map[*openBrowser]bool{}}

// browserLeave is how long Kyro's own end waits for profiles to go, and
// profileTries how long a profile is tried for: on a very busy Windows the
// ended browser's processes keep its files for half a minute.
const (
	browserLeave = 5 * time.Second
	profileTries = 90 * time.Second
)

// CloseBrowsers ends every browser this process still runs and removes
// their profiles. One that is still held after a moment is left to
// SweepScratch.
func CloseBrowsers() { closeBrowsers(browserLeave) }

func closeBrowsers(wait time.Duration) {
	browsersOpen.Lock()
	var list []*openBrowser
	for r := range browsersOpen.list {
		list = append(list, r)
	}
	browsersOpen.Unlock()
	for _, r := range list {
		r.close()
	}
	late := time.After(wait)
	for _, r := range list {
		select {
		case <-r.cleaned:
		case <-late:
			return
		}
	}
}

// browserFlags are more options for the browser, for the tests.
var browserFlags []string

// launchBrowser starts the installed browser headless with a fresh profile
// under dir, and readies its one page.
func launchBrowser(ctx context.Context, dir string, base int, decide func(string) permission.Decision) (*openBrowser, error) {
	path := FindBrowser()
	if _, err := os.Stat(path); path == "" || err != nil {
		return nil, errors.New("no Chrome, Chromium, Edge or Brave is installed here, so pages cannot be used; do not install one: say in your reply that the page was not tested")
	}
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	profile, err := os.MkdirTemp(dir, "browser-")
	if err != nil {
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	proc, err := startBrowser(path, append(append(pageArgs(profile), browserFlags...), "about:blank"))
	if err != nil {
		os.RemoveAll(profile)
		return nil, err
	}
	r := &openBrowser{decide: decide, proc: proc, profile: profile, base: base, dead: make(chan struct{}),
		cleaned: make(chan struct{}), requests: map[string]pageRequest{}, wide: browserWide, high: browserHigh}
	browsersOpen.Lock()
	browsersOpen.list[r] = true
	browsersOpen.Unlock()
	if err := r.ready(ctx); err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

// pageArgs are the browser's options for the page, with its profile in
// profile.
func pageArgs(profile string) []string {
	args := []string{"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + profile, "--no-first-run",
		"--no-default-browser-check", "--disable-gpu", "--disable-extensions", "--disable-sync", "--disable-background-networking",
		"--disable-component-update", "--disable-breakpad", "--password-store=basic", "--use-mock-keychain", "--hide-scrollbars",
		"--mute-audio", fmt.Sprintf("--window-size=%d,%d", browserWide, browserHigh)}
	args = append(args, noRelaunch...)
	if runtime.GOOS == "linux" {
		args = append(args, "--no-sandbox")
	}
	return args
}

// ready waits for the browser's debugging port and sets its page up.
func (r *openBrowser) ready(ctx context.Context) error {
	var where []string
	for {
		b, _ := os.ReadFile(filepath.Join(r.profile, "DevToolsActivePort"))
		if where = strings.Fields(string(b)); len(where) == 2 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.proc.done:
			return errors.New("the browser ended as it started")
		case <-time.After(30 * time.Millisecond):
		}
	}
	r.port = where[0]
	cdp, err := dialDevtools(ctx, "ws://127.0.0.1:"+where[0]+where[1], r.event)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.cdp = cdp
	r.mu.Unlock()
	var all struct {
		TargetInfos []struct{ TargetID, Type string }
	}
	if err := cdp.call(ctx, "", "Target.getTargets", nil, &all); err != nil {
		return err
	}
	target := ""
	for _, t := range all.TargetInfos {
		if t.Type == "page" {
			target = t.TargetID
			break
		}
	}
	if target == "" {
		return errors.New("the browser started without a page")
	}
	r.mu.Lock()
	r.target = target // before the event of the call below, which tells it from new windows
	r.mu.Unlock()
	var at struct{ SessionID string }
	if err := cdp.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, &at); err != nil {
		return err
	}
	r.mu.Lock()
	r.session = at.SessionID
	r.mu.Unlock()
	// Every page is asked about before it loads, and so is every request to
	// this machine or the local network by its name or number.
	patterns := []map[string]any{{"urlPattern": "*", "resourceType": "Document"}}
	for _, p := range []string{"localhost*", "*.localhost*", "*.local*", "127.*", "10.*", "172.*", "192.168.*", "169.254.*", "0.*", "[*"} {
		patterns = append(patterns, map[string]any{"urlPattern": "*://" + p})
	}
	for _, c := range []struct {
		session, method string
		params          any
	}{
		{"", "Browser.setDownloadBehavior", map[string]any{"behavior": "deny", "eventsEnabled": true}},
		{"", "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true, "filter": []map[string]any{{"type": "page"}}}},
		{at.SessionID, "Inspector.enable", nil},
		{at.SessionID, "Page.enable", nil},
		{at.SessionID, "Runtime.enable", nil},
		{at.SessionID, "Log.enable", nil},
		{at.SessionID, "Network.enable", map[string]any{"maxTotalBufferSize": 1 << 20, "maxResourceBufferSize": 1 << 20}},
		// Every file comes from the server, never the browser's cache: a page
		// being made is changed between opens, and a server such as python's
		// http.server lets a browser keep a script it sent (Last-Modified, no
		// Cache-Control) while the model edits it (kd-014).
		{at.SessionID, "Network.setCacheDisabled", map[string]any{"cacheDisabled": true}},
		{at.SessionID, "Fetch.enable", map[string]any{"patterns": patterns, "handleAuthRequests": true}},
		{at.SessionID, "Page.setInterceptFileChooserDialog", map[string]any{"enabled": true}},
		{at.SessionID, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}},
		{at.SessionID, "Emulation.setDeviceMetricsOverride", map[string]any{"width": browserWide, "height": browserHigh, "deviceScaleFactor": 1, "mobile": false}},
	} {
		if err := cdp.call(ctx, c.session, c.method, c.params, nil); err != nil {
			if ctx.Err() == nil && !errors.Is(err, errBrowserGone) {
				err = fmt.Errorf("this browser cannot be driven (%s: %v)", c.method, err)
			}
			return err
		}
	}
	return nil
}

// close ends the browser and returns at once. Its profile, which Windows
// holds until the last process is gone, is removed in the background.
func (r *openBrowser) close() {
	r.once.Do(func() {
		r.proc.kill()
		r.mu.Lock()
		cdp := r.cdp
		r.mu.Unlock()
		if cdp != nil {
			cdp.conn.Abort()
		}
		go func() {
			<-r.proc.done
			for start := time.Now(); os.RemoveAll(r.profile) != nil && time.Since(start) < profileTries; {
				time.Sleep(100 * time.Millisecond)
			}
			browsersOpen.Lock()
			delete(browsersOpen.list, r)
			browsersOpen.Unlock()
			close(r.cleaned)
		}()
	})
}

// call makes a call to the page.
func (r *openBrowser) call(ctx context.Context, method string, params, out any) error {
	r.mu.Lock()
	session := r.session
	r.mu.Unlock()
	return r.cdp.call(ctx, session, method, params, out)
}

// end marks the page as gone, with why. r.mu is held.
func (r *openBrowser) end(why string) {
	if r.why == "" {
		r.why = why
		close(r.dead)
	}
}

// tell keeps a line for the next answer. r.mu is held.
func (r *openBrowser) tell(format string, a ...any) {
	if s := fmt.Sprintf(format, a...); len(r.news) < pageNewsMax && !slices.Contains(r.news, s) {
		r.news = append(r.news, s)
	}
}

// pageEvent holds the parts used of any event.
type pageEvent struct {
	FrameID, TargetID, SessionID, RequestID string
	URL, Message, Type                      string
	SuggestedFilename                       string
	ErrorText, BlockedReason                string
	Canceled                                bool
	Frame                                   struct{ ID, URL string }
	TargetInfo                              struct{ TargetID string }
	Request                                 struct{ URL, Method string }
	Response                                struct {
		URL    string
		Status int
	}
	Entry            struct{ Source, Level, Text, URL string }
	Args             []struct{ Value, Description, Type any }
	ExceptionDetails pageException
	StackTrace       pageStack
}

// event takes in one event of the browser. It is called by the goroutine
// that reads the connection, so it never waits: answers are only posted.
func (r *openBrowser) event(session, method string, params json.RawMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cdp == nil {
		return
	}
	var p pageEvent
	json.Unmarshal(params, &p) // a part that is not as expected is left empty
	switch method {            // of the browser as a whole
	case "Target.attachedToTarget":
		if p.TargetInfo.TargetID != r.target {
			// A new window is closed before it loads anything. It starts
			// stopped, and may hold the page's own process still until it runs.
			r.cdp.post(p.SessionID, "Fetch.enable", nil)
			r.cdp.post("", "Target.closeTarget", map[string]any{"targetId": p.TargetInfo.TargetID})
			r.cdp.post(p.SessionID, "Runtime.runIfWaitingForDebugger", nil)
		}
		return
	case "Target.detachedFromTarget":
		if p.SessionID == r.session && r.session != "" {
			r.end("the page closed itself")
		}
		return
	case "Browser.downloadWillBegin":
		r.tell("The page offered %s to download: not downloaded.", quoted(p.SuggestedFilename, 80))
		return
	}
	if session != r.session || session == "" {
		return
	}
	switch method {
	case "Inspector.targetCrashed":
		r.end("the page crashed")
	case "Page.frameNavigated":
		if p.Frame.ID == r.target {
			r.address = p.Frame.URL
			r.docs++
			r.world = 0
			r.docErrors = 0
			for id, q := range r.requests {
				if !q.page && time.Since(q.start) > 2*time.Second {
					delete(r.requests, id)
				}
			}
		}
	case "Page.navigatedWithinDocument":
		if p.FrameID == r.target {
			r.address = p.URL
		}
	case "Page.frameStartedLoading":
		if p.FrameID == r.target {
			r.loading = true
			r.status = 0
		}
	case "Page.frameStoppedLoading":
		if p.FrameID == r.target {
			r.loading, r.lastNet = false, time.Now()
		}
	case "Page.windowOpen":
		r.tell("The page wanted to open %s in a new window: not opened; use open to go there.", shortAddress(p.URL))
	case "Page.fileChooserOpened":
		r.tell("The page asked for a file: none can be given here.")
	case "Page.javascriptDialogOpening":
		r.dialog(session, p)
	case "Network.requestWillBeSent":
		r.lastNet = time.Now()
		if p.Type != "EventSource" && p.Type != "Ping" && !strings.HasPrefix(p.Request.URL, "data:") {
			r.requests[p.RequestID] = pageRequest{what: p.Request.Method + " " + r.near(p.Request.URL), start: time.Now(),
				page: p.Type == "Document" && p.FrameID == r.target}
		}
	case "Network.responseReceived":
		if r.requests[p.RequestID].page {
			r.status = p.Response.Status
		}
		if p.Response.Status >= 400 && !strings.HasSuffix(p.Response.URL, "/favicon.ico") {
			what := r.requests[p.RequestID].what
			if what == "" {
				what = r.near(p.Response.URL)
			}
			r.log.add(fmt.Sprintf("%s: status %d", what, p.Response.Status))
		}
	case "Network.loadingFinished":
		delete(r.requests, p.RequestID)
		r.lastNet = time.Now()
	case "Network.loadingFailed":
		q := r.requests[p.RequestID]
		delete(r.requests, p.RequestID)
		r.lastNet = time.Now()
		if !p.Canceled && q.what != "" && !q.page && !strings.HasSuffix(q.what, "/favicon.ico") {
			why := strings.TrimPrefix(p.ErrorText, "net::")
			if strings.HasPrefix(why, "ERR_BLOCKED_BY_CLIENT") {
				why = "blocked, as a page of another site may not reach this machine or the local network"
			} else if p.BlockedReason != "" {
				why += " (" + p.BlockedReason + ")"
			}
			r.log.add(q.what + " failed: " + why)
		}
	case "Log.entryAdded":
		// The network's own errors come with the requests above.
		if p.Entry.Level == "error" && (p.Entry.Source != "network" || r.chatty && !strings.HasSuffix(p.Entry.URL, "/favicon.ico")) {
			r.log.add(logLine(p.Entry.Text, r.near(p.Entry.URL), 0))
		}
	case "Runtime.exceptionThrown":
		r.log.add(r.exceptionLine(p.ExceptionDetails))
		r.docErrors++
	case "Runtime.consoleAPICalled":
		if p.Type != "error" && p.Type != "assert" && !r.chatty {
			return
		}
		var parts []string
		for _, a := range p.Args {
			switch {
			case a.Value != nil:
				parts = append(parts, fmt.Sprint(a.Value))
			case a.Description != nil:
				parts = append(parts, fmt.Sprint(a.Description))
			default:
				parts = append(parts, fmt.Sprint(a.Type))
			}
		}
		text := strings.Join(parts, " ")
		if p.Type == "assert" {
			text = "Assertion failed: " + text
		}
		where, line := p.StackTrace.top()
		r.log.add(logLine(text, r.near(where), line))
	case "Fetch.requestPaused":
		var q pausedRequest
		if json.Unmarshal(params, &q) == nil {
			go r.judgeRequest(session, q)
		}
	case "Fetch.authRequired":
		r.tell("The site asked for a user name and password: not given.")
		r.cdp.post(session, "Fetch.continueWithAuth", map[string]any{"requestId": p.RequestID, "authChallengeResponse": map[string]any{"response": "CancelAuth"}})
	}
}

// dialog answers a dialog of the page: yes on a page of this machine, so
// what follows can be tested, no on another site. r.mu is held.
func (r *openBrowser) dialog(session string, p pageEvent) {
	yes := p.Type == "alert" || p.Type == "beforeunload" || permission.LocalPage(r.address) && permission.LocalPage(p.URL)
	r.cdp.post(session, "Page.handleJavaScriptDialog", map[string]any{"accept": yes})
	switch {
	case p.Type == "beforeunload":
	case p.Type == "alert":
		r.tell("An alert said %s.", quoted(p.Message, 200))
	case yes:
		r.tell("A %s dialog asked %s: answered OK.", p.Type, quoted(p.Message, 200))
	default:
		r.tell("A %s dialog asked %s: answered Cancel.", p.Type, quoted(p.Message, 200))
	}
}

type pageStack struct {
	CallFrames []struct {
		URL        string
		LineNumber int
	}
}

func (s pageStack) top() (address string, line int) {
	for _, f := range s.CallFrames {
		if f.URL != "" {
			return f.URL, f.LineNumber + 1
		}
	}
	return "", 0
}

type pageException struct {
	Text, URL  string
	LineNumber int
	Exception  struct {
		Description string
		Value       any
	}
	StackTrace pageStack
}

// exceptionLine is a script error in one line. r.mu is held.
func (r *openBrowser) exceptionLine(e pageException) string {
	text := e.Exception.Description
	if text == "" && e.Exception.Value != nil {
		text = fmt.Sprint(e.Exception.Value)
	}
	where, line := e.StackTrace.top()
	if where == "" && e.URL != "" {
		where, line = e.URL, e.LineNumber+1
	}
	return logLine(strings.TrimSpace(e.Text+" "+text), r.near(where), line)
}

// logLine is one line of the log: the text without its stack, and where it
// came from.
func logLine(text, where string, line int) string {
	text, _, _ = strings.Cut(text, "\n    at ")
	text = shortLine(text, 200)
	switch {
	case where != "" && line > 0:
		return fmt.Sprintf("%s (%s:%d)", text, where, line)
	case where != "":
		return text + " (" + where + ")"
	}
	return text
}

// near is an address in short, as seen from the page: its path on the
// page's own site, its name in the page's own folder. r.mu is held.
func (r *openBrowser) near(address string) string {
	u, err := url.Parse(address)
	from, err2 := url.Parse(r.address)
	if err != nil || err2 != nil || address == "" || !strings.EqualFold(u.Scheme, from.Scheme) || !strings.EqualFold(u.Host, from.Host) {
		return shortAddress(address)
	}
	if u.Scheme != "file" {
		return shortLine(u.RequestURI(), 120)
	}
	folder := from.Path[:strings.LastIndexByte(from.Path, '/')+1]
	return shortLine(strings.TrimPrefix(u.Path, folder), 120)
}

// shortAddress is an address fit for a line.
func shortAddress(address string) string { return shortLine(address, 160) }

// shortLine is s on one line, at most n characters of it.
func shortLine(s string, n int) string {
	s = strings.Join(strings.FieldsFunc(s, func(c rune) bool { return c <= ' ' || c >= 0x7f && c <= 0xa0 || c == ' ' || c == ' ' }), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func quoted(s string, n int) string { return `"` + shortLine(s, n) + `"` }

type pausedRequest struct {
	RequestID, FrameID, NetworkID, ResourceType, RedirectedRequestID string
	Request                                                          struct{ URL string }
}

// blankPage reports whether an address is no page at all: a new browser's,
// or the browser's own error page.
func blankPage(address string) bool {
	return address == "" || strings.HasPrefix(address, "about:") || strings.HasPrefix(address, "chrome-error:")
}

// judgeRequest lets a request of the page through or stops it.
func (r *openBrowser) judgeRequest(session string, q pausedRequest) {
	to := q.Request.URL
	r.mu.Lock()
	from, main, redirected := r.address, q.FrameID == r.target && q.ResourceType == "Document", q.RedirectedRequestID != ""
	if main && redirected && r.hop.address != "" && (r.hop.id == q.NetworkID || q.NetworkID == "") {
		from = r.hop.address
	}
	judged := main && !redirected && goesTo(r.pass, to) // the call that goes there was judged itself
	if judged {
		r.pass = ""
	}
	r.mu.Unlock()
	stop := ""
	if q.ResourceType == "Document" {
		if !judged {
			stop = r.mayLead(from, to, main)
		}
	} else if !permission.LocalPage(from) && !blankPage(from) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if !onLocalNet(ctx, from) && onLocalNet(ctx, to) {
			stop = "blocked"
		}
		cancel()
	}
	if stop == "" {
		if main {
			r.mu.Lock()
			r.hop = pageHop{q.NetworkID, to}
			r.mu.Unlock()
		}
		r.cdp.post(session, "Fetch.continueRequest", map[string]any{"requestId": q.RequestID})
		return
	}
	reason := "BlockedByClient"
	if main {
		reason = "Aborted" // the page stays as it is
		r.mu.Lock()
		r.tell("The page wanted to go to %s: %s.", shortAddress(to), stop)
		r.mu.Unlock()
	}
	r.cdp.post(session, "Fetch.failRequest", map[string]any{"requestId": q.RequestID, "errorReason": reason})
}

// goesTo reports whether the first request of a call that goes to pass is
// to, which the browser writes in its own way: the same site, or the same
// file.
func goesTo(pass, to string) bool {
	a, err1 := url.Parse(pass)
	b, err2 := url.Parse(to)
	if pass == "" || err1 != nil || err2 != nil {
		return false
	}
	if strings.EqualFold(a.Scheme, "file") {
		return strings.EqualFold(b.Scheme, "file") && strings.EqualFold(a.Path, b.Path)
	}
	for _, c := range a.Host {
		if c > 0x7f { // the browser writes such a name in letters of its own
			return strings.HasPrefix(b.Hostname(), "xn--") || strings.Contains(b.Hostname(), ".xn--")
		}
	}
	return sameSite(pass, to)
}

// mayLead says why the page at from may not lead to another, "" when it
// may: a link, a form, a script or a redirect goes only where the model may
// go without asking, stays on its own site, or goes between pages of this
// machine. A frame may hold another site's page, as any page's may.
func (r *openBrowser) mayLead(from, to string, main bool) string {
	u, err := url.Parse(to)
	if err != nil {
		return "not a valid address"
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "about", "data", "blob":
		return ""
	case "http", "https", "file":
	default:
		return "only http, https and file addresses are opened"
	}
	if permission.LocalPage(to) && u.Port() == r.port && r.port != "" {
		return "not opened, as that is the browser's own port"
	}
	d := permission.AskUser
	if r.decide != nil {
		d = r.decide(to)
	}
	if d == permission.Deny {
		return "not allowed"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !blankPage(from) && !onLocalNet(ctx, from) && onLocalNet(ctx, to) {
		return "not opened, as a page of another site may not lead to this machine or the local network; use open to go there"
	}
	switch {
	case d == permission.Allow, sameSite(from, to),
		scheme != "file" && permission.LocalPage(from) && permission.LocalPage(to),
		scheme != "file" && !main:
		return ""
	}
	return "not opened, as it is another address; use open to go there"
}

// onLocalNet reports whether an address is of this machine or the local
// network.
func onLocalNet(ctx context.Context, address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		return true
	case "http", "https", "ws", "wss":
		return web.LocalHost(ctx, u.Hostname())
	}
	return false
}

// sameSite reports whether two web addresses are of one site: the same
// host, with or without www., on the same port, never from https to http.
func sameSite(a, b string) bool {
	x, err1 := url.Parse(a)
	y, err2 := url.Parse(b)
	if err1 != nil || err2 != nil || x.Host == "" || y.Host == "" {
		return false
	}
	host := func(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") }
	port := func(u *url.URL) string {
		if p := u.Port(); !(strings.EqualFold(u.Scheme, "http") && p == "80") && !(strings.EqualFold(u.Scheme, "https") && p == "443") {
			return p
		}
		return ""
	}
	if host(x) != host(y) || port(x) != port(y) {
		return false
	}
	from, to := strings.ToLower(x.Scheme), strings.ToLower(y.Scheme)
	return from == to && (to == "http" || to == "https") || from == "http" && to == "https"
}

// pageAnswer is what a function of the page script answers.
type pageAnswer struct {
	URL, Title                          string
	N, Index, Top, Height, View, Share  int
	From                                int // where a scroll started
	Across                              int // the view's width, as the page lays out
	Lines, Went, Options                []string
	Tight                               []string // what a page at a phone's width does not fit there
	Labels                              map[string]string
	Label, Secret, Over, Value          string
	X, Y                                float64
	OK, More, Gone, Hidden, Set, Frame  bool
	Disabled, Readonly, NoText, NotList bool

	doc int // the document it was asked of, as docs counts them
}

// errMoved is a page that went elsewhere under a call that changes it.
var errMoved = errors.New("the page went to another address meanwhile")

// js calls a function of the page script, loading it first where the
// document does not have it yet. Where the document goes away under the
// call, its successor is asked, unless the call changes the page.
func (r *openBrowser) js(ctx context.Context, fn string, args ...any) (pageAnswer, error) {
	list := make([]string, len(args))
	for i, a := range args {
		b, _ := json.Marshal(a)
		list[i] = string(b)
	}
	for try := 0; ; try++ {
		var ans pageAnswer
		world, doc, err := r.pageWorld(ctx)
		if err == nil {
			err = r.eval(ctx, world, "K."+fn+"("+strings.Join(list, ",")+")", &ans)
			if err != nil && movedOn(err) && (fn == "set" || fn == "pick") {
				return ans, errMoved
			}
		}
		if err == nil {
			ans.doc = doc
			r.mu.Lock()
			r.base = max(r.base, ans.N)
			r.mu.Unlock()
			return ans, nil
		}
		if ctx.Err() != nil || errors.Is(err, errBrowserGone) {
			return ans, err
		}
		if try == 20 || !movedOn(err) {
			return ans, fmt.Errorf("the page could not be used: %s", shortLine(err.Error(), 200))
		}
		r.mu.Lock()
		if r.world == world {
			r.world = 0
		}
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return ans, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// movedOn reports whether a call failed as its document went away.
func movedOn(err error) bool {
	s := strings.ToLower(err.Error())
	for _, part := range []string{"context", "navigated", "no frame", "not attached"} {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}

// pageWorld is the page script's context in the page's document, made on
// first use.
func (r *openBrowser) pageWorld(ctx context.Context) (world, doc int, err error) {
	r.mu.Lock()
	world, doc = r.world, r.docs
	base, frame := r.base, r.target
	r.mu.Unlock()
	if world != 0 {
		return world, doc, nil
	}
	var made struct{ ExecutionContextID int }
	if err := r.call(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": frame, "worldName": "kyro"}, &made); err != nil {
		return 0, doc, err
	}
	if err := r.eval(ctx, made.ExecutionContextID, fmt.Sprintf("void(globalThis.K=(%s)(%d))", pageScript, base), nil); err != nil {
		return 0, doc, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.docs != doc {
		return 0, doc, errors.New("navigated")
	}
	r.world = made.ExecutionContextID
	return r.world, doc, nil
}

func (r *openBrowser) eval(ctx context.Context, world int, expression string, out any) error {
	var got struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *pageException
	}
	if err := r.call(ctx, "Runtime.evaluate", map[string]any{"contextId": world, "expression": expression, "returnByValue": true}, &got); err != nil {
		return err
	}
	if e := got.ExceptionDetails; e != nil {
		return errors.New("script error: " + e.Exception.Description)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(got.Result.Value, out)
}

// settle waits until the page has loaded and is quiet, at most limit; a
// request open for long (a stream, a poll) is not waited for. It reports
// whether the page got quiet.
func (r *openBrowser) settle(ctx context.Context, limit time.Duration) (bool, error) {
	for start := time.Now(); ; {
		now := time.Now()
		r.mu.Lock()
		busy := r.loading || now.Sub(r.lastNet) < 300*time.Millisecond
		for _, q := range r.requests {
			busy = busy || q.page || now.Sub(q.start) < 2*time.Second
		}
		r.mu.Unlock()
		if took := now.Sub(start); took >= 150*time.Millisecond && !busy {
			return true, nil
		} else if took >= limit {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-r.cdp.gone:
			return false, errBrowserGone
		case <-time.After(40 * time.Millisecond):
		}
	}
}
