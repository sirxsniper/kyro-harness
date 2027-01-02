package provider

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Turn headers are request headers a program driving Kyro (kyro --rpc)
// gives with a prompt or a compaction, such as a token its model server
// reads per turn. While they are set, every request to a model server
// carries them: the turn's own stream, the helpers at work meanwhile
// (inline or in the background), a compaction and the side requests. They
// are set for one turn at a time and taken off when it ends, so a helper
// still at work after it sends none. They are never logged, never written
// to a session and never sent on a redirect to another host.

var (
	turnMu      sync.Mutex
	turnHeaders http.Header
	// turnNames are the names of every turn header set in this process: a
	// redirect drops them all, so one that comes after its turn ended (the
	// headers taken off meanwhile) still never carries a turn's header to
	// another host (kyro-agent review M-4).
	turnNames = map[string]bool{}
)

// MaxTurnHeaders is how many headers a turn may carry.
const MaxTurnHeaders = 4

// turnHeaderRefused are names a program may not set: the key, the
// conversation's id and what HTTP itself decides.
var turnHeaderRefused = map[string]bool{"Authorization": true, "Cookie": true, "Host": true, "X-Api-Key": true,
	http.CanonicalHeaderKey(affinityHeader): true, http.CanonicalHeaderKey(resumeHeader): true}

// CheckTurnHeaders checks headers a program gave for a turn and returns
// them as a header set: at most 4, each name X- and 1 to 64 letters,
// digits or dashes, each value 1 to 512 printable ASCII characters, none
// of Authorization, Cookie, Host, X-Api-Key or the headers Kyro sets
// itself. nil for none.
func CheckTurnHeaders(in map[string]string) (http.Header, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > MaxTurnHeaders {
		return nil, fmt.Errorf("at most %d headers, not %d", MaxTurnHeaders, len(in))
	}
	names := make([]string, 0, len(in))
	for n := range in {
		names = append(names, n)
	}
	sort.Strings(names)
	out := http.Header{}
	for _, n := range names {
		v := in[n]
		rest, ok := strings.CutPrefix(n, "X-")
		if !ok {
			rest, ok = strings.CutPrefix(n, "x-")
		}
		if !ok || rest == "" || len(rest) > 64 || strings.Trim(rest, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return nil, fmt.Errorf("header %q: a name is X- and 1 to 64 letters, digits or dashes", n)
		}
		key := http.CanonicalHeaderKey(n)
		if turnHeaderRefused[key] {
			return nil, fmt.Errorf("header %q is Kyro's own and cannot be set", n)
		}
		if out.Get(key) != "" {
			return nil, fmt.Errorf("header %q is given twice", n)
		}
		if v == "" || len(v) > 512 || strings.IndexFunc(v, func(r rune) bool { return r < 0x20 || r > 0x7e }) >= 0 {
			return nil, fmt.Errorf("header %q: a value is 1 to 512 printable ASCII characters", n)
		}
		out.Set(key, v)
	}
	return out, nil
}

// SetTurnHeaders makes h the headers every model request carries from now
// on; nil takes them off.
func SetTurnHeaders(h http.Header) {
	turnMu.Lock()
	defer turnMu.Unlock()
	if len(h) == 0 {
		turnHeaders = nil
		return
	}
	turnHeaders = h.Clone()
	for k := range h {
		turnNames[http.CanonicalHeaderKey(k)] = true
	}
}

// TurnHeaders are the headers set now (nil for none): a copy.
func TurnHeaders() http.Header {
	turnMu.Lock()
	defer turnMu.Unlock()
	if turnHeaders == nil {
		return nil
	}
	return turnHeaders.Clone()
}

// withTurnHeaders puts the turn's headers on a request.
func withTurnHeaders(req *http.Request) {
	for k, vs := range TurnHeaders() {
		req.Header[k] = vs
	}
}

// dropTurnHeaders takes the turn's headers off a request that goes to
// another host: every name a turn has set, whether or not a turn runs now.
func dropTurnHeaders(req *http.Request) {
	turnMu.Lock()
	names := make([]string, 0, len(turnNames))
	for k := range turnNames {
		names = append(names, k)
	}
	turnMu.Unlock()
	for _, k := range names {
		req.Header.Del(k)
	}
}
