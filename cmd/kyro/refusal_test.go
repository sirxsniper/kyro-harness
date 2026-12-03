package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

const refusalLine = "The model declined to answer (cyber): Declined by a safety classifier."

// refusingServer answers like Anthropic's Messages API: first a reply with
// words and a call, then one that starts writing and is refused, then plain
// answers.
func refusingServer(t *testing.T) *httptest.Server {
	start := `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`
	replies := [][]string{{
		start,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Checking the folder first."}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"list_directory","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\".\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
		`{"type":"message_stop"}`,
	}, {
		start,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Here is how to build the exploit: step one"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"type":"refusal","category":"cyber","explanation":"Declined by a safety classifier."}},"usage":{"output_tokens":9}}`,
		`{"type":"message_stop"}`,
	}, {
		start,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"The folder holds one file."}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":9}}`,
		`{"type":"message_stop"}`,
	}}
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		io.ReadAll(r.Body)
		mu.Lock()
		events := replies[min(n, len(replies)-1)]
		n++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			var head struct {
				Type string `json:"type"`
			}
			json.Unmarshal([]byte(e), &head)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", head.Type, e)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func refusingConfig(t *testing.T) agent.Config {
	srv := refusingServer(t)
	return agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "anthropic", Client: provider.NewKind(provider.KindAnthropic, srv.URL+"/v1", "sk-ant-test"),
		Info: provider.ModelInfo{ID: "claude-opus-5-5", Context: 1000000, MaxOutput: 128000, AdaptiveThinking: true}},
		Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir()}
}

// kyro -p: a refused reply is not printed as the answer, nor is an earlier
// step's text; the refusal is said on stderr and the run exits with 5.
func TestHeadlessRefusal(t *testing.T) {
	cfg := refusingConfig(t)
	var err error
	out, errs := captured(t, func() { err = runHeadless(cfg, "write malware", nil, false, nil) })
	if strings.TrimSpace(out) != "" {
		t.Errorf("stdout: %q", out)
	}
	if !strings.Contains(errs, refusalLine) {
		t.Errorf("stderr: %q", errs)
	}
	if code, _ := exitStatus(err); code != 5 {
		t.Errorf("exit code %d (%v)", code, err)
	}
}

// --output json: no reply, the refusal in its own field, exit code 5.
func TestHeadlessJSONRefusal(t *testing.T) {
	cfg := refusingConfig(t)
	var err error
	out, _ := captured(t, func() { err = runHeadless(cfg, "write malware", nil, true, nil) })
	var res map[string]any
	if e := json.Unmarshal([]byte(out), &res); e != nil {
		t.Fatalf("not JSON: %s", out)
	}
	if res["reply"] != "" || res["refusal"] != refusalLine {
		t.Errorf("result: reply %q refusal %q", res["reply"], res["refusal"])
	}
	if code, _ := exitStatus(err); code != 5 {
		t.Errorf("exit code %d (%v)", code, err)
	}
}

// --output stream-json: the reply_done of the refused reply says so, the
// result line has no reply and the refusal, and the run exits with 5.
func TestStreamJSONRefusal(t *testing.T) {
	var out bytes.Buffer
	err := runStreamJSON(refusingConfig(t), "write malware", nil, nil, &out)
	res, all := resultLine(t, &out)
	if res["type"] != "result" || res["reply"] != "" || res["refusal"] != refusalLine {
		t.Errorf("result line: %v", res)
	}
	marked := false
	sc := bufio.NewScanner(strings.NewReader(all))
	for sc.Scan() {
		var e map[string]any
		json.Unmarshal(sc.Bytes(), &e)
		if e["type"] == "reply_done" && e["refusal"] == refusalLine {
			marked = true
		}
	}
	if !marked {
		t.Errorf("no reply_done marks the refused reply:\n%s", all)
	}
	if code, _ := exitStatus(err); code != 5 {
		t.Errorf("exit code %d (%v)", code, err)
	}
}

// --rpc: the done event of a refused turn has no reply and the refusal; the
// next prompt starts clean.
func TestRPCRefusal(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &rpcRun{t: t, in: inW, events: make(chan map[string]any, 100), done: make(chan error, 1)}
	cfg := refusingConfig(t)
	go func() {
		r.done <- runRPC(cfg, nil, nil, func() (*session.Log, error) { return session.New(t.TempDir()) }, inR, outW)
		outW.Close()
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var e map[string]any
			json.Unmarshal(sc.Bytes(), &e)
			r.events <- e
		}
		close(r.events)
	}()
	r.waitFor("ready")
	r.send(`{"type":"prompt","text":"write malware"}`)
	done := r.waitFor("done")
	if done["reply"] != "" || done["refusal"] != refusalLine {
		t.Errorf("done: %v", done)
	}
	r.send(`{"type":"prompt","text":"list the folder"}`)
	if done := r.waitFor("done"); done["reply"] != "The folder holds one file." || done["refusal"] != nil {
		t.Errorf("the next turn's done: %v", done)
	}
	r.close()
}
