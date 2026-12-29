package cloud

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"sync"
	"time"
)

// maxLine is the longest SSE line read: past the largest done event (a
// picture of 4 MP is about 16 MB of base64). A bufio.Scanner left as it
// is stops at 64 KiB, the provider's stream reader at 16 MiB.
const maxLine = 64 << 20

// errLineTooLong is an SSE line past maxLine.
var errLineTooLong = errors.New("Kyro Cloud sent an answer larger than Kyro reads (64 MB).")

// sseReader reads server-sent events: the data lines of an event joined
// with newlines, its event name ("" for a plain message); comments
// (": kyro-ping") skipped.
type sseReader struct {
	r *bufio.Reader
}

func newSSE(r io.Reader) *sseReader { return &sseReader{r: bufio.NewReaderSize(r, 64<<10)} }

// line is the next line without its end, grown past the buffer as far as
// maxLine.
func (s *sseReader) line() ([]byte, error) {
	b, err := s.r.ReadSlice('\n')
	if err == nil || err == io.EOF && len(b) > 0 {
		return bytes.TrimRight(b, "\r\n"), nil
	}
	if err != bufio.ErrBufferFull {
		return nil, err
	}
	long := append([]byte(nil), b...)
	for {
		b, err = s.r.ReadSlice('\n')
		if len(long)+len(b) > maxLine {
			return nil, errLineTooLong
		}
		long = append(long, b...)
		switch {
		case err == bufio.ErrBufferFull:
			continue
		case err == nil, err == io.EOF && len(long) > 0:
			return bytes.TrimRight(long, "\r\n"), nil
		default:
			return nil, err
		}
	}
}

// next is the next event; io.EOF after the last.
func (s *sseReader) next() (event string, data []byte, err error) {
	var buf []byte
	have := false
	for {
		l, err := s.line()
		if err != nil {
			if err == io.EOF && have {
				return event, buf, nil
			}
			return "", nil, err
		}
		switch {
		case len(l) == 0:
			if have || event != "" {
				return event, buf, nil
			}
		case l[0] == ':':
		default:
			field, value, _ := bytes.Cut(l, []byte(":"))
			value = bytes.TrimPrefix(value, []byte(" "))
			switch string(field) {
			case "event":
				event = string(value)
			case "data":
				if have {
					buf = append(buf, '\n')
				}
				buf = append(buf, value...)
				have = true
			}
		}
	}
}

// idleBody is an answer's body that ends the call when nothing at all
// comes for idle (the console pings every 15 s): stop cancels the call's
// context.
type idleBody struct {
	io.ReadCloser
	t    *time.Timer
	idle time.Duration
	once sync.Once
}

func watchIdle(body io.ReadCloser, idle time.Duration, stop func()) *idleBody {
	b := &idleBody{ReadCloser: body, idle: idle}
	b.t = time.AfterFunc(idle, stop)
	return b
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.t.Reset(b.idle)
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.once.Do(func() { b.t.Stop() })
	return b.ReadCloser.Close()
}
