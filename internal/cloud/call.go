package cloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/picture"
)

// The timeouts of a picture call: 8 minutes in all, and 60 s with no byte
// at all (the console sends a progress event or a ping every 15 s).
var (
	pictureTotal = 8 * time.Minute
	pictureIdle  = 60 * time.Second
)

// pictureSlot lets one picture call of this process run at a time (two
// windows, or the main agent and a helper, never race into the console's
// 429 for a second picture of the account).
var pictureSlot = make(chan struct{}, 1)

// takeSlot waits for slot, saying so when it has to; false when ctx ended.
func takeSlot(ctx context.Context, slot chan struct{}, progress func(string), waiting string) bool {
	select {
	case slot <- struct{}{}:
		return true
	default:
	}
	progress(waiting)
	select {
	case slot <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// reqBody is a request's body, made again for each try (and for the
// sign-in's one resend after it renewed its token).
type reqBody struct {
	ctype string
	size  int64
	make  func() io.ReadCloser
}

// jsonBody is v as a JSON body.
func jsonBody(v any) reqBody {
	b, _ := json.Marshal(v)
	return reqBody{ctype: "application/json", size: int64(len(b)), make: func() io.ReadCloser { return io.NopCloser(bytes.NewReader(b)) }}
}

// part is one file of a multipart body.
type part struct {
	name, file, mime string
	data             []byte
}

// multipartBody writes fields, then files, as multipart/form-data through a
// pipe, so the pictures stream from the memory they are in without a copy;
// its length is counted first, so it goes with a Content-Length.
func multipartBody(fields [][2]string, files []part) reqBody {
	var rb [16]byte
	rand.Read(rb[:])
	boundary := "kyro-" + hex.EncodeToString(rb[:])
	write := func(w io.Writer) error {
		mw := multipart.NewWriter(w)
		if err := mw.SetBoundary(boundary); err != nil {
			return err
		}
		for _, f := range fields {
			if err := mw.WriteField(f[0], f[1]); err != nil {
				return err
			}
		}
		for _, f := range files {
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, f.name, f.file))
			h.Set("Content-Type", f.mime)
			pw, err := mw.CreatePart(h)
			if err != nil {
				return err
			}
			if _, err := pw.Write(f.data); err != nil {
				return err
			}
		}
		return mw.Close()
	}
	var n counter
	write(&n)
	return reqBody{
		ctype: "multipart/form-data; boundary=" + boundary,
		size:  int64(n),
		make: func() io.ReadCloser {
			pr, pw := io.Pipe()
			go func() { pw.CloseWithError(write(pw)) }()
			return pr
		},
	}
}

type counter int64

func (c *counter) Write(p []byte) (int, error) { *c += counter(len(p)); return len(p), nil }

// item is one picture of a done answer.
type item struct {
	B64    string  `json:"b64_json"`
	MIME   string  `json:"mime"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Bytes  int64   `json:"bytes"`
	Frames int     `json:"frames"`
	FPS    float64 `json:"fps"`
	Motion string  `json:"motion"`
}

// doneAnswer is the console's done event (or JSON body).
type doneAnswer struct {
	Data    []item    `json:"data"`
	Model   string    `json:"model"`
	Seconds float64   `json:"seconds"`
	Tries   int       `json:"tries"`
	Error   *apiError `json:"error"`
}

type apiError struct {
	Code    any    `json:"code"`
	Message string `json:"message"`
}

func (a *apiError) err() *Error {
	code, _ := a.Code.(string)
	msg := strings.TrimSpace(a.Message)
	if msg == "" {
		msg = "Kyro Cloud could not make it."
	}
	return &Error{Code: code, Message: msg}
}

// pic is a picture Kyro Cloud made, decoded.
type pic struct {
	data   []byte
	mime   string
	w, h   int
	frames int
}

// answer is a picture call's result.
type answer struct {
	pics    []pic
	model   string
	seconds float64
}

// pictureCall makes one picture request to the console's path and reads
// its answer: the progress events said, the done event decoded, an error
// event or an error answer as an Error.
func (s *Service) pictureCall(ctx context.Context, path string, b reqBody, progress func(string)) (answer, error) {
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(call, http.MethodPost, s.Base+path, b.make())
	if err != nil {
		return answer{}, err
	}
	req.ContentLength = b.size
	req.GetBody = func() (io.ReadCloser, error) { return b.make(), nil }
	req.Header.Set("Content-Type", b.ctype)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return answer{}, s.callFailed(ctx, err, "picture")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return answer{}, s.errorFrom(resp)
	}
	body := watchIdle(resp.Body, pictureIdle, cancel)
	defer body.Close()
	var d doneAnswer
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		sse := newSSE(body)
		for {
			event, data, err := sse.next()
			if err != nil {
				if errors.Is(err, errLineTooLong) {
					return answer{}, &Error{Code: "cloud_too_big", Message: err.Error()}
				}
				return answer{}, s.callFailed(ctx, err, "picture")
			}
			switch event {
			case "progress":
				var p struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(data, &p) == nil && strings.TrimSpace(p.Text) != "" {
					progress(strings.TrimSpace(p.Text))
				}
				continue
			case "error":
				var e doneAnswer
				if json.Unmarshal(data, &e) != nil || e.Error == nil {
					return answer{}, &Error{Code: "cloud_down", Message: "Kyro Cloud's answer could not be read."}
				}
				return answer{}, e.Error.err()
			case "done":
				if err := json.Unmarshal(data, &d); err != nil {
					return answer{}, &Error{Code: "cloud_down", Message: "Kyro Cloud's answer could not be read."}
				}
			default:
				continue
			}
			break
		}
	} else {
		// An older console, or one that answers JSON: leading whitespace
		// kept the connection open while it worked.
		raw, err := io.ReadAll(io.LimitReader(body, maxLine))
		if err != nil {
			return answer{}, s.callFailed(ctx, err, "picture")
		}
		if err := json.Unmarshal(bytes.TrimLeft(raw, " \t\r\n"), &d); err != nil {
			return answer{}, &Error{Code: "cloud_down", Message: "Kyro Cloud's answer could not be read."}
		}
	}
	if d.Error != nil {
		return answer{}, d.Error.err()
	}
	if len(d.Data) == 0 {
		return answer{}, &Error{Code: "cloud_down", Message: "Kyro Cloud sent no picture."}
	}
	out := answer{model: d.Model, seconds: d.Seconds}
	for _, it := range d.Data {
		data, err := base64.StdEncoding.DecodeString(it.B64)
		if err != nil {
			return answer{}, &Error{Code: "cloud_down", Message: "Kyro Cloud's picture could not be read."}
		}
		kind := picture.Sniff(data)
		if kind == "" {
			return answer{}, &Error{Code: "cloud_down", Message: "Kyro Cloud sent something that is not a picture."}
		}
		p := pic{data: data, mime: kind, w: it.Width, h: it.Height, frames: it.Frames}
		if p.w == 0 || p.h == 0 {
			p.w, p.h, _ = picture.Size(data)
		}
		out.pics = append(out.pics, p)
	}
	return out, nil
}

// callFailed is why a call got no answer: Esc, Kyro's own time running
// out, or the connection.
func (s *Service) callFailed(ctx context.Context, err error, what string) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		if what == "picture" {
			return errStopped
		}
		return ctx.Err()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Code: "cloud_timeout", Message: "Kyro Cloud took longer than 8 minutes and was stopped."}
	case errors.Is(err, context.Canceled):
		return &Error{Code: "cloud_timeout", Message: "Kyro Cloud sent nothing for a minute, so Kyro stopped waiting."}
	}
	return &Error{Code: "cloud_down", Message: "Kyro Cloud could not be reached through " + s.Console + " (" + plainErr(err) + "). Try again in a minute."}
}

// plainErr is a connection error in a few words.
func plainErr(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && strings.Contains(msg, "://") {
		msg = msg[i+2:]
	}
	return strings.TrimRight(msg, ". ")
}

// tries makes call until it answers, waiting where the console says to: a
// 429 cloud_queue (another app of this account is making a picture) its
// Retry-After, at most 30 s, up to 8 times; cloud_restarting once after
// 10 s; a 413 once after shrink made the pictures smaller (shrink nil: no
// such try). The error says how long Kyro waited.
func (s *Service) tries(ctx context.Context, progress func(string), shrink func() bool, call func() (answer, error)) (answer, error) {
	var waited time.Duration
	queued, restarted, shrunk := 0, false, false
	for {
		a, err := call()
		var e *Error
		if !errors.As(err, &e) {
			return a, err
		}
		var wait time.Duration
		switch {
		case e.Code == "cloud_queue" && e.Retry && queued < 8:
			queued++
			wait = e.RetryAfter
			if wait <= 0 {
				wait = 10 * time.Second
			}
			wait = min(wait, 30*time.Second)
			progress("Waiting for your other Kyro Cloud picture to finish")
		case e.Code == "cloud_restarting" && !restarted:
			restarted, wait = true, 10*time.Second
			progress("The console restarted; Kyro tries again in 10 s")
		case e.Status == http.StatusRequestEntityTooLarge && shrink != nil && !shrunk:
			shrunk = true
			if shrink() {
				progress("The pictures were larger than the console takes; Kyro sends them smaller")
				continue
			}
		}
		if wait == 0 {
			e.Tried = waited
			return a, e
		}
		if err := s.sleep(ctx, wait); err != nil {
			return a, s.callFailed(ctx, err, "picture")
		}
		waited += wait
	}
}
