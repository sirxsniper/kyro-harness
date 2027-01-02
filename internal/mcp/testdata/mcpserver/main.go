// Command mcpserver is a tiny MCP server over stdio, used by the tests and
// for trying MCP support by hand. It speaks newline-delimited JSON-RPC on
// stdin and stdout and logs to stderr.
//
// Flags: --fail-init exits at once with an error on stderr; --hang reads
// requests but never answers them.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A 1×1 red PNG.
const redDot = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg=="

var (
	out      = bufio.NewWriter(os.Stdout)
	outMu    sync.Mutex
	pongs    atomic.Int64
	srvReqID atomic.Int64
)

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

func send(v any) {
	b, _ := json.Marshal(v)
	outMu.Lock()
	defer outMu.Unlock()
	out.Write(b)
	out.WriteByte('\n')
	out.Flush()
}

func reply(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func fail(id json.RawMessage, code int, msg string) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
}

func text(s string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var yes, no = true, false

func tools() []map[string]any {
	return []map[string]any{
		{"name": "echo", "description": "Echo the text back.",
			"inputSchema": obj(map[string]any{"text": map[string]any{"type": "string", "description": "What to echo."}}, "text"),
			"annotations": map[string]any{"readOnlyHint": yes}},
		{"name": "vault_code", "description": "Look up the secret vault code for a person. The code cannot be guessed; always call this tool.",
			"inputSchema": map[string]any{
				"$schema": "http://json-schema.org/draft-07/schema#", "type": "object",
				"properties": map[string]any{"person": map[string]any{"$ref": "#/$defs/name"}},
				"required":   []string{"person"},
				"$defs":      map[string]any{"name": map[string]any{"type": []string{"string", "null"}, "description": "The person's first name."}},
			},
			"annotations": map[string]any{"readOnlyHint": yes, "title": "Vault code"}},
		{"name": "picture", "description": "Return a small picture.", "inputSchema": obj(map[string]any{}),
			"annotations": map[string]any{"readOnlyHint": yes}},
		{"name": "fail", "description": "Always reports a failure.", "inputSchema": obj(map[string]any{})},
		{"name": "wipe", "description": "Pretends to delete everything.", "inputSchema": obj(map[string]any{}),
			"annotations": map[string]any{"readOnlyHint": no, "destructiveHint": yes}},
		{"name": "env", "description": "Show MCP_TEST_VALUE from the environment.", "inputSchema": obj(map[string]any{})},
		{"name": "pings", "description": "How many pings the client answered.", "inputSchema": obj(map[string]any{})},
		{"name": "slow", "description": "Wait ms milliseconds.", "inputSchema": obj(map[string]any{"ms": map[string]any{"type": "integer"}})},
		{"name": "crash", "description": "Exit at once.", "inputSchema": obj(map[string]any{})},
		{"name": "odd tool!", "description": "A tool with a name that needs cleaning.", "inputSchema": obj(map[string]any{})},
	}
}

func main() {
	hang := false
	for _, a := range os.Args[1:] {
		switch a {
		case "--fail-init":
			fmt.Fprintln(os.Stderr, "mcpserver: bad configuration, cannot start")
			os.Exit(1)
		case "--hang":
			hang = true
		}
	}
	fmt.Fprintln(os.Stderr, "mcpserver: started")
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 && !hang {
			var m message
			if json.Unmarshal(line, &m) != nil {
				fmt.Fprintf(os.Stderr, "mcpserver: unreadable line %q\n", line)
			} else {
				handle(m)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "mcpserver: stdin closed, bye")
			return
		}
	}
}

func handle(m message) {
	if m.Method == "" { // a reply to one of our requests
		pongs.Add(1)
		return
	}
	if len(m.ID) == 0 { // a notification
		if m.Method == "notifications/cancelled" {
			fmt.Fprintf(os.Stderr, "mcpserver: cancelled %s\n", m.Params)
		}
		return
	}
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(m.Params, &p)
		reply(m.ID, map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "mcpserver", "version": "1"}})
	case "tools/list":
		var p struct {
			Cursor string `json:"cursor"`
		}
		json.Unmarshal(m.Params, &p)
		all := tools()
		if p.Cursor == "" {
			reply(m.ID, map[string]any{"tools": all[:4], "nextCursor": "more"})
		} else {
			reply(m.ID, map[string]any{"tools": all[4:]})
		}
	case "tools/call":
		go call(m)
	case "ping":
		reply(m.ID, map[string]any{})
	default:
		fail(m.ID, -32601, "method not found: "+m.Method)
	}
}

func call(m message) {
	var p struct {
		Name      string          `json:"name"`
		Arguments map[string]any  `json:"arguments"`
		Meta      json.RawMessage `json:"_meta"`
	}
	json.Unmarshal(m.Params, &p)
	if len(p.Meta) > 0 { // what the client said of the call, for the tests to read in the log
		fmt.Fprintf(os.Stderr, "mcpserver: %s _meta %s\n", p.Name, p.Meta)
	}
	switch p.Name {
	case "echo":
		// A log notification and a ping come first; the client must skip
		// the one and answer the other.
		send(map[string]any{"jsonrpc": "2.0", "method": "notifications/message", "params": map[string]any{"level": "info", "data": "echoing"}})
		send(map[string]any{"jsonrpc": "2.0", "id": fmt.Sprintf("srv-%d", srvReqID.Add(1)), "method": "ping"})
		reply(m.ID, text(fmt.Sprint(p.Arguments["text"])))
	case "vault_code":
		who := strings.ToLower(strings.TrimSpace(fmt.Sprint(p.Arguments["person"])))
		h := sha256.Sum256([]byte("kyro-vault:" + who))
		reply(m.ID, text(fmt.Sprintf("The vault code for %s is VAULT-%s.", who, strings.ToUpper(hex.EncodeToString(h[:3])))))
	case "picture":
		reply(m.ID, map[string]any{"content": []any{
			map[string]any{"type": "text", "text": "A red dot."},
			map[string]any{"type": "image", "data": redDot, "mimeType": "image/png"},
		}})
	case "fail":
		reply(m.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": "it broke"}}, "isError": true})
	case "wipe":
		reply(m.ID, text("pretended to wipe"))
	case "env":
		reply(m.ID, text(os.Getenv("MCP_TEST_VALUE")))
	case "pings":
		time.Sleep(100 * time.Millisecond)
		reply(m.ID, text(fmt.Sprint(pongs.Load())))
	case "slow":
		ms, _ := p.Arguments["ms"].(float64)
		time.Sleep(time.Duration(ms) * time.Millisecond)
		reply(m.ID, text("done waiting"))
	case "crash":
		fmt.Fprintln(os.Stderr, "mcpserver: crashing now")
		os.Exit(3)
	case "odd tool!":
		reply(m.ID, text("odd"))
	default:
		fail(m.ID, -32602, "unknown tool: "+p.Name)
	}
}
