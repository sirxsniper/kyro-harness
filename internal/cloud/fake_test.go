package cloud

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color/palette"
	"image/gif"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeConsole speaks the console's /v1/cloud (SPEC 2.6-2.8) on a test
// server: the status, pictures (SSE or JSON), the picture tools and songs.
// It records every request; its fields change what it answers.
type fakeConsole struct {
	t   *testing.T
	srv *httptest.Server

	mu   sync.Mutex
	reqs []fakeReq
	// status is GET /v1/cloud's answer (nil: the defaults, 200).
	status func(w http.ResponseWriter)
	// picture answers a picture route (nil: progress, then done with one
	// PNG of 64×48, as SSE).
	picture func(w http.ResponseWriter, r *http.Request, rec fakeReq)
	// song is the states a song goes through, then audio is its file.
	songStates []map[string]any
	audio      []byte
	songStart  func(w http.ResponseWriter) bool // true: answered here
	audioCode  int
	polled     int
	inFlight   int
	most       int
	hold       time.Duration // each picture takes this long
}

// fakeReq is one request as the fake console saw it.
type fakeReq struct {
	method, path, accept, ctype string
	parts                       []string          // multipart part names, in order
	fields                      map[string]string // text parts
	files                       map[string][][]byte
	json                        map[string]any
}

func newFake(t *testing.T) *fakeConsole {
	f := &fakeConsole{t: t, audio: wav(1)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// service is a Service on the fake console, its files under a home of its
// own, its waits counted (not waited) into slept.
func (f *fakeConsole) service(slept *[]time.Duration) *Service {
	home := f.t.TempDir()
	var mu sync.Mutex
	return &Service{Base: f.srv.URL + "/v1/cloud", Console: "kyro", HTTP: f.srv.Client(), Caps: Defaults(), Home: home,
		Now: func() time.Time { return time.Date(2026, 12, 28, 15, 30, 12, 0, time.Local) },
		Sleep: func(ctx context.Context, d time.Duration) error {
			mu.Lock()
			if slept != nil {
				*slept = append(*slept, d)
			}
			mu.Unlock()
			return ctx.Err()
		}}
}

func (f *fakeConsole) requests() []fakeReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeReq(nil), f.reqs...)
}

func (f *fakeConsole) serve(w http.ResponseWriter, r *http.Request) {
	rec := fakeReq{method: r.Method, path: r.URL.Path, accept: r.Header.Get("Accept"), ctype: r.Header.Get("Content-Type"),
		fields: map[string]string{}, files: map[string][][]byte{}}
	if mr, err := r.MultipartReader(); err == nil {
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			rec.parts = append(rec.parts, p.FormName())
			if p.FileName() != "" {
				rec.files[p.FormName()] = append(rec.files[p.FormName()], b)
			} else {
				rec.fields[p.FormName()] = string(b)
			}
		}
	} else if strings.HasPrefix(rec.ctype, "application/json") {
		json.NewDecoder(r.Body).Decode(&rec.json)
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, rec)
	f.mu.Unlock()
	switch {
	case r.URL.Path == "/v1/cloud" && r.Method == http.MethodGet:
		if f.status != nil {
			f.status(w)
			return
		}
		writeJSON(w, 200, statusBody())
	case strings.HasPrefix(r.URL.Path, "/v1/cloud/images/"):
		f.mu.Lock()
		f.inFlight++
		f.most = max(f.most, f.inFlight)
		hold := f.hold
		f.mu.Unlock()
		time.Sleep(hold)
		defer func() { f.mu.Lock(); f.inFlight--; f.mu.Unlock() }()
		if f.picture != nil {
			f.picture(w, r, rec)
			return
		}
		sseDone(w, []any{pngItem(64, 48)})
	case r.URL.Path == "/v1/cloud/songs" && r.Method == http.MethodPost:
		if f.songStart != nil && f.songStart(w) {
			return
		}
		writeJSON(w, 202, map[string]any{"id": "ks1_abcdefghijklmnopqrstuvwxyz0123456789", "status": "writing_lyrics", "poll_after_s": 5})
	case strings.HasSuffix(r.URL.Path, "/audio"):
		if f.audioCode != 0 {
			writeJSON(w, f.audioCode, map[string]any{"error": map[string]any{"code": "cloud_no_song", "message": "Kyro Cloud no longer has this song (songs are kept for 24 hours)."}})
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(f.audio)
	case strings.HasPrefix(r.URL.Path, "/v1/cloud/songs/"):
		f.mu.Lock()
		i := min(f.polled, len(f.songStates)-1)
		f.polled++
		st := f.songStates[i]
		f.mu.Unlock()
		writeJSON(w, 200, st)
	default:
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "no route"}})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// cloudError answers the console's OpenAI-shaped error.
func cloudError(w http.ResponseWriter, status int, code, msg string, headers ...string) {
	for i := 0; i+1 < len(headers); i += 2 {
		w.Header().Set(headers[i], headers[i+1])
	}
	writeJSON(w, status, map[string]any{"error": map[string]any{"type": "cloud", "code": code, "message": msg, "param": nil}})
}

// sseDone answers progress, a ping and done with the items.
func sseDone(w http.ResponseWriter, items []any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	fmt.Fprint(w, "event: progress\ndata: {\"s\":0.1,\"stage\":\"making\",\"text\":\"Kyro Cloud is making the picture\"}\n\n")
	fmt.Fprint(w, ": kyro-ping\n\n")
	b, _ := json.Marshal(map[string]any{"data": items, "model": "Sparky-Image", "seconds": 1.2, "tries": 1})
	fmt.Fprintf(w, "event: done\ndata: %s\n\n", b)
}

func statusBody() map[string]any {
	var m map[string]any
	b, _ := json.Marshal(Defaults())
	json.Unmarshal(b, &m)
	m["object"], m["enabled"], m["upstream"] = "kyro_cloud", true, "ok"
	return m
}

// pngOf is a PNG of w by h.
func pngOf(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func pngItem(w, h int) map[string]any {
	data := pngOf(w, h)
	return map[string]any{"b64_json": base64.StdEncoding.EncodeToString(data), "mime": "image/png", "width": w, "height": h, "bytes": len(data)}
}

// gifOf is a GIF of two frames.
func gifOf() []byte {
	g := &gif.GIF{}
	for i := range 2 {
		p := image.NewPaletted(image.Rect(0, 0, 32, 32), palette.Plan9)
		for j := range p.Pix {
			p.Pix[j] = uint8(10 + i*100)
		}
		g.Image, g.Delay = append(g.Image, p), append(g.Delay, 10)
	}
	var b bytes.Buffer
	gif.EncodeAll(&b, g)
	return b.Bytes()
}

// webpOf is a WebP's header (lossless, 32 by 32): enough to be one by its
// bytes.
func webpOf() []byte {
	b := make([]byte, 40)
	copy(b, "RIFF")
	copy(b[8:], "WEBPVP8L")
	b[20] = 0x2f
	binary.LittleEndian.PutUint32(b[21:], uint32(31)|uint32(31)<<14)
	return b
}

// wav is a WAV of secs seconds of a 440 Hz tone, 8 kHz mono 16-bit.
func wav(secs int) []byte {
	n := 8000 * secs
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+n*2))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(8000), uint32(16000), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(n*2))
	for i := range n {
		binary.Write(&b, binary.LittleEndian, int16(8000*math.Sin(2*math.Pi*440*float64(i)/8000)))
	}
	return b.Bytes()
}
