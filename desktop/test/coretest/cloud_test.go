package coretest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fm "github.com/sirxsniper/kyro-harness/desktop/test/fakemodel"
)

// madeFile writes a file Kyro Cloud made into the home's media folder and
// gives its media item as the log keeps it.
func madeFile(t *testing.T, dir, name, kind, mime string, data []byte, more map[string]any) map[string]any {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(data)
	it := map[string]any{"kind": kind, "mime": mime, "path": p, "sha256": hex.EncodeToString(h[:]), "bytes": len(data)}
	for k, v := range more {
		it[k] = v
	}
	return it
}

// A reopened conversation's history shows what its Kyro Cloud calls made,
// from the log's media events (the core reads no file to build it): the
// picture and the animation's still with its GIF in the turn of the calls,
// the song as a clip, one whose call a compaction took first as
// earlier_media; the files reach the window's cache (copied by the core,
// their SHA-256 checked) and the pictures its Pictures tab (made, no proof
// number). A song file changed since is missing, and is not copied.
func TestAReopenedConversationShowsWhatKyroCloudMade(t *testing.T) {
	sc := oneModel()
	sc.Default = &fm.Turn{Reply: []fm.Step{{Text: "noted: {{user}}"}}}
	s, _, h := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("remember the lighthouse")
	s.WaitItem("the reply", Kind("assistant_message", "lighthouse"))
	s.Idle()
	var part struct {
		Conversation string `json:"conversation"`
	}
	if !s.State("desktop", &part) || !strings.HasSuffix(part.Conversation, ".jsonl") {
		t.Fatalf("no conversation in the desktop part: %+v", part)
	}
	s.Quit()

	media := filepath.Join(h.Dir, "media", "proj")
	os.MkdirAll(media, 0o700)
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("p"), 400)...)
	still := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("s"), 300)...)
	pic := madeFile(t, media, "fox.png", "image", "image/png", png, map[string]any{"w": 1024, "h": 1024})
	early := madeFile(t, media, "early.png", "image", "image/png", append(png, 'e'), nil)
	os.WriteFile(filepath.Join(media, "wink.poster.png"), still, 0o600)
	sh := sha256.Sum256(still)
	gif := madeFile(t, media, "wink.gif", "image", "image/gif", []byte("GIF89a moving"), map[string]any{"poster_sha256": hex.EncodeToString(sh[:])})
	song := madeFile(t, media, "song.wav", "audio", "audio/wav", append([]byte("RIFF....WAVEfmt "), bytes.Repeat([]byte{1}, 2000)...),
		map[string]any{"seconds": 2.0, "title": "Harbour Lights", "lyrics": "[Verse]\nLights"})
	old := madeFile(t, media, "old.wav", "audio", "audio/wav", []byte("RIFF old song"), nil)
	os.WriteFile(old["path"].(string), []byte("RIFF old song, changed"), 0o600) // changed since: another size

	at := time.Now().UTC().Format(time.RFC3339Nano)
	call := func(id, name string) map[string]any {
		return map[string]any{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": "{}"}}
	}
	ev := func(id, tool string, items ...map[string]any) map[string]any {
		return map[string]any{"t": at, "kind": "media", "data": map[string]any{"id": id, "tool": tool, "items": items}}
	}
	msg := func(m map[string]any) map[string]any { return map[string]any{"t": at, "kind": "message", "msg": m} }
	lines := []map[string]any{
		ev("gone", "make_picture", early), // a call no message holds any more
		msg(map[string]any{"role": "user", "content": "draw a fox, animate it, and a song"}),
		msg(map[string]any{"role": "assistant", "content": "", "tool_calls": []any{call("c1", "make_picture"), call("c2", "retouch_picture"), call("c3", "make_song"), call("c4", "make_song")}}),
		ev("c1", "make_picture", pic), ev("c2", "retouch_picture", gif), ev("c3", "make_song", song), ev("c4", "make_song", old),
		msg(map[string]any{"role": "tool", "tool_call_id": "c1", "content": "made"}),
		msg(map[string]any{"role": "tool", "tool_call_id": "c2", "content": "made"}),
		msg(map[string]any{"role": "tool", "tool_call_id": "c3", "content": "made"}),
		msg(map[string]any{"role": "tool", "tool_call_id": "c4", "content": "made"}),
		msg(map[string]any{"role": "assistant", "content": "Here they are."}),
	}
	f, err := os.OpenFile(part.Conversation, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		b, _ := json.Marshal(l)
		f.Write(append(b, '\n'))
	}
	f.Close()

	s2 := Start(t, h, StartOptions{Args: []string{"-c"}}).Ready()
	hist := s2.WaitItem("the history with what the calls made", func(it Item) bool {
		b, _ := json.Marshal(it.Fields)
		return it.Kind == "history" && strings.Contains(string(b), "earlier_media")
	})
	var hf struct {
		Turns []struct {
			Media []map[string]any `json:"media"`
		} `json:"turns"`
		Earlier []map[string]any `json:"earlier_media"`
	}
	b, _ := json.Marshal(hist.Fields)
	json.Unmarshal(b, &hf)
	blobOf := func(m map[string]any, k string) string {
		r, _ := m[k].(map[string]any)
		s, _ := r["blob"].(string)
		return s
	}
	if len(hf.Earlier) != 1 || blobOf(hf.Earlier[0], "picture") != early["sha256"] {
		t.Fatalf("earlier media = %v", hf.Earlier)
	}
	last := hf.Turns[len(hf.Turns)-1].Media
	if len(last) != 4 || blobOf(last[0], "picture") != pic["sha256"] || blobOf(last[1], "picture") != hex.EncodeToString(sh[:]) ||
		blobOf(last[1], "moving") != gif["sha256"] || blobOf(last[2], "clip") != song["sha256"] || last[2]["kind"] != "song" ||
		last[3]["missing"] != true || last[3]["clip"] != nil {
		t.Fatalf("the turn's media = %v", last)
	}
	// The files reach the window's cache, copied whole; the changed song does not.
	cache := filepath.Join(h.Dir, "cache", "blobs")
	for _, it := range []map[string]any{pic, early, gif, song} {
		sha := it["sha256"].(string)
		s2.Wait("the file in the cache", 20*time.Second, func(*Session) bool {
			got, err := os.ReadFile(filepath.Join(cache, sha))
			want, _ := os.ReadFile(it["path"].(string))
			return err == nil && bytes.Equal(got, want)
		})
	}
	if _, err := os.Stat(filepath.Join(cache, old["sha256"].(string))); err == nil {
		t.Fatal("a song changed since was copied")
	}
	// The Pictures tab has the made pictures, never as proof.
	s2.Wait("the Pictures tab", 20*time.Second, func(s *Session) bool {
		var d struct {
			Pictures []map[string]any `json:"pictures"`
		}
		ok := s.state["desktop"] != nil && json.Unmarshal(s.state["desktop"], &d) == nil // under the session's lock
		n := 0
		for _, p := range d.Pictures {
			if p["kind"] == "made" && p["number"] == nil {
				n++
			}
		}
		return ok && n == 3
	})
}

// A forked conversation keeps what its Kyro Cloud calls made: /fork ("All
// of it") of a reopened conversation writes the kept calls' media events
// into the new log, so the forked history shows the picture right after
// the fork and again when it is reopened; the original keeps it too.
func TestAForkedConversationKeepsWhatKyroCloudMade(t *testing.T) {
	sc := oneModel()
	sc.Default = &fm.Turn{Reply: []fm.Step{{Text: "noted: {{user}}"}}}
	s, _, h := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("remember the lighthouse")
	s.WaitItem("the reply", Kind("assistant_message", "lighthouse"))
	s.Idle()
	var part struct {
		Conversation string `json:"conversation"`
	}
	if !s.State("desktop", &part) || !strings.HasSuffix(part.Conversation, ".jsonl") {
		t.Fatalf("no conversation in the desktop part: %+v", part)
	}
	conv := part.Conversation
	s.Quit()

	media := filepath.Join(h.Dir, "media", "proj")
	os.MkdirAll(media, 0o700)
	pic := madeFile(t, media, "fox.png", "image", "image/png", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("p"), 400)...), map[string]any{"w": 1024, "h": 1024})
	sha := pic["sha256"].(string)
	at := time.Now().UTC().Format(time.RFC3339Nano)
	msg := func(m map[string]any) map[string]any { return map[string]any{"t": at, "kind": "message", "msg": m} }
	f, err := os.OpenFile(conv, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []map[string]any{
		msg(map[string]any{"role": "user", "content": "draw a fox"}),
		msg(map[string]any{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "make_picture", "arguments": "{}"}}}}),
		{"t": at, "kind": "media", "data": map[string]any{"id": "c1", "tool": "make_picture", "items": []any{pic}}},
		msg(map[string]any{"role": "tool", "tool_call_id": "c1", "content": "made"}),
		msg(map[string]any{"role": "assistant", "content": "Here it is."}),
	} {
		b, _ := json.Marshal(l)
		f.Write(append(b, '\n'))
	}
	f.Close()

	holds := func(it Item) bool {
		b, _ := json.Marshal(it.Fields)
		return it.Kind == "history" && strings.Contains(string(b), sha)
	}
	s2 := Start(t, h, StartOptions{Args: []string{"-c"}}).Ready()
	s2.WaitItem("the history with the picture", holds)
	s2.Idle()
	s2.Run("fork", "")
	p := s2.Prompt("picker")
	pick := ""
	for _, o := range p.Options() {
		if strings.HasPrefix(o.Label, "All of it") {
			pick = o.ID
		}
	}
	if pick == "" {
		t.Fatalf("the fork picker: %+v", p.Options())
	}
	s2.Answer(p, pick, nil)
	s2.Wait("the forked conversation", 20*time.Second, func(s *Session) bool {
		raw := s.state["desktop"]
		return raw != nil && json.Unmarshal(raw, &part) == nil && part.Conversation != "" && part.Conversation != conv
	})
	forked := part.Conversation
	s2.Wait("the forked history with the picture", 20*time.Second, func(s *Session) bool {
		for i := len(s.items) - 1; i >= 0; i-- {
			if s.items[i].Kind == "history" {
				return holds(s.items[i])
			}
		}
		return false
	})
	s2.Quit()
	b, _ := os.ReadFile(forked)
	if n := bytes.Count(b, []byte(`"kind":"media"`)); n != 1 {
		t.Fatalf("the forked log holds %d media events", n)
	}
	s3 := Start(t, h, StartOptions{Args: []string{"-c"}}).Ready()
	s3.WaitItem("the reopened fork's history with the picture", holds)
	s3.Quit()
	if b, _ := os.ReadFile(conv); !bytes.Contains(b, []byte(sha)) {
		t.Fatal("the original lost its media event")
	}
}
