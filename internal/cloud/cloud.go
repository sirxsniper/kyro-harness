// Package cloud is Kyro Cloud in the engine: the pictures, picture tools and
// songs a Kyro console makes with its owner's service for a device signed in
// with a Kyro account (Sparky's chat is an ordinary provider of cmd/kyro).
// The console holds the service's key; Kyro only ever talks to the console,
// through the sign-in's own HTTP client, which cmd/kyro gives it.
//
// The tools are decided when a conversation starts afresh, from the last
// state the console really answered (cmd/kyro keeps it on disk), so a slow
// network never changes the prompt start. Within a conversation the list
// stays as it began; a call made while Kyro Cloud is off answers in one
// plain line without a request.
package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// Caps is what an account may use, as the console's GET /v1/cloud says
// (its body, kept in the state cache): the tools' definitions are built
// from it, so they are the same bytes from start to start until the
// console's answer really changes.
type Caps struct {
	// Upstream is the console's word on its service: "ok", or "unknown" and
	// "down", which are no news about the rest (the cached caps are kept).
	Upstream string      `json:"upstream,omitempty"`
	Chat     []ChatModel `json:"chat"`
	Images   *Images     `json:"images"`
	Songs    *Songs      `json:"songs"`
}

// ChatModel is one chat model of Kyro Cloud (Sparky).
type ChatModel struct {
	ID               string   `json:"id"`
	Name             string   `json:"name,omitempty"`
	Context          int      `json:"context,omitempty"`
	Vision           bool     `json:"vision,omitempty"`
	Tools            bool     `json:"tools,omitempty"`
	Reasoning        []string `json:"reasoning,omitempty"`
	DefaultReasoning string   `json:"default_reasoning,omitempty"`
}

// Images is what Kyro Cloud does with pictures.
type Images struct {
	Model          string            `json:"model"`
	PromptMaxBytes int               `json:"prompt_max_bytes,omitempty"`
	MaxPixels      int               `json:"max_pixels,omitempty"`
	Sizes          map[string]string `json:"sizes,omitempty"`
	Edit           *Edit             `json:"edit"`
	Tools          []string          `json:"tools"`
}

// Edit is how pictures are changed: null when nothing can change them;
// Steps null when changes go to the picture model itself.
type Edit struct {
	Model     string `json:"model"`
	InputsMax int    `json:"inputs_max,omitempty"`
	Mask      bool   `json:"mask,omitempty"`
	Steps     []int  `json:"steps"`
}

// Songs is what Kyro Cloud does with songs, for this account.
type Songs struct {
	Model     string   `json:"model"`
	Duration  Range    `json:"duration_s"`
	Formats   []string `json:"formats,omitempty"`
	WavMax    int      `json:"wav_max_s,omitempty"`
	PromptMax int      `json:"prompt_max,omitempty"`
	LyricsMax int      `json:"lyrics_max,omitempty"`
	KeptHours int      `json:"kept_hours,omitempty"`
	Licence   string   `json:"licence,omitempty"`
}

// Range is a song's length in seconds: the account's least, most and
// default.
type Range struct {
	Min     int `json:"min"`
	Max     int `json:"max"`
	Default int `json:"default"`
}

// pictureTools are the picture tools Kyro knows, by the console's route
// names; anything else the console lists is left out.
var pictureTools = []string{"remove-background", "upscale", "restore-face", "animate"}

// PictureTools are the picture tools the account may use, in Kyro's order.
func (c Caps) PictureTools() []string {
	if c.Images == nil {
		return nil
	}
	var out []string
	for _, t := range pictureTools {
		for _, have := range c.Images.Tools {
			if have == t {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// NoNews reports a status that says nothing of the caps: the console's
// service has not answered it yet, or not for an hour.
func (c Caps) NoNews() bool { return c.Upstream == "unknown" || c.Upstream == "down" }

// Whole reports caps that say what pictures and songs are (not the nulls of
// a service that is down).
func (c Caps) Whole() bool { return c.Images != nil && c.Songs != nil }

// Defaults are the caps Kyro takes when the console's service is down and
// nothing was kept: the console's own built-in values.
func Defaults() Caps {
	return Caps{
		Upstream: "unknown",
		Chat: []ChatModel{{ID: "Sparky", Name: "Sparky", Context: 1048576, Vision: true, Tools: true,
			Reasoning: []string{"low", "medium", "high", "xhigh"}, DefaultReasoning: "xhigh"}},
		Images: &Images{Model: "Sparky-Image", PromptMaxBytes: 2000, MaxPixels: 1048576,
			Sizes: map[string]string{"square": "1024x1024", "landscape": "1536x1024", "portrait": "1024x1536"},
			Edit:  &Edit{Model: "Sparky-Image-Edit", InputsMax: 3, Mask: true, Steps: []int{4, 8}},
			Tools: append([]string(nil), pictureTools...)},
		Songs: &Songs{Model: "sparky-music-flash", Duration: Range{Min: 10, Max: 300, Default: 120},
			Formats: []string{"mp3", "wav"}, WavMax: 120, PromptMax: 2000, LyricsMax: 3500, KeptHours: 24,
			Licence: "Personal use only (music made with ACE Music)."},
	}
}

// State is whether Kyro Cloud is on for the account: Code says why not
// ("" when on): cloud_off, cloud_off_all, cloud_needs_sign_in,
// cloud_not_set_up, signed_out, unreachable, and Line says it in words.
type State struct {
	On   bool   `json:"on"`
	Code string `json:"code,omitempty"`
	Line string `json:"line,omitempty"`
}

// The codes of a State that is off.
const (
	CodeOff         = "cloud_off"
	CodeOffAll      = "cloud_off_all"
	CodeNeedsSignIn = "cloud_needs_sign_in"
	CodeNotSetUp    = "cloud_not_set_up"
	CodeSignedOut   = "signed_out"
	CodeUnreachable = "unreachable"
)

// Answered reports a state the console said itself (on, off, signed out,
// not set up), which the state cache keeps; unreachable is no answer.
func (s State) Answered() bool { return s.On || s.Code != CodeUnreachable && s.Code != "" }

// Status is Kyro Cloud as a screen shows it (Kyro Desktop's desktop.cloud,
// /connect): State is on, off, off_all, signed_out, key_console,
// not_set_up, unreachable or no_console.
type Status struct {
	State    string   `json:"state"`
	Console  string   `json:"console,omitempty"`
	Line     string   `json:"line,omitempty"`
	Chat     []string `json:"chat,omitempty"`
	Pictures bool     `json:"pictures,omitempty"`
	Songs    bool     `json:"songs,omitempty"`
	Folder   string   `json:"folder,omitempty"`
	Licence  string   `json:"licence,omitempty"`
}

// StatusOf is the screens' Status of a state with its caps, on console,
// with its files going to folder.
func StatusOf(st State, caps Caps, console, folder string) Status {
	out := Status{Console: console, Line: st.Line}
	switch {
	case st.On:
		out.State = "on"
		for _, c := range caps.Chat {
			out.Chat = append(out.Chat, c.ID)
		}
		out.Pictures, out.Songs, out.Folder = caps.Images != nil, caps.Songs != nil, folder
		if caps.Songs != nil {
			out.Licence = caps.Songs.Licence
		}
	case st.Code == CodeOff:
		out.State = "off"
	case st.Code == CodeOffAll:
		out.State = "off_all"
	case st.Code == CodeSignedOut || st.Code == CodeNeedsSignIn:
		out.State = "signed_out"
	case st.Code == CodeNotSetUp:
		out.State = "not_set_up"
	default:
		out.State = "unreachable"
	}
	return out
}

// Service is Kyro Cloud through one console, for the calls of the tools.
type Service struct {
	Base    string       // https://kyro.skynest.uk/v1/cloud
	Console string       // the console's provider name (for messages)
	HTTP    *http.Client // the sign-in's transport; no Timeout (each call has its own)
	Caps    Caps
	Home    string // config.Dir()
	Folder  string // the kyro_cloud folder setting ("" = <home>/media/{project})

	// Sleep and Now are the clock the calls wait and stamp by (nil: the
	// real one); tests set them.
	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time

	live *Live // the state it is part of: an answer that Kyro Cloud is off turns it off
}

func (s *Service) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Live is the state the tools read at call time; cmd/kyro changes it
// through the agent's SetCloud, a call that the console answered "off"
// changes it itself.
type Live struct {
	mu   sync.Mutex
	svc  *Service
	st   State
	caps Caps
	// Changed is told a state a call found (Kyro Cloud switched off while
	// the conversation ran), for the state cache; nil: nobody is.
	Changed func(State)
}

// NewLive is a Live state to start with.
func NewLive(svc *Service, st State, caps Caps) *Live {
	l := &Live{}
	l.Set(svc, st, caps)
	return l
}

// Set changes the state now.
func (l *Live) Set(svc *Service, st State, caps Caps) {
	if l == nil {
		return
	}
	if svc != nil {
		svc.live = l
	}
	l.mu.Lock()
	l.svc, l.st, l.caps = svc, st, caps
	l.mu.Unlock()
}

// Get is the state now: the service (nil when off), the state and the caps.
func (l *Live) Get() (*Service, State, Caps) {
	if l == nil {
		return nil, State{Code: CodeNotSetUp}, Caps{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.svc, l.st, l.caps
}

// found takes a state a call's answer said (switched off), told to Changed.
func (l *Live) found(st State) {
	l.mu.Lock()
	l.st = st
	tell := l.Changed
	l.mu.Unlock()
	if tell != nil {
		tell(st)
	}
}

// Error is an answer of Kyro Cloud that is not what was asked for: the
// console's code and its plain message, or Kyro's own.
type Error struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
	Retry      bool          // x-should-retry: true
	Tried      time.Duration // how long Kyro itself waited and tried again
}

func (e *Error) Error() string {
	msg := e.Message
	if msg == "" {
		msg = fmt.Sprintf("Kyro Cloud answered HTTP %d.", e.Status)
	}
	if e.Tried >= time.Second && tellsTries[e.Code] {
		msg = strings.TrimRight(msg, " ") + fmt.Sprintf(" Kyro tried for %d s.", int(e.Tried.Seconds()))
	}
	return msg
}

// tellsTries are the codes whose line says how long Kyro waited for them.
var tellsTries = map[string]bool{"cloud_busy": true, "cloud_short_of_memory": true, "cloud_queue": true, "cloud_limit": true,
	"cloud_timeout": true, "cloud_down": true, "cloud_refused": true}

// Stopped is a song left running at Kyro Cloud: Esc while Kyro waited for
// it, or Kyro's own wait running out. It is no failure: the song can be
// fetched with its id for 24 hours.
type Stopped struct {
	SongID string
	Waited bool // Kyro's wait ran out (not Esc)
}

func (s *Stopped) Error() string { return stoppedLine(s.SongID) }

func stoppedLine(id string) string {
	return "The song is still being made by Kyro Cloud (id " + id + "). Call make_song with song_id \"" + id + "\" to get it; Kyro Cloud keeps it for 24 hours."
}

// userAgent is Kyro's own, as on every model request.
var userAgent = provider.UserAgent(version.Version, runtime.GOOS)

// Probe asks the console what this account may use (GET base, 3 s at the
// most from the caller's ctx): 200 is on; 401 or the sign-in's own 401 is
// signed out; 403 its code; 503 cloud_not_set_up, and 404 (a console without
// Kyro Cloud, after a rollback say), not set up; anything else, or no
// answer, unreachable (the caller then keeps what the console last said).
// console names it in the lines.
func Probe(ctx context.Context, hc *http.Client, base, console string) (Caps, State) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
	if err != nil {
		return Caps{}, State{Code: CodeUnreachable, Line: unreachableLine(console)}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return Caps{}, State{Code: CodeUnreachable, Line: unreachableLine(console)}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if line := strings.TrimSpace(resp.Header.Get(provider.SignInHeader)); line != "" && resp.StatusCode == http.StatusUnauthorized {
		return Caps{}, State{Code: CodeSignedOut, Line: signedOutLine(line, console)}
	}
	code, msg := errorParts(b)
	switch {
	case resp.StatusCode == http.StatusOK:
		var body struct {
			Enabled *bool `json:"enabled"`
			Caps
		}
		if json.Unmarshal(b, &body) != nil {
			return Caps{}, State{Code: CodeUnreachable, Line: unreachableLine(console)}
		}
		if body.Enabled != nil && !*body.Enabled {
			return Caps{}, State{Code: CodeOff, Line: offLine}
		}
		return body.Caps, State{On: true}
	case resp.StatusCode == http.StatusUnauthorized:
		return Caps{}, State{Code: CodeSignedOut, Line: signedOutLine("", console)}
	case resp.StatusCode == http.StatusForbidden && code != "":
		if msg == "" {
			msg = "Kyro Cloud is switched off for your account."
		}
		return Caps{}, State{Code: code, Line: msg}
	case resp.StatusCode == http.StatusServiceUnavailable && code == CodeNotSetUp:
		return Caps{}, State{Code: CodeNotSetUp, Line: cmpOr(msg, "Kyro Cloud is not set up on this console.")}
	case resp.StatusCode == http.StatusNotFound:
		return Caps{}, State{Code: CodeNotSetUp, Line: NotOnLine(console)}
	}
	return Caps{}, State{Code: CodeUnreachable, Line: unreachableLine(console)}
}

// OnLine is what a sign-in says when Kyro Cloud is on for the account.
const OnLine = "Kyro Cloud is on for this account: Sparky is in /model, and Kyro can make pictures and songs."

// offLine is the console's words for a member switched off.
const offLine = "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."

// NotOnLine is a console with no Kyro Cloud (404 on /v1/cloud: an older
// version, after a rollback say).
func NotOnLine(console string) string {
	return "Kyro Cloud is not on " + console + " (it may be running an older version). Pick another model with /model."
}

func unreachableLine(console string) string {
	return "Kyro Cloud did not answer through " + console + ". Try again in a minute."
}

// signedOutLine is the sign-in's own line for a call that went out signed
// out: the sign-in ended (its line as it is), or there is none.
func signedOutLine(line, console string) string {
	if line != "" && !strings.HasPrefix(line, "Not signed in") {
		return line
	}
	return "Kyro Cloud needs your Kyro sign-in on " + console + ": sign in with /connect."
}

// errorParts are an error answer's code and message, in the OpenAI shape
// the console writes.
func errorParts(b []byte) (code, msg string) {
	var j struct {
		Error struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(string(b))), &j) != nil {
		return "", ""
	}
	code, _ = j.Error.Code.(string)
	return code, strings.TrimSpace(j.Error.Message)
}

// errorFrom is a non-2xx answer as an Error: the sign-in's own line first
// (a call that went out signed out reads it, never "HTTP 401"), then the
// console's code and words.
func (s *Service) errorFrom(resp *http.Response) *Error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	e := &Error{Status: resp.StatusCode}
	if line := strings.TrimSpace(resp.Header.Get(provider.SignInHeader)); line != "" {
		e.Code, e.Message = CodeSignedOut, signedOutLine(line, s.Console)
		if resp.StatusCode == http.StatusForbidden {
			e.Code = "" // the console's 403: its code below
		}
	}
	code, msg := errorParts(b)
	if e.Code == "" {
		e.Code = code
	}
	if e.Message == "" {
		e.Message = msg
	}
	if ra, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && ra > 0 {
		e.RetryAfter = time.Duration(min(ra, 600)) * time.Second
	}
	e.Retry = strings.EqualFold(resp.Header.Get("X-Should-Retry"), "true")
	switch {
	case resp.StatusCode == http.StatusNotFound && !strings.HasPrefix(e.Code, "cloud_"):
		// No Kyro Cloud route: an older console (a rollback).
		e.Code, e.Message = CodeNotSetUp, NotOnLine(s.Console)
	case e.Code == "" && e.Message == "":
		e.Message = fmt.Sprintf("Kyro Cloud answered HTTP %d through %s.", resp.StatusCode, s.Console)
	case !strings.HasPrefix(e.Message, "Kyro Cloud") && e.Message != "" && e.Code != CodeSignedOut && !strings.HasPrefix(e.Message, "The console") &&
		!strings.HasPrefix(e.Message, "Your Kyro sign-in"):
		e.Message = "Kyro Cloud refused it: " + strings.TrimRight(e.Message, ". ") + "."
	}
	return e
}

// offCodes are the console's answers that Kyro Cloud is off for this
// account: a call that gets one turns the live state off at once.
var offCodes = map[string]bool{CodeOff: true, CodeOffAll: true, CodeNeedsSignIn: true}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// errStopped is Esc while a picture was being made.
var errStopped = errors.New("Stopped. Kyro Cloud may still finish the picture, but it will not be saved.")
