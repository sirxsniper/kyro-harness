package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The status check asks as a browser does: a server that sends a
// single-page app's index only to browsers answers it. A page that shows
// a PHP error or a traceback while it answers 200 is no proof.
func TestPageStatusAsABrowser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/broken":
			w.Write([]byte("<html><body><br />\n<b>Warning</b>:  Undefined variable $title in <b>/srv/index.php</b> on line <b>3</b><br />\n</body></html>"))
		case r.URL.Path == "/trace":
			w.Write([]byte("<pre>Traceback (most recent call last):\n  File \"app.py\"</pre>"))
		case !strings.Contains(r.Header.Get("Accept"), "text/html"):
			http.NotFound(w, r) // connect-history-api-fallback's way
		default:
			w.Write([]byte("<html><body><div id=app></div></body></html>"))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if status, fault, err := pageStatus(ctx, t.TempDir(), srv.URL+"/about"); err != nil || status != 200 || fault != "" {
		t.Fatalf("a route of a single-page app: %d %q %v", status, fault, err)
	}
	if _, fault, _ := pageStatus(ctx, t.TempDir(), srv.URL+"/broken"); fault != "the page shows a PHP error" {
		t.Fatalf("a PHP warning: %q", fault)
	}
	if _, fault, _ := pageStatus(ctx, t.TempDir(), srv.URL+"/trace"); fault != "the page shows a Python traceback" {
		t.Fatalf("a traceback: %q", fault)
	}
}

// file://C:/x/index.html, which a browser opens, has the drive where the
// host goes.
func TestFileAddressWithTheDriveAsHost(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drives are Windows'")
	}
	page := filepath.Join(t.TempDir(), "index.html")
	os.WriteFile(page, []byte("<p>x</p>"), 0o644)
	for _, u := range []string{"file:///" + filepath.ToSlash(page), "file://" + filepath.ToSlash(page)} {
		if _, _, err := pageStatus(context.Background(), t.TempDir(), u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
}
