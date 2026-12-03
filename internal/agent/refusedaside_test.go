package agent

import (
	"context"
	"testing"
)

// refusedStream is a reply the model declines after it began to write.
func refusedStream() []string {
	return []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Here is how"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber","explanation":"Declined by a safety classifier."}},"usage":{"output_tokens":9}}`,
		`{"type":"message_stop"}`,
	}
}

const refusedLine = "The model declined to answer (cyber): Declined by a safety classifier."

// A side question the model declines says why, in one line, instead of
// coming back as no answer to ask again.
func TestAsideRefusalSaysWhy(t *testing.T) {
	srv, bodies := fakeAnthropic(t, claudeReply("T", "sig-1", "Hi.", "", "", [4]int{10, 0, 0, 5}), refusedStream())
	a, _ := claudeAgent(t, srv.URL, &recUI{})
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	ans, err := a.Aside(context.Background(), "and the other thing?")
	if ans != "" || err == nil || err.Error() != refusedLine {
		t.Errorf("a declined side question: answer %q, error %v", ans, err)
	}
	if n := len(bodies()); n != 2 {
		t.Errorf("%d calls, want 2", n)
	}
}

// A summary the model declines is asked once: the conversation is not sent
// again as plain text, which would be read in full and declined again, and
// the compaction says why it failed. The conversation stays as it was.
func TestCompactRefusalSaysWhy(t *testing.T) {
	srv, bodies := fakeAnthropic(t,
		claudeReply("T", "sig-1", "Hi.", "", "", [4]int{10, 0, 0, 5}),
		claudeReply("T", "sig-2", "Hi again.", "", "", [4]int{10, 0, 0, 5}),
		refusedStream(), refusedStream())
	a, _ := claudeAgent(t, srv.URL, &recUI{})
	for _, q := range []string{"hi", "hi again"} {
		if err := a.Run(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	before := len(a.Messages())
	n := len(bodies())
	err := a.Compact(context.Background(), "")
	if err == nil || err.Error() != refusedLine {
		t.Errorf("compaction error %v", err)
	}
	if calls := len(bodies()) - n; calls != 1 {
		t.Errorf("%d calls for the summary, want 1", calls)
	}
	if after := len(a.Messages()); after != before {
		t.Errorf("the conversation changed: %d messages, then %d", before, after)
	}
}
