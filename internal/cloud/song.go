package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// SongRequest is make_song's: what it is about (Prompt), the Lyrics to sing
// (Kyro Cloud writes them when there are none), Style tags, Instrumental,
// Seconds (10 to the account's most; 0: the default), Format mp3 or wav;
// SaveAs a path in the project (Root); ID a song Kyro Cloud is still making,
// fetched instead of a new one.
type SongRequest struct {
	Prompt, Lyrics, Style, Format string
	Instrumental                  bool
	Seconds                       int
	Seed                          *int64
	SaveAs, Root, ID              string
}

// MadeSong is a song saved: the audio at Path, its title, style and lyrics
// in TextPath beside it.
type MadeSong struct {
	Path, TextPath, MIME, SHA, ID, Title, Style, Lyrics, Model string
	Seconds                                                    float64
	Bytes                                                      int64
	Licence                                                    string
}

// The waits of a song: its start may be told to wait (the service makes one
// song at a time) up to 10 times in 15 minutes; it is asked after every 5 s,
// each request at most 30 s; Kyro waits 120 s + 1.5 × the length + 300 s
// for it, at most 25 minutes.
var (
	songStartTries = 10
	songStartFor   = 15 * time.Minute
	songPoll       = 5 * time.Second
	songAsk        = 30 * time.Second
	songIdle       = 90 * time.Second
)

// songWait is how long Kyro waits for a song of the length given (a
// variable for the tests).
var songWait = func(seconds int) time.Duration {
	d := 120*time.Second + time.Duration(float64(seconds)*1.5*float64(time.Second)) + 300*time.Second
	return min(d, 25*time.Minute)
}

// songSlot lets one song start of this process go at a time.
var songSlot = make(chan struct{}, 1)

// Song makes a song (or fetches r.ID's) and saves it with a .txt of its
// title, style and lyrics beside it. Esc while Kyro waits for it, or Kyro's
// wait running out, is a *Stopped with its id: the song goes on at Kyro
// Cloud, and can be fetched for 24 hours.
func (s *Service) Song(ctx context.Context, r SongRequest, progress func(string)) (MadeSong, error) {
	if progress == nil {
		progress = func(string) {}
	}
	sc := s.Caps.Songs
	if sc == nil {
		return MadeSong{}, &Error{Code: CodeNotSetUp, Message: "Kyro Cloud makes no songs right now."}
	}
	id := strings.TrimSpace(r.ID)
	seconds := r.Seconds
	if seconds == 0 {
		seconds = cmpInt(sc.Duration.Default, 120)
	}
	if id == "" {
		if err := songChecks(r, sc, seconds); err != nil {
			return MadeSong{}, err
		}
		var err error
		if id, err = s.startSong(ctx, r, sc, seconds, progress); err != nil {
			s.noteOff(err)
			return MadeSong{}, err
		}
	}
	wait, cancel := context.WithTimeout(ctx, songWait(seconds))
	defer cancel()
	st, err := s.pollSong(wait, id, progress)
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return MadeSong{}, &Stopped{SongID: id}
		case errors.Is(wait.Err(), context.DeadlineExceeded):
			return MadeSong{}, &Stopped{SongID: id, Waited: true}
		}
		s.noteOff(err)
		return MadeSong{}, err
	}
	return s.fetchSong(ctx, r, sc, id, st, progress)
}

// songChecks refuses, before any request, what the console would.
func songChecks(r SongRequest, sc *Songs, seconds int) error {
	prompt := strings.TrimSpace(r.Prompt)
	switch {
	case prompt == "":
		return errors.New("Say in prompt what the song is about, and its style, mood and voice.")
	case len([]rune(prompt)) > cmpInt(sc.PromptMax, 2000):
		return fmt.Errorf("The song's description is longer than Kyro Cloud takes (%d characters).", cmpInt(sc.PromptMax, 2000))
	case len([]rune(r.Lyrics)) > cmpInt(sc.LyricsMax, 3500):
		return fmt.Errorf("The lyrics are longer than Kyro Cloud takes (%d characters).", cmpInt(sc.LyricsMax, 3500))
	case seconds < cmpInt(sc.Duration.Min, 10):
		return fmt.Errorf("A song is at least %d seconds.", cmpInt(sc.Duration.Min, 10))
	case sc.Duration.Max > 0 && seconds > sc.Duration.Max:
		return fmt.Errorf("Songs can be at most %s for your account.", minutes(sc.Duration.Max))
	}
	switch f := strings.ToLower(strings.TrimSpace(r.Format)); {
	case f != "" && f != "mp3" && f != "wav":
		return errors.New("format: mp3 or wav.")
	case f == "wav" && sc.WavMax > 0 && seconds > sc.WavMax:
		return fmt.Errorf("A WAV song can be at most %s here; ask for mp3 for a longer one.", minutes(sc.WavMax))
	}
	return nil
}

// minutes says a length in whole minutes where it is ("2 minutes"), else
// in seconds.
func minutes(s int) string {
	switch {
	case s == 60:
		return "1 minute"
	case s%60 == 0:
		return fmt.Sprintf("%d minutes", s/60)
	}
	return fmt.Sprintf("%d seconds", s)
}

// startSong asks Kyro Cloud for the song and gives its id; a busy service
// is waited for as it says (Retry-After, at most 60 s), up to 10 tries in
// 15 minutes.
func (s *Service) startSong(ctx context.Context, r SongRequest, sc *Songs, seconds int, progress func(string)) (string, error) {
	req := map[string]any{"prompt": strings.TrimSpace(r.Prompt), "duration": seconds}
	if l := strings.TrimSpace(r.Lyrics); l != "" {
		req["lyrics"] = l
	}
	if st := strings.TrimSpace(r.Style); st != "" {
		req["style"] = st
	}
	if r.Instrumental {
		req["instrumental"] = true
	}
	if f := strings.ToLower(strings.TrimSpace(r.Format)); f != "" {
		req["format"] = f
	}
	if r.Seed != nil {
		req["seed"] = *r.Seed
	}
	if !takeSlot(ctx, songSlot, progress, "Waiting for the other Kyro Cloud song of this session to start") {
		return "", ctx.Err()
	}
	defer func() { <-songSlot }()
	began := s.now()
	var waited time.Duration
	restarted := false
	for try := 1; ; try++ {
		id, err := s.songRequest(ctx, req)
		var e *Error
		if err == nil || !errors.As(err, &e) {
			return id, err
		}
		retry := e.Retry && (e.Status == http.StatusTooManyRequests || e.Status == http.StatusServiceUnavailable)
		wait := e.RetryAfter
		switch {
		case e.Code == "cloud_restarting" && !restarted:
			restarted, wait = true, 10*time.Second
			progress("The console restarted; Kyro tries again in 10 s")
		case retry && try < songStartTries && s.now().Sub(began) < songStartFor:
			if wait <= 0 {
				wait = 20 * time.Second
			}
			wait = min(wait, 60*time.Second)
			progress(fmt.Sprintf("Kyro Cloud is making other songs; trying again in %d s", int(wait.Seconds())))
		default:
			e.Tried = waited
			return "", e
		}
		if err := s.sleep(ctx, wait); err != nil {
			return "", err
		}
		waited += wait
	}
}

// songRequest is one POST of a song: its id, at 202.
func (s *Service) songRequest(ctx context.Context, body map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, songAsk)
	defer cancel()
	b := jsonBody(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+"/songs", b.make())
	if err != nil {
		return "", err
	}
	req.ContentLength = b.size
	req.GetBody = func() (io.ReadCloser, error) { return b.make(), nil }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", &Error{Code: "cloud_down", Retry: true, Status: http.StatusServiceUnavailable,
				Message: "Kyro Cloud did not answer in time through " + s.Console + ". Try again in a minute."}
		}
		return "", s.callFailed(ctx, err, "song")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return "", s.errorFrom(resp)
	}
	var j struct {
		ID string `json:"id"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(bytes.TrimSpace(raw), &j) != nil || j.ID == "" {
		return "", &Error{Code: "cloud_down", Message: "Kyro Cloud's answer could not be read."}
	}
	return j.ID, nil
}

// songState is the console's answer to GET songs/{id}.
type songState struct {
	Status        string  `json:"status"`
	Title         string  `json:"title"`
	Style         string  `json:"style"`
	Lyrics        string  `json:"lyrics"`
	Format        string  `json:"format"`
	Seconds       float64 `json:"duration_s"`
	Bytes         int64   `json:"bytes"`
	QueuePosition *int    `json:"queue_position"`
	Error         *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// pollSong asks after the song every 5 s until it is made: busy, a network
// error or a 5xx while polling does not end it; three 404s in a row, a
// failed song or an answer that it is off do.
func (s *Service) pollSong(ctx context.Context, id string, progress func(string)) (songState, error) {
	began := s.now()
	gone := 0
	last := ""
	for {
		st, err := s.songGet(ctx, id)
		var e *Error
		switch {
		case err == nil:
			gone = 0
			switch st.Status {
			case "succeeded":
				return st, nil
			case "failed":
				why := "it gave no reason"
				if st.Error != nil && strings.TrimSpace(st.Error.Message) != "" {
					why = strings.TrimRight(strings.TrimSpace(st.Error.Message), ".")
				}
				return st, &Error{Code: "cloud_song_failed", Message: "Kyro Cloud could not make the song: " + why + "."}
			case "writing_lyrics":
				last = say(progress, last, "Writing the lyrics…")
			case "queued":
				if st.QueuePosition != nil && *st.QueuePosition > 0 {
					last = say(progress, last, fmt.Sprintf("Queued (%d ahead)…", *st.QueuePosition))
				} else {
					last = say(progress, last, "Queued…")
				}
			default:
				d := s.now().Sub(began)
				last = say(progress, last, fmt.Sprintf("Making the song · %d:%02d", int(d.Minutes()), int(d.Seconds())%60))
			}
		case errors.As(err, &e) && e.Status == http.StatusNotFound:
			if gone++; gone >= 3 {
				return st, e
			}
		case errors.As(err, &e) && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden):
			return st, e
		case ctx.Err() != nil:
			return st, ctx.Err()
		}
		if err := s.sleep(ctx, songPoll); err != nil {
			return st, err
		}
	}
}

// say tells progress a line that differs from the last.
func say(progress func(string), last, line string) string {
	if line != last {
		progress(line)
	}
	return line
}

// songGet is one GET of a song's state.
func (s *Service) songGet(ctx context.Context, id string) (songState, error) {
	ctx, cancel := context.WithTimeout(ctx, songAsk)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+"/songs/"+url.PathEscape(id), nil)
	if err != nil {
		return songState{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return songState{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return songState{}, s.errorFrom(resp)
	}
	var st songState
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := json.Unmarshal(bytes.TrimSpace(raw), &st); err != nil {
		return st, err
	}
	return st, nil
}

// sniffAudio is a song's type by its first bytes: audio/mpeg (an ID3 tag or
// an MPEG frame), audio/wav, or "".
func sniffAudio(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("ID3")), len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0:
		return "audio/mpeg"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE":
		return "audio/wav"
	}
	return ""
}

// fetchSong downloads a made song, streamed into a .part file renamed when
// it is whole, and writes its .txt.
func (s *Service) fetchSong(ctx context.Context, r SongRequest, sc *Songs, id string, st songState, progress func(string)) (MadeSong, error) {
	dl, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(dl, http.MethodGet, s.Base+"/songs/"+url.PathEscape(id)+"/audio", nil)
	if err != nil {
		return MadeSong{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return MadeSong{}, &Stopped{SongID: id}
		}
		return MadeSong{}, s.callFailed(ctx, err, "song")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return MadeSong{}, s.errorFrom(resp)
	}
	body := watchIdle(resp.Body, songIdle, cancel) // the console relays the song as it comes
	defer body.Close()
	head := make([]byte, 12)
	n, _ := io.ReadFull(body, head)
	head = head[:n]
	mime := sniffAudio(head)
	if mime == "" {
		return MadeSong{}, &Error{Code: "cloud_down", Message: "Kyro Cloud sent something that is not a song."}
	}
	title := strings.TrimSpace(st.Title)
	path, err := s.target(r.Root, r.SaveAs, slugOf(cmpOr(title, r.Prompt), "song"), extFor[mime])
	if err != nil {
		var te *takenError
		if errors.As(err, &te) {
			return MadeSong{}, err
		}
		return MadeSong{}, fmt.Errorf("Could not save the song to %s: %s.", path, plainErr(err))
	}
	sha, size, err := write(path, func(w io.Writer) error {
		if _, err := w.Write(head); err != nil {
			return err
		}
		buf := make([]byte, 64<<10)
		var got int64
		next := int64(1 << 20)
		for {
			k, rerr := body.Read(buf)
			if k > 0 {
				if _, err := w.Write(buf[:k]); err != nil {
					return err
				}
				if got += int64(k); got >= next {
					progress(fmt.Sprintf("Downloading the song · %.1f MB", float64(got+int64(len(head)))/1e6))
					next += 1 << 20
				}
			}
			if rerr == io.EOF {
				return nil
			}
			if rerr != nil {
				return rerr
			}
		}
	})
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return MadeSong{}, &Stopped{SongID: id}
		case dl.Err() != nil:
			return MadeSong{}, &Error{Code: "cloud_down", Message: "Kyro Cloud's song stopped coming (nothing for 90 s). " + strings.TrimPrefix(stoppedLine(id), "The song is still being made by Kyro Cloud (id "+id+"). ")}
		}
		return MadeSong{}, fmt.Errorf("Could not save the song to %s: %s.", path, plainErr(err))
	}
	m := MadeSong{Path: path, MIME: mime, SHA: sha, ID: id, Title: title, Style: strings.TrimSpace(st.Style), Lyrics: strings.TrimSpace(st.Lyrics),
		Model: sc.Model, Seconds: st.Seconds, Bytes: size, Licence: cmpOr(sc.Licence, "Personal use only (music made with ACE Music).")}
	if m.Seconds == 0 {
		m.Seconds = float64(cmpInt(r.Seconds, cmpInt(sc.Duration.Default, 120)))
	}
	m.TextPath = s.songText(path, m)
	return m, nil
}

// songText writes <name>.txt beside the song: its title, style, where it was
// made and its licence, then its lyrics; "" when it could not be written.
func (s *Service) songText(path string, m MadeSong) string {
	base := strings.TrimSuffix(path, extFor[m.MIME])
	text := "Title: " + cmpOr(m.Title, "(none)") + "\nStyle: " + cmpOr(m.Style, "(none)") + "\n" +
		"Made with Kyro Cloud (" + m.Model + ") on " + s.now().Format("2006-01-02") + ". " + m.Licence + "\n\n" + m.Lyrics + "\n"
	for n := 1; n < 100; n++ {
		p := base + ".txt"
		if n > 1 {
			p = fmt.Sprintf("%s-%d.txt", base, n)
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return ""
		}
		f.Close()
		if _, _, err := write(p, func(w io.Writer) error { _, err := io.WriteString(w, text); return err }); err != nil {
			return ""
		}
		return p
	}
	return ""
}
