package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Files go over HTTPS with the device's access token, never through the
// socket (section 7): Kyro's own (pictures, long texts) are uploaded to
// blobs_url before the event that refers to them, and the page's uploads
// are downloaded before the message that names them runs.

// fileClient is the HTTP client for files: the link's transport, which
// waits for the console's 100 Continue before it sends a body.
func fileClient(tr http.RoundTripper) *http.Client {
	if t, ok := tr.(*http.Transport); ok {
		c := t.Clone()
		c.ExpectContinueTimeout = 2 * time.Second
		tr = c
	}
	if tr == nil {
		c := http.DefaultTransport.(*http.Transport).Clone()
		c.ExpectContinueTimeout = 2 * time.Second
		tr = c
	}
	return &http.Client{Transport: tr, Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

// uploadError is an upload the console refused.
type uploadError struct {
	status     int
	code       string
	retryAfter time.Duration
}

func (e *uploadError) Error() string {
	return fmt.Sprintf("the console refused a file: %d %s", e.status, e.code)
}

// upload sends b to the remote's blobs_url, with the access token tok.
func upload(ctx context.Context, c *http.Client, blobsURL, tok, ua string, b *Blob) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, blobsURL+b.SHA(), bytes.NewReader(b.Data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(b.Data))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Expect", "100-continue")
	mime := b.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	req.Header.Set("Content-Type", mime)
	if b.Name != "" {
		req.Header.Set("X-Kyro-Filename", url.PathEscape(CleanLine(b.Name)))
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
		return nil
	}
	e := &uploadError{status: resp.StatusCode}
	if he := handshakeError(resp); he != nil {
		e.code, e.retryAfter = he.Code, he.RetryAfter
	}
	return e
}

// remove forgets a file on the console.
func remove(ctx context.Context, c *http.Client, blobsURL, tok, ua, sha string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, blobsURL+sha, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("User-Agent", ua)
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
}

// onConsole is a file address the console gave, as it is reached at base:
// the console names itself by its public address, which may not be the
// one Kyro reaches it at (a console on the local network), so only the
// path is taken, and only a remote's files ("" for any other address).
// The token goes only where the sign-in was made.
func onConsole(base, addr string) string {
	u, err := url.Parse(addr)
	if err != nil || !strings.HasPrefix(u.Path, Path+"/") || !strings.Contains(u.Path, "/blobs/") && !strings.HasSuffix(u.Path, "/blobs") {
		return ""
	}
	b, err := url.Parse(base)
	if err != nil || b.Host == "" {
		return ""
	}
	return b.Scheme + "://" + b.Host + u.EscapedPath()
}

// download saves a page's upload into dir: only a remote's file, from
// the console's own address, at most 20 MiB, its SHA-256 checked against
// the reference.
func download(ctx context.Context, c *http.Client, base, tok, ua, dir string, f *FileRef) error {
	addr := onConsole(base, f.URL)
	if addr == "" {
		return errors.New("the file is not one of this remote's on the console")
	}
	if len(f.Blob) != 64 || !strings.HasSuffix(addr, "/"+strings.ToLower(f.Blob)) {
		return errors.New("the file has no SHA-256")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("User-Agent", ua)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the console answered %d for the file", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, blobMax+1))
	if err != nil {
		return err
	}
	if len(data) > blobMax {
		return errors.New("the file is larger than 20 MiB")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != strings.ToLower(f.Blob) {
		return errors.New("the file is not the one the page sent")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, f.Blob[:12]+"-"+safeName(f.Name))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	f.Path, f.Data = path, data
	return nil
}

// safeName is a file name that is safe on every system: letters, digits,
// dots, dashes and underscores, at most 80.
func safeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		out = "file"
	}
	if len(out) > 80 {
		ext := filepath.Ext(out)
		if len(ext) > 10 {
			ext = ""
		}
		out = out[:80-len(ext)] + ext
	}
	return out
}

// uploads sends files at most four at a time.
type uploads struct {
	c   *http.Client
	ua  string
	mu  sync.Mutex
	has map[string]bool // the files this remote holds
}

func newUploads(tr http.RoundTripper, ua string) *uploads {
	return &uploads{c: fileClient(tr), ua: ua, has: map[string]bool{}}
}

// forget clears what the console holds (blobs_kept: false).
func (u *uploads) forget() {
	u.mu.Lock()
	u.has = map[string]bool{}
	u.mu.Unlock()
}

// held marks a file the console holds already: a page's upload Kyro
// downloaded from it.
func (u *uploads) held(sha string) {
	u.mu.Lock()
	u.has[strings.ToLower(sha)] = true
	u.mu.Unlock()
}

// lost marks files the console says it does not hold.
func (u *uploads) lost(shas []string) {
	u.mu.Lock()
	for _, s := range shas {
		delete(u.has, s)
	}
	u.mu.Unlock()
}

// missing is the files of want the console does not hold yet.
func (u *uploads) missing(want map[string]*Blob) []*Blob {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []*Blob
	for sha, b := range want {
		if !u.has[sha] && len(b.Data) <= blobMax {
			out = append(out, b)
		}
	}
	return out
}

// send uploads bs, four at once, with tok (renew: only after a 401, as a
// renewal refreshes the sign-in); full is called once when the remote's
// room for files ran out.
func (u *uploads) send(ctx context.Context, blobsURL string, tok func(renew bool) (string, error), full func(), bs []*Blob) {
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var once sync.Once
	for _, b := range bs {
		wg.Add(1)
		sem <- struct{}{}
		go func(b *Blob) {
			defer wg.Done()
			defer func() { <-sem }()
			renew := false
			for try := 0; try < 3; try++ {
				t, err := tok(renew)
				renew = false
				if err != nil {
					return
				}
				err = upload(ctx, u.c, blobsURL, t, u.ua, b)
				if err == nil {
					u.mu.Lock()
					u.has[b.SHA()] = true
					u.mu.Unlock()
					return
				}
				var ue *uploadError
				if !errors.As(err, &ue) {
					if ctx.Err() != nil {
						return
					}
					continue // dropped on the way: once more
				}
				switch {
				case ue.status == http.StatusUnauthorized:
					renew = true // a renewed token
					continue
				case ue.status == http.StatusRequestEntityTooLarge && ue.code == "remote_full":
					once.Do(full)
					continue
				case ue.status == http.StatusTooManyRequests || ue.status == http.StatusServiceUnavailable:
					wait := min(max(ue.retryAfter, time.Second), 30*time.Second)
					select {
					case <-time.After(wait):
					case <-ctx.Done():
						return
					}
					continue
				}
				return // refused for good: the item shows the file as missing
			}
		}(b)
	}
	wg.Wait()
}
