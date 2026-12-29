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
	"unicode/utf8"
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

// smallText is the longest text attached as at the terminal (Kyro reads
// the first 200 KB of an attached file); pictureMax the largest picture.
// Any other file is saved in the working folder for the model's tools.
const (
	smallText  = 200 << 10
	pictureMax = blobMax
)

// download saves a page's upload: only a remote's file, from the console's
// own address, at most most bytes (the console's blob_max), streamed to
// disk, its SHA-256 checked against the reference. A picture or a small
// text goes into dir, as at the terminal, with Data; any other file (a
// .zip, a binary, a big file) into uploads under its own safe name, never
// over another file (Other). With uploads "", every file goes into dir.
func download(ctx context.Context, c *http.Client, base, tok, ua, dir, uploads string, most int64, f *FileRef) error {
	addr := onConsole(base, f.URL)
	if addr == "" {
		return errors.New("the file is not one of this remote's on the console")
	}
	if len(f.Blob) != 64 || !strings.HasSuffix(addr, "/"+strings.ToLower(f.Blob)) {
		return errors.New("the file has no SHA-256")
	}
	tooBig := fmt.Errorf("the file is larger than %s, the console's limit", sizeWords(most))
	if f.Size > most {
		return tooBig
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
	if resp.ContentLength > most {
		return tooBig
	}
	// A file too big to be a picture is written where it stays, so it is
	// never copied from one disk to another.
	at := dir
	if uploads != "" && max(f.Size, resp.ContentLength) > pictureMax {
		at = uploads
	}
	if err := os.MkdirAll(at, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(at, ".part-*")
	if err != nil {
		return err
	}
	fail := func(err error) error {
		os.Remove(tmp.Name())
		return err
	}
	h := sha256.New()
	head := &headBuf{max: 8192}
	n, err := io.Copy(io.MultiWriter(tmp, h, head), io.LimitReader(resp.Body, most+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return fail(err)
	case n > most:
		return fail(tooBig)
	case hex.EncodeToString(h.Sum(nil)) != strings.ToLower(f.Blob):
		return fail(errors.New("the file is not the one the page sent"))
	}
	f.Size = n
	if uploads == "" || isPicture(f.Name) && n <= pictureMax || n <= smallText && isText(head.b) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fail(err)
		}
		path := filepath.Join(dir, f.Blob[:12]+"-"+safeName(f.Name))
		if err := moveFile(tmp.Name(), path, true); err != nil {
			return fail(err)
		}
		f.Path = path
		if n <= blobMax {
			if f.Data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		return nil
	}
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		return fail(err)
	}
	keepOutOfGit(uploads)
	path, err := freeName(uploads, safeName(f.Name))
	if err != nil {
		return fail(err)
	}
	if err := moveFile(tmp.Name(), path, false); err != nil {
		return fail(err)
	}
	f.Path, f.Other = path, true
	return nil
}

// headBuf keeps the first max bytes written to it.
type headBuf struct {
	b   []byte
	max int
}

func (h *headBuf) Write(p []byte) (int, error) {
	if room := h.max - len(h.b); room > 0 {
		h.b = append(h.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// isPicture is a picture Kyro attaches, by its name: PNG, JPEG, GIF, WebP.
func isPicture(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

// isText is a file's start that is text: UTF-8 with no NUL (a character
// cut at its end does not count).
func isText(b []byte) bool {
	for i := 0; i < 3 && len(b) > 0 && !utf8.Valid(b); i++ {
		b = b[:len(b)-1]
	}
	return utf8.Valid(b) && bytes.IndexByte(b, 0) < 0
}

// freeName is a path in dir for name that no file has: name, or name-2,
// name-3 ... before its extension.
func freeName(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i <= 1000; i++ {
		p := filepath.Join(dir, name)
		if i > 1 {
			p = filepath.Join(dir, fmt.Sprintf("%s-%d%s", stem, i, ext))
		}
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p, nil
		}
	}
	return "", errors.New("the uploads folder has too many files of that name")
}

// moveFile moves from to to (over a file there only with replace),
// copying when they are on different disks.
func moveFile(from, to string, replace bool) error {
	if !replace {
		if _, err := os.Lstat(to); err == nil {
			return fmt.Errorf("%s is there already", filepath.Base(to))
		}
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if !replace {
		flag = os.O_CREATE | os.O_WRONLY | os.O_EXCL
	}
	out, err := os.OpenFile(to, flag, 0o600)
	if err != nil {
		in.Close()
		return err
	}
	_, err = io.Copy(out, in)
	in.Close()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(to)
		return err
	}
	os.Remove(from)
	return nil
}

// keepOutOfGit puts a .gitignore of "*" in dir, so the page's files are
// never committed with the project.
func keepOutOfGit(dir string) {
	p := filepath.Join(dir, ".gitignore")
	if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
		os.WriteFile(p, []byte("# Files sent from the console page: kept out of git.\n*\n"), 0o600) //nolint:errcheck // only a convenience
	}
}

// sizeWords is n bytes in words: "500 MB".
func sizeWords(n int64) string {
	switch {
	case n >= 1<<30 && n%(1<<30) == 0:
		return fmt.Sprintf("%d GB", n>>30)
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", max(n>>10, 1))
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
	dl  *http.Client // the page's files: no time limit of its own, as a big one takes its time
	ua  string
	mu  sync.Mutex
	has map[string]bool // the files this remote holds
	// local are the local-only files items referred to (Blob.Local): never
	// uploaded, never sent again for.
	local map[string]bool
}

func newUploads(tr http.RoundTripper, ua string) *uploads {
	c := fileClient(tr)
	dl := *c
	dl.Timeout = 0
	return &uploads{c: c, dl: &dl, ua: ua, has: map[string]bool{}}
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

// lost marks files the console says it does not hold, and returns those
// to send again: a local-only file (Blob.Local, a song) never went and
// never goes, so the items that refer to it are not sent again for it
// (the console would answer blob_missing for ever).
func (u *uploads) lost(shas []string) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	var again []string
	for _, s := range shas {
		delete(u.has, s)
		if !u.local[strings.ToLower(s)] {
			again = append(again, s)
		}
	}
	return again
}

// missing is the files of want the console does not hold yet. A
// local-only file (Blob.Local: a song, an animation, a file of a reopened
// conversation's history) is never uploaded.
func (u *uploads) missing(want map[string]*Blob) []*Blob {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []*Blob
	for sha, b := range want {
		if b.Local {
			if u.local == nil {
				u.local = map[string]bool{}
			}
			u.local[sha] = true
			continue
		}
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
