package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// Scripts that asked for JSON get errors as JSON: --output json one object,
// --output stream-json and --rpc a line like their other events.
func TestErrorsComeInTheFormatAsked(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"-p", "x", "--output", "json"}, "json"},
		{[]string{"-p", "x", "--output=json"}, "json"},
		{[]string{"-p", "x", "-output", "stream-json"}, "events"},
		{[]string{"--output=stream-json", "-p", "x"}, "events"},
		{[]string{"--rpc", "-c"}, "events"},
		{[]string{"-rpc"}, "events"},
		{[]string{"-p", "x"}, "text"},
		{[]string{"-p", "json"}, "text"},
	}
	for _, c := range cases {
		if got := errorFormat(c.args); got != c.want {
			t.Errorf("%q: %s, want %s", c.args, got, c.want)
		}
	}
	var b bytes.Buffer
	reportError(&b, "events", errors.New("this folder is not trusted yet"))
	reportError(&b, "json", errors.New("spark does not answer"))
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 2 || lines[0] != `{"error":"this folder is not trusted yet","type":"error"}` || lines[1] != `{"error":"spark does not answer"}` {
		t.Fatalf("error lines:\n%s", b.String())
	}
}

// Every way of running ends with the same codes: 1 for an error, 2 for
// failing checks, 3 for the weekly limit; an error already in the JSON
// result is not printed again.
func TestExitStatus(t *testing.T) {
	cases := []struct {
		err  error
		code int
		show bool
	}{
		{nil, 0, false},
		{tui.ErrCancelled, 0, false},
		{errors.New("boom"), 1, true},
		{&exitCode{code: 1, err: errors.New("boom"), reported: true}, 1, false},
		{&exitCode{code: 2, reported: true}, 2, false},
		{&exitCode{code: 3, reported: true}, 3, false},
		{fmt.Errorf("wrapped: %w", &exitCode{code: 2}), 2, false},
	}
	for _, c := range cases {
		if code, show := exitStatus(c.err); code != c.code || show != c.show {
			t.Errorf("%v: code %d show %v, want %d %v", c.err, code, show, c.code, c.show)
		}
	}
}

// stream-json reports a failed run in its result line and ends with code 1,
// returned rather than exited, so everything is stopped first.
func TestStreamJSONFailedRun(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		http.Error(w, "server overloaded", http.StatusBadRequest)
	}))
	defer srv.Close()
	cfg := agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 32768}},
		Mode: permission.Auto, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Headless: true}
	var out bytes.Buffer
	err := runStreamJSON(cfg, "hello", nil, nil, &out)
	if code, show := exitStatus(err); code != 1 || show {
		t.Fatalf("code %d, shown again %v (%v)", code, show, err)
	}
	var last map[string]any
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		last = nil
		if json.Unmarshal(sc.Bytes(), &last) != nil {
			t.Fatalf("not a JSON line: %s", sc.Bytes())
		}
	}
	if last["type"] != "result" || last["error"] == nil {
		t.Fatalf("last line: %v", last)
	}
}
