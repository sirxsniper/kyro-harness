package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func shaOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// madeFile writes a made file and gives its Media as a Kyro Cloud call
// gives it.
func madeFile(t *testing.T, dir, name, kind, mime string, data []byte) tools.Media {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return tools.Media{Kind: kind, MIME: mime, Path: p, SHA: shaOf(data), Bytes: int64(len(data))}
}

// itemOf is the newest item of a kind the view was sent.
func itemOf(t *testing.T, evs []remote.Event, kind string) map[string]any {
	t.Helper()
	var out map[string]any
	for _, ev := range evs {
		if ev["type"] == "item_add" && ev["kind"] == kind {
			out = asJSON(ev["fields"])
		}
		if ev["type"] == "snapshot" {
			for _, x := range ev["items"].([]any) {
				if it := asJSON(x); it["kind"] == kind {
					out, _ = it["fields"].(map[string]any)
				}
			}
		}
	}
	return out
}

// A Kyro Cloud call's item carries what it made: the picture with its
// bytes, the animation as its still with the GIF in moving (file-backed and
// local-only), the song file-backed and local-only, the files in saved;
// the family is media; the pictures go to the Pictures tab without a proof
// number, even with a proof screenshot not listed yet.
func TestCloudCallItemCarriesWhatItMade(t *testing.T) {
	m, v := deskModel(t)
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\n made")
	pic := madeFile(t, dir, "fox.png", "image", "image/png", png)
	pic.Data, pic.Width, pic.Height = png, 1024, 1024
	gif := madeFile(t, dir, "wink.gif", "image", "image/gif", []byte("GIF89a moving"))
	gif.Poster = []byte("\x89PNG\r\n\x1a\n still")
	gif.Also = []string{filepath.Join(dir, "wink.webp")}
	song := madeFile(t, dir, "song.wav", "audio", "audio/wav", []byte("RIFF....WAVEfmt song"))
	song.Seconds, song.Title, song.Style, song.Lyrics = 2, "Through Your Eyes", "pop", "[verse]\nLa la"

	// a proof screenshot the State keeps, not listed yet: a made picture never takes its number
	m.a.State().AddPicture(tools.Pic{Place: "/index.html", W: 1280, H: 800, At: time.Now()})
	v.Take() // the start's snapshot
	m.rcEvent(agent.Event{Kind: agent.EvToolStart, Tool: "make_picture", CallID: "c1", Summary: "a fox"})
	m.rcEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "make_picture", CallID: "c1", Link: pic.Path, Display: "picture · fox.png", Media: []tools.Media{pic}})
	m.rcEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "retouch_picture", CallID: "c2", Link: gif.Path, Media: []tools.Media{gif}})
	m.rcEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "make_song", CallID: "c3", Link: song.Path, Media: []tools.Media{song}})
	evs := v.Take()

	var calls []map[string]any
	var blobs = remote.Blobs(evs)
	for _, ev := range evs {
		if ev["type"] == "item_add" && ev["kind"] == "tool_call" || ev["type"] == "item_update" {
			if f := asJSON(ev["fields"]); f["saved"] != nil {
				calls = append(calls, f)
			}
		}
	}
	if len(calls) != 3 {
		t.Fatalf("calls with what they made: %v", calls)
	}
	p := calls[0]
	if p["family"] != "media" || len(p["images"].([]any)) != 1 || p["moving"] != nil || p["saved"].([]any)[0] != pic.Path {
		t.Fatalf("the picture's item = %v", p)
	}
	if b := blobs[pic.SHA]; b == nil || b.Local || len(b.Data) == 0 {
		t.Fatalf("the picture rides with its bytes: %+v", b)
	}
	a := calls[1]
	still := a["images"].([]any)[0].(map[string]any)["blob"].(string)
	mv := a["moving"].([]any)[0].(map[string]any)
	if still != shaOf(gif.Poster) || mv["blob"] != gif.SHA {
		t.Fatalf("the animation = %v", a)
	}
	if b := blobs[gif.SHA]; b == nil || !b.Local || b.Data != nil || b.Path != gif.Path {
		t.Fatalf("the GIF is file-backed and local-only: %+v", b)
	}
	s := calls[2]
	clip := s["audio"].([]any)[0].(map[string]any)
	if clip["mime"] != "audio/wav" || clip["title"] != "Through Your Eyes" || clip["duration_ms"] != float64(2000) || clip["lyrics"] != "[verse]\nLa la" || clip["path"] != song.Path {
		t.Fatalf("the song = %v", clip)
	}
	if b := blobs[song.SHA]; b == nil || !b.Local || b.Data != nil {
		t.Fatalf("the song is file-backed and local-only: %+v", b)
	}

	m.rcState(false)
	d := asJSON(deskPartOf(t, v))
	rows, _ := d["pictures"].([]any)
	if len(rows) != 2 {
		t.Fatalf("the Pictures tab = %v", d["pictures"])
	}
	for _, r := range rows {
		row := r.(map[string]any)
		if row["kind"] != "made" || row["number"] != nil {
			t.Fatalf("a made picture took a proof number: %v", row)
		}
	}
	if rows[0].(map[string]any)["moving"] != gif.SHA || rows[1].(map[string]any)["path"] != pic.Path {
		t.Fatalf("the rows (newest first) = %v", rows)
	}
}

// The desktop part says what Kyro Cloud is for the account, as the console
// last said it; with no Kyro console it says so.
func TestDesktopPartSaysKyroCloud(t *testing.T) {
	m, v := deskModel(t)
	m.rcState(false)
	if c := asJSON(deskPartOf(t, v))["cloud"].(map[string]any); c["state"] != "no_console" {
		t.Fatalf("no console: %v", c)
	}
	m.cloudTook(cloud.Status{State: "on", Console: "kyro", Chat: []string{"Sparky"}, Pictures: true, Songs: true, Folder: `C:\media\proj`, Licence: "Personal use only."}, false)
	m.rcState(false)
	c := asJSON(deskPartOf(t, v))["cloud"].(map[string]any)
	if c["state"] != "on" || c["console"] != "kyro" || c["chat"].([]any)[0] != "Sparky" || c["pictures"] != true || c["songs"] != true || c["folder"] != `C:\media\proj` || c["licence"] != "Personal use only." {
		t.Fatalf("on: %v", c)
	}
	m.cloudTook(cloud.Status{State: "off", Console: "kyro", Line: "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."}, false)
	m.rcState(false)
	c = asJSON(deskPartOf(t, v))["cloud"].(map[string]any)
	if c["state"] != "off" || !strings.HasPrefix(c["line"].(string), "Kyro Cloud is switched off") || c["pictures"] != nil {
		t.Fatalf("off: %v", c)
	}
}

// A reopened conversation's history shows what its calls made, from the
// log's media events, file-backed by their SHA-256 with no file read: in
// the turn of the call, and those of calls no longer in the messages (a
// compaction) as earlier_media; a file gone or changed is missing; the
// pictures are in the Pictures tab again.
func TestHistoryShowsWhatTheCallsMade(t *testing.T) {
	m, v := deskModel(t)
	dir := t.TempDir()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pic := madeFile(t, dir, "fox.png", "image", "image/png", []byte("\x89PNG fox"))
	gif := madeFile(t, dir, "wink.gif", "image", "image/gif", []byte("GIF89a wink"))
	still := []byte("\x89PNG still")
	os.WriteFile(filepath.Join(dir, "wink.poster.png"), still, 0o644)
	song := madeFile(t, dir, "song.mp3", "audio", "audio/mpeg", []byte("ID3 song"))
	edited := madeFile(t, dir, "old.mp3", "audio", "audio/mpeg", []byte("ID3 old"))
	early := madeFile(t, dir, "early.png", "image", "image/png", []byte("\x89PNG early"))
	ev := func(id, tool string, md tools.Media, poster string) {
		it := map[string]any{"kind": md.Kind, "mime": md.MIME, "path": md.Path, "sha256": md.SHA, "bytes": md.Bytes, "title": "T " + id}
		if poster != "" {
			it["poster_sha256"] = poster
		}
		log.Event("media", map[string]any{"id": id, "tool": tool, "items": []any{it}})
	}
	ev("gone1", "make_picture", early, "") // its call was compacted away
	ev("c1", "make_picture", pic, "")
	ev("c2", "retouch_picture", gif, shaOf(still))
	ev("c3", "make_song", song, "")
	ev("c4", "make_song", edited, "")
	os.WriteFile(edited.Path, []byte("ID3 old!"), 0o644) // changed since: another size
	call := func(id, name string) provider.ToolCall {
		return provider.ToolCall{ID: id, Type: "function", Function: provider.FuncCall{Name: name, Arguments: "{}"}}
	}
	msgs := []provider.Message{
		{Role: "user", Content: "[Summary of the earlier conversation]\nThey made a picture."},
		{Role: "assistant", Content: "Noted."},
		{Role: "user", Content: "draw a fox"},
		{Role: "assistant", ToolCalls: []provider.ToolCall{call("c1", "make_picture"), call("c2", "retouch_picture")}},
		{Role: "tool", ToolCallID: "c1", Content: "made"},
		{Role: "tool", ToolCallID: "c2", Content: "made"},
		{Role: "assistant", Content: "Here they are."},
		{Role: "user", Content: "a song"},
		{Role: "assistant", ToolCalls: []provider.ToolCall{call("c3", "make_song"), call("c4", "make_song")}},
		{Role: "tool", ToolCallID: "c3", Content: "made"},
		{Role: "tool", ToolCallID: "c4", Content: "made"},
	}
	log.Close()
	m.a.SetLog(log)
	m.a.LoadMessages(msgs)
	m.rcReset("resume")
	h := itemOf(t, v.Take(), "history")
	if h == nil {
		t.Fatal("no history")
	}
	before := h["earlier_media"].([]any)
	if len(before) != 1 || before[0].(map[string]any)["path"] != early.Path || before[0].(map[string]any)["picture"].(map[string]any)["blob"] != early.SHA {
		t.Fatalf("earlier media = %v", before)
	}
	var turns []map[string]any
	for _, t := range h["turns"].([]any) {
		turns = append(turns, t.(map[string]any))
	}
	fox := turns[len(turns)-2]["media"].([]any)
	if len(fox) != 2 || fox[0].(map[string]any)["kind"] != "picture" || fox[0].(map[string]any)["picture"].(map[string]any)["blob"] != pic.SHA {
		t.Fatalf("the fox turn's media = %v", fox)
	}
	if w := fox[1].(map[string]any); w["picture"].(map[string]any)["blob"] != shaOf(still) || w["moving"].(map[string]any)["blob"] != gif.SHA {
		t.Fatalf("the animation in history = %v", w)
	}
	songs := turns[len(turns)-1]["media"].([]any)
	if s := songs[0].(map[string]any); s["kind"] != "song" || s["clip"].(map[string]any)["blob"] != song.SHA || s["missing"] != nil {
		t.Fatalf("the song in history = %v", s)
	}
	if s := songs[1].(map[string]any); s["missing"] != true || s["clip"] != nil {
		t.Fatalf("a song changed since = %v", s)
	}
	m.rcReset("resume") // read twice: listed once
	m.rcState(false)
	rows, _ := asJSON(deskPartOf(t, v))["pictures"].([]any)
	if len(rows) != 3 {
		t.Fatalf("the Pictures tab after a reopen = %v", rows)
	}
}

// Past the newest 200, a history names what was made without its file.
func TestHistoryMediaPastTheMostAreNotLoaded(t *testing.T) {
	m, v := deskModel(t)
	dir := t.TempDir()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	md := madeFile(t, dir, "p.png", "image", "image/png", []byte("\x89PNG p"))
	var calls []provider.ToolCall
	for i := range historyMediaMax + 3 {
		id := "c" + string(rune('a'+i%26)) + strings.Repeat("x", i/26)
		calls = append(calls, provider.ToolCall{ID: id, Type: "function", Function: provider.FuncCall{Name: "make_picture", Arguments: "{}"}})
		log.Event("media", map[string]any{"id": id, "tool": "make_picture", "items": []any{map[string]any{"kind": "image", "mime": "image/png", "path": md.Path, "sha256": md.SHA, "bytes": md.Bytes}}})
	}
	log.Close()
	m.a.SetLog(log)
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "many"}, {Role: "assistant", ToolCalls: calls}})
	m.rcReset("resume")
	h := itemOf(t, v.Take(), "history")
	media := h["turns"].([]any)[0].(map[string]any)["media"].([]any)
	off := 0
	for _, x := range media {
		if x.(map[string]any)["not_loaded"] == true {
			off++
		}
	}
	if len(media) != historyMediaMax+3 || off != 3 || media[0].(map[string]any)["not_loaded"] != true {
		t.Fatalf("%d media, %d not loaded", len(media), off)
	}
}

// A reopened conversation's made pictures keep when they were made (the
// log's time) and the turn they were made in, in the Pictures tab and in
// the history (the viewer's When and From): never "just now" and
// "earlier" for a picture of a turn shown. One a compaction took is
// earlier.
func TestHistoryPicturesKeepTheirTurnAndTime(t *testing.T) {
	m, v := deskModel(t)
	dir := t.TempDir()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := log.Path
	log.Close()
	fox := madeFile(t, dir, "fox.png", "image", "image/png", []byte("\x89PNG fox"))
	early := madeFile(t, dir, "early.png", "image", "image/png", []byte("\x89PNG early"))
	made := time.Now().Add(-72 * time.Hour).UTC().Truncate(time.Millisecond)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		id string
		md tools.Media
	}{{"gone1", early}, {"c1", fox}} {
		b, _ := json.Marshal(map[string]any{"t": made, "kind": "media", "data": map[string]any{"id": x.id, "tool": "make_picture",
			"items": []any{map[string]any{"kind": "image", "mime": "image/png", "path": x.md.Path, "sha256": x.md.SHA, "bytes": x.md.Bytes}}}})
		f.Write(append(b, '\n'))
	}
	f.Close()
	msgs := []provider.Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "Hi."},
		{Role: "user", Content: "draw a fox"},
		{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Type: "function", Function: provider.FuncCall{Name: "make_picture", Arguments: "{}"}}}},
		{Role: "tool", ToolCallID: "c1", Content: "made"},
	}
	l2, err := session.Append(path)
	if err != nil {
		t.Fatal(err)
	}
	m.a.SetLog(l2)
	m.a.LoadMessages(msgs)
	m.rcReset("resume")
	evs := v.Take()
	h := itemOf(t, evs, "history")
	row := h["turns"].([]any)[1].(map[string]any)["media"].([]any)[0].(map[string]any)
	if row["turn"] != float64(2) || row["tool"] != "make_picture" || row["at"] != float64(made.UnixMilli()) {
		t.Fatalf("the fox in history = %v", row)
	}
	m.rcState(false)
	rows, _ := asJSON(deskPartOf(t, v))["pictures"].([]any)
	got := map[string]map[string]any{}
	for _, r := range rows {
		got[r.(map[string]any)["sha"].(string)] = r.(map[string]any)
	}
	if r := got[fox.SHA]; r == nil || r["turn"] != float64(2) || r["at"] != float64(made.UnixMilli()) || r["kind"] != "made" {
		t.Fatalf("the fox in the Pictures tab = %v (made %d)", r, made.UnixMilli())
	}
	if r := got[early.SHA]; r == nil || r["turn"] != float64(0) || r["at"] != float64(made.UnixMilli()) {
		t.Fatalf("the compacted call's picture = %v", r)
	}
	l2.Close()
}

// desktop.cloud_folder makes Kyro Cloud's folder when it is not there
// yet, so Settings' Show folder opens it before the first picture or song;
// with Kyro Cloud not on it is refused and nothing is made.
func TestDesktopCloudFolderIsMadeForShowFolder(t *testing.T) {
	m, v := deskModel(t)
	dir := filepath.Join(t.TempDir(), "media", "proj")
	m.cloudTook(cloud.Status{State: "signed_out", Console: "kyro", Folder: dir}, false)
	ack := deskRun(t, m, v, remote.Command{Type: "desktop.cloud_folder", ID: "d1"})
	if ack["status"] != remote.Refused {
		t.Fatalf("signed out: %v", ack)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("the folder was made with Kyro Cloud not on")
	}
	m.cloudTook(cloud.Status{State: "on", Console: "kyro", Pictures: true, Folder: dir}, false)
	ack = deskRun(t, m, v, remote.Command{Type: "desktop.cloud_folder", ID: "d2"})
	if ack["status"] == remote.Refused || asJSON(ack["result"])["folder"] != dir {
		t.Fatalf("on: %v", ack)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("the folder is not there: %v", err)
	}
}
