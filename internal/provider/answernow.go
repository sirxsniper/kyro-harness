package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// A Kyro console can end the thinking of a request that is running and have
// it answer at once: POST /answer_now {"request_id": "<X-Kyro-Request-Id>"}.
// The engine closes the thinking at its next token and writes the answer. The
// console knows a request's engine id only once the engine's head has come,
// so a request still waiting in the console (its queue, a model switch, the
// memory pool) is unknown to it: 404 unknown_request, which works once the
// first event of the stream has come. A request that has finished thinking,
// or thinks not at all, is refused with 409 not_thinking.

// answerNowWait is how long the console may take to answer.
var answerNowWait = 20 * time.Second

// AnswerNowError is the console's refusal to answer now, or the request
// that never reached it.
type AnswerNowError struct {
	Status  int    // the HTTP status (0 when the console was not reached)
	Code    string // its error code or type: unknown_request, not_thinking, ...
	Message string // its own words, or why it was not reached
}

// NotStarted reports the console not knowing the request yet (404
// unknown_request): it has not reached the engine.
func (e *AnswerNowError) NotStarted() bool {
	return e.Status == http.StatusNotFound && e.Code == "unknown_request"
}

// NotThinking reports a request that is not thinking (409 not_thinking): it
// has finished thinking, is answering already, or has thinking off.
func (e *AnswerNowError) NotThinking() bool {
	return e.Status == http.StatusConflict && (e.Code == "not_thinking" || e.Code == "")
}

// Error is the refusal as one plain line.
func (e *AnswerNowError) Error() string {
	switch {
	case e.Status == 0:
		return "Could not ask the console to answer now: " + e.Message
	case e.NotThinking():
		return "The reply was no longer thinking, so there was nothing to cut short."
	case e.NotStarted() || e.Status == http.StatusNotFound:
		return "The console did not find this reply, so it could not answer now."
	}
	msg := cutRunes(strings.Join(strings.Fields(e.Message), " "), 200)
	if msg == "" {
		msg = "HTTP " + itoa(e.Status)
	}
	return "The console did not answer now: " + strings.TrimSuffix(msg, ".") + "."
}

// AnswerNow asks the server to end the thinking of the request it named
// requestID (the X-Kyro-Request-Id of its head) and answer at once. nil means
// the console took it; an *AnswerNowError says why not.
func (c *Client) AnswerNow(ctx context.Context, requestID string) error {
	body, _ := json.Marshal(map[string]string{"request_id": requestID})
	ctx, cancel := context.WithTimeout(ctx, answerNowWait)
	defer cancel()
	req, err := c.newReq(ctx, http.MethodPost, "/answer_now", bytes.NewReader(body))
	if err != nil {
		return &AnswerNowError{Message: err.Error()}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		reason := connReason(err)
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "it did not answer in time"
		}
		return &AnswerNowError{Message: reason}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	ae := &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header}
	code, typ, _ := ae.parts()
	if code == "" {
		code = typ
	}
	if resp.StatusCode/100 == 2 && code == "" {
		return nil
	}
	status := resp.StatusCode
	if status/100 == 2 { // an error under a 200 head
		status = http.StatusBadGateway
	}
	return &AnswerNowError{Status: status, Code: code, Message: ae.Message()}
}
