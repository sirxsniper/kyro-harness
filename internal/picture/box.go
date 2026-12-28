package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

// ErrWebPTooBig is a WebP picture over the limits FitBox was given: there
// is no WebP decoder here to scale it with.
var ErrWebPTooBig = errors.New("a WebP picture larger than the limits")

// ErrNotPicture is data that is not a PNG, JPEG or WebP picture FitBox can
// read.
var ErrNotPicture = errors.New("not a PNG, JPEG or WebP picture")

// boxQuality is the quality a JPEG FitBox writes is saved at: the picture
// is changed by a model afterwards, so it keeps more than Fit's.
const boxQuality = 92

// Sniff is a picture's type by its first bytes: image/png, image/jpeg,
// image/webp or image/gif, "" for anything else.
func Sniff(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif"
	}
	return ""
}

// FitBox returns a PNG, JPEG or WebP picture within maxEdge pixels on its
// long edge and maxPixels in all (0: no limit of that kind), in the same
// format, and its size as it goes out. A PNG keeps its alpha. A JPEG is
// turned upright first as its EXIF orientation says (a phone's photo lies
// on its side otherwise, the tag being lost once it is written again), so
// one small enough whose orientation is not 1 is written again too. A WebP
// cannot be scaled here: one within the limits (its size read from its
// header) comes back as it is, one over them is ErrWebPTooBig. note says
// what was done ("turned upright, scaled from 4000×3000 to 2048×1536"), ""
// when nothing was.
func FitBox(mime string, data []byte, maxEdge, maxPixels int) (out []byte, w, h int, note string, err error) {
	kind := Sniff(data)
	if m := strings.ToLower(mime); m != "" && m != kind && !(m == "image/jpg" && kind == "image/jpeg") {
		return nil, 0, 0, "", ErrNotPicture
	}
	switch kind {
	case "image/webp":
		ww, wh, ok := WebPSize(data)
		if !ok {
			return nil, 0, 0, "", ErrNotPicture
		}
		if dw, dh := boxSize(ww, wh, maxEdge, maxPixels); dw != ww || dh != wh {
			return nil, ww, wh, "", ErrWebPTooBig
		}
		return data, ww, wh, "", nil
	case "image/png", "image/jpeg":
	default:
		return nil, 0, 0, "", ErrNotPicture
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, "", ErrNotPicture
	}
	sw, sh := cfg.Width, cfg.Height
	orient := 1
	if kind == "image/jpeg" {
		orient = Orientation(data)
	}
	uw, uh := sw, sh // upright
	if orient >= 5 {
		uw, uh = sh, sw
	}
	dw, dh := boxSize(uw, uh, maxEdge, maxPixels)
	if orient == 1 && dw == uw && dh == uh {
		return data, uw, uh, "", nil
	}
	if sw <= 0 || sh <= 0 || int64(sw)*int64(sh) > maxPixels64 {
		return nil, 0, 0, "", fmt.Errorf("the picture is too large to read (%d×%d)", sw, sh)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, "", ErrNotPicture
	}
	var img image.Image = src
	var notes []string
	if orient != 1 {
		img = upright(src, orient)
		notes = append(notes, "turned upright")
	}
	if dw != uw || dh != uh {
		img = scale(img, dw, dh)
		notes = append(notes, fmt.Sprintf("scaled from %d×%d to %d×%d", uw, uh, dw, dh))
	}
	var b bytes.Buffer
	if kind == "image/png" {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: boxQuality})
	}
	if err != nil {
		return nil, 0, 0, "", err
	}
	return b.Bytes(), dw, dh, strings.Join(notes, ", "), nil
}

// maxPixels64 is the largest picture FitBox decodes (as Fit's maxPixels).
const maxPixels64 = int64(maxPixels)

// boxSize is w by h scaled down, keeping its shape, to at most maxEdge on
// the long edge and maxPixels in all (0: no such limit); never scaled up.
func boxSize(w, h, maxEdge, maxPixels int) (int, int) {
	if w <= 0 || h <= 0 {
		return w, h
	}
	f := 1.0
	if long := max(w, h); maxEdge > 0 && long > maxEdge {
		f = float64(maxEdge) / float64(long)
	}
	if px := float64(w) * float64(h); maxPixels > 0 && px*f*f > float64(maxPixels) {
		f = math.Sqrt(float64(maxPixels) / px)
	}
	if f >= 1 {
		return w, h
	}
	dw, dh := max(1, int(float64(w)*f)), max(1, int(float64(h)*f))
	for maxPixels > 0 && dw*dh > maxPixels { // rounding may leave it a pixel over
		if dw >= dh {
			dw--
		} else {
			dh--
		}
	}
	return dw, dh
}

// Size is a PNG, JPEG, GIF or WebP picture's width and height read from its
// header, turned as a JPEG's EXIF orientation says; ok is false when they
// cannot be read.
func Size(data []byte) (w, h int, ok bool) {
	if Sniff(data) == "image/webp" {
		return WebPSize(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, false
	}
	w, h = cfg.Width, cfg.Height
	if Sniff(data) == "image/jpeg" && Orientation(data) >= 5 {
		w, h = h, w
	}
	return w, h, true
}

// WebPSize is a WebP picture's size from its VP8, VP8L or VP8X header.
func WebPSize(b []byte) (w, h int, ok bool) {
	if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(b[12:16]) {
	case "VP8 ": // lossy: a key frame's start code, then 14-bit sides
		if b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, false
		}
		return int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff), int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff), true
	case "VP8L": // lossless: a signature, then 14 bits each of width-1 and height-1
		if b[20] != 0x2f {
			return 0, 0, false
		}
		v := binary.LittleEndian.Uint32(b[21:25])
		return int(v&0x3fff) + 1, int(v>>14&0x3fff) + 1, true
	case "VP8X": // extended: 24 bits each of the canvas's width-1 and height-1
		w := int(b[24]) | int(b[25])<<8 | int(b[26])<<16
		h := int(b[27]) | int(b[28])<<8 | int(b[29])<<16
		return w + 1, h + 1, true
	}
	return 0, 0, false
}

// Orientation is a JPEG's EXIF orientation (APP1, tag 0x0112): 1 to 8, 1
// when it says none or cannot be read.
func Orientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		if marker == 0xD8 || marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 || marker == 0xFF {
			i += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // the picture's data starts: no EXIF before it
			return 1
		}
		n := int(binary.BigEndian.Uint16(b[i+2 : i+4]))
		if n < 2 || i+2+n > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+n]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			if o := exifOrientation(seg[6:]); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
		i += 2 + n
	}
	return 1
}

// exifOrientation reads the orientation tag of a TIFF header's first IFD.
func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[off : off+2]))
	for k := range n {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[e:e+2]) == 0x0112 && bo.Uint16(t[e+2:e+4]) == 3 {
			return int(bo.Uint16(t[e+8 : e+10]))
		}
	}
	return 0
}

// upright is src turned as an EXIF orientation of 2 to 8 says, so it shows
// the right way up with no tag.
func upright(src image.Image, orient int) *image.RGBA {
	b := src.Bounds()
	in := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(in, in.Rect, src, b.Min, draw.Src)
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if orient >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for oy := range oh {
		for ox := range ow {
			var sx, sy int
			switch orient {
			case 2:
				sx, sy = w-1-ox, oy
			case 3:
				sx, sy = w-1-ox, h-1-oy
			case 4:
				sx, sy = ox, h-1-oy
			case 5:
				sx, sy = oy, ox
			case 6:
				sx, sy = oy, h-1-ox
			case 7:
				sx, sy = w-1-oy, h-1-ox
			case 8:
				sx, sy = w-1-oy, ox
			default:
				sx, sy = ox, oy
			}
			copy(out.Pix[oy*out.Stride+ox*4:oy*out.Stride+ox*4+4], in.Pix[sy*in.Stride+sx*4:sy*in.Stride+sx*4+4])
		}
	}
	return out
}
