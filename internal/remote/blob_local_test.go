package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// A file-backed blob (a song) has the SHA-256 it was given and no data; it
// is never uploaded, and the console's blob_missing for it sends nothing
// again (it would answer the same for ever).
func TestLocalBlobsAreNeverUploaded(t *testing.T) {
	sum := sha256.Sum256([]byte("the song"))
	sha := hex.EncodeToString(sum[:])
	song := FileBlob(`C:\media\p\song.mp3`, sha, "song.mp3", "audio/mpeg")
	if song.SHA() != sha || song.Data != nil || !song.Local || song.Ref()["blob"] != sha || song.Ref()["name"] != "song.mp3" {
		t.Fatalf("file blob = %+v %v", song, song.Ref())
	}
	pic := NewBlob([]byte("\x89PNG picture"), "p.png", "image/png")
	u := newUploads(nil, "test")
	miss := u.missing(map[string]*Blob{song.SHA(): song, pic.SHA(): pic})
	if len(miss) != 1 || miss[0] != pic {
		t.Fatalf("to upload: %v", miss)
	}
	if again := u.lost([]string{song.SHA(), pic.SHA()}); len(again) != 1 || again[0] != pic.SHA() {
		t.Fatalf("sent again for: %v", again)
	}
	if blobBytes(map[string]any{"clip": song}) != 0 {
		t.Fatal("a file-backed blob counts bytes it does not hold")
	}
}
