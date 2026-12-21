package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// The writers behind kyro mcp add and remove, and /mcp's on and off.

// EditMCPServers changes the user's MCP servers and saves them. change gets
// them as settings.json has them at that moment, not as they were when this
// process started, so a server added in another terminal is kept; an error
// from it leaves the file as it is.
func (s *Settings) EditMCPServers(change func(servers map[string]MCPServer) error) error {
	disk, err := readFields(SettingsPath())
	if err != nil {
		return err
	}
	servers := map[string]MCPServer{}
	raw, had := disk["mcp_servers"]
	if had {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return fmt.Errorf(`cannot read "mcp_servers" in %s, so nothing was saved: %v`, SettingsPath(), err)
		}
	}
	if servers == nil { // "mcp_servers": null
		servers = map[string]MCPServer{}
	}
	if err := change(servers); err != nil {
		return err
	}
	saveMu.Lock()
	s.MCPServers = servers
	if s.synced != nil { // what Save compares with is what the file holds now
		if had {
			s.synced["mcp_servers"] = raw
		} else {
			delete(s.synced, "mcp_servers")
		}
	}
	saveMu.Unlock()
	return s.Save()
}

// jsonField is one field of a JSON object, its value as it is written.
type jsonField struct {
	name  string
	value json.RawMessage
}

// jsonFields reads an object field by field, in the order it is written.
func jsonFields(b []byte) ([]jsonField, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim('{') {
		return nil, errors.New("it is not an object")
	}
	var out []jsonField
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, err
		}
		f := jsonField{name: k.(string)}
		if err := d.Decode(&f.value); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// joinFields writes the fields as an object again.
func joinFields(fields []jsonField) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(plainJSON(f.name))
		b.WriteByte(':')
		b.Write(f.value)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// plainJSON is v as JSON with & and < as they are, for a file people read.
func plainJSON(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

// editProjectServers changes "mcp_servers" of one of a project's settings
// files and keeps everything else in it, in its order. change reports
// whether it changed anything; a file that cannot be read is left alone.
func editProjectServers(root, file string, change func([]jsonField) ([]jsonField, bool)) error {
	var whole json.RawMessage
	if _, err := readProjectFile(root, file, &whole); err != nil {
		return fmt.Errorf("%v; fix the file first, nothing was changed", err)
	}
	var fields, servers []jsonField
	var err error
	if len(whole) > 0 {
		if fields, err = jsonFields(whole); err != nil {
			return fmt.Errorf(".kyro/%s cannot be read as settings (%v); nothing was changed", file, err)
		}
	}
	at := slices.IndexFunc(fields, func(f jsonField) bool { return f.name == "mcp_servers" })
	if at >= 0 && string(fields[at].value) != "null" {
		if servers, err = jsonFields(fields[at].value); err != nil {
			return fmt.Errorf(`"mcp_servers" in .kyro/%s cannot be read (%v); nothing was changed`, file, err)
		}
	}
	servers, changed := change(servers)
	switch {
	case !changed:
		return nil
	case at < 0:
		fields = append(fields, jsonField{"mcp_servers", joinFields(servers)})
	case len(servers) == 0:
		fields = slices.Delete(fields, at, at+1)
	default:
		fields[at].value = joinFields(servers)
	}
	var out bytes.Buffer
	if err := json.Indent(&out, joinFields(fields), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	dir := filepath.Join(root, ".kyro")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, file), out.Bytes(), 0o644)
}

// AddProjectMCPServer saves an MCP server in a project's .kyro/settings.json.
func AddProjectMCPServer(root, name string, s MCPServer) error {
	return editProjectServers(root, "settings.json", func(list []jsonField) ([]jsonField, bool) {
		list = slices.DeleteFunc(list, func(f jsonField) bool { return f.name == name })
		return append(list, jsonField{name, plainJSON(s)}), true
	})
}

// ProjectMCPServer finds an MCP server in a project's settings files, for
// kyro mcp add and remove: the files that hold it, and its settings (the
// local file's win). It starts nothing and needs no trust.
func ProjectMCPServer(root, name string) (s MCPServer, files []string, err error) {
	for _, f := range projectFiles {
		var p struct {
			MCPServers map[string]MCPServer `json:"mcp_servers"`
		}
		if _, err := readProjectFile(root, f, &p); err != nil {
			return s, nil, err
		}
		if v, ok := p.MCPServers[name]; ok {
			s, files = v, append(files, f)
		}
	}
	return s, files, nil
}

// RemoveProjectMCPServer takes an MCP server out of a project's settings
// files, wherever it is.
func RemoveProjectMCPServer(root, name string) error {
	for _, f := range projectFiles {
		err := editProjectServers(root, f, func(list []jsonField) ([]jsonField, bool) {
			n := len(list)
			list = slices.DeleteFunc(list, func(f jsonField) bool { return f.name == name })
			return list, len(list) != n
		})
		if err != nil {
			return err
		}
	}
	return nil
}
