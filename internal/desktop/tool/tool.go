// Package tool is the work Kyro Desktop's window asks of the engine
// outside a session: reading saved conversations (as /resume does),
// searching them, naming one, and the first run's import from Kyro Code.
// The window does not link the engine (it stays small and starts fast), so
// it runs the session core's program once with --desktop-tool, one request
// on its stdin, one answer on its stdout (Serve). Everything here is the
// engine's own code: internal/session, internal/config, internal/signin.
package tool

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// Request is one request: Op and its fields.
type Request struct {
	Op string `json:"op"` // conversations, search, rename, turns, import_offer, import

	Files  []string     `json:"files,omitempty"`  // conversations: the logs to read
	Folder string       `json:"folder,omitempty"` // search
	Query  string       `json:"query,omitempty"`  // search
	Path   string       `json:"path,omitempty"`   // rename, turns
	Title  string       `json:"title,omitempty"`  // rename
	Choice ImportChoice `json:"choice,omitzero"`  // import
	// Declined: the window's prefs say the import was declined.
	Declined bool `json:"declined,omitempty"`
}

// Answer is the one answer.
type Answer struct {
	Error  string `json:"error,omitempty"`
	Result any    `json:"result,omitempty"`
}

// Conversation is a saved conversation, as the window's api.Conversation.
type Conversation struct {
	Path    string `json:"path"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Named   bool   `json:"named"`
	Started int64  `json:"started"`
	Updated int64  `json:"updated"`
	Turns   int    `json:"turns"`
	Files   int    `json:"files,omitempty"` // the files its edit and write calls changed
	Fork    bool   `json:"fork"`
	Match   string `json:"match,omitempty"`
	// OK: it has a turn (one without is not listed).
	OK bool `json:"ok"`
	// Size and Mod are the log's size and time when read (UnixNano), for
	// the window's cache.
	Size int64 `json:"size"`
	Mod  int64 `json:"mod"`
}

// More are the requests the program that serves them adds, by op, each
// given the request whole: cmd/kyro's own, for what only the command
// line's code does (kyro plugin, kyro mcp, kyro doctor).
var More = map[string]func(raw json.RawMessage) (any, error){}

// Serve answers one request from in on out.
func Serve(in io.Reader, out io.Writer) error {
	var req Request
	var raw json.RawMessage
	dec := json.NewDecoder(io.LimitReader(in, 16<<20))
	var ans Answer
	err := dec.Decode(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &req)
	}
	if err != nil {
		ans.Error = "the request could not be read: " + err.Error()
	} else if more := More[req.Op]; more != nil {
		if res, err := more(raw); err != nil {
			ans.Error = err.Error()
		} else {
			ans.Result = res
		}
	} else if res, err := Do(req); err != nil {
		ans.Error = err.Error()
	} else {
		ans.Result = res
	}
	e := json.NewEncoder(out)
	e.SetEscapeHTML(false)
	return e.Encode(ans)
}

// Do answers one request.
func Do(req Request) (any, error) {
	switch req.Op {
	case "conversations":
		out := make([]Conversation, 0, len(req.Files))
		for _, f := range req.Files {
			if p, err := sessionLog(f); err == nil {
				out = append(out, Read(p))
			}
		}
		return out, nil
	case "search":
		return Search(req.Folder, req.Query)
	case "rename":
		p, err := sessionLog(req.Path)
		if err != nil {
			return nil, err
		}
		title := strings.TrimSpace(req.Title)
		if title == "" {
			return nil, errors.New("give it a name")
		}
		return nil, session.AddEvent(p, "name", map[string]any{"name": title})
	case "turns":
		p, err := sessionLog(req.Path)
		if err != nil {
			return nil, err
		}
		return Turns(p)
	case "import_offer":
		return Offer(req.Declined)
	case "import":
		return Import(req.Choice)
	}
	return nil, errors.New("unknown request " + req.Op)
}

// sessionLog checks a path names a saved conversation in this app's own
// sessions folder.
func sessionLog(p string) (string, error) {
	abs, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil || p == "" || !strings.HasSuffix(strings.ToLower(abs), ".jsonl") {
		return "", errors.New("that is not a saved conversation")
	}
	rel, err := filepath.Rel(config.Path("sessions"), abs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("that is not a saved conversation of this app's")
	}
	return abs, nil
}

// Read describes one saved conversation, as /resume lists it.
func Read(p string) Conversation {
	c := Conversation{Path: p}
	if st, err := os.Stat(p); err == nil {
		c.Size, c.Mod = st.Size(), st.ModTime().UnixNano()
		c.Updated = st.ModTime().UnixMilli()
	}
	info, ok := session.Read(p)
	c.OK, c.Title, c.Named, c.Turns, c.Files, c.Fork = ok, info.Title, info.Named, info.Turns, info.Files, info.Fork
	c.ID = session.ShortID(session.RemoteID(p))
	if !info.Started.IsZero() {
		c.Started = info.Started.UnixMilli()
	} else {
		c.Started = c.Updated
	}
	return c
}

// Search finds every word of query in a folder's conversations (their
// titles and what was said), as /resume's search does, the newest first;
// Match is the line the first word was found in.
func Search(folder, query string) ([]Conversation, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, errors.New("no folder given")
	}
	words := strings.Fields(strings.ToLower(query))
	out := []Conversation{}
	if len(words) == 0 {
		return out, nil
	}
	for _, info := range session.List(config.Path("sessions", config.ProjectSlug(folder))) {
		hay := strings.ToLower(info.Title + "\n" + info.Text)
		all := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				all = false
				break
			}
		}
		if !all {
			continue
		}
		c := Conversation{Path: info.Path, Title: info.Title, Named: info.Named, Turns: info.Turns, Files: info.Files, Fork: info.Fork, OK: true,
			ID: session.ShortID(session.RemoteID(info.Path)), Started: info.Started.UnixMilli()}
		if st, err := os.Stat(info.Path); err == nil {
			c.Size, c.Mod, c.Updated = st.Size(), st.ModTime().UnixNano(), st.ModTime().UnixMilli()
		}
		if info.Started.IsZero() {
			c.Started = c.Updated
		}
		c.Match = MatchLine(info.Title+"\n"+info.Text, words[0])
		out = append(out, c)
	}
	return out, nil
}

// MatchLine is the line a word was found in, about 160 characters around
// it.
func MatchLine(text, word string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		low := strings.ToLower(line)
		i := strings.Index(low, word)
		if i < 0 {
			continue
		}
		r := []rune(line)
		at := min(len([]rune(low[:i])), len(r))
		from := max(0, at-60)
		to := min(len(r), from+160)
		s := string(r[from:to])
		if from > 0 {
			s = "…" + s
		}
		if to < len(r) {
			s += "…"
		}
		return s
	}
	return ""
}

var _ = time.Now
