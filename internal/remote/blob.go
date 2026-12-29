package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// Blob is a file an item refers to: a picture, or a text too long to send
// in the socket. It is uploaded to the console before the event that
// refers to it, and sent as {"blob": <sha-256>, "name", "alt", "preview",
// "lines"}.
type Blob struct {
	Data    []byte
	Name    string
	MIME    string
	Alt     string
	Preview string
	Lines   int
	// Path is the file on this computer a file-backed blob (FileBlob)
	// stands for, with no Data held; Local says it is never uploaded to
	// the console (a song, an animation: Kyro Desktop's window alone shows
	// it, from its own copy).
	Path  string
	Local bool

	once sync.Once
	sha  string
}

// TextMax is the longest text sent in an item as text; a longer one goes as
// a text file (Text).
const TextMax = 256 << 10

// blobMax is the largest file the console takes.
const blobMax = 20 << 20

// NewBlob is a file of data.
func NewBlob(data []byte, name, mime string) *Blob {
	return &Blob{Data: data, Name: name, MIME: mime}
}

// FileBlob is a file on this computer that the window may show, by its
// known SHA-256, without holding it in memory. It is never uploaded to the
// console: a remote page shows such a reference as a missing file. Kyro
// Desktop's core copies it into the window's file cache, checking the
// SHA-256 as it copies (a file changed since has none).
func FileBlob(path, sha, name, mime string) *Blob {
	b := &Blob{Name: name, MIME: mime, Path: path, Local: true}
	b.once.Do(func() { b.sha = strings.ToLower(sha) })
	return b
}

// TextBlob is a text as a file, with its first lines as the preview the
// page shows until the whole text is loaded. A text past the console's
// 20 MiB is cut, with a note at its end.
func TextBlob(text, name string) *Blob {
	text = Clean(text)
	if len(text) > blobMax-200 {
		cut := strings.ToValidUTF8(text[:blobMax-200], "")
		text = cut + fmt.Sprintf("\n… cut here: %d more bytes are only in the terminal", len(text)-len(cut))
	}
	preview := text
	if len(preview) > 4096 {
		preview = strings.ToValidUTF8(preview[:4096], "") + "…"
	}
	return &Blob{Data: []byte(text), Name: name, MIME: "text/plain; charset=utf-8", Preview: preview, Lines: strings.Count(text, "\n") + 1}
}

// Verbatim is s as Markdown that shows it as written: one code block,
// its fence longer than any run of backticks in s, so no line of s ends
// it, and a page that reads Markdown (Kyro Desktop's window, the console)
// draws a * or a [x](y) in s as it is.
func Verbatim(s string) string {
	run, n := 0, 0
	for _, r := range s {
		if r != '`' {
			n = 0
			continue
		}
		n++
		run = max(run, n)
	}
	fence := strings.Repeat("`", max(3, run+1))
	return fence + "\n" + strings.TrimRight(s, "\n") + "\n" + fence
}

// Text is s as a field takes it: the text itself while it is at most
// TextMax bytes, else a text file named name.
func Text(s, name string) any {
	if len(s) <= TextMax {
		return Clean(s)
	}
	return TextBlob(s, name)
}

// SHA is the file's SHA-256, in lower-case hex (a FileBlob's as given).
func (b *Blob) SHA() string {
	b.once.Do(func() {
		sum := sha256.Sum256(b.Data)
		b.sha = hex.EncodeToString(sum[:])
	})
	return b.sha
}

// Ref is the reference an item holds.
func (b *Blob) Ref() map[string]any {
	r := map[string]any{"blob": b.SHA()}
	if b.Name != "" {
		r["name"] = cutRunes(CleanLine(b.Name), 255)
	}
	if b.Alt != "" {
		r["alt"] = cutRunes(CleanLine(b.Alt), 1000)
	}
	if b.Preview != "" {
		r["preview"] = cutRunes(b.Preview, 65536)
	}
	if b.Lines > 0 {
		r["lines"] = b.Lines
	}
	return r
}

// MarshalJSON writes the reference.
func (b *Blob) MarshalJSON() ([]byte, error) { return json.Marshal(b.Ref()) }

// Ref is a file the console holds already (a page's upload), referred to
// without uploading it again.
type Ref struct {
	SHA   string
	Name  string
	Lines int
}

// MarshalJSON writes the reference.
func (r Ref) MarshalJSON() ([]byte, error) {
	m := map[string]any{"blob": r.SHA}
	if r.Name != "" {
		m["name"] = cutRunes(CleanLine(r.Name), 255)
	}
	if r.Lines > 0 {
		m["lines"] = r.Lines
	}
	return json.Marshal(m)
}

// Upload is a page's upload Kyro downloaded, as an item refers to it: a
// file of Kyro's own, so it is sent again when the console lost it (after
// a restart), or a reference to the console's copy while Kyro holds none.
func Upload(f FileRef, lines int) any {
	ref := Ref{SHA: f.Blob, Name: f.Name, Lines: lines}
	if len(f.Data) == 0 {
		return ref
	}
	b := &Blob{Data: f.Data, Name: f.Name, MIME: f.ContentType, Lines: lines}
	if b.SHA() != strings.ToLower(f.Blob) {
		return ref
	}
	return b
}

// blobsIn adds every *Blob v holds to out.
func blobsIn(v any, out map[string]*Blob) {
	switch x := v.(type) {
	case *Blob:
		if x != nil {
			out[x.SHA()] = x
		}
	case []any:
		for _, e := range x {
			blobsIn(e, out)
		}
	case map[string]any:
		for _, e := range x {
			blobsIn(e, out)
		}
	case Fields:
		for _, e := range x {
			blobsIn(e, out)
		}
	}
}

// textLen is the bytes of text v holds, roughly what it takes as JSON.
func textLen(v any) int {
	switch x := v.(type) {
	case string:
		return len(x) + 2
	case *Blob:
		return 100 + len(x.Preview)
	case []any:
		n := 2
		for _, e := range x {
			n += textLen(e) + 1
		}
		return n
	case map[string]any:
		n := 2
		for k, e := range x {
			n += len(k) + 4 + textLen(e)
		}
		return n
	case Fields:
		return textLen(map[string]any(x))
	}
	return 8
}

// blobBytes is the bytes of the files v holds.
func blobBytes(v any) int {
	m := map[string]*Blob{}
	blobsIn(v, m)
	n := 0
	for _, b := range m {
		n += len(b.Data)
	}
	return n
}
