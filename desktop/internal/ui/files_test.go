package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// pickedSave answers the save dialog with to, and keeps what it was asked.
func pickedSave(t *testing.T, to string) *[]string {
	t.Helper()
	var asked []string
	was := saveDialog
	saveDialog = func(_ *Desktop, _ context.Context, name, ext string) (string, error) {
		asked = append(asked, name+"|"+ext)
		return to, nil
	}
	t.Cleanup(func() { saveDialog = was })
	return &asked
}

func cached(t *testing.T, d *Desktop, data []byte) string {
	t.Helper()
	h := sha256.Sum256(data)
	sha := hex.EncodeToString(h[:])
	os.MkdirAll(d.Paths.Blobs, 0o700)
	if err := os.WriteFile(filepath.Join(d.Paths.Blobs, sha), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return sha
}

// Save a copy… copies only from the blob cache, by its SHA-256, to where
// the dialog says; the window never names a file to copy, a name with
// folders is only a name, and a cancelled dialog copies nothing.
func TestSaveBlobCopiesOnlyFromTheCache(t *testing.T) {
	d := testDesktop(t, nil)
	song := []byte("ID3 a song")
	sha := cached(t, d, song)
	to := filepath.Join(t.TempDir(), "Through Your Eyes.mp3")
	asked := pickedSave(t, to)
	got, err := d.SaveBlob(context.Background(), api.SaveBlobRequest{Blob: sha, Name: `..\..\Through Your Eyes.mp3`})
	if err != nil || got != to {
		t.Fatalf("saved to %q, %v", got, err)
	}
	if b, _ := os.ReadFile(to); string(b) != string(song) {
		t.Fatalf("the copy = %q", b)
	}
	if len(*asked) != 1 || (*asked)[0] != "Through Your Eyes.mp3|.mp3" {
		t.Fatalf("the dialog was asked %v", *asked)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(to), ".kyro-copy-*")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
	// Not a SHA-256, a path, or a file not in the cache: refused, no dialog.
	for _, bad := range []string{"", "../secret", strings.Repeat("A", 64), strings.Repeat("0", 64), filepath.Join(d.Paths.Home, "settings.json")} {
		if _, err := d.SaveBlob(context.Background(), api.SaveBlobRequest{Blob: bad, Name: "x"}); err == nil || err.Error() != "That file is no longer in Kyro Desktop's cache." {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if len(*asked) != 1 {
		t.Fatal("the dialog opened for a file not in the cache")
	}
	// Cancelled: nothing.
	pickedSave(t, "")
	if got, err := d.SaveBlob(context.Background(), api.SaveBlobRequest{Blob: sha, Name: "a.mp3"}); got != "" || err != nil {
		t.Fatalf("cancelled: %q %v", got, err)
	}
	// A folder that cannot be written: said plainly.
	pickedSave(t, filepath.Join(t.TempDir(), "no-such-folder", "a.mp3"))
	if _, err := d.SaveBlob(context.Background(), api.SaveBlobRequest{Blob: sha, Name: "a.mp3"}); err == nil || !strings.HasPrefix(err.Error(), "Could not save the copy to ") {
		t.Fatalf("unwritable: %v", err)
	}
}

// /kd/blob takes ?type= audio/mpeg and audio/wav (an MP3 with no ID3 tag
// reads as octet-stream otherwise) and no other audio or application type;
// a song is served in ranges (seeking).
func TestBlobsServeSongsByTheirType(t *testing.T) {
	d := testDesktop(t, nil)
	mp3 := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 4092)...)
	sha := cached(t, d, mp3)
	h := Assets(os.DirFS(t.TempDir()), d.Paths)
	get := func(q string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, BlobPrefix+sha+q, nil)
		if len(hdr) == 2 {
			r.Header.Set(hdr[0], hdr[1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := get(""); w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("no type given: %q", w.Header().Get("Content-Type"))
	}
	for _, typ := range []string{"audio/mpeg", "audio/wav"} {
		if w := get("?type=" + typ); w.Code != 200 || w.Header().Get("Content-Type") != typ || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %d %q", typ, w.Code, w.Header().Get("Content-Type"))
		}
	}
	for _, typ := range []string{"audio/ogg", "application/javascript", "video/mp4"} {
		if w := get("?type=" + typ); w.Header().Get("Content-Type") == typ {
			t.Fatalf("%s was taken", typ)
		}
	}
	if w := get("?type=audio/mpeg", "Range", "bytes=1000-1999"); w.Code != http.StatusPartialContent || w.Body.Len() != 1000 {
		t.Fatalf("a range: %d, %d bytes", w.Code, w.Body.Len())
	}
}
