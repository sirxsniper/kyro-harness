package ui

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// Files made ready for a message, as the terminal takes them: a picture
// (PNG, JPEG, GIF, WebP) or a text file is attached (Kyro sees it whole,
// the window shows a preview from the blob cache), any other file or a
// folder is mentioned by its path (@path in the message), as the
// terminal's @ does. The session core reads the attached files where they
// are: nothing is copied through the pipe.

const (
	// attachMax is the largest file attached: pictures are scaled by the
	// engine, texts read to their first 200 KB, so anything bigger is
	// mentioned instead.
	attachMax = 30 << 20
	// dataMax is the most AttachData takes (a pasted picture or text).
	dataMax = 30 << 20
)

// Attach prepares local files for a message.
func (d *Desktop) Attach(paths []string) ([]api.AttachFile, error) {
	if len(paths) > 100 {
		return nil, errors.New("at most 100 files at a time")
	}
	out := make([]api.AttachFile, 0, len(paths))
	for _, p := range paths {
		f, err := d.attachOne(p)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func (d *Desktop) attachOne(p string) (api.AttachFile, error) {
	p = strings.TrimSpace(p)
	if p == "" || !filepath.IsAbs(p) {
		return api.AttachFile{}, fmt.Errorf("%q is not a full path", p)
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	if err != nil {
		return api.AttachFile{}, fmt.Errorf("%s cannot be read: %v", filepath.Base(p), err)
	}
	f := api.AttachFile{Path: p, Name: filepath.Base(p), Size: st.Size()}
	if st.IsDir() {
		f.Kind, f.MIME, f.Mention = "file", "inode/directory", mentionToken(filepath.ToSlash(p))
		return f, nil
	}
	kind, typ := kindOf(p, st.Size())
	f.MIME = typ
	if kind == "file" {
		f.Kind, f.Mention = "file", mentionToken(filepath.ToSlash(p))
		return f, nil
	}
	sum, err := fileSHA(p)
	if err != nil {
		return api.AttachFile{}, err
	}
	f.Kind = kind
	f.Ref = api.FileRef{Blob: sum, Name: f.Name, Size: f.Size, ContentType: typ, Kind: kind}
	if kind == "picture" {
		if err := d.blobCopy(p, sum); err == nil {
			f.Preview = BlobPrefix + sum
		}
	}
	return f, nil
}

// kindOf is how a file goes with a message: picture, text or file
// (mentioned), and its media type.
func kindOf(p string, size int64) (kind, typ string) {
	if t := pictureType(p); t != "" {
		if size > attachMax {
			return "file", t
		}
		return "picture", t
	}
	typ = mime.TypeByExtension(strings.ToLower(filepath.Ext(p)))
	if size > attachMax {
		return "file", orOctet(typ)
	}
	fh, err := os.Open(p)
	if err != nil {
		return "file", orOctet(typ)
	}
	head := make([]byte, 8192)
	n, _ := io.ReadFull(fh, head)
	fh.Close()
	if isText(head[:n]) {
		if typ == "" || !strings.HasPrefix(typ, "text/") {
			typ = "text/plain; charset=utf-8"
		}
		return "text", typ
	}
	return "file", orOctet(typ)
}

func orOctet(t string) string {
	if t == "" {
		return "application/octet-stream"
	}
	return t
}

// pictureType is a picture's media type by its name: the kinds Kyro sends
// a model (the engine's imageMIME).
func pictureType(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// isText: UTF-8 without NUL bytes (a character cut at the end allowed), as
// the engine's attachable checks.
func isText(head []byte) bool {
	for i := 0; i < 3 && len(head) > 0 && !utf8.Valid(head); i++ {
		head = head[:len(head)-1]
	}
	return utf8.Valid(head) && !strings.ContainsRune(string(head), 0)
}

// mentionToken is a path as the terminal's @ mention writes it: quoted
// when it has a space.
func mentionToken(p string) string {
	if strings.ContainsAny(p, " \t\"") {
		return `@"` + strings.ReplaceAll(p, `"`, "") + `"`
	}
	return "@" + p
}

func fileSHA(p string) (string, error) {
	fh, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// blobCopy puts a file into the blob cache, for the window to show.
func (d *Desktop) blobCopy(p, sum string) error {
	dst := filepath.Join(d.Paths.Blobs, sum)
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.MkdirAll(d.Paths.Blobs, 0o700); err != nil {
		return err
	}
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)

// AttachData saves data the window has (a pasted picture, a long paste)
// as a file to attach.
func (d *Desktop) AttachData(name, mimeType, data string) (api.AttachFile, error) {
	if base64.StdEncoding.DecodedLen(len(data)) > dataMax+3 {
		return api.AttachFile{}, fmt.Errorf("it is too big (at most %d MB)", dataMax>>20)
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return api.AttachFile{}, errors.New("the data could not be read")
	}
	return d.attachBytes(name, mimeType, b)
}

// attachBytes saves data the window has (pasted, captured) as a file under
// the home's tmp\desktop-attach and prepares it as Attach does.
func (d *Desktop) attachBytes(name, mimeType string, b []byte) (api.AttachFile, error) {
	if len(b) == 0 {
		return api.AttachFile{}, errors.New("there is nothing in it")
	}
	if len(b) > dataMax {
		return api.AttachFile{}, fmt.Errorf("it is too big (at most %d MB)", dataMax>>20)
	}
	sum := sha256.Sum256(b)
	hexSum := hex.EncodeToString(sum[:])
	name = strings.TrimSpace(unsafeName.ReplaceAllString(filepath.Base(name), "-"))
	if name == "" || name == "." {
		name = "pasted"
	}
	if filepath.Ext(name) == "" {
		if exts, _ := mime.ExtensionsByType(strings.TrimSpace(strings.Split(mimeType, ";")[0])); len(exts) > 0 {
			name += pickExt(exts)
		} else if strings.HasPrefix(mimeType, "text/") {
			name += ".txt"
		}
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[len(r)-80:])
	}
	dir := filepath.Join(d.Paths.Attach, hexSum[:16])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return api.AttachFile{}, err
	}
	p := filepath.Join(dir, name)
	if err := writeFileAtomic(p, b); err != nil {
		return api.AttachFile{}, err
	}
	return d.attachOne(p)
}

// pickExt prefers the usual extension of a type (.png over .apng).
func pickExt(exts []string) string {
	for _, e := range exts {
		switch e {
		case ".png", ".jpg", ".gif", ".webp", ".txt", ".md", ".json":
			return e
		}
	}
	return exts[0]
}
