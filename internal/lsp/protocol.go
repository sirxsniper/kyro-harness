// Package lsp is a small client for language servers (gopls, clangd,
// rust-analyzer and friends) over stdio, and a manager that starts the right
// server for a file when it is installed.
package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// ---- JSON-RPC framing ---------------------------------------------------------

// message is any JSON-RPC 2.0 message: a request, a notification or a
// response.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// reply is a response the client sends to a request from the server; result
// must always be present, even when it is null.
type reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%s (code %d)", e.Message, e.Code) }

// maxMessage guards against a broken length header.
const maxMessage = 64 << 20

// readMessage reads one Content-Length framed message.
func readMessage(r *bufio.Reader) ([]byte, error) {
	length := -1
	headers := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			if err == io.EOF && line == "" && headers == 0 {
				return nil, io.EOF
			}
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if headers == 0 {
				continue // stray blank line between messages
			}
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue // not a header; some servers print noise before the first message
		}
		headers++
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 {
				return nil, fmt.Errorf("bad Content-Length %q", strings.TrimSpace(value))
			}
			length = n
		}
	}
	if length < 0 {
		return nil, errors.New("message without Content-Length")
	}
	if length > maxMessage {
		return nil, fmt.Errorf("message of %d bytes is too large", length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// writeMessage writes v as one framed message in a single write.
func writeMessage(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	frame := make([]byte, 0, len(b)+32)
	frame = append(frame, "Content-Length: "...)
	frame = strconv.AppendInt(frame, int64(len(b)), 10)
	frame = append(frame, "\r\n\r\n"...)
	frame = append(frame, b...)
	_, err = w.Write(frame)
	return err
}

// ---- protocol types ---------------------------------------------------------------

// Position is a 0-based line and UTF-16 offset, as the protocol has it.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a span between two positions.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a range in a file.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// Severity of a diagnostic.
const (
	SevError   = 1
	SevWarning = 2
	SevInfo    = 3
	SevHint    = 4
)

// Diagnostic is one problem a server reports.
type Diagnostic struct {
	Range    Range           `json:"range"`
	Severity int             `json:"severity,omitempty"`
	Code     json.RawMessage `json:"code,omitempty"`
	Source   string          `json:"source,omitempty"`
	Message  string          `json:"message"`
}

// Symbol is one entry of a file's outline.
type Symbol struct {
	Name     string
	Detail   string
	Kind     int
	Range    Range // where the name is
	Children []Symbol
}

type textDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

type docID struct {
	URI string `json:"uri"`
}

type versionedDocID struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

type posParams struct {
	TextDocument docID    `json:"textDocument"`
	Position     Position `json:"position"`
}

type publishParams struct {
	URI         string       `json:"uri"`
	Version     *int         `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// parseLocations reads a definition or references result: null, a Location,
// a list of Locations or a list of LocationLinks.
func parseLocations(raw json.RawMessage) ([]Location, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	type either struct {
		URI                  string `json:"uri"`
		Range                Range  `json:"range"`
		TargetURI            string `json:"targetUri"`
		TargetRange          Range  `json:"targetRange"`
		TargetSelectionRange *Range `json:"targetSelectionRange"`
	}
	var list []either
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
	} else {
		var one either
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, err
		}
		list = []either{one}
	}
	out := make([]Location, 0, len(list))
	for _, e := range list {
		switch {
		case e.TargetURI != "":
			r := e.TargetRange
			if e.TargetSelectionRange != nil {
				r = *e.TargetSelectionRange
			}
			out = append(out, Location{URI: e.TargetURI, Range: r})
		case e.URI != "":
			out = append(out, Location{URI: e.URI, Range: e.Range})
		}
	}
	return out, nil
}

// parseHover reads a hover result into plain text.
func parseHover(raw json.RawMessage) string {
	var h struct {
		Contents json.RawMessage `json:"contents"`
	}
	if err := json.Unmarshal(raw, &h); err != nil || len(h.Contents) == 0 {
		return ""
	}
	return strings.TrimSpace(markedText(h.Contents))
}

// markedText reads MarkupContent, a MarkedString or a list of MarkedStrings.
func markedText(raw json.RawMessage) string {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	switch raw[0] {
	case '"':
		var s string
		json.Unmarshal(raw, &s)
		return s
	case '[':
		var parts []json.RawMessage
		json.Unmarshal(raw, &parts)
		var out []string
		for _, p := range parts {
			if t := strings.TrimSpace(markedText(p)); t != "" {
				out = append(out, t)
			}
		}
		return strings.Join(out, "\n\n")
	case '{':
		var m struct {
			Kind     string `json:"kind"`
			Language string `json:"language"`
			Value    string `json:"value"`
		}
		json.Unmarshal(raw, &m)
		if m.Language != "" {
			return "```" + m.Language + "\n" + m.Value + "\n```"
		}
		return m.Value
	}
	return ""
}

// parseSymbols reads a documentSymbol result: DocumentSymbols (a tree) or
// SymbolInformation (a flat list).
func parseSymbols(raw json.RawMessage) ([]Symbol, error) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	type node struct {
		Name           string          `json:"name"`
		Detail         string          `json:"detail"`
		Kind           int             `json:"kind"`
		Range          Range           `json:"range"`
		SelectionRange *Range          `json:"selectionRange"`
		Location       *Location       `json:"location"`
		Children       json.RawMessage `json:"children"`
	}
	var nodes []node
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return nil, err
	}
	out := make([]Symbol, 0, len(nodes))
	for _, n := range nodes {
		s := Symbol{Name: n.Name, Detail: n.Detail, Kind: n.Kind, Range: n.Range}
		switch {
		case n.SelectionRange != nil:
			s.Range = *n.SelectionRange
		case n.Location != nil:
			s.Range = n.Location.Range
		}
		if len(n.Children) > 0 {
			s.Children, _ = parseSymbols(n.Children)
		}
		out = append(out, s)
	}
	return out, nil
}

var symbolKinds = map[int]string{
	1: "file", 2: "module", 3: "namespace", 4: "package", 5: "class", 6: "method", 7: "property",
	8: "field", 9: "constructor", 10: "enum", 11: "interface", 12: "function", 13: "variable",
	14: "constant", 15: "string", 16: "number", 17: "boolean", 18: "array", 19: "object",
	20: "key", 21: "null", 22: "enum member", 23: "struct", 24: "event", 25: "operator", 26: "type parameter",
}

// KindName names a symbol kind.
func KindName(k int) string {
	if n, ok := symbolKinds[k]; ok {
		return n
	}
	return "symbol"
}

// ---- paths and columns --------------------------------------------------------------

// PathToURI turns an absolute path into a file URI.
func PathToURI(p string) string {
	s := filepath.ToSlash(p)
	if !strings.HasPrefix(s, "/") {
		s = "/" + s // C:/x becomes /C:/x
	}
	return (&url.URL{Scheme: "file", Path: s}).String()
}

// URIToPath turns a file URI back into a path; other URIs come back as they are.
func URIToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return uri
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p))
}

// charColumn turns a 0-based UTF-16 offset in line into a 1-based column
// counted in characters. Past the end of the line (or when the line is not
// known) each unit counts as one character.
func charColumn(line string, u16 int) int {
	col, units := 1, 0
	for _, r := range line {
		if units >= u16 {
			break
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		col++
	}
	if units < u16 {
		col += u16 - units
	}
	return col
}

// utf16Offset turns a 1-based character column into a 0-based UTF-16 offset,
// stopping at the end of the line.
func utf16Offset(line string, col int) int {
	units, n := 0, 1
	for _, r := range line {
		if n >= col {
			break
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		n++
	}
	return units
}
