package skillimport

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// headOf reads the commit a folder's own .git is at, and that commit's
// date, from the files alone: git never runs inside a folder Kyro does not
// own (its .git/config could name a program, gpg.program with
// log.showSignature, that a git command there would start). Only a .git
// that is a real folder counts: a .git file ("gitdir: …", a worktree's, or
// one naming a share) and anything that is a link are not followed, so
// reading never opens a path somewhere else. "" when it cannot tell.
func headOf(dir string) (string, time.Time) {
	git := filepath.Join(dir, ".git")
	if !realDir(git) {
		return "", time.Time{}
	}
	head, ok := smallFile(filepath.Join(git, "HEAD"), 4<<10)
	if !ok {
		return "", time.Time{}
	}
	line := strings.TrimSpace(string(head))
	sha := ""
	if ref, isRef := strings.CutPrefix(line, "ref:"); isRef {
		sha = refSHA(git, strings.TrimSpace(ref))
	} else if isFullSHA(line) {
		sha = line
	}
	if sha == "" {
		return "", time.Time{}
	}
	return sha, commitDate(git, sha)
}

// realDir is true for a folder that is not a link, junction or other
// reparse point.
func realDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().Type() == fs.ModeDir
}

// smallFile reads a regular file (never a link) of at most max bytes.
func smallFile(p string, max int64) ([]byte, bool) {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, false
	}
	b, err := os.ReadFile(p)
	return b, err == nil
}

// refSHA is the commit a ref names: its loose file, or its packed-refs
// line.
func refSHA(git, ref string) string {
	if !strings.HasPrefix(ref, "refs/") || strings.Contains(ref, "..") || strings.ContainsAny(ref, "\\:*?\"<>|\x00") {
		return ""
	}
	if b, ok := smallFile(filepath.Join(git, filepath.FromSlash(ref)), 4<<10); ok {
		if s := strings.TrimSpace(string(b)); isFullSHA(s) {
			return s
		}
		return ""
	}
	fi, err := os.Lstat(filepath.Join(git, "packed-refs"))
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(filepath.Join(git, "packed-refs"))
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 64<<20))
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	for sc.Scan() {
		sha, name, ok := strings.Cut(sc.Text(), " ")
		if ok && name == ref && isFullSHA(sha) {
			return sha
		}
	}
	return ""
}

// commitDate is a commit's committer date, read from its loose object or
// from a pack (a commit stored whole; one stored as a delta gives no date).
func commitDate(git, sha string) time.Time {
	objects := filepath.Join(git, "objects")
	if !realDir(objects) {
		return time.Time{}
	}
	if b, ok := smallFile(filepath.Join(objects, sha[:2], sha[2:]), 16<<20); ok {
		return dateOf(bytes.NewReader(b), true)
	}
	want, err := hex.DecodeString(sha)
	if err != nil {
		return time.Time{}
	}
	idxs, _ := filepath.Glob(filepath.Join(objects, "pack", "pack-*.idx"))
	for _, idx := range idxs {
		off, ok := packOffset(idx, want)
		if !ok {
			continue
		}
		return packedDate(strings.TrimSuffix(idx, ".idx")+".pack", off)
	}
	return time.Time{}
}

// dateOf inflates a commit's start and reads its committer line; loose is
// true when the object begins with its "commit <size>\0" header.
func dateOf(r io.Reader, loose bool) time.Time {
	z, err := zlib.NewReader(r)
	if err != nil {
		return time.Time{}
	}
	defer z.Close()
	b, _ := io.ReadAll(io.LimitReader(z, 64<<10))
	if loose {
		head, rest, ok := bytes.Cut(b, []byte{0})
		if !ok || !bytes.HasPrefix(head, []byte("commit ")) {
			return time.Time{}
		}
		b = rest
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" {
			break
		}
		if rest, ok := strings.CutPrefix(line, "committer "); ok {
			f := strings.Fields(rest)
			if len(f) >= 2 {
				if n, err := strconv.ParseInt(f[len(f)-2], 10, 64); err == nil {
					return time.Unix(n, 0)
				}
			}
		}
	}
	return time.Time{}
}

// packOffset looks a commit up in a version 2 pack index.
func packOffset(idx string, want []byte) (int64, bool) {
	fi, err := os.Lstat(idx)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<30 {
		return 0, false
	}
	f, err := os.Open(idx)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	head := make([]byte, 8+256*4)
	if _, err := io.ReadFull(f, head); err != nil || !bytes.Equal(head[:8], []byte{0xff, 't', 'O', 'c', 0, 0, 0, 2}) {
		return 0, false
	}
	fan := func(i int) uint32 { return binary.BigEndian.Uint32(head[8+i*4:]) }
	n := int64(fan(255))
	lo, hi := int64(0), int64(fan(int(want[0])))
	if want[0] > 0 {
		lo = int64(fan(int(want[0]) - 1))
	}
	shaAt := func(i int64) []byte {
		b := make([]byte, 20)
		if _, err := f.ReadAt(b, 8+256*4+i*20); err != nil {
			return nil
		}
		return b
	}
	for lo < hi {
		mid := (lo + hi) / 2
		got := shaAt(mid)
		if got == nil {
			return 0, false
		}
		switch c := bytes.Compare(got, want); {
		case c == 0:
			base := 8 + 256*4 + n*20 + n*4
			b := make([]byte, 4)
			if _, err := f.ReadAt(b, base+mid*4); err != nil {
				return 0, false
			}
			o := binary.BigEndian.Uint32(b)
			if o&0x80000000 == 0 {
				return int64(o), true
			}
			big := make([]byte, 8)
			if _, err := f.ReadAt(big, base+n*4+int64(o&0x7fffffff)*8); err != nil {
				return 0, false
			}
			return int64(binary.BigEndian.Uint64(big)), true
		case c < 0:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return 0, false
}

// packedDate reads a commit stored whole at off in a pack.
func packedDate(pack string, off int64) time.Time {
	fi, err := os.Lstat(pack)
	if err != nil || !fi.Mode().IsRegular() || off <= 0 || off >= fi.Size() {
		return time.Time{}
	}
	f, err := os.Open(pack)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	r := bufio.NewReader(io.NewSectionReader(f, off, fi.Size()-off))
	c, err := r.ReadByte()
	if err != nil || (c>>4)&7 != 1 { // 1 is a commit; deltas are not followed
		return time.Time{}
	}
	for c&0x80 != 0 {
		if c, err = r.ReadByte(); err != nil {
			return time.Time{}
		}
	}
	return dateOf(r, false)
}
