package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Week is a weekly token allowance as a server reports it. Kyro's console
// sends it with every answer for an account that has one, and ends the week
// gracefully: the request that reaches 100% is the week's one last turn
// (marked x-kyro-last-turn: 1), and every request after it is refused with
// 429 until the week resets. Other servers send none of this, and nothing
// here changes how Kyro treats them.
type Week struct {
	Limited  bool
	UsedPct  int       // 0 to 100; -1 when not reported
	ResetsAt time.Time // zero when not reported
	State    string    // "open", "last_turn" or "closed"
	// LimitTokens and RemainingTokens come only to the account's owner;
	// members get the percent alone. 0 when not reported.
	LimitTokens, RemainingTokens int64
}

// Closed reports whether the week allows no more requests: its last turn
// was had or it was refused, and it has not reset since.
func (w *Week) Closed(now time.Time) bool {
	if w == nil || (w.State != "closed" && w.State != "last_turn") {
		return false
	}
	return w.ResetsAt.IsZero() || now.Before(w.ResetsAt)
}

// WeekFromHeaders reads the week from an answer's headers. It returns nil
// unless a weekly header is there: per-minute rate limit headers alone
// (x-ratelimit-*, as OpenAI sends) are not a week.
func WeekFromHeaders(h http.Header, now time.Time) *Week {
	pct := strings.TrimSpace(h.Get("x-kyro-week-used-percent"))
	util := strings.TrimSpace(h.Get("anthropic-ratelimit-unified-7d-utilization"))
	last := h.Get("x-kyro-last-turn") == "1"
	if pct == "" && util == "" && !last {
		return nil
	}
	w := &Week{Limited: true, UsedPct: -1, State: "open"}
	if n, err := strconv.Atoi(pct); err == nil {
		w.UsedPct = min(max(n, 0), 100)
	} else if f, err := strconv.ParseFloat(util, 64); err == nil {
		w.UsedPct = min(max(int(math.Round(f*100)), 0), 100)
	}
	if d, ok := parseDays(h.Get("x-ratelimit-reset-tokens")); ok {
		w.ResetsAt = now.Add(d)
	} else if t, err := time.Parse(time.RFC3339, strings.TrimSpace(h.Get("anthropic-ratelimit-tokens-reset"))); err == nil {
		w.ResetsAt = t
	} else if s, err := strconv.ParseInt(strings.TrimSpace(h.Get("anthropic-ratelimit-unified-reset")), 10, 64); err == nil && s > 0 {
		w.ResetsAt = time.Unix(s, 0)
	}
	if n, err := strconv.ParseInt(firstOf(h, "x-ratelimit-limit-tokens", "anthropic-ratelimit-tokens-limit"), 10, 64); err == nil {
		w.LimitTokens = n
	}
	if n, err := strconv.ParseInt(firstOf(h, "x-ratelimit-remaining-tokens", "anthropic-ratelimit-tokens-remaining"), 10, 64); err == nil {
		w.RemainingTokens = n
	}
	switch {
	case last:
		w.State, w.UsedPct = "last_turn", 100
	case strings.EqualFold(h.Get("anthropic-ratelimit-unified-status"), "rejected") || w.UsedPct >= 100:
		w.State = "closed"
	}
	return w
}

func firstOf(h http.Header, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(h.Get(n)); v != "" {
			return v
		}
	}
	return ""
}

// parseDays reads a Go duration that may start with days ("2d4h12m0s").
func parseDays(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	var days time.Duration
	if i := strings.IndexByte(s, 'd'); i > 0 {
		n, err := strconv.Atoi(s[:i])
		if err != nil {
			return 0, false
		}
		days, s = time.Duration(n)*24*time.Hour, s[i+1:]
	}
	if s == "" {
		return days, true
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, false
	}
	return days + d, true
}

// Quota reports whether the server refused the request because the weekly
// allowance is used up: a 429 with insufficient_quota, x-should-retry:
// false, or a message that starts with "Weekly limit reached". Other 429s
// are ordinary errors, and so is every error Kyro reads closely and says in
// its own line (Line: Anthropic's, whose Messages API has no weekly
// allowance).
func (e *APIError) Quota() bool {
	if e == nil || e.Status != http.StatusTooManyRequests || e.Final || e.Line != "" {
		return false
	}
	code, typ, msg := e.parts()
	return code == "insufficient_quota" || typ == "insufficient_quota" ||
		strings.EqualFold(e.Header.Get("x-should-retry"), "false") ||
		strings.HasPrefix(msg, "Weekly limit reached")
}

// Message is the server's own message: from an error body in the OpenAI or
// Anthropic shape or another server's (otherMessage), what a proxy's error
// page means, the body when it is not JSON, or for a JSON body without a
// message its type or code in words (never the JSON as it came).
func (e *APIError) Message() string {
	code, typ, msg := e.parts()
	if msg != "" {
		return msg
	}
	if words := e.gatewayMeaning(); words != "" {
		return words
	}
	body := strings.TrimSpace(e.Body)
	if !strings.HasPrefix(body, "{") || !json.Valid([]byte(body)) {
		return body
	}
	if msg := otherMessage(body); msg != "" {
		return msg
	}
	for _, s := range []string{typ, code} {
		if s != "" && s != "error" {
			return strings.ReplaceAll(s, "_", " ")
		}
	}
	return http.StatusText(e.Status)
}

// otherMessage is the message of an error body in a shape other than
// {"error": {"message": ...}}: an "error" that is a string (Text Generation
// Inference, LM Studio, Ollama), or a top-level "message" (vLLM) or
// "detail" that is one.
func otherMessage(body string) string {
	var j map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &j) != nil {
		return ""
	}
	for _, k := range []string{"error", "message", "detail"} {
		var s string
		if raw, ok := j[k]; ok && json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// RetryAfter is when the server says to try again (zero when it does not).
func (e *APIError) RetryAfter(now time.Time) time.Time {
	if e == nil {
		return time.Time{}
	}
	if s, err := strconv.Atoi(strings.TrimSpace(e.Header.Get("retry-after"))); err == nil && s > 0 {
		return now.Add(time.Duration(s) * time.Second)
	}
	return time.Time{}
}

// parts reads an error body in the OpenAI shape {"error": {...}} or the
// Anthropic one {"type": "error", "error": {...}}.
func (e *APIError) parts() (code, typ, msg string) {
	var j struct {
		Error struct {
			Code    any    `json:"code"`
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(e.Body)), &j) != nil {
		return "", "", ""
	}
	if s, ok := j.Error.Code.(string); ok {
		code = s
	}
	return code, j.Error.Type, strings.TrimSpace(j.Error.Message)
}

// Usage asks the server for the week: GET <base>/usage with the same key.
// It returns nil, nil when the server has no such endpoint or the account
// has no weekly limit.
func (c *Client) Usage(ctx context.Context) (*Week, error) {
	if c.Kind == KindAnthropic {
		return nil, nil // the Messages API has no weekly allowance to ask for
	}
	req, err := c.newReq(ctx, http.MethodGet, "/usage", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
	case resp.StatusCode/100 != 2:
		return nil, nil // no usage endpoint here
	}
	var u struct {
		Object string `json:"object"`
		Week   *struct {
			Limited      bool    `json:"limited"`
			UsedPercent  *int    `json:"used_percent"`
			ResetsAt     string  `json:"resets_at"`
			ResetsAtUnix int64   `json:"resets_at_unix"`
			ResetsInS    float64 `json:"resets_in_s"`
			State        string  `json:"state"`
		} `json:"week"`
		LimitTokens     int64 `json:"limit_tokens"`
		RemainingTokens int64 `json:"remaining_tokens"`
	}
	if json.Unmarshal(b, &u) != nil || u.Object != "usage" || u.Week == nil || !u.Week.Limited {
		return nil, nil
	}
	w := &Week{Limited: true, UsedPct: -1, State: u.Week.State, LimitTokens: u.LimitTokens, RemainingTokens: u.RemainingTokens}
	if u.Week.UsedPercent != nil {
		w.UsedPct = min(max(*u.Week.UsedPercent, 0), 100)
	}
	if t, err := time.Parse(time.RFC3339, u.Week.ResetsAt); err == nil {
		w.ResetsAt = t
	} else if u.Week.ResetsAtUnix > 0 {
		w.ResetsAt = time.Unix(u.Week.ResetsAtUnix, 0)
	} else if u.Week.ResetsInS > 0 {
		w.ResetsAt = time.Now().Add(time.Duration(u.Week.ResetsInS * float64(time.Second)))
	}
	if w.State == "" {
		w.State = "open"
	}
	return w, nil
}
