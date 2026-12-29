package skillimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Pinner is an Asker that is told, before each question an install, an
// update or a programs switch asks, the identity of what its yes would
// install or turn on (Plan.Identity; a bundle's files for programs on).
// Kyro Desktop's window answers in a call of its own, which fetches again:
// it ties each answer to that identity and to the question, so a source
// that changed in between is shown and asked about again, never installed
// on the yes given for what it held before.
type Pinner interface{ Fetched(identity string) }

// Identity is what the plan's fetches hold: each one's kind, source and
// folder with its full commit (an archive's or a file's sha256, an npm
// package's integrity), and, for a folder copied here, the sha256 of every
// file copied: a folder that is a git repository is copied as it is now,
// its working tree, so its HEAD commit alone does not say what is copied.
// Two plans with the same identity install the same files.
func (p *Plan) Identity() string {
	if p == nil {
		return ""
	}
	h := sha256.New()
	for _, st := range p.stages {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00", st.kind, st.source, st.path, st.commit)
		if st.commit == "" || st.kind == "folder" {
			if st.digest == "" {
				st.digest = hashesDigest(TreeHashes(st.src))
			}
			h.Write([]byte(st.digest))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hashesDigest is one sha256 over a folder's TreeHashes.
func hashesDigest(files map[string]string) string {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%s\x00%s\x00", k, files[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// pin tells a Pinner what the plans fetched, before a question.
func pin(a Asker, plans ...*Plan) {
	pn, ok := a.(Pinner)
	if !ok {
		return
	}
	ids := make([]string, 0, len(plans))
	for _, p := range plans {
		ids = append(ids, p.Identity())
	}
	pn.Fetched(strings.Join(ids, "\n"))
}

// pinDir tells a Pinner what a bundle's folder holds, before a question
// about it (its programs).
func pinDir(a Asker, dir string) {
	if pn, ok := a.(Pinner); ok {
		pn.Fetched(hashesDigest(TreeHashes(dir)))
	}
}
