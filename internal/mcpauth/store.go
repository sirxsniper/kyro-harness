package mcpauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/flock"
)

// A sign-in is kept in the same key store as the API keys, never in a
// settings file. It is one line of text, cut into entries small enough for
// every store: mcp:<server>, mcp:<server>:2 and so on. The first says how
// many there are and holds a check, so one half written is never used.

// KeyStore is where the sign-ins are kept.
type KeyStore struct {
	Get    func(name string) string
	Set    func(name, value string) error
	Delete func(name string) error
}

// Keys is Kyro's key store; tests put their own in its place.
var Keys = KeyStore{
	Get:    func(name string) string { return config.GetKey(name, "") },
	Set:    config.SetKey,
	Delete: config.DeleteKey,
}

const (
	keyPrefix  = "mcp:"
	entryBytes = 2000 // Windows Credential Manager takes 2560
	maxEntries = 32
)

// IsKey reports whether a name in the key store is part of a sign-in kept
// here.
func IsKey(name string) bool { return strings.HasPrefix(name, keyPrefix) }

func keyName(server string, i int) string {
	n := keyPrefix + url.QueryEscape(server)
	if i > 1 {
		n += ":" + strconv.Itoa(i)
	}
	return n
}

// record is a sign-in as it is kept.
type record struct {
	server          string // urlHash of the only server the tokens are sent to
	resource        string // what the tokens were asked for
	endpoint        string // where they are renewed
	client, secret  string // Kyro as that server knows it
	auth            string // how the secret is sent
	access, refresh string
	expires         int64 // unix time to renew it at; 0 = not said
	near            bool  // the server is on this computer or network
}

func (r *record) expired() bool { return r.expires > 0 && time.Now().Unix() >= r.expires }

// usable reports a sign-in that works now or can be renewed.
func (r *record) usable() bool { return r != nil && (r.refresh != "" || !r.expired()) }

func urlHash(address string) string {
	h := sha256.Sum256([]byte(address))
	return hex.EncodeToString(h[:])
}

func (r *record) encode() string {
	v := url.Values{}
	for k, s := range map[string]string{"server": r.server, "resource": r.resource, "endpoint": r.endpoint,
		"client": r.client, "secret": r.secret, "auth": r.auth, "access": r.access, "refresh": r.refresh} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if r.expires > 0 {
		v.Set("expires", strconv.FormatInt(r.expires, 10))
	}
	if r.near {
		v.Set("near", "1")
	}
	return v.Encode()
}

func decode(s string) *record {
	v, err := url.ParseQuery(s)
	if err != nil || v.Get("access") == "" {
		return nil
	}
	r := &record{server: v.Get("server"), resource: v.Get("resource"), endpoint: v.Get("endpoint"), client: v.Get("client"),
		secret: v.Get("secret"), auth: v.Get("auth"), access: v.Get("access"), refresh: v.Get("refresh"), near: v.Get("near") == "1"}
	r.expires, _ = strconv.ParseInt(v.Get("expires"), 10, 64)
	return r
}

func check(s string) string { return urlHash(s)[:8] }

// load reads a server's sign-in; nil when there is none, or when it was
// made for another address than the server has now.
func load(s Server) *record {
	for try := 0; ; try++ {
		text, half := readEntries(s.Name)
		if !half || try == 3 {
			if r := decode(text); r != nil && r.server == urlHash(s.URL) {
				return r
			}
			return nil
		}
		time.Sleep(100 * time.Millisecond) // another Kyro is writing it
	}
}

// readEntries puts a sign-in's entries together; half says they do not
// belong together.
func readEntries(server string) (text string, half bool) {
	first := Keys.Get(keyName(server, 1))
	if first == "" {
		return "", false
	}
	n, sum, rest := head(first)
	if n == 0 {
		return "", false
	}
	for i := 2; i <= n; i++ {
		rest += Keys.Get(keyName(server, i))
	}
	if check(rest) != sum {
		return "", true
	}
	return rest, false
}

// head reads the first entry: how many there are, the check, and the text.
func head(first string) (n int, sum, text string) {
	p := strings.SplitN(first, ".", 3)
	if len(p) != 3 {
		return 0, "", ""
	}
	n, err := strconv.Atoi(p[0])
	if err != nil || n < 1 || n > maxEntries {
		return 0, "", ""
	}
	return n, p[1], p[2]
}

// save keeps a sign-in in the place of the one the server had.
func save(s Server, r *record) error {
	text := r.encode()
	sum := check(text)
	const headBytes = 16
	n := (len(text) + headBytes + entryBytes - 1) / entryBytes
	if n > maxEntries {
		return errors.New("the sign-in server gave tokens too long to keep")
	}
	before, _, _ := head(Keys.Get(keyName(s.Name, 1)))
	cut := min(entryBytes-headBytes, len(text))
	first, rest := fmt.Sprintf("%d.%s.%s", n, sum, text[:cut]), text[cut:]
	for i := 2; i <= n; i++ {
		cut = min(entryBytes, len(rest))
		if err := Keys.Set(keyName(s.Name, i), rest[:cut]); err != nil {
			return err
		}
		rest = rest[cut:]
	}
	if err := Keys.Set(keyName(s.Name, 1), first); err != nil {
		return err
	}
	for i := n + 1; i <= before; i++ {
		Keys.Delete(keyName(s.Name, i))
	}
	return nil
}

// drop removes a server's sign-in; had says there was one.
func drop(server string) (had bool, err error) {
	first := Keys.Get(keyName(server, 1))
	if first == "" {
		return false, nil
	}
	n, _, _ := head(first)
	for i := max(n, 1); i >= 1; i-- { // the first last: it says how many there are
		if e := Keys.Delete(keyName(server, i)); e != nil && err == nil {
			err = e
		}
	}
	return true, err
}

// SignedIn reports whether a server has a sign-in that can be used.
func SignedIn(s Server) bool { return load(s).usable() }

// Forget removes a server's sign-in, whatever address it was made for. had
// says there was one.
func Forget(server string) (had bool, err error) {
	unlock := lock(context.Background(), server)
	defer unlock()
	return drop(server)
}

// ForgetFor is Forget for the sign-in of this address only: another server
// of the same name keeps its own.
func ForgetFor(s Server) (had bool, err error) {
	unlock := lock(context.Background(), s.Name)
	defer unlock()
	if load(s) == nil {
		return false, nil
	}
	return drop(s.Name)
}

// lockWait is how long a Kyro waits for another that renews the same
// sign-in; it then goes on without the lock, as one that hangs must not
// stop the others.
const lockWait = 25 * time.Second

// lock keeps other Kyros away from a server's sign-in until the returned
// function is called: a token to renew with works once, so two must not use
// it at the same time.
func lock(ctx context.Context, server string) (unlock func()) {
	none := func() {}
	dir := config.Path("mcp-signin")
	if os.MkdirAll(dir, 0o700) != nil {
		return none
	}
	f, err := os.OpenFile(filepath.Join(dir, urlHash(server)[:16]+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return none
	}
	for end := time.Now().Add(lockWait); ; {
		ok, err := flock.Lock(f)
		if ok && err == nil {
			return func() { flock.Unlock(f); f.Close() }
		}
		if err != nil || time.Now().After(end) || ctx.Err() != nil {
			f.Close()
			return none
		}
		time.Sleep(50 * time.Millisecond)
	}
}
