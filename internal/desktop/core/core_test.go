package core

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/desktop/wire"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

func TestLocalFilesGoIntoTheCommand(t *testing.T) {
	c := remote.Command{Type: "send_message", Attachments: []remote.FileRef{{Blob: "aa"}, {Blob: "bb"}}, Pastes: []remote.FileRef{{Blob: "cc"}}}
	local(&c, map[string]string{"aa": `C:\x\shot.png`, "cc": `C:\x\paste.txt`})
	if c.Attachments[0].Path != `C:\x\shot.png` || c.Pastes[0].Path != `C:\x\paste.txt` {
		t.Fatalf("paths not set: %+v %+v", c.Attachments, c.Pastes)
	}
	if c.Attachments[1].Err == nil || c.Attachments[1].Path != "" {
		t.Fatalf("a file the window did not give is not refused: %+v", c.Attachments[1])
	}
}

func TestAckEventIsACommandAck(t *testing.T) {
	text := "taken back"
	raw, err := ackEvent(remote.Ack{CommandID: "d4", Status: remote.Accepted, What: "taken_back", Text: &text})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(raw, &m)
	if m["type"] != "command_ack" || m["command_id"] != "d4" || m["text"] != "taken back" {
		t.Fatalf("ack event = %s", raw)
	}
}

func TestBlobsAreWrittenOnceBySHA(t *testing.T) {
	dir := t.TempDir()
	b := remote.NewBlob([]byte("picture"), "shot.png", "image/png")
	writeBlob(dir, b.SHA(), b.Data)
	writeBlob(dir, b.SHA(), []byte("something else")) // there already: kept
	got, err := os.ReadFile(filepath.Join(dir, b.SHA()))
	if err != nil || string(got) != "picture" {
		t.Fatalf("blob = %q, %v", got, err)
	}
	writeBlob(dir, "../escape", []byte("x"))
	if _, err := os.Stat(filepath.Join(dir, "..", "escape")); err == nil {
		t.Fatal("a name that is not a SHA-256 was written")
	}
}

func TestPumpFoldsChangesIntoFewFrames(t *testing.T) {
	m := remote.NewMirror()
	v := m.Watch()
	defer v.Close()
	var out bytes.Buffer
	w := &writer{out: &out}
	stop := make(chan struct{})
	done := make(chan struct{})
	shown := &atomic.Bool{}
	shown.Store(true)
	go pump(v, w, Options{Every: 40 * time.Millisecond}, shown, stop, done)
	id := m.Add("a", "assistant_message", "", remote.Fields{"text": "", "done": false})
	for i := 0; i < 500; i++ {
		m.Append(id, "text", "x")
	}
	time.Sleep(120 * time.Millisecond)
	close(stop)
	<-done
	frames := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(frames) > 4 {
		t.Fatalf("%d frames for one burst of 500 pieces, want a few", len(frames))
	}
	text := ""
	for _, line := range frames {
		var f wire.Out
		if err := json.Unmarshal([]byte(line), &f); err != nil || f.T != wire.Events {
			t.Fatalf("frame %q: %v", line, err)
		}
		for _, raw := range f.Events {
			var ev map[string]any
			json.Unmarshal(raw, &ev)
			switch ev["type"] {
			case "snapshot":
				for _, it := range ev["items"].([]any) {
					text += it.(map[string]any)["fields"].(map[string]any)["text"].(string)
				}
			case "item_add":
				text += ev["fields"].(map[string]any)["text"].(string)
			case "item_append":
				text += ev["text"].(string)
			}
		}
	}
	if text != strings.Repeat("x", 500) {
		t.Fatalf("the reply arrived as %d characters, want 500", len(text))
	}
}

// TestPumpSlowsForAHiddenSession: a session the window does not show sends
// at most one frame each Idle.
func TestPumpSlowsForAHiddenSession(t *testing.T) {
	m := remote.NewMirror()
	v := m.Watch()
	defer v.Close()
	var out bytes.Buffer
	w := &writer{out: &out}
	stop := make(chan struct{})
	done := make(chan struct{})
	shown := &atomic.Bool{}
	go pump(v, w, Options{Every: 5 * time.Millisecond, Idle: 300 * time.Millisecond}, shown, stop, done)
	id := m.Add("a", "assistant_message", "", remote.Fields{"text": "", "done": false})
	for i := 0; i < 20; i++ {
		m.Append(id, "text", "x")
		time.Sleep(20 * time.Millisecond) // 400 ms of changes
	}
	close(stop)
	<-done
	w.mu.Lock()
	frames := strings.Count(out.String(), `"t":"events"`)
	w.mu.Unlock()
	if frames > 4 {
		t.Fatalf("a hidden session sent %d frames in 400 ms", frames)
	}
	if !strings.Contains(out.String(), "xxxxxxxxxx") {
		t.Fatal("the changes were lost")
	}
}

// A file-backed blob (a song) is copied into the cache from its file,
// hashed as it is copied: kept only when its SHA-256 is the one named, so a
// file changed since leaves none.
func TestFileBlobsAreCopiedWhenTheirHashHolds(t *testing.T) {
	dir, src := t.TempDir(), t.TempDir()
	song := filepath.Join(src, "song.mp3")
	os.WriteFile(song, []byte("ID3 the song"), 0o644)
	b := remote.NewBlob([]byte("ID3 the song"), "song.mp3", "audio/mpeg")
	fb := remote.FileBlob(song, b.SHA(), "song.mp3", "audio/mpeg")
	copyBlob(dir, fb.SHA(), fb.Path)
	if got, err := os.ReadFile(filepath.Join(dir, fb.SHA())); err != nil || string(got) != "ID3 the song" {
		t.Fatalf("copied = %q, %v", got, err)
	}
	other := filepath.Join(src, "other.mp3")
	os.WriteFile(other, []byte("ID3 changed"), 0o644)
	wrongSHA := remote.NewBlob([]byte("ID3 as it was"), "", "").SHA()
	copyBlob(dir, wrongSHA, other)
	if _, err := os.Stat(filepath.Join(dir, wrongSHA)); err == nil {
		t.Fatal("a file whose hash is not the one named was kept")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
	copyBlob(dir, "../escape", song)
	if _, err := os.Stat(filepath.Join(dir, "..", "escape")); err == nil {
		t.Fatal("a name that is not a SHA-256 was written")
	}
	// The pump writes it as it sends the events that name it.
	m := remote.NewMirror()
	v := m.Watch()
	defer v.Close()
	v.Take()
	m.Add("t", "tool_call", "", remote.Fields{"audio": []any{map[string]any{"clip": fb}}})
	cache := t.TempDir()
	var out bytes.Buffer
	flush(v, &writer{out: &out}, Options{Blobs: cache})
	if _, err := os.Stat(filepath.Join(cache, fb.SHA())); err != nil {
		t.Fatalf("the song is not in the cache: %v", err)
	}
}
