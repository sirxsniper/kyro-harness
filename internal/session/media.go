package session

import "encoding/json"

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
				W: it.W, H: it.H, Seconds: it.Seconds, Bytes: it.Bytes})
		}
	}
	return out
}
