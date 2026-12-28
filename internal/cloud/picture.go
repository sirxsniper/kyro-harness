package cloud

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/picture"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Made is one file Kyro Cloud made, saved: its sha256 computed while
// saving; Data the file for a screen when it is at most 8 MiB; Poster a
// moving picture's first frame as a PNG (saved beside it as
// <name>.poster.png); Also the other files of the same result (an
// animation's WebP); Note what Kyro changed of the request (a 4× upscale
// made 2×).
type Made struct {
	Path, MIME, SHA string
	Data, Poster    []byte
	PosterPath      string
	Width, Height   int
	Bytes           int64
	Also            []string
	Note            string
	Model           string
}

// PictureRequest is make_picture's: a new picture, or 1 to 3 pictures
// changed (Images, with an optional PNG Mask; Fine: the finer, slower pass).
// Size is a new picture's: square, landscape or portrait. SaveAs is a path
// in the project (Root) to save it to; "" is Kyro's folder.
type PictureRequest struct {
	Prompt, Size string
	Images       []string
	Mask         string
	Fine         bool
	Seed         *int64
	SaveAs, Root string
}

// RetouchRequest is retouch_picture's: Action remove_background, upscale
// (Scale 2 or 4), restore_face or animate (Motion).
type RetouchRequest struct {
	Image, Action string
	Scale         int
	Motion        string
	SaveAs, Root  string
}

// The limits a picture sent is fitted to: a change, background removal
// and face restoring take a long edge of 2048 and 4 MP; animate 1 MP;
// upscale keeps its result within 4 MP (x4 up to 0.25 MP, x2 up to 1 MP).
const (
	editEdge     = 2048
	editPixels   = 4 << 20
	animPixels   = 1 << 20
	upscale4Max  = 512 * 512
	upscale2Max  = 1 << 20
	inputMaxSize = 12 << 20
	readMaxSize  = 128 << 20
	shrunkEdge   = 1536
	screenMax    = 8 << 20
)

// input is one picture to send, fitted.
type input struct {
	given, path string
	data        []byte
	mime        string
	w, h        int
	note        string
	raw         []byte // as read, to fit again smaller
}

// loadInput reads a picture to send: absolute or relative to root, a
// regular file of PNG, JPEG or WebP (a mask: PNG), fitted within maxEdge
// and maxPixels, at most 12 MB after that. The errors are plain lines.
func loadInput(root, given string, maxEdge, maxPixels int, mask bool) (input, error) {
	given = strings.TrimSpace(given)
	in := input{given: given, path: tools.Resolve(root, given)}
	st, err := os.Stat(in.path)
	if err != nil || st.IsDir() {
		return in, errors.New("There is no picture at " + given + ".")
	}
	if st.Size() > readMaxSize {
		return in, errors.New(given + " is larger than Kyro Cloud takes (12 MB).")
	}
	raw, err := os.ReadFile(in.path)
	if err != nil {
		return in, errors.New("Could not read " + given + ": " + plainErr(err) + ".")
	}
	kind := picture.Sniff(raw)
	switch {
	case mask && kind != "image/png":
		return in, errors.New(given + " is not a PNG picture; a mask must be one.")
	case kind != "image/png" && kind != "image/jpeg" && kind != "image/webp":
		return in, errors.New(given + " is not a PNG, JPEG or WebP picture.")
	}
	in.raw, in.mime = raw, kind
	if err := in.fit(maxEdge, maxPixels); err != nil {
		return in, err
	}
	return in, nil
}

// fit fits the picture as read within the limits.
func (in *input) fit(maxEdge, maxPixels int) error {
	out, w, h, note, err := picture.FitBox(in.mime, in.raw, maxEdge, maxPixels)
	switch {
	case errors.Is(err, picture.ErrWebPTooBig):
		return errors.New(in.given + " is a WebP picture larger than Kyro Cloud takes; convert it to PNG or JPEG.")
	case errors.Is(err, picture.ErrNotPicture):
		return errors.New(in.given + " is not a PNG, JPEG or WebP picture.")
	case err != nil:
		return errors.New("Could not read " + in.given + ": " + err.Error() + ".")
	case len(out) > inputMaxSize:
		return errors.New(in.given + " is larger than Kyro Cloud takes (12 MB).")
	}
	in.data, in.w, in.h, in.note = out, w, h, note
	return nil
}

// file is the picture as a part of a multipart body.
func (in input) file(name string) part {
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}[in.mime]
	return part{name: name, file: "picture" + ext, mime: in.mime, data: in.data}
}

// Picture makes a picture (r.Images empty) or changes 1 to 3 pictures
// (Kyro Cloud's edit model; with Fine its finer pass), and saves what came.
// One picture call of this process runs at a time.
func (s *Service) Picture(ctx context.Context, r PictureRequest, progress func(string)) ([]Made, error) {
	if progress == nil {
		progress = func(string) {}
	}
	imgs := s.Caps.Images
	if imgs == nil {
		return nil, &Error{Code: CodeNotSetUp, Message: "Kyro Cloud makes no pictures right now."}
	}
	prompt := strings.TrimSpace(r.Prompt)
	if prompt == "" {
		return nil, errors.New("Say in prompt what to make or what to change.")
	}
	if limit := cmpInt(imgs.PromptMaxBytes, 2000); len(prompt) > limit {
		return nil, fmt.Errorf("The picture's description is longer than Kyro Cloud takes (%d bytes). Make it shorter.", limit)
	}
	if err := checkSaveAs(r.Root, r.SaveAs, ".png"); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, pictureTotal)
	defer cancel()
	var path string
	var body func() reqBody
	var shrink func() bool
	if len(r.Images) == 0 {
		size := strings.ToLower(strings.TrimSpace(r.Size))
		if size == "" {
			size = "square"
		}
		if size != "square" && size != "landscape" && size != "portrait" {
			return nil, errors.New("size: square, landscape or portrait.")
		}
		req := map[string]any{"prompt": prompt, "size": size}
		if r.Seed != nil {
			req["seed"] = *r.Seed
		}
		path, body = "/images/generations", func() reqBody { return jsonBody(req) }
	} else {
		edit := imgs.Edit
		if edit == nil {
			return nil, &Error{Code: CodeNotSetUp, Message: "Kyro Cloud cannot change pictures right now."}
		}
		if most := cmpInt(edit.InputsMax, 3); len(r.Images) > most {
			return nil, fmt.Errorf("Kyro Cloud changes 1 to %d pictures at a time.", most)
		}
		var ins []input
		for _, p := range r.Images {
			in, err := loadInput(r.Root, p, editEdge, editPixels, false)
			if err != nil {
				return nil, err
			}
			if in.note != "" {
				progress(filepath.Base(in.path) + ": " + in.note)
			}
			ins = append(ins, in)
		}
		var mask *input
		if strings.TrimSpace(r.Mask) != "" {
			m, err := loadInput(r.Root, r.Mask, editEdge, editPixels, true)
			if err != nil {
				return nil, err
			}
			mask = &m
		}
		fields := [][2]string{{"prompt", prompt}}
		if len(edit.Steps) > 0 {
			steps := edit.Steps[0]
			for _, st := range edit.Steps {
				if r.Fine && st == 8 || !r.Fine && st == 4 {
					steps = st
				}
			}
			fields = append(fields, [2]string{"steps", strconv.Itoa(steps)})
		}
		if r.Seed != nil {
			fields = append(fields, [2]string{"seed", strconv.FormatInt(*r.Seed, 10)})
		}
		path = "/images/edits"
		body = func() reqBody {
			var files []part
			name := "image"
			if len(ins) > 1 {
				name = "image[]"
			}
			for _, in := range ins {
				files = append(files, in.file(name))
			}
			if mask != nil {
				files = append(files, mask.file("mask"))
			}
			return multipartBody(fields, files)
		}
		shrink = func() bool {
			for i := range ins {
				if ins[i].fit(shrunkEdge, editPixels) != nil {
					return false
				}
			}
			if mask != nil && mask.fit(shrunkEdge, editPixels) != nil {
				return false
			}
			return true
		}
	}
	if !takeSlot(ctx, pictureSlot, progress, "Waiting for the other Kyro Cloud picture of this session to finish") {
		return nil, s.callFailed(ctx, ctx.Err(), "picture")
	}
	defer func() { <-pictureSlot }()
	a, err := s.tries(ctx, progress, shrink, func() (answer, error) { return s.pictureCall(ctx, path, body(), progress) })
	if err != nil {
		s.noteOff(err)
		return nil, err
	}
	slug := slugOf(prompt, "picture")
	var out []Made
	for _, p := range a.pics {
		m, err := s.savePicture(r.Root, r.SaveAs, slug, p)
		if err != nil {
			return out, err
		}
		m.Model = a.model
		out = append(out, m)
		r.SaveAs = "" // a second picture of one answer gets a name of its own
	}
	return out, nil
}

// Retouch retouches one picture: the background removed, upscaled,
// faces restored, or a face animated (a GIF and a WebP, both saved; the
// GIF's Made carries the still and names the WebP in Also).
func (s *Service) Retouch(ctx context.Context, r RetouchRequest, progress func(string)) ([]Made, error) {
	if progress == nil {
		progress = func(string) {}
	}
	route := map[string]string{"remove_background": "remove-background", "upscale": "upscale", "restore_face": "restore-face", "animate": "animate"}[r.Action]
	if route == "" {
		return nil, errors.New("action: remove_background, upscale, restore_face or animate.")
	}
	offered := false
	for _, t := range s.Caps.PictureTools() {
		offered = offered || t == route
	}
	if !offered {
		return nil, &Error{Code: CodeNotSetUp, Message: "Kyro Cloud cannot " + strings.ReplaceAll(r.Action, "_", " ") + " pictures right now."}
	}
	saveExt := ".png"
	if route == "animate" {
		saveExt = ".gif"
	}
	if err := checkSaveAs(r.Root, r.SaveAs, saveExt); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, pictureTotal)
	defer cancel()
	maxPixels := editPixels
	if route == "animate" {
		maxPixels = animPixels
	}
	in, err := loadInput(r.Root, r.Image, editEdge, maxPixels, false)
	if err != nil {
		return nil, err
	}
	var fields [][2]string
	note, slug := "", slugOf(strings.TrimSuffix(filepath.Base(in.path), filepath.Ext(in.path)), "picture")
	switch route {
	case "upscale":
		asked := r.Scale
		if asked != 2 {
			asked = 4
		}
		scale := asked
		px := in.w * in.h
		switch {
		case px <= upscale4Max:
		case px <= upscale2Max:
			scale = 2
		default:
			if err := in.fit(editEdge, upscale2Max); err != nil {
				return nil, err
			}
			scale = 2
		}
		if scale != asked {
			note = fmt.Sprintf("made %d× so it stays within 4 megapixels", scale)
		}
		fields = append(fields, [2]string{"scale", strconv.Itoa(scale)})
		slug += "-upscaled-" + strconv.Itoa(scale) + "x"
	case "animate":
		if m := strings.TrimSpace(r.Motion); m != "" {
			fields = append(fields, [2]string{"motion", m})
			slug += "-" + slugOf(m, "")
		}
		slug += "-animated"
	case "remove-background":
		slug += "-no-background"
	case "restore-face":
		slug += "-restored"
	}
	if in.note != "" {
		progress(filepath.Base(in.path) + ": " + in.note)
	}
	if !takeSlot(ctx, pictureSlot, progress, "Waiting for the other Kyro Cloud picture of this session to finish") {
		return nil, s.callFailed(ctx, ctx.Err(), "picture")
	}
	defer func() { <-pictureSlot }()
	shrink := func() bool { return route != "animate" && in.fit(shrunkEdge, maxPixels) == nil }
	a, err := s.tries(ctx, progress, shrink, func() (answer, error) {
		return s.pictureCall(ctx, "/images/"+route, multipartBody(fields, []part{in.file("image")}), progress)
	})
	if err != nil {
		s.noteOff(err)
		return nil, err
	}
	var out []Made
	saveAs := r.SaveAs
	for _, p := range a.pics {
		var m Made
		var err error
		if route == "animate" && len(out) > 0 {
			m, err = s.saveBeside(out[0].Path, p) // the WebP beside its GIF
		} else {
			m, err = s.savePicture(r.Root, saveAs, slug, p)
		}
		if err != nil {
			return out, err
		}
		m.Model, saveAs = a.model, ""
		out = append(out, m)
	}
	if len(out) > 0 {
		out[0].Note = note
	}
	if route == "animate" && len(out) > 1 && out[0].MIME == "image/gif" {
		for _, m := range out[1:] {
			out[0].Also = append(out[0].Also, m.Path)
		}
	}
	return out, nil
}

// noteOff turns the live state off when the console said Kyro Cloud is off
// for this account (set by the tools; nil otherwise).
func (s *Service) noteOff(err error) {
	var e *Error
	if errors.As(err, &e) && offCodes[e.Code] && s.live != nil {
		s.live.found(State{Code: e.Code, Line: e.Message})
	}
}

// poster is a GIF's first frame as a PNG (nil when it cannot be read).
func poster(data []byte) []byte {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil || len(g.Image) == 0 {
		return nil
	}
	w, h := g.Config.Width, g.Config.Height
	if w <= 0 || h <= 0 {
		b := g.Image[0].Bounds()
		w, h = b.Max.X, b.Max.Y
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, g.Image[0].Bounds(), g.Image[0], g.Image[0].Bounds().Min, draw.Over)
	var b bytes.Buffer
	if png.Encode(&b, canvas) != nil {
		return nil
	}
	return b.Bytes()
}

func cmpInt(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}
