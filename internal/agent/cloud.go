package agent

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Kyro Cloud's tools (make_picture, retouch_picture, make_song) are in the
// list when its state is on as a conversation starts afresh, last of the
// built-in tools, built from the caps the state cache keeps, so the list is
// the same bytes from start to start. Within a conversation the list stays
// as it began (fixedstart.go): SetCloud changes the live state at once,
// which the tools read when called (off: they answer the line and send
// nothing), and the list at the next fresh start (/new, a compaction, a
// reopened conversation, /reload's next one). Subagents never use them.

// cloudTools are Kyro Cloud's tools for a start with cfg: none without
// Kyro Cloud or while it is off.
func cloudTools(cfg Config) []tools.Tool {
	if cfg.Cloud == nil {
		return nil
	}
	_, st, caps := cfg.Cloud.Get()
	if cfg.CloudCaps.Images != nil || cfg.CloudCaps.Songs != nil {
		caps = cfg.CloudCaps
	}
	if !st.On {
		return nil
	}
	return cloud.Tools(cfg.Cloud, caps)
}

// lastBuiltin is the name of the last built-in tool before Kyro Cloud's.
func lastBuiltin(cfg Config) string {
	c := cfg
	c.Cloud = nil
	list := builtinTools(c)
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1].Name()
}

// SetCloud takes Kyro Cloud's state as Kyro last found it (a sign-in, a
// sign-out, /reload, a call that the console answered "off"): at once for
// the calls, which read it; for the tool list at the next fresh start, or
// now when this conversation has sent nothing yet. Nothing else changes the
// cloud tools, so the prompt start stays the same within a conversation.
func (a *Agent) SetCloud(svc *cloud.Service, st cloud.State, caps cloud.Caps) {
	if a.cfg.Cloud == nil || a.sub != "" {
		return
	}
	a.cfg.Cloud.Set(svc, st, caps)
	a.mu.Lock()
	if !a.toolsFixed {
		a.cloudToolsLocked()
	}
	a.mu.Unlock()
}

// CloudLive is Kyro Cloud's live state (nil: none in this session).
func (a *Agent) CloudLive() *cloud.Live { return a.cfg.Cloud }

// cloudToolsLocked makes the tool list match Kyro Cloud's state: its tools
// in their place after the built-in ones while it is on, none while it is
// off. Call with a.mu held, at a fresh start.
func (a *Agent) cloudToolsLocked() {
	if a.cfg.Cloud == nil || a.sub != "" {
		return
	}
	_, st, caps := a.cfg.Cloud.Get()
	var want []tools.Tool
	if st.On {
		want = cloud.Tools(a.cfg.Cloud, caps)
	}
	keep := map[string]bool{}
	for _, t := range want {
		keep[t.Name()] = true
	}
	var gone []string
	for _, n := range cloud.Names {
		if _, ok := a.reg.Get(n); ok && !keep[n] {
			gone = append(gone, n)
		}
	}
	a.reg.Remove(gone...)
	if len(want) > 0 {
		a.reg.Insert(a.cloudAt, want...)
	}
}

// mediaItem is one file of a "media" event in the session log: what a
// reopened conversation shows again, by its hash, with no data.
type mediaItem struct {
	Kind    string   `json:"kind"`
	MIME    string   `json:"mime"`
	Path    string   `json:"path"`
	SHA     string   `json:"sha256"`
	Bytes   int64    `json:"bytes"`
	W       int      `json:"w,omitempty"`
	H       int      `json:"h,omitempty"`
	Seconds float64  `json:"seconds,omitempty"`
	Title   string   `json:"title,omitempty"`
	Style   string   `json:"style,omitempty"`
	Lyrics  string   `json:"lyrics,omitempty"`
	Poster  string   `json:"poster_sha256,omitempty"`
	Also    []string `json:"also,omitempty"`
}

// mediaLog is a call's media as the log keeps them.
func mediaLog(ms []tools.Media) []mediaItem {
	out := make([]mediaItem, 0, len(ms))
	for _, m := range ms {
		it := mediaItem{Kind: m.Kind, MIME: m.MIME, Path: m.Path, SHA: m.SHA, Bytes: m.Bytes, W: m.Width, H: m.Height,
			Seconds: m.Seconds, Title: m.Title, Style: m.Style, Lyrics: m.Lyrics, Also: m.Also}
		if len(m.Poster) > 0 {
			h := sha256.Sum256(m.Poster)
			it.Poster = hex.EncodeToString(h[:])
		}
		out = append(out, it)
	}
	return out
}
