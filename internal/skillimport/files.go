package skillimport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Copying, hashing and comparing plugin folders, for the import engine and
// kyro plugin.

const (
	// RecordFile is where an installed plugin's record is.
	RecordFile = ".kyro-source.json"
	// ImportDir holds what an import keeps beside the plugin: the upstream
	// files it converted, and what the preview said.
	ImportDir = ".kyro-import"
	// PrevDir holds each bundle's copy before its last update.
	PrevDir = ".prev"
)

// ReadRecord reads the record of the plugin in dir.
func ReadRecord(dir string) (Record, bool) {
	var r Record
	b, err := os.ReadFile(filepath.Join(dir, RecordFile))
	if err != nil || json.Unmarshal(b, &r) != nil || r.Source == "" {
		return Record{}, false
	}
	return r, true
}

// WriteRecord writes the record of the plugin in dir (stamped when it has
// no time yet); in a git clone the record stays out of git status.
func WriteRecord(dir string, r Record) error {
	if r.Added == "" {
		r.Added = time.Now().Format(time.RFC3339)
	}
	b, _ := json.MarshalIndent(r, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, RecordFile), append(b, '\n'), 0o644); err != nil {
		return err
	}
	if fi, err := os.Stat(filepath.Join(dir, ".git")); err == nil && fi.IsDir() {
		exclude := filepath.Join(dir, ".git", "info", "exclude")
		old, _ := os.ReadFile(exclude)
		if !strings.Contains(string(old), RecordFile) {
			os.MkdirAll(filepath.Dir(exclude), 0o755)
			f, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
					f.WriteString("\n")
				}
				f.WriteString(RecordFile + "\n")
				f.Close()
			}
		}
	}
	return nil
}

// CopyTree copies a folder: regular files keep their modes, .git and the
// install record are left out, and so are links (counted in skipped); at
// most maxFiles files and maxBytes in all.
func CopyTree(src, dst string, maxFiles int, maxBytes int64) (skipped int, err error) {
	files, size := 0, int64(0)
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if rel == "." {
			return nil
		}
		if d.Name() == ".git" || rel == RecordFile {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			skipped++
			return nil
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case !info.Mode().IsRegular():
			skipped++
			return nil
		}
		files++
		size += info.Size()
		if files > maxFiles || size > maxBytes {
			return &tooBig{fmt.Errorf("%s is too big (more than %d files or %d MB)", src, maxFiles, maxBytes>>20)}
		}
		return CopyFile(path, target, info.Mode().Perm())
	})
	return skipped, err
}

// tooBig is a copy past its caps.
type tooBig struct{ error }

// CopyFile copies one file, made writable for its owner.
func CopyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// FileChange is one file that differs between two versions of a plugin.
type FileChange struct {
	Kind string // "added", "changed" or "removed"
	Path string // relative, with forward slashes
}

// skipInHash: what Kyro writes beside an installed plugin, never part of
// what is compared.
func skipInHash(rel string) bool {
	rel = filepath.ToSlash(rel)
	return rel == RecordFile || rel == ImportDir || strings.HasPrefix(rel, ImportDir+"/")
}

// TreeHashes maps each regular file of a plugin folder (.git, the record and
// .kyro-import left out, but for an import's hooks and MCP servers there,
// ext.ProgramsFile) to a hash of its content and whether it may be run.
func TreeHashes(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		programs := filepath.ToSlash(rel) == ext.ProgramsFile
		if d.IsDir() && filepath.ToSlash(rel) == ImportDir {
			return nil // only its programs file is looked at
		}
		if (d.Name() == ".git" || skipInHash(rel)) && d.IsDir() {
			return filepath.SkipDir
		}
		if d.IsDir() || skipInHash(rel) && !programs || !d.Type().IsRegular() {
			return nil
		}
		h, err := fileHash(path)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out[filepath.ToSlash(rel)] = h + fmt.Sprint(info.Mode().Perm()&0o111 != 0)
		return nil
	})
	return out
}

// fileHash is the sha256 of a file, in hex.
func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// contentHashes maps each file of an installed bundle (Kyro's own files
// beside it and plugin.json left out) to its sha256: the record's Files.
func contentHashes(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == ".git" || skipInHash(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if skipInHash(rel) || rel == "plugin.json" || !d.Type().IsRegular() {
			return nil
		}
		if h, err := fileHash(path); err == nil {
			out[rel] = h
		}
		return nil
	})
	return out
}

// DiffTrees lists the files that differ between two plugin folders.
func DiffTrees(oldDir, newDir string) []FileChange {
	return diffHashes(TreeHashes(oldDir), TreeHashes(newDir))
}

func diffHashes(a, b map[string]string) []FileChange {
	var out []FileChange
	for p, h := range b {
		if old, ok := a[p]; !ok {
			out = append(out, FileChange{"added", p})
		} else if old != h {
			out = append(out, FileChange{"changed", p})
		}
	}
	for p := range a {
		if _, ok := b[p]; !ok {
			out = append(out, FileChange{"removed", p})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// localEdits are the installed files whose content is no longer what was
// installed (the record's Files), changed or removed.
func localEdits(dir string, rec Record) []string {
	if len(rec.Files) == 0 {
		return nil
	}
	now := contentHashes(dir)
	var out []string
	for p, h := range rec.Files {
		if now[p] != h {
			out = append(out, p)
		}
	}
	for p := range now {
		if _, ok := rec.Files[p]; !ok {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// MoveInto replaces dest with the folder at stage, keeping the old one until
// the new one is in place.
func MoveInto(stage, dest string) error {
	old := filepath.Join(filepath.Dir(dest), ".old-"+filepath.Base(dest)+fmt.Sprintf("-%d", time.Now().UnixNano()))
	if err := renameRetry(dest, old); err != nil {
		return err
	}
	if err := renameRetry(stage, dest); err != nil {
		os.Rename(old, dest)
		return err
	}
	os.Chmod(dest, 0o755)
	return os.RemoveAll(old)
}

// renameDelay is how long a rename that Windows refused waits before its one
// retry (a file held open by another program).
var renameDelay = 2 * time.Second

// renameRetry renames, and on Windows tries once more after renameDelay when
// the folder is in use.
func renameRetry(from, to string) error {
	err := os.Rename(from, to)
	if err == nil || runtime.GOOS != "windows" || errors.Is(err, fs.ErrNotExist) {
		return err
	}
	time.Sleep(renameDelay)
	return os.Rename(from, to)
}

// inside reports whether rel (with / or \) stays inside its folder: no
// absolute path, no drive, no .. part.
func inside(rel string) bool {
	rel = strings.ReplaceAll(rel, `\`, "/")
	if rel == "" || strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) || len(rel) > 1 && rel[1] == ':' {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

// plainPart reports whether one part of a path is kept as written: "" and
// "." (a/./b, a//b) are, ".." is not, nor one ending in a dot or a space
// (Windows drops those, so "..." or ".. " would name the folder above),
// nor one with <>:"|?*, a backslash or a control character.
func plainPart(part string) bool {
	switch {
	case part == "" || part == ".":
		return true
	case part == "..", strings.HasSuffix(part, "."), strings.HasSuffix(part, " "):
		return false
	}
	for _, r := range part {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*\`, r) {
			return false
		}
	}
	return true
}

// reservedName reports a name Windows keeps for itself (CON, NUL, COM1…).
func reservedName(name string) bool {
	base := strings.ToUpper(strings.TrimSpace(name))
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
		// COM1…COM9, and the superscript ¹ ² ³ Windows reads as digits too.
		switch strings.TrimSpace(base[3:]) {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
			return true
		}
	}
	return false
}

// secretFileName reports a file an import never copies: keys, passwords,
// sign-ins (§5.6).
func secretFileName(name string) bool {
	n := strings.ToLower(name)
	switch {
	case n == ".env" || strings.HasPrefix(n, ".env."):
		return true
	case strings.HasSuffix(n, ".pem"), strings.HasSuffix(n, ".key"), strings.HasSuffix(n, ".p12"), strings.HasSuffix(n, ".pfx"):
		return true
	case strings.HasPrefix(n, "id_rsa"), strings.HasPrefix(n, "id_ed25519"), strings.HasPrefix(n, "id_ecdsa"), strings.HasPrefix(n, "id_dsa"):
		return true
	case strings.HasPrefix(n, "credentials"):
		return true
	case n == "auth.json", n == ".npmrc", n == ".pypirc", n == ".credentials.yaml", n == ".netrc", n == "_netrc":
		return true
	}
	return false
}

// secretCheck says what an import does with one file: "" keep it, "out"
// leave it out (its name or its content look like a key), "kept" keep
// Markdown that shows something like a key (documentation).
func secretCheck(path, name string, size int64) string {
	if secretFileName(name) {
		return "out"
	}
	if size > 1<<20 || size == 0 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil || bytes.IndexByte(b, 0) >= 0 {
		return "" // a binary file is no text with a key in it
	}
	if len(tools.SecretSpans(string(b))) == 0 {
		return ""
	}
	if strings.EqualFold(filepath.Ext(name), ".md") || strings.EqualFold(filepath.Ext(name), ".markdown") {
		return "kept"
	}
	return "out"
}

// dirSize is the bytes of the files in dir.
func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
