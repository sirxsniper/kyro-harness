package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Tokens is the device's Kyro account sign-in: the access token to send
// now, and a new one after the console refused one. Fatal reports an
// error that no new try mends (not signed in, signed out, disabled).
type Tokens interface {
	Token(ctx context.Context) (string, error)
	Renew(ctx context.Context, used string) (string, error)
	Fatal(err error) bool
}

// Config is what a link needs.
type Config struct {
	Base      string // the console's address, as https://kyro.skynest.uk (a /v1 after it is cut)
	Hello     Hello  // the session id, title, folder, host and version
	Tokens    Tokens
	Transport http.RoundTripper
	UserAgent string
	Mirror    *Mirror
	// Deliver is called for every command but complete, in the order they
	// came, once the files a message names are downloaded (FileRef.Path).
	// Its result goes through Mirror.Ack.
	Deliver func(Command)
	// Complete answers a complete command (nil: refused).
	Complete func(Command) Ack
	// OnStatus is told each change of the link's status.
	OnStatus func(Status)
	Dir      string // where the page's pictures and small texts are saved
	// Uploads is where the page's other files are saved (a .zip, a binary,
	// a big file): the session's working folder's .kyro/uploads ("": with
	// the pictures, in Dir).
	Uploads string
	Log     io.Writer // the frames' types, seqs and close codes; never a token or any text (nil: none)
}

// The link's states.
const (
	Connecting = "connecting"
	Connected  = "connected"
	Retrying   = "retrying"
	Ended      = "ended"
)

// Status is how the link stands, for the status bar and /remote-control.
type Status struct {
	State     string
	URL       string
	Viewers   int
	Device    string
	RetryAt   time.Time
	Why       string // why it waits to try again, or why it ended
	EndedBy   string // off, quit, console, idle, replaced, signed_out, refused, too_many
	BadFrames int
	Since     time.Time // connected since
}

// Link is one remote-control session with the console: it connects, sends
// the mirror's changes, runs the page's commands, and connects again after
// a drop, until it is stopped or the console ends it.
type Link struct {
	cfg  Config
	base string
	up   *uploads

	mu       sync.Mutex
	status   Status
	stopWhy  string
	stopCh   chan struct{}
	stopOnce sync.Once
	done     chan struct{}

	// The events sent and not yet acked, and the seqs.
	smu      sync.Mutex
	seq      int64 // the next seq
	acked    int64 // the last seq the console acked
	unacked  []sent
	unackedN int
	overflow bool // events were dropped: the next connection starts with a snapshot

	first   bool        // no connection has been made yet
	serving atomic.Bool // a connection is open past its ready
	saidBye atomic.Bool // the bye went out to the console
	tok     string      // the access token in use
	tokMu   sync.Mutex
	blobs   string       // the remote's blobs_url
	fileMax atomic.Int64 // the console's largest file (ready.limits.blob_max)
	cmds    chan Command
	logMu   sync.Mutex
	q       *queue // this link's queue in the mirror (set as run starts)
}

// sent is an event sent and not yet acked.
type sent struct {
	seq  int64
	data []byte
	ack  *op // a result, sent again after a snapshot
}

// unackedMax is how much is kept for sending again (section 4).
const unackedMax = 8 << 20

// maxEvent is the largest event sent: one socket message (section 12).
const maxEvent = 1 << 20

// Start opens a link; it connects in the background.
func Start(cfg Config) *Link {
	base := strings.TrimRight(cfg.Base, "/")
	base = strings.TrimSuffix(base, "/v1")
	if cfg.UserAgent == "" {
		cfg.UserAgent = "KyroHarness"
	}
	l := &Link{cfg: cfg, base: base, up: newUploads(cfg.Transport, cfg.UserAgent), stopCh: make(chan struct{}), done: make(chan struct{}),
		seq: 1, first: true, cmds: make(chan Command, 64)}
	l.status = Status{State: Connecting}
	go l.worker()
	go l.run()
	return l
}

// Status is how the link stands now.
func (l *Link) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Stop ends remote control: a bye (why: off or quit), up to 2 seconds for
// the console to close, then the connection closes. It returns once the
// link has ended.
func (l *Link) Stop(why string) {
	l.stopOnce.Do(func() {
		l.mu.Lock()
		l.stopWhy = why
		l.mu.Unlock()
		close(l.stopCh)
	})
	select {
	case <-l.done:
	case <-time.After(5 * time.Second):
	}
}

// SaidBye reports whether the bye went out to the console: false when the
// link was stopped while it was not connected.
func (l *Link) SaidBye() bool { return l.saidBye.Load() }

// FileMax is the largest file the console takes (ready.limits.blob_max; 0
// before its ready).
func (l *Link) FileMax() int64 { return l.fileMax.Load() }

// Done is closed once the link has ended.
func (l *Link) Done() <-chan struct{} { return l.done }

func (l *Link) setStatus(f func(s *Status)) {
	l.mu.Lock()
	f(&l.status)
	s := l.status
	l.mu.Unlock()
	if l.cfg.OnStatus != nil {
		l.cfg.OnStatus(s)
	}
}

func (l *Link) logf(format string, a ...any) {
	if l.cfg.Log == nil {
		return
	}
	l.logMu.Lock()
	fmt.Fprintf(l.cfg.Log, time.Now().Format("2006-01-02 15:04:05.000")+" "+format+"\n", a...)
	l.logMu.Unlock()
}

// outcome is how one connection ended.
type outcome struct {
	stop       bool          // remote control ends
	endedBy    string        // and why, in a word
	why        string        // for the user
	retryAfter time.Duration // wait at least this long before the next try
	now        bool          // try again at once
	connected  time.Duration // how long it was connected
	bug        bool          // a protocol error of Kyro's
}

// run connects again and again until the link is stopped or ended.
func (l *Link) run() {
	defer close(l.done)
	l.q = l.cfg.Mirror.attach()
	defer l.cfg.Mirror.detach(l.q)
	attempt, bugs := 0, 0
	for {
		if l.stopping() {
			l.end("off", "")
			return
		}
		l.setStatus(func(s *Status) { s.State, s.Why = Connecting, "" })
		res := l.connect()
		if res.stop {
			l.end(res.endedBy, res.why)
			return
		}
		if res.bug {
			bugs++
			if bugs > 3 {
				l.end("refused", "Remote control stopped after repeated protocol errors: "+res.why)
				return
			}
		}
		if res.connected >= time.Minute {
			attempt = 0
		}
		wait := backoff(attempt)
		attempt++
		if res.retryAfter > wait {
			wait = res.retryAfter
		}
		if res.now {
			wait = 0
		}
		at := time.Now().Add(wait)
		l.setStatus(func(s *Status) { s.State, s.RetryAt, s.Why, s.Viewers = Retrying, at, res.why, 0 })
		l.logf("retry in %s: %s", wait.Round(time.Millisecond), res.why)
		select {
		case <-time.After(wait):
		case <-l.stopCh:
			l.end("off", "")
			return
		}
	}
}

// backoff is the wait before try n: 1, 2, 4, 8, 16, then 30 seconds, each
// give or take a fifth.
func backoff(n int) time.Duration {
	d := 30 * time.Second
	if n < 5 {
		d = time.Duration(1<<n) * time.Second
	}
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

func (l *Link) stopping() bool {
	select {
	case <-l.stopCh:
		return true
	default:
		return false
	}
}

func (l *Link) end(by, why string) {
	if by == "off" {
		l.mu.Lock()
		if l.stopWhy != "" {
			by = l.stopWhy
		}
		l.mu.Unlock()
	}
	l.logf("ended: %s", by)
	l.setStatus(func(s *Status) { s.State, s.EndedBy, s.Why, s.Viewers = Ended, by, why, 0 })
}

// token is the access token to send, renewed when renew is set.
func (l *Link) token(ctx context.Context, renew bool) (string, error) {
	l.tokMu.Lock()
	used := l.tok
	l.tokMu.Unlock()
	var t string
	var err error
	if renew && used != "" {
		t, err = l.cfg.Tokens.Renew(ctx, used)
	} else {
		t, err = l.cfg.Tokens.Token(ctx)
	}
	if err == nil {
		l.tokMu.Lock()
		l.tok = t
		l.tokMu.Unlock()
	}
	return t, err
}

// socketURL is the console's remote-control socket.
func (l *Link) socketURL() string {
	u := l.base + Path
	if strings.HasPrefix(u, "https://") {
		return "wss://" + strings.TrimPrefix(u, "https://")
	}
	return "ws://" + strings.TrimPrefix(u, "http://")
}

// connect makes one connection and serves it until it ends.
func (l *Link) connect() outcome {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-l.stopCh:
			// a connection being made stops at once; one made sends bye first
			if !l.serving.Load() {
				cancel()
			}
		case <-ctx.Done():
		}
	}()
	renewed := false
	for {
		tok, err := l.token(ctx, renewed)
		if err != nil {
			if l.cfg.Tokens.Fatal(err) {
				return outcome{stop: true, endedBy: "signed_out", why: err.Error()}
			}
			return outcome{why: err.Error()}
		}
		h := http.Header{}
		h.Set("Authorization", "Bearer "+tok)
		h.Set("User-Agent", l.cfg.UserAgent)
		l.logf("connecting")
		conn, err := Dial(ctx, l.socketURL(), DialOptions{Header: h, Subprotocol: Subprotocol, Transport: l.cfg.Transport, MaxMessage: 4 << 20})
		if err != nil {
			var he *HandshakeError
			if !errors.As(err, &he) {
				if l.stopping() {
					return outcome{stop: true, endedBy: "off"}
				}
				return outcome{why: "cannot reach the console: " + shortErr(err)}
			}
			l.logf("refused: %d %s", he.Status, he.Code)
			res, again := l.refused(he, renewed)
			if again {
				renewed = true
				continue
			}
			return res
		}
		return l.serve(ctx, conn)
	}
}

// refused is what a refused handshake means (section 2); again: renew the
// token and connect at once.
func (l *Link) refused(he *HandshakeError, renewed bool) (outcome, bool) {
	msg := he.Message
	switch {
	case he.Status == http.StatusUnauthorized:
		if !renewed && strings.Contains(he.WWWAuthenticate, "invalid_token") {
			return outcome{}, true
		}
		return outcome{stop: true, endedBy: "signed_out", why: product.Say("The console did not take this device's sign-in. Sign in again with kyro login.")}, false
	case he.Status == http.StatusForbidden && he.Code == "device_required":
		return outcome{stop: true, endedBy: "refused", why: product.Say(NeedsSignIn)}, false
	case he.Status == http.StatusForbidden && he.Code == "two_step_required":
		return outcome{stop: true, endedBy: "refused", why: "Turn on two-step sign-in on the console (Profile › Security) to use remote control."}, false
	case he.Status == http.StatusForbidden:
		if msg == "" {
			msg = "The console refused remote control (" + he.Code + ")."
		}
		return outcome{stop: true, endedBy: "refused", why: msg}, false
	case he.Status == http.StatusNotFound:
		return outcome{stop: true, endedBy: "refused", why: "This console has no remote control."}, false
	case he.Status == http.StatusTooManyRequests:
		return outcome{retryAfter: max(he.RetryAfter, 10*time.Second), why: "the console asks to wait"}, false
	case he.Status == http.StatusServiceUnavailable && he.Code == "not_set_up":
		return outcome{stop: true, endedBy: "refused", why: "The console is not set up."}, false
	case he.Status >= 500:
		return outcome{retryAfter: he.RetryAfter, why: "the console is busy or restarting"}, false
	}
	if msg == "" {
		msg = fmt.Sprintf("The console refused remote control (%d %s).", he.Status, he.Code)
	}
	return outcome{stop: true, endedBy: "refused", why: msg}, false
}

// NeedsSignIn is what Kyro says when the server is used with an API key.
const NeedsSignIn = "Remote control needs the Kyro account sign-in. Sign in with kyro login (or /connect › Sign in with your Kyro account), then turn it on again."

// frame is one frame from the console, as the reader hands it on.
type frame struct {
	Type          string          `json:"type"`
	Seq           *int64          `json:"seq"`
	Count         int             `json:"count"`
	Code          string          `json:"code"`
	Message       string          `json:"message"`
	Blobs         []string        `json:"blobs"`
	AuthExpiresAt string          `json:"auth_expires_at"`
	raw           json.RawMessage `json:"-"`
}

// serve runs one connection: hello, ready, then the events out and the
// console's frames in, until it ends.
func (l *Link) serve(ctx context.Context, conn *Conn) outcome {
	defer conn.Abort()
	start := time.Now()
	acked := l.ackedSeq()
	if err := l.write(conn, Hello{Session: l.cfg.Hello.Session, ResumeFrom: acked, Title: l.cfg.Hello.Title, Folder: l.cfg.Hello.Folder,
		Host: l.cfg.Hello.Host, Version: l.cfg.Hello.Version, App: l.cfg.Hello.App}, "hello"); err != nil {
		return outcome{why: "the connection dropped"}
	}
	// The first frame is ready.
	readyCh := make(chan []byte, 1)
	errCh := make(chan error, 1)
	go func() {
		b, err := conn.ReadMessage()
		if err != nil {
			errCh <- err
			return
		}
		readyCh <- b
	}()
	var ready Ready
	select {
	case b := <-readyCh:
		var head struct {
			Type string `json:"type"`
		}
		json.Unmarshal(b, &head)
		if head.Type != "ready" {
			l.logf("first frame %s, not ready", head.Type)
			return outcome{why: "the console's first answer was not ready", bug: true}
		}
		if err := json.Unmarshal(b, &ready); err != nil {
			return outcome{why: "the console's ready could not be read", bug: true}
		}
	case err := <-errCh:
		return l.closed(err, 0)
	case <-time.After(20 * time.Second):
		return outcome{why: "the console did not answer hello"}
	case <-l.stopCh:
		return outcome{stop: true, endedBy: "off"}
	}
	l.serving.Store(true)
	defer l.serving.Store(false)
	if ready.Limits.MaxMessage == 0 {
		ready.Limits = DefaultLimits
	}
	if ready.Limits.BlobMax <= 0 {
		ready.Limits.BlobMax = DefaultLimits.BlobMax
	}
	l.fileMax.Store(int64(ready.Limits.BlobMax))
	l.blobs = onConsole(l.base, ready.BlobsURL) // where Kyro reaches the console, not its public name
	if !ready.BlobsKept {
		l.up.forget()
	}
	l.logf("ready: resume_from %d, need_snapshot %v, blobs_kept %v, viewers %d", ready.ResumeFrom, ready.NeedSnapshot, ready.BlobsKept, ready.Viewers)
	l.setStatus(func(s *Status) {
		s.State, s.URL, s.Viewers, s.Device, s.Why, s.Since = Connected, ready.URL, ready.Viewers, ready.Device, "", time.Now()
	})

	// What the console holds decides what is sent again (section 9).
	snapshotWhy := l.resume(ready)
	if l.first {
		snapshotWhy, l.first = "start", false
	}
	if snapshotWhy == "" && !ready.BlobsKept {
		// The console kept the transcript but none of its files: every
		// file it refers to goes again.
		var all []any
		for _, b := range l.cfg.Mirror.allBlobs() {
			all = append(all, b)
		}
		l.uploadFor(ctx, all)
	}
	// The reader hands the console's frames on.
	in := make(chan frame, 256)
	readErr := make(chan error, 1)
	served := make(chan struct{}) // closed as serve returns: the reader hands nothing more on
	defer close(served)
	go l.read(conn, in, readErr, served)
	// Pings, every ping_s.
	pingErr := make(chan error, 1)
	pingStop := make(chan struct{})
	defer close(pingStop)
	go func() {
		every := time.Duration(max(ready.Limits.PingS, 5)) * time.Second
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if err := conn.Ping(10 * time.Second); err != nil {
					pingErr <- err
					return
				}
			case <-pingStop:
				return
			}
		}
	}()
	// The access token is refreshed before it ends, and sent in an auth frame.
	authAt := authTime(ready.AuthExpiresAt)
	l.tokMu.Lock()
	sentTok := l.tok // the token this connection was made with
	l.tokMu.Unlock()
	authTimer := time.NewTimer(time.Until(authAt))
	defer authTimer.Stop()

	if snapshotWhy == "" {
		if err := l.resend(conn); err != nil {
			return outcome{why: "the connection dropped", connected: time.Since(start)}
		}
	} else if err := l.sendSnapshot(ctx, conn, snapshotWhy, ready.Limits, nil); err != nil {
		return outcome{why: "the connection dropped", connected: time.Since(start)}
	}
	// What the mirror queued goes every 100 ms, so streamed text gathers
	// into one append per item and tick; state at most every 250 ms.
	flush := time.NewTicker(100 * time.Millisecond)
	defer flush.Stop()
	lastState := time.Time{}
	var heldParts map[string]any
	for {
		select {
		case <-flush.C:
		case f := <-in:
			switch f.Type {
			case "resync":
				l.logf("resync")
				if err := l.sendSnapshot(ctx, conn, "resync", ready.Limits, nil); err != nil {
					return outcome{why: "the connection dropped", connected: time.Since(start)}
				}
			case "auth_ok":
				authTimer.Reset(time.Until(authTime(f.AuthExpiresAt)))
			case "error":
				l.consoleError(f)
			}
			continue
		case err := <-readErr:
			return l.closed(err, time.Since(start))
		case <-pingErr:
			l.logf("no pong")
			return outcome{why: "the console stopped answering", connected: time.Since(start)}
		case <-authTimer.C:
			tok, err := l.token(ctx, false)
			if err != nil {
				if l.cfg.Tokens.Fatal(err) {
					return outcome{stop: true, endedBy: "signed_out", why: err.Error()}
				}
				authTimer.Reset(30 * time.Second)
				continue
			}
			if tok == sentTok {
				authTimer.Reset(15 * time.Second) // not refreshed yet: soon again
				continue
			}
			sentTok = tok
			b, _ := json.Marshal(map[string]string{"type": "auth", "token": tok})
			if conn.WriteText(b) != nil {
				return outcome{why: "the connection dropped", connected: time.Since(start)}
			}
			l.logf("auth sent")
			authTimer.Reset(time.Minute) // until auth_ok says the new end
			continue
		case <-l.stopCh:
			l.flushOps(ctx, conn, ready.Limits, &heldParts, true) //nolint:errcheck // bye follows either way
			l.bye(conn, readErr)
			return outcome{stop: true, endedBy: "off"}
		}
		due := time.Since(lastState) >= 250*time.Millisecond
		sentState, err := l.flushOps(ctx, conn, ready.Limits, &heldParts, due)
		if err != nil {
			return outcome{why: "the connection dropped", connected: time.Since(start)}
		}
		if sentState {
			lastState = time.Now()
		}
	}
}

// authTime is when to refresh: shortly before the token's last 5 minutes.
func authTime(at string) time.Time {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return time.Now().Add(10 * time.Minute)
	}
	return t.Add(-290 * time.Second)
}

// closed is how a connection the console (or the network) closed ends.
func (l *Link) closed(err error, connected time.Duration) outcome {
	var ce *CloseError
	if !errors.As(err, &ce) {
		return outcome{why: "the connection dropped", connected: connected}
	}
	l.logf("closed: %d", ce.Code)
	why := ce.Reason
	switch ce.Code {
	case 1000:
		return outcome{stop: true, endedBy: "off", why: why, connected: connected}
	case 4000:
		return outcome{stop: true, endedBy: "console", why: "Remote control was ended on the console.", connected: connected}
	case 4001:
		return outcome{stop: true, endedBy: "idle", why: "Remote control ended after 24 hours without activity.", connected: connected}
	case 4002:
		return outcome{stop: true, endedBy: "replaced", why: "Another connection for this session took over remote control.", connected: connected}
	case 4400:
		return outcome{stop: true, endedBy: "refused", why: "The console refused Kyro's hello: " + why, connected: connected}
	case 4403:
		if why == "" {
			why = "the device was signed out"
		}
		return outcome{stop: true, endedBy: "signed_out", why: "Remote control ended: " + why + ".", connected: connected}
	case 4429:
		return outcome{stop: true, endedBy: "too_many", why: "Too many remote sessions are open for this account: end one on the console first.", connected: connected}
	case 4401:
		return outcome{now: true, why: "the sign-in is being refreshed", connected: connected}
	case 1002, 1003, 1007, 1009:
		return outcome{bug: true, why: fmt.Sprintf("a protocol error (%d)", ce.Code), connected: connected}
	}
	if why == "" {
		why = "the connection dropped"
	}
	return outcome{why: why, connected: connected}
}

// read hands the console's frames on; commands go to the worker. It ends
// with the connection, or once served is closed.
func (l *Link) read(conn *Conn, in chan<- frame, errc chan<- error, served <-chan struct{}) {
	for {
		b, err := conn.ReadMessage()
		if err != nil {
			errc <- err
			return
		}
		var f frame
		if json.Unmarshal(b, &f) != nil {
			continue
		}
		switch f.Type {
		case "ack":
			if f.Seq != nil {
				l.ackTo(*f.Seq)
			}
		case "viewers":
			l.setStatus(func(s *Status) { s.Viewers = f.Count })
		case "resync", "auth_ok", "error":
			select {
			case in <- f:
			case <-served:
				return
			}
		case "send_message", "run_command", "set_control", "answer", "stop", "take_back", "answer_now", "complete", "cancel_queued":
			var c Command
			if json.Unmarshal(b, &c) != nil || !ValidID(c.ID) {
				continue
			}
			if l.cfg.Mirror.seen.has(c.ID) { // run in this session, by this link or an earlier one
				l.logf("command again, not run twice: %s", c.Type)
				continue
			}
			l.cfg.Mirror.seen.add(c.ID)
			l.logf("command: %s", c.Type)
			select {
			case l.cmds <- c:
			default:
				l.cfg.Mirror.Ack(Refuse(c.ID, "Kyro is busy with earlier commands; try again in a moment."))
			}
		}
	}
}

// consoleError takes an error frame: a file the console does not hold is
// uploaded again with the items that refer to it.
func (l *Link) consoleError(f frame) {
	seq := "-"
	if f.Seq != nil {
		seq = fmt.Sprint(*f.Seq)
	}
	l.logf("error: %s at %s %v", f.Code, seq, f.Blobs)
	switch f.Code {
	case "bad_frame":
		l.setStatus(func(s *Status) { s.BadFrames++ })
		l.logf("bad frame: %s", firstLine(f.Message))
	case "blob_missing":
		l.cfg.Mirror.resendWith(l.q, l.up.lost(f.Blobs)) // never for a local-only file (a song)
	}
}

// worker runs the commands in order: a message's files are downloaded
// first; a completion is answered here, at once.
func (l *Link) worker() {
	for {
		select {
		case c := <-l.cmds:
			l.runCommand(c)
		case <-l.done:
			return
		}
	}
}

func (l *Link) runCommand(c Command) {
	if c.Type == "complete" {
		a := Refuse(c.ID, "Kyro offers no completions of that kind.")
		if l.cfg.Complete != nil {
			a = l.cfg.Complete(c)
		}
		a.CommandID = c.ID
		l.cfg.Mirror.Ack(a)
		return
	}
	if c.Type == "send_message" {
		// A big file takes its time: two minutes, and a second more for
		// each 256 KiB the page says the files have.
		var size int64
		for _, list := range [][]FileRef{c.Attachments, c.Pastes} {
			for _, f := range list {
				size += max(f.Size, 0)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute+time.Duration(size>>18)*time.Second)
		most := l.fileMax.Load()
		if most <= 0 {
			most = int64(DefaultLimits.BlobMax)
		}
		for j, list := range [][]FileRef{c.Attachments, c.Pastes} {
			uploads := l.cfg.Uploads
			if j == 1 {
				uploads = "" // a pasted text is a text: never a file of its own
			}
			for i := range list {
				f := &list[i]
				tok, err := l.token(ctx, false)
				if err == nil {
					err = download(ctx, l.up.dl, l.base, tok, l.cfg.UserAgent, l.cfg.Dir, uploads, most, f)
					var he *url.Error
					if err != nil && errors.As(err, &he) {
						err = errors.New("the file could not be downloaded")
					}
					if err == nil {
						l.up.held(f.Blob) // the items refer to it; sent again only when the console lost it
					}
				}
				f.Err = err
			}
		}
		cancel()
	}
	if l.cfg.Deliver != nil {
		l.cfg.Deliver(c)
	}
}

// ackedSeq is the last seq the console acked.
func (l *Link) ackedSeq() int64 {
	l.smu.Lock()
	defer l.smu.Unlock()
	return l.acked
}

// ackTo drops every event up to seq.
func (l *Link) ackTo(seq int64) {
	l.smu.Lock()
	defer l.smu.Unlock()
	if seq > l.acked {
		l.acked = seq
	}
	i := 0
	for i < len(l.unacked) && l.unacked[i].seq <= seq {
		l.unackedN -= len(l.unacked[i].data)
		i++
	}
	l.unacked = append(l.unacked[:0:0], l.unacked[i:]...)
}

// resume drops what the console holds and says whether a snapshot must
// come first (its reason), else what is still held is sent again.
func (l *Link) resume(r Ready) string {
	l.smu.Lock()
	defer l.smu.Unlock()
	if r.ResumeFrom > l.acked {
		l.acked = r.ResumeFrom
	}
	i := 0
	for i < len(l.unacked) && l.unacked[i].seq <= r.ResumeFrom {
		l.unackedN -= len(l.unacked[i].data)
		i++
	}
	l.unacked = append(l.unacked[:0:0], l.unacked[i:]...)
	if l.seq <= r.ResumeFrom {
		// A new process for a session the console holds: it goes on past
		// the console's seq, with a snapshot.
		l.seq = r.ResumeFrom + 1
		return "start"
	}
	switch {
	case r.NeedSnapshot, l.overflow:
		return "start"
	case len(l.unacked) > 0 && l.unacked[0].seq != r.ResumeFrom+1:
		return "resync"
	case len(l.unacked) == 0 && l.seq != r.ResumeFrom+1:
		return "resync"
	}
	return ""
}

// resend sends again every event the console has not acked, in order.
func (l *Link) resend(conn *Conn) error {
	l.smu.Lock()
	list := append([]sent(nil), l.unacked...)
	l.smu.Unlock()
	for _, s := range list {
		if err := conn.WriteText(s.data); err != nil {
			return err
		}
	}
	if len(list) > 0 {
		l.logf("sent again: %d events from seq %d", len(list), list[0].seq)
	}
	return nil
}

// write sends a frame that has no seq.
func (l *Link) write(conn *Conn, v any, what string) error {
	m := map[string]any{}
	b, _ := json.Marshal(v)
	json.Unmarshal(b, &m)
	m["type"] = what
	b, err := marshal(m)
	if err != nil {
		return err
	}
	return conn.WriteText(b)
}

// event sends one event with the next seq and keeps it until acked.
func (l *Link) event(conn *Conn, ev map[string]any, ack *op) error {
	l.smu.Lock()
	seq := l.seq
	ev["seq"] = seq
	b, err := marshal(ev)
	if err != nil {
		l.smu.Unlock()
		return nil // never sent: nothing in it can be written
	}
	if len(b) > maxEvent {
		// More than one message holds (shrink found nothing more to make
		// a file): the console would close the socket (1009) and refuse
		// it again after every reconnect, so it is left out.
		l.smu.Unlock()
		l.logf("left out: %s of %d bytes", ev["type"], len(b))
		return nil
	}
	l.seq++
	l.unacked = append(l.unacked, sent{seq: seq, data: b, ack: ack})
	l.unackedN += len(b)
	if l.unackedN > unackedMax {
		// Too much unacked: dropped, and the next connection begins with
		// a snapshot.
		l.unacked, l.unackedN, l.overflow = nil, 0, true
	}
	l.smu.Unlock()
	l.logf("sent %s %d", ev["type"], seq)
	return conn.WriteText(b)
}

// uploadFor uploads the files v refers to that the console does not hold.
func (l *Link) uploadFor(ctx context.Context, v any) {
	want := map[string]*Blob{}
	blobsIn(v, want)
	if len(want) == 0 || l.blobs == "" {
		return
	}
	miss := l.up.missing(want)
	if len(miss) == 0 {
		return
	}
	l.up.send(ctx, l.blobs, func(renew bool) (string, error) { return l.token(ctx, renew) }, func() { l.freeRoom(ctx) }, miss)
}

// freeRoom deletes the files on the console that no item or state refers to
// any more.
func (l *Link) freeRoom(ctx context.Context) {
	used := l.cfg.Mirror.allBlobs()
	l.up.mu.Lock()
	var gone []string
	for sha := range l.up.has {
		if used[sha] == nil {
			gone = append(gone, sha)
			delete(l.up.has, sha)
		}
	}
	l.up.mu.Unlock()
	tok, err := l.token(ctx, false)
	if err != nil {
		return
	}
	for _, sha := range gone {
		remove(ctx, l.up.c, l.blobs, tok, l.cfg.UserAgent, sha)
	}
}

// sendSnapshot sends the whole transcript and state: the oldest items that
// fit one message in it, the rest as item_add events after it; then the
// results that were waiting: those sent and not acked, those taken from the
// queue with the snapshot's request (pending), and those queued since.
func (l *Link) sendSnapshot(ctx context.Context, conn *Conn, reason string, lim Limits, pending []*op) error {
	s := l.cfg.Mirror.snapshot(l.q)
	l.smu.Lock()
	// What was sent and not acked is in the snapshot, but the results.
	var acks []*op
	for _, u := range l.unacked {
		if u.ack != nil {
			acks = append(acks, u.ack)
		}
	}
	l.unacked, l.unackedN, l.overflow = nil, 0, false
	l.smu.Unlock()
	acks = append(acks, keepAcks(pending)...)
	acks = append(acks, s.acks...)
	l.uploadFor(ctx, s.state)
	room := min(lim.MaxMessage, 1<<20) - 64<<10
	stateJS, _ := marshal(s.state)
	used := len(stateJS) + 256
	var in, after []Item
	for i, it := range s.items {
		b, _ := marshal(itemFrame(it))
		if len(after) == 0 && used+len(b)+1 <= room {
			in = append(in, it)
			used += len(b) + 1
			continue
		}
		after = s.items[i:]
		break
	}
	l.uploadFor(ctx, itemsValue(in))
	items := make([]any, 0, len(in))
	for _, it := range in {
		items = append(items, itemFrame(it))
	}
	ev := map[string]any{"type": "snapshot", "reason": reason, "omitted": s.omitted, "items": items}
	if len(s.state) > 0 {
		ev["state"] = s.state
	}
	if err := l.event(conn, ev, nil); err != nil {
		return err
	}
	for _, it := range after {
		ev := itemFrame(it)
		ev["type"] = "item_add"
		ev = shrink(ev, lim)
		l.uploadFor(ctx, ev["fields"]) // the files shrink made too
		if err := l.event(conn, ev, nil); err != nil {
			return err
		}
	}
	for _, a := range acks {
		if err := l.event(conn, ackFrame(a.Ack), a); err != nil {
			return err
		}
	}
	return nil
}

func itemsValue(items []Item) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = map[string]any(it.Fields)
	}
	return out
}

// itemFrame is an item as a snapshot or an item_add carries it.
func itemFrame(it Item) map[string]any {
	m := map[string]any{"id": it.ID, "kind": it.Kind, "fields": map[string]any(it.Fields)}
	if it.Parent != "" {
		m["parent"] = it.Parent
	}
	return m
}

func ackFrame(a *Ack) map[string]any {
	b, _ := json.Marshal(a)
	m := map[string]any{}
	json.Unmarshal(b, &m)
	m["type"] = "command_ack"
	if a.Result != nil {
		m["result"] = a.Result // as it is: its blobs are written where a viewer reads them (Blobs)
	}
	return m
}

// flushOps sends what the mirror queued, and the state parts that changed
// when state is due (at most every 250 ms; parts held back meanwhile wait
// in held).
func (l *Link) flushOps(ctx context.Context, conn *Conn, lim Limits, held *map[string]any, state bool) (sentState bool, err error) {
	ops, snapshot, parts := l.cfg.Mirror.take(l.q)
	if snapshot != "" {
		*held = nil // the snapshot holds the whole state and items, but not the results taken with it
		return true, l.sendSnapshot(ctx, conn, snapshot, lim, ops)
	}
	for _, o := range ops {
		ev := opFrame(o)
		if ev == nil {
			continue
		}
		if o.Fields != nil {
			ev = shrink(ev, lim)
			l.uploadFor(ctx, ev["fields"]) // the item's files and those shrink made
		}
		var ack *op
		if o.Type == "command_ack" {
			ack = o
		}
		if o.Type == "item_append" && len(o.Text) > lim.MaxMessage/2 {
			for _, piece := range pieces(o.Text, lim.MaxMessage/4) {
				if err := l.event(conn, map[string]any{"type": "item_append", "id": o.ID, "field": o.Field, "text": piece}, nil); err != nil {
					return false, err
				}
			}
			continue
		}
		if err := l.event(conn, ev, ack); err != nil {
			return false, err
		}
	}
	if len(parts) > 0 {
		if *held == nil {
			*held = map[string]any{}
		}
		for k, v := range parts {
			(*held)[k] = v
		}
	}
	if state && len(*held) > 0 {
		ev := map[string]any{"type": "state"}
		for k, v := range *held {
			ev[k] = v
		}
		l.uploadFor(ctx, *held)
		*held = nil
		if err := l.event(conn, ev, nil); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// opFrame is a queued op as its event.
func opFrame(o *op) map[string]any {
	switch o.Type {
	case "item_add":
		m := map[string]any{"type": o.Type, "id": o.ID, "kind": o.Kind, "fields": map[string]any(o.Fields)}
		if o.Parent != "" {
			m["parent"] = o.Parent
		}
		return m
	case "item_update":
		fields := map[string]any{}
		for k, v := range o.Fields {
			fields[k] = v
		}
		return map[string]any{"type": o.Type, "id": o.ID, "fields": fields}
	case "item_append":
		return map[string]any{"type": o.Type, "id": o.ID, "field": o.Field, "text": o.Text}
	case "item_remove", "item_truncate":
		return map[string]any{"type": o.Type, "id": o.ID}
	case "command_ack":
		return ackFrame(o.Ack)
	}
	return nil
}

// shrink makes an event fit one message: its largest fields become text
// files, a text as itself and a list or a map (a call's input with a
// file's whole content in it) as its JSON, until the event's JSON fits.
// What is measured is the JSON itself, escapes included.
func shrink(ev map[string]any, lim Limits) map[string]any {
	room := min(lim.MaxMessage, 1<<20) - 32<<10
	f, ok := ev["fields"].(map[string]any)
	if !ok || textLen(f)*6 < room {
		return ev // small: even all escapes would fit
	}
	for {
		b, err := marshal(ev)
		if err != nil || len(b) <= room {
			return ev
		}
		key, n := "", 0
		for k, v := range f {
			switch v.(type) {
			case *Blob, Ref, nil:
				continue
			}
			vb, _ := marshal(v)
			if len(vb) > n {
				key, n = k, len(vb)
			}
		}
		if n < 4096 {
			return ev
		}
		g := map[string]any{}
		for k, v := range f {
			g[k] = v
		}
		if s, ok := f[key].(string); ok {
			g[key] = TextBlob(s, key+".txt")
		} else {
			g[key] = TextBlob(jsonText(f[key]), key+".json")
		}
		f = g
		ev["fields"] = f
	}
}

// pieces cuts s into parts of at most n bytes, at character boundaries.
func pieces(s string, n int) []string {
	var out []string
	for len(s) > n {
		cut := n
		for cut > 0 && !utf8RuneStart(s[cut]) {
			cut--
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	return append(out, s)
}

func utf8RuneStart(b byte) bool { return b&0xc0 != 0x80 }

// bye ends the session on the console: it acks and closes with 1000; up to
// 2 seconds are given for that.
func (l *Link) bye(conn *Conn, readErr <-chan error) {
	l.mu.Lock()
	why := l.stopWhy
	l.mu.Unlock()
	if why != "quit" {
		why = "off"
	}
	if l.event(conn, map[string]any{"type": "bye", "why": why}, nil) != nil {
		return
	}
	l.saidBye.Store(true)
	select {
	case <-readErr:
	case <-time.After(2 * time.Second):
		conn.Close(1000, "Remote control ended in the terminal")
	}
}

// shortErr is an error in a few words.
func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && len(s)-i < 80 {
		s = s[i+2:]
	}
	return cutRunes(s, 120)
}

// seenIDs are the last command ids run, so a command sent again after a
// reconnect is never run twice.
type seenIDs struct {
	mu    sync.Mutex
	max   int
	order []string
	set   map[string]bool
}

func newSeen(n int) *seenIDs { return &seenIDs{max: n, set: map[string]bool{}} }

func (s *seenIDs) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set[id]
}

func (s *seenIDs) add(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set[id] {
		return
	}
	s.set[id] = true
	s.order = append(s.order, id)
	if len(s.order) > s.max {
		delete(s.set, s.order[0])
		s.order = s.order[1:]
	}
}
