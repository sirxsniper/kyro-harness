// Package remote shares a running Kyro Code session with the Kyro console,
// so the user can watch and drive it from a browser or a phone: one
// WebSocket to the console for the transcript, the state and the commands,
// and plain HTTPS for files both ways (the console's kyro-harness-remote.md
// is the protocol). Kyro sends items (a kind and its fields) and state; the
// page sends commands, which Kyro applies through the same path as its own
// keys. The only credential is the device's Kyro account sign-in.
package remote

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// The protocol's names.
const (
	Subprotocol = "kyro-remote.v1"
	Path        = "/v1/kyro/remote"
)

// Limits are the console's numbers (ready.limits), with these defaults.
type Limits struct {
	MaxMessage    int `json:"max_message"`
	PingS         int `json:"ping_s"`
	ItemMax       int `json:"item_max"`
	ItemsMax      int `json:"items_max"`
	TranscriptMax int `json:"transcript_max"`
	BlobMax       int `json:"blob_max"`
	BlobsMax      int `json:"blobs_max"`
	OptionsMax    int `json:"options_max"`
	ControlsMax   int `json:"controls_max"`
	CommandsMax   int `json:"commands_max"`
	QueueMax      int `json:"queue_max"`
	PanelsMax     int `json:"panels_max"`
	LinesMax      int `json:"lines_max"`
	AnswerTextMax int `json:"answer_text_max"`
}

// DefaultLimits are the limits of section 12.
var DefaultLimits = Limits{MaxMessage: 1 << 20, PingS: 15, ItemMax: 4 << 20, ItemsMax: 20000, TranscriptMax: 16 << 20,
	BlobMax: 20 << 20, BlobsMax: 64 << 20, OptionsMax: 1000, ControlsMax: 64, CommandsMax: 500, QueueMax: 100,
	PanelsMax: 32, LinesMax: 50, AnswerTextMax: 4096}

// Ready is the console's answer to hello.
type Ready struct {
	RemoteID      string `json:"remote_id"`
	URL           string `json:"url"`
	BlobsURL      string `json:"blobs_url"`
	ExpiresAt     string `json:"expires_at"`
	AuthExpiresAt string `json:"auth_expires_at"`
	ResumeFrom    int64  `json:"resume_from"`
	NeedSnapshot  bool   `json:"need_snapshot"`
	BlobsKept     bool   `json:"blobs_kept"`
	Viewers       int    `json:"viewers"`
	Device        string `json:"device"`
	Limits        Limits `json:"limits"`
}

// Hello is Kyro's first frame.
type Hello struct {
	Session    string `json:"session"`
	ResumeFrom int64  `json:"resume_from"`
	Title      string `json:"title,omitempty"`
	Folder     string `json:"folder,omitempty"`
	Host       string `json:"host,omitempty"`
	Version    string `json:"kyro_version,omitempty"`
	// App is the program sharing the session, as its window says it:
	// "Kyro Code" or "Kyro Desktop" (product.Name()), so a page names it
	// and never says "the terminal" of a desktop window. A console that
	// does not know it leaves it.
	App string `json:"app,omitempty"`
}

// FileRef is a file a page uploaded, as a command names it.
type FileRef struct {
	Blob        string `json:"blob"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	Kind        string `json:"kind"`
	URL         string `json:"url"`

	// Path is where Kyro saved it ("" until downloaded), Data what it
	// holds (a picture or a small text: empty for any other file), Err why
	// it could not be. Other is a file that is neither a picture nor a
	// small text (a .zip, a binary, a big file), saved in Config.Uploads.
	Path  string `json:"-"`
	Data  []byte `json:"-"`
	Err   error  `json:"-"`
	Other bool   `json:"-"`
}

// Command is what the page asks for (section 6).
type Command struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	By     string `json:"by"`
	SentAt string `json:"sent_at"`

	// send_message
	Text        string    `json:"text"`
	Attachments []FileRef `json:"attachments"`
	Pastes      []FileRef `json:"pastes"`
	AfterTurn   bool      `json:"after_turn"`
	// run_command, set_control
	Name  string          `json:"name"`
	Args  string          `json:"args"`
	Value json.RawMessage `json:"value"`
	// answer
	RequestID string   `json:"request_id"`
	OptionID  string   `json:"option_id"`
	OptionIDs []string `json:"option_ids"`
	Action    string   `json:"action"`
	Dismiss   bool     `json:"dismiss"`
	// stop
	Target string `json:"target"`
	// complete
	What  string `json:"what"`
	Query string `json:"query"`
	// cancel_queued
	MessageID string `json:"message_id"`
}

// Line is one line Kyro said for a command.
type Line struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// FileResult is what became of one attachment.
type FileResult struct {
	Blob    string `json:"blob"`
	Status  string `json:"status"` // attached or refused
	Message string `json:"message,omitempty"`
}

// Completion is one hit of a complete command.
type Completion struct {
	Value  string `json:"value"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Result statuses.
const (
	Accepted = "accepted"
	Refused  = "refused"
	Prompted = "prompt"
)

// Ack is a command's result (command_ack).
type Ack struct {
	CommandID   string       `json:"command_id"`
	Status      string       `json:"status"`
	What        string       `json:"what,omitempty"`
	Message     string       `json:"message,omitempty"`
	Lines       []Line       `json:"lines,omitempty"`
	PromptID    string       `json:"prompt_id,omitempty"`
	Text        *string      `json:"text,omitempty"`
	Files       []FileResult `json:"files,omitempty"`
	Completions []Completion `json:"completions,omitempty"`
	// Result is a Kyro Desktop command's result (desktop.*): any value,
	// blobs in it written as their references.
	Result any `json:"result,omitempty"`
}

// Refuse is a refused command's result with its line.
func Refuse(id, message string) Ack {
	msg := firstLine(message)
	return Ack{CommandID: id, Status: Refused, Message: cutRunes(msg, 300), Lines: []Line{{Level: "warn", Text: cutRunes(message, 2000)}}}
}

var (
	idRE    = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	kindRE  = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	fieldRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
)

// reservedIDs are names the page keys its objects by.
var reservedIDs = map[string]bool{"__proto__": true, "constructor": true, "prototype": true}

// ValidID reports whether s may be an id: 1-128 of A-Z a-z 0-9 . _ : -.
func ValidID(s string) bool { return idRE.MatchString(s) && !reservedIDs[s] }

// ValidKind reports whether s may be a kind.
func ValidKind(s string) bool { return kindRE.MatchString(s) && !reservedIDs[s] }

// ValidField reports whether s may be a field name.
func ValidField(s string) bool { return fieldRE.MatchString(s) }

// Clean is text as it may be sent: without colours or other escape
// sequences, without control characters but tab and line break, CRLF and
// lone CR as LF, and valid UTF-8.
func Clean(s string) string {
	if s == "" {
		return s
	}
	if strings.Contains(s, "\x1b") || strings.ContainsRune(s, '\u009b') {
		s = ansi.Strip(s)
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	if strings.Contains(s, "\r") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	clean := true
	for _, r := range s {
		if r != '\t' && r != '\n' && (r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r != '\t' && r != '\n' && (r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f) {
			return -1
		}
		return r
	}, s)
}

// CleanLine is Clean on one line: line breaks and tabs become spaces.
func CleanLine(s string) string {
	s = Clean(s)
	if strings.ContainsAny(s, "\n\t") {
		s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\t' }), " ")
	}
	return strings.TrimSpace(s)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// cutRunes is s cut to at most n characters.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// Fields are an item's content: named values. A value is text, a number,
// true or false, nil, a list, a map of named values, or a *Blob.
type Fields map[string]any

// maxSafe is the largest whole number the page reads exactly (2^53-1).
const maxSafe = 1<<53 - 1

// Wire is v as it may be sent, for a value nested depth levels into its
// frame: text cleaned, a whole number past 2^53 as text, a map whose names
// the console would refuse (or that holds "blob" of its own) as its JSON
// text, anything nested past the frame's 16 levels as JSON text too, and
// a *Blob kept as it is (it is written as its reference). Values of other
// types go through JSON.
func Wire(v any, depth int) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return Clean(x)
	case bool:
		return x
	case int:
		if x > maxSafe || x < -maxSafe {
			return itoa(int64(x))
		}
		return x
	case int64:
		if x > maxSafe || x < -maxSafe {
			return itoa(x)
		}
		return x
	case float64:
		if x != x || x > 1e308 || x < -1e308 {
			return nil
		}
		return x
	case *Blob:
		return x // kept as the file, written as its reference
	case Ref:
		return x
	case []any:
		if depth >= 14 {
			return jsonText(x)
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = Wire(e, depth+1)
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = Clean(e)
		}
		return out
	case Fields:
		return wireMap(map[string]any(x), depth)
	case map[string]any:
		return wireMap(x, depth)
	case json.RawMessage:
		var a any
		if json.Unmarshal(x, &a) != nil {
			return Clean(string(x))
		}
		return Wire(a, depth)
	}
	// Anything else (a struct of Kyro's): as its JSON, read back.
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var a any
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if d.Decode(&a) != nil {
		return nil
	}
	return Wire(numbers(a), depth)
}

// numbers turns json.Number values into int64 or float64.
func numbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		f, _ := x.Float64()
		return f
	case []any:
		for i := range x {
			x[i] = numbers(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = numbers(x[k])
		}
	}
	return v
}

func wireMap(m map[string]any, depth int) any {
	if depth >= 14 {
		return jsonText(m)
	}
	for k := range m {
		if !ValidField(k) || k == "blob" {
			return jsonText(m)
		}
	}
	out := make(map[string]any, len(m))
	for k, e := range m {
		out[k] = Wire(e, depth+1)
	}
	return out
}

func jsonText(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if e.Encode(v) != nil {
		return ""
	}
	return Clean(strings.TrimSuffix(b.String(), "\n"))
}

// marshal is v's JSON as it is sent: <, > and & as themselves, not as
// < and the like (the page draws text as text), so a page of HTML or
// a shell command does not grow up to sixfold on the way.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// FieldName is s made into a field name the console takes: letters, digits
// and _ only, a letter first, at most 64.
func FieldName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" || !unicode.IsLetter(rune(out[0])) {
		out = "f" + out
	}
	return cutRunes(out, 64)
}
