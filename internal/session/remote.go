package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A conversation shown on the Kyro console through remote control keeps
// the console's chat it was shown in: its log records the remote id it was
// last sent under (a "remote" record), so turning remote control on again,
// in this Kyro Code or in a background session, lands in the same chat.

// Remote records that the conversation is shown under the remote id
// session, at the page's address url ("" when not known yet).
func (l *Log) Remote(session, url string) {
	if l == nil || session == "" {
		return
	}
	l.write(record{T: time.Now(), Kind: "remote", Data: map[string]string{"session": session, "url": url}})
}

// LastRemote is the remote id and address the conversation at path was
// last shown under; ok is false when it never was.
func LastRemote(path string) (session, url string, ok bool) {
	raw, found := LastEvent(path, "remote")
	if !found {
		return "", "", false
	}
	var d struct {
		Session string `json:"session"`
		URL     string `json:"url"`
	}
	if json.Unmarshal(raw, &d) != nil || d.Session == "" {
		return "", "", false
	}
	return d.Session, d.URL, true
}

// DerivedRemoteID is the remote id made from a conversation's log path
// alone: the same each time the conversation is opened again.
func DerivedRemoteID(path string) string {
	p := path
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	sum := sha256.Sum256([]byte("remote:" + filepath.Clean(p)))
	return "kyro-" + hex.EncodeToString(sum[:12])
}

// RemoteID is the remote id the conversation at path is shown under: the
// one it was last shown under, else the one made from its path.
func RemoteID(path string) string {
	if id, _, ok := LastRemote(path); ok {
		return id
	}
	return DerivedRemoteID(path)
}

// ShortID is the part of a remote id people type: the first 6 hex
// characters after "kyro-".
func ShortID(remoteID string) string {
	h := strings.TrimPrefix(remoteID, "kyro-")
	if len(h) > 6 {
		h = h[:6]
	}
	return h
}

// FileID is a session file's own id: its name without .jsonl.
func FileID(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".jsonl")
}

// Find is the conversation in dir that query names, as kyro --resume
// takes it: a number (the row of kyro sessions, newest first), the file's
// id or a unique prefix of at least 4 characters, the short id of its
// remote id (with or without "kyro-", or more of the hex), a name given
// with Rename (case aside), or a title equal to query. It gives the one
// match, or an error that says there is none or which ones match.
func Find(dir, query string) (Info, error) {
	q := strings.TrimSpace(query)
	list := List(dir)
	if q == "" {
		return Info{}, errors.New("Name the conversation: a number, an id or a name. kyro sessions lists them.")
	}
	if n, err := strconv.Atoi(q); err == nil && n >= 1 && n <= len(list) && !strings.HasPrefix(q, "0") {
		return list[n-1], nil
	}
	pick := func(matches []Info) (Info, bool, error) {
		switch len(matches) {
		case 0:
			return Info{}, false, nil
		case 1:
			return matches[0], true, nil
		}
		var names []string
		for i, m := range matches {
			if i == 4 {
				names = append(names, "…")
				break
			}
			names = append(names, ShortID(RemoteID(m.Path))+" “"+m.Title+"”")
		}
		return Info{}, true, fmt.Errorf("“%s” matches %d conversations: %s. Give more of the id.", q, len(matches), strings.Join(names, ", "))
	}
	// The file's id, whole or a prefix of at least 4 characters.
	var byFile []Info
	for _, in := range list {
		id := FileID(in.Path)
		if id == q {
			return in, nil
		}
		if len(q) >= 4 && strings.HasPrefix(id, q) {
			byFile = append(byFile, in)
		}
	}
	if in, ok, err := pick(byFile); ok {
		return in, err
	}
	// The remote id's hex, from 4 characters.
	hexq := strings.ToLower(strings.TrimPrefix(strings.ToLower(q), "kyro-"))
	if len(hexq) >= 4 && isHex(hexq) {
		var byRemote []Info
		for _, in := range list {
			if strings.HasPrefix(strings.TrimPrefix(RemoteID(in.Path), "kyro-"), hexq) {
				byRemote = append(byRemote, in)
			}
		}
		if in, ok, err := pick(byRemote); ok {
			return in, err
		}
	}
	var byName, byTitle []Info
	for _, in := range list {
		switch {
		case in.Named && strings.EqualFold(in.Title, q):
			byName = append(byName, in)
		case in.Title == q:
			byTitle = append(byTitle, in)
		}
	}
	if in, ok, err := pick(byName); ok {
		return in, err
	}
	if in, ok, err := pick(byTitle); ok {
		return in, err
	}
	return Info{}, fmt.Errorf("No conversation here matches “%s”. kyro sessions lists them.", q)
}

func isHex(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}
