package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// switchNote and poolNote are notes as Kyro's console writes them into the
// reasoning: U+2060, lines ending "\n", U+2060 and a blank line.
const (
	switchNote = "\u2060Switching to Nova (Kyro is loaded).\nStopping Kyro... 3 s\nLoading Nova 40%... 32 s\nNova is ready after 58 s.\u2060\n\n"
	poolNote   = "\u2060Waiting for memory: 4 agents are using Nova's 512K; this answer starts when there is room.\nWaiting for memory... 12 s\nGoing on after 14 s of waiting for memory.\u2060\n\n"
)

// splitAll feeds the splitter the pieces and gives the thinking and the
// note lines, each line marked "(done)" when it ends its note.
func splitAll(pieces []string) (string, []string) {
	var n noteSplit
	var thinking strings.Builder
	var lines []string
	for _, p := range pieces {
		th, notes := n.split(p)
		thinking.WriteString(th)
		for _, d := range notes {
			l := d.Note
			if d.NoteDone {
				l += " (done)"
			}
			lines = append(lines, l)
		}
	}
	return thinking.String(), lines
}

// runes cuts s into pieces of n characters, as a stream may.
func runes(s string, n int) []string {
	var out []string
	for s != "" {
		i, k := 0, 0
		for i < len(s) && k < n {
			_, w := utf8.DecodeRuneInString(s[i:])
			i += w
			k++
		}
		out = append(out, s[:i])
		s = s[i:]
	}
	return out
}

func TestNoteSplit(t *testing.T) {
	reasoning := switchNote + poolNote + "The user wants the file list.\nI will run ls."
	wantLines := []string{
		"Switching to Nova (Kyro is loaded).", "Stopping Kyro... 3 s", "Loading Nova 40%... 32 s", "Nova is ready after 58 s. (done)",
		"Waiting for memory: 4 agents are using Nova's 512K; this answer starts when there is room.", "Waiting for memory... 12 s", "Going on after 14 s of waiting for memory. (done)",
	}
	// However the stream cuts it, the notes come out whole and the
	// thinking without them or the blank line after them.
	for _, n := range []int{1, 2, 3, 7, 40, len(reasoning)} {
		th, lines := splitAll(runes(reasoning, n))
		if th != "The user wants the file list.\nI will run ls." {
			t.Errorf("pieces of %d: thinking %q", n, th)
		}
		if strings.Join(lines, "|") != strings.Join(wantLines, "|") {
			t.Errorf("pieces of %d: notes %q", n, lines)
		}
	}
	// A mark in the middle of a line is the model's own: thinking.
	mid := "Use the word\u2060joiner here, and \u2060 this."
	if th, lines := splitAll(runes(mid, 3)); th != mid || len(lines) != 0 {
		t.Errorf("mid-line mark: %q %q", th, lines)
	}
	// A note that ends on a line break closes on the line before it.
	if _, lines := splitAll([]string{"\u2060Waiting for the engine... 5 s\n\u2060\n\nok"}); strings.Join(lines, "|") != "Waiting for the engine... 5 s|Waiting for the engine... 5 s (done)" {
		t.Errorf("closed after a line break: %q", lines)
	}
	// Control characters never reach the screen.
	if _, lines := splitAll([]string{"\u2060Loading\x1b[2J Nova\x07 40%\u2060\n\n"}); len(lines) != 1 || lines[0] != "Loading[2J Nova 40% (done)" {
		t.Errorf("control characters: %q", lines)
	}
}

// A note streams as status, not as thinking; the reply's reasoning keeps it
// byte for byte, and with it the model's own thinking, untrimmed. The model
// that answered is named by the model's chunks, not by the note's.
func TestStreamShowsNotesAsStatus(t *testing.T) {
	thinking := "  The user wants the file list.\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, piece := range runes(switchNote, 9) {
			b, _ := json.Marshal(piece)
			fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-kr_0123456789abcdef\",\"model\":\"kyro\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"reasoning_content\":%s}}]}\n\n", b)
			fmt.Fprint(w, ": keep-alive\n\n")
		}
		b, _ := json.Marshal(thinking)
		fmt.Fprint(w, "data: {\"id\":\"chatcmpl-9f\",\"model\":\"nova\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n")
		fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-9f\",\"model\":\"nova\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":%s}}]}\n\n", b)
		fmt.Fprint(w, "data: {\"id\":\"chatcmpl-9f\",\"model\":\"nova\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"a.py\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"chatcmpl-9f\",\"model\":\"nova\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	var shown strings.Builder
	var notes []Delta
	res, err := New(srv.URL, "").Stream(context.Background(), Request{Model: "nova", Messages: []Message{{Role: "user", Content: "ls"}}}, func(d Delta) {
		if d.Note != "" {
			if d.Reasoning != "" || d.Content != "" {
				t.Errorf("a note with more in it: %+v", d)
			}
			notes = append(notes, d)
		}
		shown.WriteString(d.Reasoning)
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Reasoning != switchNote+thinking {
		t.Fatalf("reasoning kept %q, want it byte for byte", res.Reasoning)
	}
	if shown.String() != thinking {
		t.Fatalf("shown as thinking: %q", shown.String())
	}
	if len(notes) != 4 || notes[2].Note != "Loading Nova 40%... 32 s" || notes[2].NoteDone || notes[3].Note != "Nova is ready after 58 s." || !notes[3].NoteDone {
		t.Fatalf("notes: %+v", notes)
	}
	if res.Model != "nova" || res.Content != "a.py" {
		t.Fatalf("model %q, content %q", res.Model, res.Content)
	}
}

// Reasoning goes back exactly as it came: the console's note with its marks,
// spaces and blank lines, and characters JSON escapes.
func TestReasoningGoesBackByteForByte(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		json.Unmarshal(b, &body)
		mu.Lock()
		for _, m := range body.Messages {
			if s, ok := m["reasoning_content"].(string); ok {
				sent = append(sent, s)
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(srv.URL, "")
	c.SendReasoning = true
	kept := poolNote + "\tCheck <a> & \"b\"\u2028 then\u00a0go.  \n\n"
	msgs := []Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "ok", ReasoningContent: kept}, {Role: "user", Content: "again"}}
	if _, err := c.Stream(context.Background(), Request{Model: "m", Messages: msgs}, nil); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0] != kept {
		t.Fatalf("sent back %q, want %q", sent, kept)
	}
}
