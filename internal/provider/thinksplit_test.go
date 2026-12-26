package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// split feeds text to a thinkSplit in pieces of n bytes, then ends it.
func split(text string, n int) (reasoning, content string) {
	var t thinkSplit
	for i := 0; i < len(text); i += n {
		r, c := t.feed(text[i:min(i+n, len(text))])
		reasoning += r
		content += c
	}
	r, c := t.off()
	return reasoning + r, content + c
}

// A leading <think> block is reasoning however the stream cuts it, tags
// included; content without one is passed through whole.
func TestThinkSplitAcrossChunks(t *testing.T) {
	cases := []struct{ in, reasoning, content string }{
		{"<think>\nplan it\n</think>\n\nAnswer here", "plan it\n", "Answer here"},
		{"\n  <think>a</think>b", "a", "b"},
		{"<think>\n\n</think>\n\nJust the answer", "", "Just the answer"},
		{"<think>never closed", "never closed", ""},
		{"Hello <think> world", "", "Hello <think> world"},
		{"  <thinking>", "", "  <thinking>"},
		{"<thi", "", "<thi"},
		{"Use </think> to close it", "", "Use </think> to close it"},
		{"<think>a </thin b</think>c", "a </thin b", "c"},
	}
	for _, c := range cases {
		for n := 1; n <= len(c.in); n++ {
			r, got := split(c.in, n)
			if r != c.reasoning || got != c.content {
				t.Fatalf("%q in pieces of %d: reasoning %q, content %q; want %q, %q", c.in, n, r, got, c.reasoning, c.content)
			}
		}
	}
}

// Content that is not the tag is never held back: it streams as it comes.
func TestThinkSplitHoldsOnlyATag(t *testing.T) {
	var s thinkSplit
	if _, c := s.feed("Hi"); c != "Hi" {
		t.Fatalf("plain content held: %q", c)
	}
	var in thinkSplit
	in.feed("<think>plan")
	if r, _ := in.feed(" more</th"); r != " more" {
		t.Fatalf("reasoning before a cut tag = %q", r)
	}
}

func sseChunks(w http.ResponseWriter, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, c := range chunks {
		fmt.Fprint(w, "data: "+c+"\n\n")
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// A model that streams its reasoning in <think> tags in the content has it
// streamed as reasoning, never as the reply, the tags cut between chunks.
func TestThinkTagsStreamAsReasoning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sseChunks(w,
			`{"choices":[{"delta":{"content":"<thi"}}]}`,
			`{"choices":[{"delta":{"content":"nk>\nplan"}}]}`,
			`{"choices":[{"delta":{"content":" it</thi"}}]}`,
			`{"choices":[{"delta":{"content":"nk>\n\nThe answer"}}]}`,
			`{"choices":[{"delta":{"content":"."},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	var reasoning, content strings.Builder
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(d Delta) {
		reasoning.WriteString(d.Reasoning)
		content.WriteString(d.Content)
	})
	if err != nil {
		t.Fatal(err)
	}
	if reasoning.String() != "plan it" || content.String() != "The answer." {
		t.Fatalf("streamed reasoning %q, content %q", reasoning.String(), content.String())
	}
	if res.Reasoning != "plan it" || res.Content != "The answer." {
		t.Fatalf("reply: reasoning %q, content %q", res.Reasoning, res.Content)
	}
}

// Reasoning in its own field leaves a <think> in the content alone (the
// end of a leaked block is the reply's finish's to mend).
func TestThinkTagsLeftAloneWithAReasoningField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sseChunks(w,
			`{"choices":[{"delta":{"reasoning_content":"plan"}}]}`,
			`{"choices":[{"delta":{"content":"<think> is a tag"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	var content strings.Builder
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(d Delta) { content.WriteString(d.Content) })
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "<think> is a tag" || res.Reasoning != "plan" || res.Content != "<think> is a tag" {
		t.Fatalf("streamed %q; reply %q / %q", content.String(), res.Reasoning, res.Content)
	}
}

// An OpenAI-style refusal field is the model declining: its words are the
// refusal's line, and none of it is the reply.
func TestOpenAIRefusalField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sseChunks(w,
			`{"choices":[{"delta":{"role":"assistant","refusal":"I can't help"}}]}`,
			`{"choices":[{"delta":{"refusal":" with that."},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	var content strings.Builder
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(d Delta) { content.WriteString(d.Content) })
	if err != nil {
		t.Fatal(err)
	}
	if content.Len() > 0 || res.Content != "" {
		t.Fatalf("the refusal streamed as the reply: %q / %q", content.String(), res.Content)
	}
	if res.FinishReason != "refusal" || res.Refusal != "The model declined to answer: I can't help with that." {
		t.Fatalf("finish %q, refusal %q", res.FinishReason, res.Refusal)
	}
}

// A reply that finishes with "refusal" says what the model wrote as the
// refusal, never an empty line, and keeps none of it as the reply.
func TestOpenAIRefusalFinish(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sseChunks(w,
			`{"choices":[{"delta":{"content":"I won't."}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"refusal"}]}`)
	}))
	defer srv.Close()
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.FinishReason != "refusal" || res.Refusal != "The model declined to answer: I won't." || res.Content != "" {
		t.Fatalf("finish %q, refusal %q, content %q", res.FinishReason, res.Refusal, res.Content)
	}
	if openAIRefusal("") != "The model declined to answer." {
		t.Fatal("an empty refusal has no line")
	}
}

// A server that names the field reasoning (not reasoning_content) has it
// streamed as reasoning too, and the answer as the answer.
func TestReasoningFieldNamedReasoning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sseChunks(w,
			`{"choices":[{"delta":{"reasoning":"weigh it"}}]}`,
			`{"choices":[{"delta":{"content":"Yes."},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	var reasoning, content strings.Builder
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}}, func(d Delta) {
		reasoning.WriteString(d.Reasoning)
		content.WriteString(d.Content)
	})
	if err != nil {
		t.Fatal(err)
	}
	if reasoning.String() != "weigh it" || content.String() != "Yes." || res.Reasoning != "weigh it" || res.Content != "Yes." {
		t.Fatalf("streamed %q / %q; reply %q / %q", reasoning.String(), content.String(), res.Reasoning, res.Content)
	}
}
