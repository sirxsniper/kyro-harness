package tools

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// read_file sends a large picture scaled to 2000 pixels on its long edge,
// in its own format, and a small one as it is.
func TestReadFileScalesLargePictures(t *testing.T) {
	env := newEnv(t)
	var big, small bytes.Buffer
	png.Encode(&big, image.NewRGBA(image.Rect(0, 0, 2880, 1800)))
	jpeg.Encode(&small, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil)
	os.WriteFile(filepath.Join(env.Root, "retina.png"), big.Bytes(), 0o644)
	os.WriteFile(filepath.Join(env.Root, "small.jpg"), small.Bytes(), 0o644)

	r := run(t, env, ReadFile{}, map[string]any{"file_path": "retina.png"})
	if r.IsError || len(r.Images) != 1 || r.Images[0].MIME != "image/png" {
		t.Fatalf("read: %+v", r)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(r.Images[0].Data))
	if err != nil || format != "png" || cfg.Width != 2000 || cfg.Height != 1250 {
		t.Fatalf("sent %d×%d %s (%v), want 2000×1250 png", cfg.Width, cfg.Height, format, err)
	}
	if !strings.Contains(r.Content, "scaled from 2880×1800 to 2000×1250") {
		t.Fatalf("the model is not told it was scaled: %q", r.Content)
	}

	r = run(t, env, ReadFile{}, map[string]any{"file_path": "small.jpg"})
	if r.IsError || len(r.Images) != 1 || !bytes.Equal(r.Images[0].Data, small.Bytes()) || strings.Contains(r.Content, "scaled") {
		t.Fatalf("a small picture changed: %q", r.Content)
	}
}
