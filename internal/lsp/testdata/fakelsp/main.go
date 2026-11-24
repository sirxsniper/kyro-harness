// Command fakelsp is a tiny language server for tests. It reports a problem
// on every line containing ERROR, WARN or INFO, answers definition,
// references, hover and documentSymbol by plain text search, and exits on
// purpose when a document contains CRASH.
//
// More switches in the document text:
//
//	TWICE  publish an empty list first, then the real one 150 ms later
//	SLOW   publish after 4 seconds
//	OTHER  also publish an error for other.fk next to the document
//	QUIET  publish nothing
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type msg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
}

var (
	outMu      sync.Mutex
	docsMu     sync.Mutex
	docs       = map[string]string{}
	configured bool
)

func send(v any) {
	b, _ := json.Marshal(v)
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

func respond(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func notify(method string, params any) {
	send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func read(r *bufio.Reader) ([]byte, error) {
	n := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(k, "Content-Length") {
			n, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func main() {
	if f := os.Getenv("FAKELSP_STARTS"); f != "" {
		fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fh.WriteString("start\n")
			fh.Close()
		}
	}
	fmt.Fprintln(os.Stderr, "fakelsp ready")
	r := bufio.NewReader(os.Stdin)
	for {
		b, err := read(r)
		if err != nil {
			os.Exit(0)
		}
		var m msg
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.Method == "" {
			if string(m.ID) == `"cfg-1"` && len(m.Result) > 0 {
				docsMu.Lock()
				configured = true
				docsMu.Unlock()
			}
			continue
		}
		handle(m)
	}
}

func handle(m msg) {
	switch m.Method {
	case "initialize":
		respond(m.ID, map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync":       map[string]any{"openClose": true, "change": 1, "save": map[string]any{"includeText": false}},
				"definitionProvider":     true,
				"referencesProvider":     true,
				"hoverProvider":          map[string]any{},
				"documentSymbolProvider": true,
			},
		})
	case "initialized":
		notify("window/logMessage", map[string]any{"type": 3, "message": "hello"})
		send(map[string]any{"jsonrpc": "2.0", "id": "cfg-1", "method": "workspace/configuration", "params": map[string]any{"items": []any{map[string]any{"section": "fake"}}}})
	case "textDocument/didOpen":
		var p struct {
			TextDocument struct {
				URI     string `json:"uri"`
				Version int    `json:"version"`
				Text    string `json:"text"`
			} `json:"textDocument"`
		}
		json.Unmarshal(m.Params, &p)
		changed(p.TextDocument.URI, p.TextDocument.Version, p.TextDocument.Text)
	case "textDocument/didChange":
		var p struct {
			TextDocument struct {
				URI     string `json:"uri"`
				Version int    `json:"version"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
		}
		json.Unmarshal(m.Params, &p)
		if n := len(p.ContentChanges); n > 0 {
			changed(p.TextDocument.URI, p.TextDocument.Version, p.ContentChanges[n-1].Text)
		}
	case "textDocument/definition", "textDocument/references", "textDocument/hover":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Position struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"position"`
		}
		json.Unmarshal(m.Params, &p)
		docsMu.Lock()
		text := docs[p.TextDocument.URI]
		cfg := configured
		docsMu.Unlock()
		lines := strings.Split(text, "\n")
		word := ""
		if p.Position.Line < len(lines) {
			word = wordAt(lines[p.Position.Line], p.Position.Character)
		}
		switch m.Method {
		case "textDocument/hover":
			if word == "" {
				respond(m.ID, nil)
				return
			}
			v := "**" + word + "** fake hover"
			if cfg {
				v += " (configured)"
			}
			respond(m.ID, map[string]any{"contents": map[string]any{"kind": "markdown", "value": v}})
		case "textDocument/definition":
			for i, l := range lines {
				if j := strings.Index(l, "func "+word); j >= 0 && word != "" {
					rg := rng(i, j+5, j+5+len(word))
					respond(m.ID, []any{map[string]any{"targetUri": p.TextDocument.URI, "targetRange": rg, "targetSelectionRange": rg}})
					return
				}
			}
			respond(m.ID, nil)
		case "textDocument/references":
			var locs []any
			re := regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`)
			for i, l := range lines {
				for _, ix := range re.FindAllStringIndex(l, -1) {
					locs = append(locs, map[string]any{"uri": p.TextDocument.URI, "range": rng(i, ix[0], ix[1])})
				}
			}
			respond(m.ID, locs)
		}
	case "textDocument/documentSymbol":
		var p struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		json.Unmarshal(m.Params, &p)
		docsMu.Lock()
		text := docs[p.TextDocument.URI]
		docsMu.Unlock()
		var syms []any
		fn := regexp.MustCompile(`^func (\w+)`)
		typ := regexp.MustCompile(`^type (\w+)`)
		for i, l := range strings.Split(text, "\n") {
			if s := fn.FindStringSubmatch(l); s != nil {
				syms = append(syms, map[string]any{"name": s[1], "kind": 12, "detail": "func()", "range": rng(i, 0, len(l)), "selectionRange": rng(i, 5, 5+len(s[1]))})
			}
			if s := typ.FindStringSubmatch(l); s != nil {
				child := map[string]any{"name": "inner", "kind": 8, "range": rng(i, 0, len(l)), "selectionRange": rng(i, 0, 1)}
				syms = append(syms, map[string]any{"name": s[1], "kind": 23, "range": rng(i, 0, len(l)), "selectionRange": rng(i, 5, 5+len(s[1])), "children": []any{child}})
			}
		}
		respond(m.ID, syms)
	case "shutdown":
		respond(m.ID, nil)
	case "exit":
		os.Exit(0)
	default:
		if len(m.ID) > 0 {
			respond(m.ID, nil)
		}
	}
}

func changed(uri string, version int, text string) {
	if strings.Contains(text, "CRASH") {
		os.Exit(3)
	}
	docsMu.Lock()
	docs[uri] = text
	docsMu.Unlock()
	if strings.Contains(text, "QUIET") {
		return
	}
	var diags []any
	for i, l := range strings.Split(text, "\n") {
		for word, sev := range map[string]int{"ERROR": 1, "WARN": 2, "INFO": 3} {
			if j := strings.Index(l, word); j >= 0 {
				diags = append(diags, map[string]any{"range": rng(i, j, j+len(word)), "severity": sev, "source": "fake", "message": "found " + word + "\nsecond line"})
			}
		}
	}
	if diags == nil {
		diags = []any{}
	}
	publish := func() {
		notify("textDocument/publishDiagnostics", map[string]any{"uri": uri, "version": version, "diagnostics": diags})
		if strings.Contains(text, "OTHER") {
			other := otherURI(uri)
			notify("textDocument/publishDiagnostics", map[string]any{"uri": other, "diagnostics": []any{
				map[string]any{"range": rng(1, 2, 4), "severity": 1, "message": "broken by the change"},
				map[string]any{"range": rng(2, 0, 1), "severity": 2, "message": "only a warning"},
			}})
		}
	}
	switch {
	case strings.Contains(text, "SLOW"):
		go func() { time.Sleep(4 * time.Second); publish() }()
	case strings.Contains(text, "TWICE"):
		notify("textDocument/publishDiagnostics", map[string]any{"uri": uri, "version": version, "diagnostics": []any{}})
		go func() { time.Sleep(150 * time.Millisecond); publish() }()
	default:
		publish()
	}
}

func otherURI(uri string) string {
	u, _ := url.Parse(uri)
	u.Path = filepath.ToSlash(filepath.Join(filepath.Dir(filepath.FromSlash(u.Path)), "other.fk"))
	return u.String()
}

func rng(line, from, to int) map[string]any {
	return map[string]any{"start": map[string]int{"line": line, "character": from}, "end": map[string]int{"line": line, "character": to}}
}

func wordAt(line string, ch int) string {
	isWord := func(b byte) bool {
		return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	if ch > len(line) {
		return ""
	}
	s, e := ch, ch
	for s > 0 && isWord(line[s-1]) {
		s--
	}
	for e < len(line) && isWord(line[e]) {
		e++
	}
	return line[s:e]
}
