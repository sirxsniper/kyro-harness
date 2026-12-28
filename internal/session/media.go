package session

import (
	"encoding/json"
	"time"
)

// MediaItem is one file a tool made for the user (a Kyro Cloud picture,
// animation or song), as the session log's "media" event records it: by
// its path and the SHA-256 it had when saved, never its data. A reopened
// conversation shows it again from the file.
type MediaItem struct {
	// ID is the tool call that made it.
	ID   string
	Tool string
	Kind string // "image" | "audio"
	MIME string
	Path string
	SHA  string
	// PosterSHA is the still of a moving picture (<name>.poster.png
	// beside the GIF), "" for a still one.
	PosterSHA string
	Title     string
	Style     string
	Lyrics    string
	// Also are the other files of the same result: an animation's WebP and
	// still, a song's lyrics (.txt).
	Also    []string
	W, H    int
	Seconds float64
	Bytes   int64
	// At is when it was made: when its event was written.
	At time.Time
}

// Media is every file the log's "media" events record, in log order: a
// conversation resumed goes on in the same log, so the files of its
// earlier runs are there too. No file is read but the log.
func Media(path string) []MediaItem {
	var out []MediaItem
	for _, e := range Events(path, "media") {
		var ev struct {
			ID    string `json:"id"`
			Tool  string `json:"tool"`
			Items []struct {
				Kind    string   `json:"kind"`
				MIME    string   `json:"mime"`
				Path    string   `json:"path"`
				SHA     string   `json:"sha256"`
				Bytes   int64    `json:"bytes"`
				W       int      `json:"w"`
				H       int      `json:"h"`
				Seconds float64  `json:"seconds"`
				Title   string   `json:"title"`
				Style   string   `json:"style"`
				Lyrics  string   `json:"lyrics"`
				Poster  string   `json:"poster_sha256"`
				Also    []string `json:"also"`
			} `json:"items"`
		}
		if json.Unmarshal(e.Data, &ev) != nil {
			continue
		}
		for _, it := range ev.Items {
			if it.Path == "" || (it.Kind != "image" && it.Kind != "audio") {
				continue
			}
			out = append(out, MediaItem{ID: ev.ID, Tool: ev.Tool, Kind: it.Kind, MIME: it.MIME, Path: it.Path, SHA: it.SHA,
				PosterSHA: it.Poster, Title: it.Title, Style: it.Style, Lyrics: it.Lyrics, Also: it.Also,
				W: it.W, H: it.H, Seconds: it.Seconds, Bytes: it.Bytes, At: e.T})
		}
	}
	return out
}

// CopyMedia writes into l the "media" events of the session log at from
// that a conversation going on from it in a log of its own keeps (a fork,
// a copy), as they were written (their time too), so its history shows
// what its calls made: those of the calls kept holds, and those of calls
// no longer in from's conversation (a compaction took their turns, which
// come before any fork). Those of calls from's conversation has and kept
// does not (the turns after a fork's cut) are left out.
func CopyMedia(l *Log, from string, kept map[string]bool) {
	if l == nil || from == "" || from == l.Path {
		return
	}
	evs := Events(from, "media")
	if len(evs) == 0 {
		return
	}
	had := map[string]bool{} // the calls of from's conversation now
	if msgs, err := load(from, true); err == nil {
		for _, m := range msgs {
			for _, tc := range m.ToolCalls {
				had[tc.ID] = true
			}
		}
	}
	for _, e := range evs {
		var ev struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(e.Data, &ev) != nil || ev.ID == "" || !kept[ev.ID] && had[ev.ID] {
			continue
		}
		l.write(record{T: e.T, Kind: "media", Data: e.Data})
	}
}
