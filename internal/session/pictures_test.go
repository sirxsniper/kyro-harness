package session

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

func bigPNG(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func widthOf(t *testing.T, u string) int {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(u[strings.Index(u, ",")+1:])
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width
}

// A picture kept from before pictures were scaled goes again scaled, but
// never a screenshot, nor one that signed reasoning was made behind.
func TestReopenedPicturesAreScaled(t *testing.T) {
	big := bigPNG(t, 3000, 300)
	pic := func(note string) provider.Message {
		return provider.Message{Role: "user", Content: []provider.Part{
			{Type: "text", Text: note}, {Type: "image_url", ImageURL: &provider.ImageURL{URL: big}},
		}}
	}
	l, _ := New(t.TempDir())
	l.KeepImages(true)
	l.Message(pic("[Attached image: signed.png]\n"))
	l.Message(provider.Message{Role: "assistant", Content: "seen", Blocks: []provider.Block{{Type: provider.BlockThinking, Text: "x", Signature: "sig"}}})
	l.Message(pic("[Attached image: design.png]\n"))
	l.Message(pic("screenshot of http://127.0.0.1:1/ at 3000×300"))
	l.Close()
	msgs, err := Load(l.Path)
	if err != nil || len(msgs) != 4 {
		t.Fatalf("read back %d messages: %v", len(msgs), err)
	}
	url := func(i int) string { return msgs[i].Content.([]provider.Part)[1].ImageURL.URL }
	if w := widthOf(t, url(0)); w != 3000 {
		t.Errorf("a picture before signed reasoning was scaled to %d", w)
	}
	if w := widthOf(t, url(2)); w != 2000 {
		t.Errorf("an attached picture reopened is %d wide, want 2000", w)
	}
	if w := widthOf(t, url(3)); w != 3000 {
		t.Errorf("a screenshot reopened is %d wide, want 3000", w)
	}
}
