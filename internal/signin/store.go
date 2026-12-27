package signin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// A server's sign-in is kept in <Kyro's folder>/signin/<server>.json, with
// <server>.lock beside it: on macOS and Linux readable only by the user
// (0600); on Windows the file takes its folder's permissions, which keep
// other accounts out in the user's own profile folder (config.OnlyYou).
// It is never put in the system's key store. Every write replaces the
// file whole (a temporary file renamed over it), so a reader never sees half
// of one; a refresh holds the lock from reading the tokens to saving the
// new pair, so one process at a time uses a refresh token.

// Stored is what Kyro keeps of a server's sign-in.
type Stored struct {
	Console   string `json:"console"` // the console's address, without /v1
	TokenURL  string `json:"token_endpoint"`
	RevokeURL string `json:"revocation_endpoint,omitempty"`
	MeURL     string `json:"userinfo_endpoint,omitempty"`

	Access       string    `json:"access_token"`
	AccessUntil  time.Time `json:"access_expires_at"`
	Refresh      string    `json:"refresh_token"`
	RefreshUntil time.Time `json:"refresh_expires_at"`
	SignedIn     time.Time `json:"signed_in_at"` // when the device signed in

	// LostAt is when a refresh with Refresh went out whose answer never
	// came: it may be sent again until LostWindow after, never later.
	LostAt time.Time `json:"refresh_lost_at,omitzero"`
	// Disabled: the console's last refusal said the account is disabled.
	Disabled bool `json:"account_disabled,omitempty"`

	// The account, as the console last said (GET /v1/me).
	Name string `json:"name,omitempty"`
	Role string `json:"role,omitempty"`
}

// Ends is when the sign-in ends unless it is refreshed before: its refresh
// token's end, and never past the longest a device stays signed in.
func (st *Stored) Ends() time.Time {
	end := st.RefreshUntil
	if !st.SignedIn.IsZero() {
		if last := st.SignedIn.Add(signInLife); end.IsZero() || last.Before(end) {
			end = last
		}
	}
	return end
}

// dir is where the sign-ins are kept.
func dir() string { return config.Path("signin") }

// fileName is a server's name as a file name: as it is when it is plain,
// else its plain letters with a short hash of the name, so two names never
// share a file.
func fileName(server string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '-'
	}, server)
	if safe == server && server != "" && !reserved[strings.ToLower(server)] {
		return server
	}
	h := sha256.Sum256([]byte(server))
	return strings.Trim(safe, "-") + "-" + hex.EncodeToString(h[:4])
}

// reserved are names Windows keeps for devices, whatever follows them.
var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// Path is the file a server's sign-in is kept in.
func Path(server string) string { return filepath.Join(dir(), fileName(server)+".json") }

func lockPath(path string) string { return strings.TrimSuffix(path, ".json") + ".lock" }

// readFile reads a sign-in; none (nil, nil) when there is no file.
func readFile(path string) (*Stored, error) {
	b, err := config.ReadShared(path) // another Kyro may be putting it in place
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &fileError{path, err}
	}
	var st Stored
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, &fileError{path, err}
	}
	if st.Access == "" && st.Refresh == "" {
		return nil, nil
	}
	return &st, nil
}

// fileError is a sign-in file that is there but cannot be read: no
// network trouble, and nothing trying again mends it; signing in again
// writes a new one.
type fileError struct {
	path string
	err  error
}

func (e *fileError) Error() string {
	why := e.err
	var pe *fs.PathError
	if errors.As(why, &pe) {
		why = pe.Err // the path is said already
	}
	return "Kyro cannot read its sign-in file " + e.path + " (" + why.Error() + "): sign in again with /connect."
}

func (e *fileError) Unwrap() error { return e.err }

// DeleteError is a sign-in file Kyro could not delete.
type DeleteError struct {
	Path string
	Err  error
}

func (e *DeleteError) Error() string {
	why := e.Err
	var pe *fs.PathError
	if errors.As(why, &pe) {
		why = pe.Err
	}
	return "Kyro could not delete " + e.Path + " (" + why.Error() + "): delete it yourself."
}

func (e *DeleteError) Unwrap() error { return e.Err }

// writeFile replaces a sign-in's file whole: a temporary file of its own in
// the same folder, written, flushed to disk and renamed over it.
func writeFile(path string, st *Stored) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// rename moves the new file over the old one.
func rename(from, to string) error {
	return retrying(func() error { return os.Rename(from, to) })
}

// removeFile deletes a file; one that is not there is gone already.
func removeFile(path string) error {
	return retrying(func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

// retrying runs f until it works, for about 2 s before it counts as
// failed: Windows refuses to replace or delete a file while another process
// has it open for a moment (reading its tokens).
func retrying(f func() error) error {
	start := time.Now()
	for {
		err := f()
		if err == nil || time.Since(start) > 2*time.Second {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// lockFile holds a sign-in's lock file until the function it returns is
// called, waiting while another process holds it. Where the disk cannot
// lock, it goes on without.
func lockFile(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		ok, err := tryLock(f)
		switch {
		case ok:
			return func() { unlock(f); f.Close() }, nil
		case err != nil:
			return func() { f.Close() }, nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// PathIn is the file a server's sign-in is kept in under another app's
// home folder (Kyro Desktop's import looks at Kyro Code's, reading only).
func PathIn(home, server string) string {
	return filepath.Join(home, "signin", fileName(server)+".json")
}

// AccountIn is the account a sign-in file names ("" for none; ok false when
// there is no sign-in there).
func AccountIn(path string) (name string, ok bool) {
	st, err := readFile(path)
	if err != nil || st == nil {
		return "", false
	}
	return st.Name, true
}
