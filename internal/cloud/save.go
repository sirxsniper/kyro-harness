package cloud

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// Folder is where made files go for the project at root: custom (the
// kyro_cloud folder setting) with {project} replaced by the project's slug,
// else <home>/media/<project slug>; made when it is not there. Kyro never
// deletes anything in it: the folder is the user's.
func Folder(home, root, custom string) (string, error) {
	dir := FolderPath(home, root, custom)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dir, err
	}
	return dir, nil
}

// FolderPath is Folder's path, not made.
func FolderPath(home, root, custom string) string {
	slug := config.ProjectSlug(root)
	if c := strings.TrimSpace(custom); c != "" {
		return filepath.Clean(strings.ReplaceAll(c, "{project}", slug))
	}
	return filepath.Join(home, "media", slug)
}

// slugOf is a name made of the first 6 words of text: lower-case a-z and
// 0-9 joined by "-", at most 48 characters; fallback when none is left.
func slugOf(text, fallback string) string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		var b strings.Builder
		for _, r := range w {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		if b.Len() > 0 {
			words = append(words, b.String())
		}
		if len(words) == 6 {
			break
		}
	}
	s := strings.Join(words, "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		return fallback
	}
	return s
}

// extFor is a made file's extension by its type.
var extFor = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif",
	"audio/mpeg": ".mp3", "audio/wav": ".wav"}

// target is where a made file goes, its name taken (an empty file holds it
// until the file is written over it): save_as as permission.SaveAsPath
// makes it (resolved in root, its extension the file's real one, never a
// folder; the path the checker judged), never a file that is there
// already; or a new name in the folder, <yyyy-mm-dd>-<hhmmss>-<slug><ext>,
// with -2, -3 on a clash.
func (s *Service) target(root, saveAs, slug, ext string) (string, error) {
	if strings.TrimSpace(saveAs) != "" {
		p, err := permission.SaveAsPath(root, "", saveAs, ext)
		if err != nil {
			return p, &lineError{err.Error()}
		}
		if _, err := os.Lstat(p); err == nil {
			return p, takenError(p) // before any folder is made for it
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return p, err
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			return p, takenError(p)
		}
		if err != nil {
			return p, err
		}
		f.Close()
		return p, nil
	}
	dir, err := Folder(s.Home, root, s.Folder)
	if err != nil {
		return dir, err
	}
	base := s.now().Format("2006-01-02-150405") + "-" + slug
	for n := 1; n < 1000; n++ {
		name := base
		if n > 1 {
			name += "-" + strconv.Itoa(n)
		}
		p := filepath.Join(dir, name+ext)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return p, err
		}
		f.Close()
		return p, nil
	}
	return dir, errors.New("too many files of that name")
}

// checkSaveAs refuses, before anything is sent, a save_as that names a
// folder (ext: the extension the file is likely to have, for the example).
func checkSaveAs(root, saveAs, ext string) error {
	if strings.TrimSpace(saveAs) == "" {
		return nil
	}
	if _, err := permission.SaveAsPath(root, "", saveAs, ext); err != nil {
		return &lineError{err.Error()}
	}
	return nil
}

// reserve takes the name <stem><ext> for a file that goes beside another
// (an animation's WebP and still, a song's .txt), or <stem>-2<ext>, -3 when
// one is there: never a file that is there already. An empty file holds it.
func reserve(stem, ext string) (string, error) {
	for n := 1; n < 100; n++ {
		p := stem + ext
		if n > 1 {
			p = stem + "-" + strconv.Itoa(n) + ext
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return p, err
		}
		f.Close()
		return p, nil
	}
	return stem + ext, errors.New("too many files of that name")
}

// lineError is an error that is already the plain line to answer.
type lineError struct{ line string }

func (e *lineError) Error() string { return e.line }

// takenError is a save_as where a file is already.
func takenError(path string) error {
	return &lineError{"There is already a file at " + path + ". Give another save_as."}
}

// write writes a file at path (held by target) from fill, through a
// .part file in the same folder renamed over it, mode 0644, and gives its
// sha256 and size. A failure leaves neither file.
func write(path string, fill func(w io.Writer) error) (sha string, n int64, err error) {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		os.Remove(path)
		return "", 0, err
	}
	h := sha256.New()
	cw := &countWriter{w: io.MultiWriter(f, h)}
	err = fill(cw)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		os.Chmod(part, 0o644)
		err = os.Rename(part, path)
	}
	if err != nil {
		os.Remove(part)
		os.Remove(path)
		return "", 0, err
	}
	return hexSum(h), cw.n, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func hexSum(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

// savePicture saves one picture Kyro Cloud made (and a GIF's still beside
// it), as a Made.
func (s *Service) savePicture(root, saveAs, slug string, p pic) (Made, error) {
	path, err := s.target(root, saveAs, slug, extFor[p.mime])
	if err != nil {
		var le *lineError
		if errors.As(err, &le) {
			return Made{}, err
		}
		return Made{}, fmt.Errorf("Could not save the picture to %s: %s.", path, plainErr(err))
	}
	return s.saveAt(path, p)
}

// saveBeside saves another picture of the same answer beside the file at
// path, by its name (an animation's WebP beside its GIF, wherever save_as
// put that), never over a file that is there.
func (s *Service) saveBeside(path string, p pic) (Made, error) {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	at, err := reserve(stem, extFor[p.mime])
	if err != nil {
		return Made{}, fmt.Errorf("Could not save the picture to %s: %s.", at, plainErr(err))
	}
	return s.saveAt(at, p)
}

// saveAt writes a picture at path (held by target or reserve), and a GIF's
// still beside it as <name>.poster.png (-2 when one is there).
func (s *Service) saveAt(path string, p pic) (Made, error) {
	ext := extFor[p.mime]
	sha, n, err := write(path, func(w io.Writer) error { _, err := w.Write(p.data); return err })
	if err != nil {
		return Made{}, fmt.Errorf("Could not save the picture to %s: %s.", path, plainErr(err))
	}
	m := Made{Path: path, MIME: p.mime, SHA: sha, Width: p.w, Height: p.h, Bytes: n}
	if n <= screenMax {
		m.Data = p.data
	}
	if p.mime == "image/gif" {
		if still := poster(p.data); still != nil {
			if pp, err := reserve(strings.TrimSuffix(path, ext)+".poster", ".png"); err == nil {
				if _, _, err := write(pp, func(w io.Writer) error { _, err := w.Write(still); return err }); err == nil {
					m.Poster, m.PosterPath = still, pp
				}
			}
		}
	}
	return m, nil
}
