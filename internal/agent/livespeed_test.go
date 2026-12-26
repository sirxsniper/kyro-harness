package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A server that drafts (Kyro's engine with MTP) sends several tokens in one
// streamed piece: the speed shown while a reply writes counts its tokens,
// not its pieces, which showed Kryo writing at 39 tok/s while it wrote at 75.
func TestTheSpeedWhileWritingCountsTokensNotPieces(t *testing.T) {
	const pieces, perPiece, gap = 40, 3, 20 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for i := 0; i < pieces; i++ {
			// three tokens in a piece of 7 characters ("word07 "), which
			// the characters alone (at 4.5 a token) count as about 1.6
			b, _ := json.Marshal(fmt.Sprintf("word%02d ", i))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
			fl.Flush()
			time.Sleep(gap)
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":%d}}\n\n", pieces*perPiece)
		fmt.Fprintf(w, "data: [DONE]\n\n")
		fl.Flush()
	}))
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Ask, ui, true)
	fastest := func(from int) float64 {
		ui.mu.Lock()
		defer ui.mu.Unlock()
		top := 0.0
		for _, e := range ui.events[from:] {
			if e.Kind == EvStats && e.Sub == "" {
				top = max(top, e.Stats.LiveTPS)
			}
		}
		return top
	}
	// Pieces come at most one each 20 ms: counted alone they never pass 50
	// a second, and their characters at 4.5 a token about 78.
	byPieces := float64(time.Second / gap)
	byChars := byPieces * 7 / 4.5
	if err := a.Run(context.Background(), "count"); err != nil {
		t.Fatal(err)
	}
	first := fastest(0)
	if first <= 0 || first > byChars*1.2 {
		t.Fatalf("before a reply says how many tokens its pieces held, its characters count (at most %.0f a second): %.1f", byChars, first)
	}
	a.mu.Lock()
	learned := a.perPiece
	a.mu.Unlock()
	if learned != perPiece {
		t.Fatalf("the reply's usage says %d tokens a piece: learned %.2f", perPiece, learned)
	}
	ui.mu.Lock()
	from := len(ui.events)
	ui.mu.Unlock()
	if err := a.Run(context.Background(), "count again"); err != nil {
		t.Fatal(err)
	}
	second := fastest(from)
	if second < first*1.5 || second < byPieces*2.2 || second > byPieces*perPiece*1.4 {
		t.Fatalf("the next reply's speed counts %d tokens a piece (about %.0f a second, never more than %.0f): %.1f", perPiece, byPieces*perPiece, byPieces*perPiece*1.4, second)
	}
	// The last reply's figure is its usage over its time, as before.
	if st := a.Stats(); st.LastTPS < byPieces*1.5 {
		t.Fatalf("the last reply's speed: %.1f", st.LastTPS)
	}
}

func TestLiveTokensAndTokensAPiece(t *testing.T) {
	// One token a piece (most servers): the pieces, whatever the text.
	if got := liveTokens(100, 300, 0); got != 100 {
		t.Fatalf("code at 3 characters a token, one a piece: %v", got)
	}
	// A drafting server's first reply: no fewer than its characters at 4.5 a token.
	if got := liveTokens(40, 900, 0); got != 200 {
		t.Fatalf("prose of 900 characters in 40 pieces: %v", got)
	}
	// Once known, the pieces count with what a piece held.
	if got := liveTokens(40, 120, 2.5); got != 100 {
		t.Fatalf("40 pieces of 2.5 tokens: %v", got)
	}
	res := func(content string, toks, chunks int) *provider.Result {
		return &provider.Result{Content: content, Usage: provider.Usage{CompletionTokens: toks}, Chunks: chunks}
	}
	long := strings.Repeat("word ", 200) // 1,000 characters
	for _, c := range []struct {
		name string
		r    *provider.Result
		want float64
	}{
		{"three a piece", res(long, 240, 80), 3},
		{"one a piece", res(long, 240, 240), 1},
		{"fewer tokens than pieces (a role or empty piece counted) reads as one", res(long, 200, 240), 1},
		{"too short to tell", res("hi", 3, 1), 0},
		{"no usage", res(long, 0, 80), 0},
		{"usage with hidden reasoning (under 2 characters a token)", res(long, 4000, 80), 0},
		{"never more than 8", res(long, 400, 20), 8},
	} {
		if got := perPieceOf(c.r); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// The calls a reply made count as what it wrote.
	withCall := &provider.Result{Usage: provider.Usage{CompletionTokens: 90}, Chunks: 30,
		ToolCalls: []provider.ToolCall{{Function: provider.FuncCall{Name: "write_file", Arguments: `{"file_path":"a.py","content":"` + strings.Repeat("x = 1\n", 60) + `"}`}}}}
	if got := perPieceOf(withCall); got != 3 {
		t.Fatalf("a reply of only a call: %v", got)
	}
}
