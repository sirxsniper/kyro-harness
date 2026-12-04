package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// The owner of a Kyro console can have it load another model in place of
// the one it runs: POST /kyro/load {"model": id, "stream": true}. The answer
// streams "event: progress" lines ({"s", "stage", "text"}; only the text is
// for people), then "event: done" with {"ok": true, "model": ..., "seconds":
// ...}, or "event: error" with the error and the progress so far. A member
// gets 403 ("Only the owner loads models."), and the console refuses a load
// it cannot make now (503) or the 21st in an hour (429) with a message of
// its own. Kyro loads a model only when the user asks for it in /model and
// says yes: requests never do (see loaded.go).

// Loaded is a load the console finished.
type Loaded struct {
	Model    string  // the model loaded
	Switched bool    // false: it was loaded already
	Seconds  float64 // how long it took, as the console says
}

// LoadError is a load the console refused or could not finish, or one
// that never reached it. Error is its message as one plain line.
type LoadError struct {
	Status  int // the HTTP status, 0 when there was none
	Message string
}

func (e *LoadError) Error() string { return e.Message }

// loadLine is a message as one plain line of at most 300 characters.
func loadLine(s string) string { return cutRunes(strings.Join(strings.Fields(s), " "), 300) }

// Load asks the server to load model in place of the one it runs, telling
// progress each step's text as it comes (progress may be nil). It returns
// once the model is loaded, or with a *LoadError.
func (c *Client) Load(ctx context.Context, model string, progress func(text string)) (*Loaded, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "stream": true})
	req, err := c.newReq(ctx, http.MethodPost, "/kyro/load", bytes.NewReader(body))
	if err != nil {
		return nil, &LoadError{Message: err.Error()}
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &LoadError{Message: "Could not reach " + c.host() + ": " + connReason(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := readSome(resp)
		ae := &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
		msg := ae.Message()
		if line := ae.gatewayLine(true); line != "" {
			msg = line
		}
		return nil, &LoadError{Status: resp.StatusCode, Message: loadLine(msg)}
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "event-stream") {
		// A server that answered in one piece: leading spaces, then the body.
		b, _ := readSome(resp)
		return loadOutcome(bytes.TrimSpace(b), resp.StatusCode)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	event := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			event = ""
			continue
		case strings.HasPrefix(line, ":"):
			continue
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		case !strings.HasPrefix(line, "data:"):
			continue
		}
		data := []byte(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		if event == "" { // no name: what the body holds says what it is
			var probe map[string]json.RawMessage
			json.Unmarshal(data, &probe)
			switch {
			case probe["error"] != nil:
				event = "error"
			case probe["ok"] != nil:
				event = "done"
			case probe["text"] != nil:
				event = "progress"
			}
		}
		switch event {
		case "progress":
			var p struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(data, &p) == nil && progress != nil {
				if t := noteLine(p.Text); t != "" {
					progress(t)
				}
			}
		case "done", "error":
			return loadOutcome(data, 0)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, &LoadError{Message: "The console stopped answering before " + model + " was loaded."}
}

// loadOutcome reads a load's last answer: done ({"ok": true, ...}) or an
// error ({"error": {...}}). status is the answer's HTTP status, 0 within a
// stream.
func loadOutcome(b []byte, status int) (*Loaded, error) {
	var out struct {
		OK       *bool           `json:"ok"`
		Model    string          `json:"model"`
		Switched bool            `json:"switched"`
		Seconds  float64         `json:"seconds"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, &LoadError{Status: status, Message: "The console's answer to the load could not be read."}
	}
	if len(out.Error) > 0 && string(out.Error) != "null" || out.OK == nil || !*out.OK {
		ae := &APIError{Status: max(status, 500), Body: string(b)}
		msg := ae.Message()
		if strings.TrimSpace(msg) == "" || msg == string(b) {
			msg = "The console did not load the model."
		}
		return nil, &LoadError{Status: status, Message: loadLine(msg)}
	}
	return &Loaded{Model: out.Model, Switched: out.Switched, Seconds: out.Seconds}, nil
}

// readSome reads at most 64 KiB of an answer's body.
func readSome(resp *http.Response) ([]byte, error) {
	return io.ReadAll(io.LimitReader(resp.Body, 64<<10))
}
