package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// cachePositions counts blocks as the prompt cache's lookback does: a run of
// consecutive tool_use blocks is one position, and so is a run of
// consecutive tool_result blocks.
func cachePositions(blocks []map[string]any) int {
	n, prev := 0, ""
	for _, b := range blocks {
		t, _ := b["type"].(string)
		if (t == "tool_use" || t == "tool_result") && t == prev {
			continue
		}
		n++
		prev = t
	}
	return n
}

func bodyBlocks(body map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range body["messages"].([]any) {
		for _, b := range m.(map[string]any)["content"].([]any) {
			out = append(out, b.(map[string]any))
		}
	}
	return out
}

// A step whose ten calls each come after a signed progress note adds more
// than the cache's 20-position lookback. The next request carries a
// breakpoint within reach of the previous request's last block, so it
// reads the conversation from the cache instead of writing it again.
func TestClaudeLongStepKeepsCacheInReach(t *testing.T) {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	ev := []string{`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1}}}`}
	thinking := func(i int, text, sig string) {
		ev = append(ev, fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"thinking","thinking":"","signature":""}}`, i),
			fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"thinking_delta","thinking":%s}}`, i, q(text)),
			fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"signature_delta","signature":%s}}`, i, q(sig)),
			fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
	}
	i := 0
	thinking(i, "plan", "sig-r")
	i++
	for k := 0; k < 10; k++ {
		thinking(i, fmt.Sprintf("Reading f%d.", k), fmt.Sprintf("sig-%d", k))
		i++
		ev = append(ev, fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"toolu_%02d","name":"read_file","input":{}}}`, i, k),
			fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`, i, q(fmt.Sprintf(`{"file_path":"f%d.txt"}`, k))),
			fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
		i++
	}
	ev = append(ev, `{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":50}}`, `{"type":"message_stop"}`)
	srv, bodies := fakeAnthropic(t, ev, claudeReply("ok", "sig-z", "Read them all.", "", "", [4]int{10, 0, 0, 5}))
	a, root := claudeAgent(t, srv.URL, &recUI{})
	for k := 0; k < 10; k++ {
		os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.txt", k)), []byte("line\n"), 0o644)
	}
	if err := a.Run(context.Background(), "read f0.txt to f9.txt"); err != nil {
		t.Fatal(err)
	}
	got := bodies()
	if len(got) != 2 {
		t.Fatalf("%d calls", len(got))
	}
	prev, next := bodyBlocks(got[0]), bodyBlocks(got[1])
	added := next[len(prev)-1:] // from the previous request's last block, its cache point, on
	if n := cachePositions(added) - 1; n <= 20 {
		t.Fatalf("the step adds %d positions; the case needs more than 20", n)
	}
	reach := -1
	for j, b := range added[1:] {
		if b["cache_control"] != nil {
			reach = cachePositions(added[:j+2]) - 1
			break
		}
	}
	if reach < 0 || reach > 20 {
		t.Fatalf("no breakpoint within 20 positions of the previous request's last block (first at %d)", reach)
	}
	if got[1]["cache_control"] == nil {
		t.Error("the top-level breakpoint is gone")
	}
}
