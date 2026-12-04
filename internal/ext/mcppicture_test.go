package ext

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/mcp"
	"github.com/sirxsniper/kyro-harness/internal/picture"
)

// A picture an MCP tool returns reaches the model scaled, as read_file's
// do; a small one is sent as it came.
func TestMCPPictureIsScaled(t *testing.T) {
	encode := func(w, h int) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 120, 255})
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	big, small := encode(4000, 1000), encode(40, 30)
	r := convert("shots__capture", &mcp.CallResult{Content: []mcp.Content{
		{Type: "image", MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(big)},
		{Type: "image", MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(small)},
	}})
	if len(r.Images) != 2 {
		t.Fatalf("got %d pictures: %+v", len(r.Images), r)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(r.Images[0].Data))
	if err != nil || format != "png" || max(cfg.Width, cfg.Height) != picture.MaxEdge || cfg.Width != 4*cfg.Height {
		t.Fatalf("the large picture went as %dx%d %s (%v)", cfg.Width, cfg.Height, format, err)
	}
	if !strings.Contains(r.Images[0].Note, "image 1 from shots__capture") || !strings.Contains(r.Images[0].Note, "scaled from 4000×1000") {
		t.Fatalf("note: %q", r.Images[0].Note)
	}
	if !bytes.Equal(r.Images[1].Data, small) || r.Images[1].Note != "image 2 from shots__capture" {
		t.Fatalf("the small picture was changed: %q", r.Images[1].Note)
	}
}
