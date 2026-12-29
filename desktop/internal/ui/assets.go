package ui

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// BlobPrefix is where the window reads the files a session's events refer
// to: /kd/blob/<sha-256>. The session core writes each once into
// Paths.Blobs; nothing else is served from the disk.
const BlobPrefix = "/kd/blob/"

var blobRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Assets serves the frontend (the built files in dist) and the sessions'
// files.
func Assets(dist fs.FS, p Paths) http.Handler {
	files := application.AssetFileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sha, ok := strings.CutPrefix(r.URL.Path, BlobPrefix); ok {
			serveBlob(w, r, p.Blobs, sha)
			return
		}
		files.ServeHTTP(w, r)
	})
}

func serveBlob(w http.ResponseWriter, r *http.Request, dir, sha string) {
	if !blobRE.MatchString(sha) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(dir, sha))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	kind := http.DetectContentType(head[:n])
	if t := r.URL.Query().Get("type"); t != "" && (strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "text/") || audioTypes[t]) {
		kind = t
	}
	if strings.HasPrefix(kind, "text/html") {
		kind = "text/plain; charset=utf-8" // a page a session wrote is shown as text, never run
	}
	f.Seek(0, 0)
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", fileTime(f), f)
}

// audioTypes are the sound types ?type= may name (a song Kyro Cloud made):
// an MP3 without its ID3 tag reads as application/octet-stream, which an
// <audio> refuses. Exactly these two; nothing else.
var audioTypes = map[string]bool{"audio/mpeg": true, "audio/wav": true}

func fileTime(f *os.File) (t time.Time) {
	if st, err := f.Stat(); err == nil {
		t = st.ModTime()
	}
	return t
}
