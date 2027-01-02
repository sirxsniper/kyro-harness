package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Kyro reads no PDF itself: one on this machine or the local network is
// "PDF not read" and never sent to Exa; a public one is read by Exa, and
// the text and the source say so.
func TestPDFs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/manual.pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Write([]byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n1 0 obj\n"))
	})
	mux.HandleFunc("/untyped", func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil // no type: sniffed from the bytes
		w.Write([]byte("%PDF-1.4\n1 0 obj\n"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	// On this machine: not read, and Exa never asked.
	f := &fakeExa{fetchText: "# Manual\nURL: https://x/\n\nThe manual's text."}
	exa := httptest.NewServer(f)
	t.Cleanup(exa.Close)
	c := New(Options{ExaURL: exa.URL})
	for _, p := range []string{"/manual.pdf", "/untyped"} {
		_, _, err := c.Fetch(tctx(t), srv.URL+p, 0)
		if err == nil || !strings.HasPrefix(err.Error(), "PDF not read: "+srv.URL+p+" is a PDF on this computer or the local network") ||
			!strings.Contains(err.Error(), "never sent to Exa") {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if f.postCount() != 0 {
		t.Fatalf("Exa was asked %d times for a local PDF", f.postCount())
	}

	// A public one: Exa reads it, and says so.
	c = newWithExa(t, f, "")
	text, src, err := c.Fetch(tctx(t), srv.URL+"/manual.pdf", 0)
	if err != nil || src != "exa-pdf" || !strings.HasPrefix(text, "A PDF, read by Exa (Kyro reads no PDFs itself).\n\n# Manual") {
		t.Fatalf("public PDF: %s %v\n%s", src, err, text)
	}
	// Exa failing: still "PDF not read", with Exa's reason.
	c = newWithExa(t, &fakeExa{status: http.StatusInternalServerError}, "")
	if _, _, err := c.Fetch(tctx(t), srv.URL+"/manual.pdf", 0); err == nil || !strings.Contains(err.Error(), "PDF not read") || !strings.Contains(err.Error(), "Exa could not read it (HTTP 500)") {
		t.Fatalf("Exa failing: %v", err)
	}
	// Exa resting after a 429: not asked, and the error says why.
	f429 := &fakeExa{status: http.StatusTooManyRequests}
	c = newWithExa(t, f429, "")
	c.Fetch(tctx(t), srv.URL+"/manual.pdf", 0)
	n := f429.postCount()
	if _, _, err := c.Fetch(tctx(t), srv.URL+"/manual.pdf", 0); err == nil || !strings.Contains(err.Error(), "Exa is not asked just now") || f429.postCount() != n {
		t.Fatalf("Exa resting: %v (%d → %d)", err, n, f429.postCount())
	}
}
