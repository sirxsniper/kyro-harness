package remote_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
)

// sendFiles sends a page's message with files and waits for it.
func sendFiles(t *testing.T, c *remotetest.Console, r *run, id string, files ...remote.FileRef) remote.Command {
	t.Helper()
	var atts []any
	for _, f := range files {
		atts = append(atts, f)
	}
	before := len(r.commands())
	c.Command("send_message", id, map[string]any{"text": "Here it is", "attachments": atts})
	deadline := time.Now().Add(20 * time.Second)
	for len(r.commands()) == before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cmds := r.commands()
	if len(cmds) == before {
		t.Fatal("the message was not delivered")
	}
	return cmds[len(cmds)-1]
}

// A page's .zip (the owner's plan and resources, 21 December 2026) is
// taken: saved in the working folder's .kyro/uploads under its own name,
// a second one of the same name beside it (never over it), kept out of
// git, and checked against its SHA-256. A picture and a small text keep
// their old way.
func TestPageZipIsSavedInTheWorkingFolder(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	r := start(t, c, remote.NewMirror(), tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"plan/README.md", "plan/steps.txt", "resources/logo.png", "notes.txt"} {
		w, _ := zw.Create(name)
		w.Write([]byte("content of " + name + "\x00\x01"))
	}
	zw.Close()
	z := c.PageUpload("plan & resources.zip", "application/zip", buf.Bytes())
	pic := c.PageUpload("shot.png", "image/png", []byte("PNG picture bytes"))
	txt := c.PageUpload("notes.md", "text/markdown", []byte("# Notes\nshort"))
	cmd := sendFiles(t, c, r, "msg-1", z, pic, txt)
	a := cmd.Attachments
	if a[0].Err != nil || !a[0].Other || len(a[0].Data) != 0 {
		t.Fatalf("the zip: err %v, other %v, %d bytes in memory", a[0].Err, a[0].Other, len(a[0].Data))
	}
	if want := filepath.Join(r.uploads, "plan__resources.zip"); a[0].Path != want {
		t.Fatalf("the zip saved at %s, want %s", a[0].Path, want)
	}
	b, _ := os.ReadFile(a[0].Path)
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != z.Blob || a[0].Size != int64(len(buf.Bytes())) {
		t.Fatal("the saved zip is not the one the page sent")
	}
	if g, err := os.ReadFile(filepath.Join(r.uploads, ".gitignore")); err != nil || !strings.Contains(string(g), "*") {
		t.Fatalf("the uploads folder is not kept out of git: %q %v", g, err)
	}
	for _, f := range a[1:] {
		if f.Err != nil || f.Other || len(f.Data) == 0 || strings.HasPrefix(f.Path, r.uploads) {
			t.Fatalf("%s left its old way: %+v", f.Name, f)
		}
	}
	again := sendFiles(t, c, r, "msg-2", z).Attachments[0]
	if again.Err != nil || again.Path != filepath.Join(r.uploads, "plan__resources-2.zip") {
		t.Fatalf("the second zip of that name: %s %v", again.Path, again.Err)
	}
	if entries, _ := os.ReadDir(r.uploads); len(entries) != 3 {
		t.Fatalf("the uploads folder holds %d files, want the two zips and .gitignore (no part left behind)", len(entries))
	}
}

// A file bigger than the old 20 MiB, within the console's own limit
// (ready.limits.blob_max), is streamed to disk where it stays; one past
// the limit, or not the file the page sent, is refused and nothing of it
// is left.
func TestBigPageFileIsStreamedWithinTheConsoleLimit(t *testing.T) {
	c := remotetest.New(t, "kyro_at_one")
	lim := remote.DefaultLimits
	lim.BlobMax, lim.BlobsMax = 40<<20, 80<<20
	c.Limits = &lim
	r := start(t, c, remote.NewMirror(), tokens("kyro_at_one"))
	c.Next("snapshot", wait)
	if got := r.l.FileMax(); got != 40<<20 {
		t.Fatalf("the console's largest file: %d", got)
	}
	big := bytes.Repeat([]byte("0123456789abcdef"), (30<<20)/16) // 30 MiB of text: too big to attach
	f := c.PageUpload("build.log", "text/plain", big)
	got := sendFiles(t, c, r, "msg-1", f).Attachments[0]
	if got.Err != nil || !got.Other || len(got.Data) != 0 || filepath.Dir(got.Path) != r.uploads {
		t.Fatalf("the big file: %+v", got.Err)
	}
	if st, err := os.Stat(got.Path); err != nil || st.Size() != int64(len(big)) {
		t.Fatalf("the saved big file: %v", err)
	}
	over := c.PageUpload("over.bin", "application/octet-stream", make([]byte, 41<<20))
	if e := sendFiles(t, c, r, "msg-2", over).Attachments[0].Err; e == nil || !strings.Contains(e.Error(), "40 MB") {
		t.Fatalf("a file past the console's limit: %v", e)
	}
	lie := c.PageUpload("lie.bin", "application/octet-stream", bytes.Repeat([]byte{1}, 25<<20))
	c.Corrupt(lie.Blob, bytes.Repeat([]byte{2}, 25<<20))
	if e := sendFiles(t, c, r, "msg-3", lie).Attachments[0].Err; e == nil || !strings.Contains(e.Error(), "not the one") {
		t.Fatalf("a file that is not the one named: %v", e)
	}
	entries, _ := os.ReadDir(r.uploads)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".part-") {
			t.Fatalf("a part was left behind: %s", e.Name())
		}
	}
}
