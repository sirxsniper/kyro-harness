package ui

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// Save a copy…: a file of the session (a picture or a song Kyro made) saved
// where the user picks in the system's dialog. The file comes only from the
// blob cache, by its SHA-256: the window never names a file to copy.

// saveDialog asks where to save (the system's dialog; tests set their
// own). "" when cancelled.
var saveDialog = func(d *Desktop, ctx context.Context, name, ext string) (string, error) {
	req := api.PickRequest{Title: "Save a copy", Filename: name}
	if f, ok := saveFilters[ext]; ok {
		req.Filters = []api.FileFilter{f, {Name: "All files", Pattern: "*.*"}}
	}
	return d.PickSave(ctx, req)
}

// saveFilters are the dialog's file types by extension.
var saveFilters = map[string]api.FileFilter{
	".png":  {Name: "PNG picture", Pattern: "*.png"},
	".jpg":  {Name: "JPEG picture", Pattern: "*.jpg;*.jpeg"},
	".jpeg": {Name: "JPEG picture", Pattern: "*.jpg;*.jpeg"},
	".gif":  {Name: "GIF animation", Pattern: "*.gif"},
	".webp": {Name: "WebP picture", Pattern: "*.webp"},
	".mp3":  {Name: "MP3 song", Pattern: "*.mp3"},
	".wav":  {Name: "WAV song", Pattern: "*.wav"},
}

// errBlobGone says the cache has no such file.
var errBlobGone = errors.New("That file is no longer in Kyro Desktop's cache.")

// SaveBlob asks where to save a copy of a file of the session and copies it
// there from the blob cache (written to a file beside the target, then
// renamed over it: the dialog asked before replacing one). It returns
// where, or "" when cancelled.
func (d *Desktop) SaveBlob(ctx context.Context, req api.SaveBlobRequest) (string, error) {
	sha := strings.TrimSpace(req.Blob)
	if !blobRE.MatchString(sha) {
		return "", errBlobGone
	}
	src := filepath.Join(d.Paths.Blobs, sha)
	if st, err := os.Stat(src); err != nil || !st.Mode().IsRegular() {
		return "", errBlobGone
	}
	name := saveName(req.Name)
	to, err := saveDialog(d, ctx, name, strings.ToLower(filepath.Ext(name)))
	if err != nil || to == "" {
		return "", err
	}
	if err := copyFile(src, to); err != nil {
		return "", errors.New("Could not save the copy to " + to + ": " + plainError(err))
	}
	return to, nil
}

// saveName is the name the dialog suggests: the item's own, as a file name
// (no folders, nothing a file name may not hold), else "file".
func saveName(name string) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// copyFile copies src to to through a temporary file beside to.
func copyFile(src, to string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(to), ".kyro-copy-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), to)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// plainError is an error's own words without the path the caller says.
func plainError(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err.Error()
	}
	return err.Error()
}
