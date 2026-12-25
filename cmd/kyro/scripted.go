package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// scripted are the options for one kyro -p run in a script. Nothing of
// them is saved in the settings.
type scripted struct {
	allow, deny  ruleList // --allow, --deny: permission rules for this run
	instructions string   // --instructions: a file or words, last in the system prompt
	mcp          string   // --mcp: a file with more MCP servers
	name         string   // --name: the session's name
	noSave       bool     // --no-save: no session file
	schema       string   // --schema: what the answer must fit
	given        []string // the ones on the command line, in the order of scriptedUse

	// What load read.
	text    string // the instructions
	servers map[string]config.MCPServer
	answer  *agent.AnswerSchema
}

// scriptedUse is how each option is written, for the line that refuses it
// without -p.
var scriptedUse = [][2]string{{"allow", "<rule>"}, {"deny", "<rule>"}, {"instructions", "<file or text>"},
	{"mcp", "<file>"}, {"name", "<name>"}, {"no-save", ""}, {"schema", "<file>"}}

// maxInstructions is the most --instructions may add to the system prompt.
const maxInstructions = 64 << 10

// ruleList is an option that may be given several times.
type ruleList []string

func (l *ruleList) String() string     { return "" }
func (l *ruleList) Set(v string) error { *l = append(*l, v); return nil }

func (s *scripted) flags(fs *flag.FlagSet) {
	fs.Var(&s.allow, "allow", "with -p: a permission rule that allows, for this run")
	fs.Var(&s.deny, "deny", "with -p: a permission rule that refuses, for this run")
	fs.StringVar(&s.instructions, "instructions", "", "with -p: a file or text the model is told for this run")
	fs.StringVar(&s.mcp, "mcp", "", "with -p: a file with more MCP servers for this run")
	fs.StringVar(&s.name, "name", "", "with -p: the session's name")
	fs.BoolVar(&s.noSave, "no-save", false, "with -p: leave no session file")
	fs.StringVar(&s.schema, "schema", "", "with -p: the JSON Schema the answer must fit")
}

// parsed notes the options given and refuses them on a command line that
// runs no single task.
func (s *scripted) parsed(fs *flag.FlagSet, f *startFlags) error {
	set := map[string]bool{}
	fs.Visit(func(g *flag.Flag) { set[g.Name] = true })
	for _, u := range scriptedUse {
		name, use := u[0], strings.TrimSpace("--"+u[0]+" "+u[1])
		if !set[name] {
			continue
		}
		s.given = append(s.given, name)
		switch {
		case f.rpc:
			return fmt.Errorf("--%s is for a kyro -p run: leave out --rpc.", name)
		case f.rc || f.prompt == "":
			return fmt.Errorf("--%s goes with -p: kyro -p \"task\" %s", name, use)
		}
	}
	return nil
}

func (s *scripted) has(name string) bool { return slices.Contains(s.given, name) }

// check refuses options that make no sense together, or empty.
func (s *scripted) check(f *startFlags) error {
	s.instructions, s.name = strings.TrimSpace(s.instructions), strings.TrimSpace(s.name)
	for name, v := range map[string]string{"instructions": s.instructions, "mcp": s.mcp, "name": s.name, "schema": s.schema} {
		if s.has(name) && v == "" {
			return fmt.Errorf("--%s is empty.", name)
		}
	}
	switch {
	case s.noSave && s.name != "":
		return errors.New("--no-save leaves no session to name: leave out --name or --no-save.")
	case s.noSave && (f.cont || f.resume):
		return errors.New("--no-save is for a new session: --continue and --resume go on in a saved one.")
	case strings.ContainsAny(s.name, "\r\n"):
		return errors.New("--name is one line.")
	}
	if s.schema != "" {
		// Kyro answers these itself, so there is no answer to check.
		if args, ok := strings.CutPrefix(f.prompt, "/goal"); ok && (args == "" || args[0] == ' ') {
			if word, own := agent.GoalWord(args); own && word != "resume" || strings.TrimSpace(args) == "" {
				return fmt.Errorf("--schema is for the model's answer, and Kyro answers %s itself.", strings.TrimSpace(f.prompt))
			}
		}
	}
	return nil
}

// load reads the files the options name (from the folder the run is in) and
// checks the rules, before a model is connected: a mistake shows at once.
func (s *scripted) load(host string) (err error) {
	if len(s.given) == 0 {
		return nil
	}
	if host != "" {
		h, err := tools.ParseHost(host, "")
		if err != nil {
			return err
		}
		host = h.Target
	}
	for _, l := range []struct {
		name  string
		rules ruleList
	}{{"allow", s.allow}, {"deny", s.deny}} {
		for i, r := range l.rules {
			if l.rules[i], err = permission.CheckRule(r, l.name == "allow", host, agent.ToolNames(), agent.ToolNamed); err != nil {
				return fmt.Errorf("--%s %q: %v.", l.name, r, err)
			}
		}
	}
	if s.instructions != "" {
		if s.text, err = instructionText(s.instructions); err != nil {
			return fmt.Errorf("--instructions: %v.", err)
		}
	}
	if s.mcp != "" {
		if s.servers, err = readServers(s.mcp); err != nil {
			return fmt.Errorf("--mcp %s: %v.", s.mcp, err)
		}
	}
	if s.schema != "" {
		b, err := os.ReadFile(s.schema)
		if err != nil {
			return fmt.Errorf("--schema %s: %v.", s.schema, fileProblem(err))
		}
		if s.answer, err = agent.ParseAnswerSchema(b); err != nil {
			return fmt.Errorf("--schema %s: %v.", s.schema, err)
		}
	}
	return nil
}

// fileProblem is why a file cannot be read, without the path the line
// already has and the full stop Windows ends it with.
func fileProblem(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return errors.New(strings.TrimSuffix(err.Error(), "."))
}

// instructionText is what --instructions gives: the text of the file it
// names, else its own words. One word written as a path (rules.md, a/b) that
// is no file is a mistake, not something to tell the model.
func instructionText(v string) (string, error) {
	fi, err := os.Stat(v)
	switch {
	case err != nil && !strings.ContainsAny(v, " \t\r\n") && strings.ContainsAny(v, `./\`):
		return "", fmt.Errorf("there is no file %s", v)
	case err == nil && fi.IsDir():
		return "", fmt.Errorf("%s is a folder", v)
	case err == nil:
		b, err := os.ReadFile(v)
		if err != nil {
			return "", fmt.Errorf("%s: %v", v, fileProblem(err))
		}
		b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
		if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			return "", fmt.Errorf("%s is not a text file", v)
		}
		file := v
		if v = strings.TrimSpace(string(b)); v == "" {
			return "", fmt.Errorf("%s is empty", file)
		}
	}
	if len(v) > maxInstructions {
		return "", fmt.Errorf("they are %d KB long, and the model reads them with every message: %d KB is the most", len(v)>>10, maxInstructions>>10)
	}
	return v, nil
}

// readServers reads the MCP servers of a file: mcp_servers as in
// settings.json, or mcpServers as other tools write it.
func readServers(path string) (map[string]config.MCPServer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fileProblem(err)
	}
	var file struct {
		Servers map[string]config.MCPServer `json:"mcp_servers"`
		Others  map[string]config.MCPServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &file); err != nil {
		// Never the text around the fault: the file may hold keys.
		return nil, errors.New(`it cannot be read as {"mcp_servers": {"<name>": {"command": ..., "args": [...]}}}`)
	}
	if len(file.Servers) == 0 {
		file.Servers = file.Others
	}
	if len(file.Servers) == 0 {
		return nil, errors.New("it names no server under mcp_servers")
	}
	for name, c := range file.Servers {
		if strings.TrimSpace(name) == "" || c.Command == "" && c.URL == "" {
			return nil, fmt.Errorf("the server %q has neither a command nor a url", name)
		}
	}
	return file.Servers, nil
}

// clash refuses a server of --mcp named as one the settings already start:
// which of the two runs would be a guess.
func (s *scripted) clash(own map[string]config.MCPServer) error {
	for name := range s.servers {
		if c, ok := own[name]; ok && c.IsEnabled() {
			return fmt.Errorf("--mcp %s: your settings already have an MCP server named %q: give this one another name.", s.mcp, name)
		}
	}
	return nil
}

// system is what the options add at the end of the system prompt.
func (s *scripted) system() string {
	out := ""
	if s.text != "" {
		out += "\n\n# Instructions for this run\n\n" + s.text
	}
	if s.answer != nil {
		out += s.answer.Prompt()
	}
	return out
}

// answer is the checked answer of a run with --schema: the JSON, and what
// in it does not fit.
type answer struct {
	json  json.RawMessage
	wrong []string
}

// takeAnswer checks the last message of a run against its schema (none:
// nothing to do), and sends one that does not fit back once with what is
// wrong. Only a run that ended well has an answer to check: end is how it
// ends (see runEnd), said the last words it printed.
func takeAnswer(ctx context.Context, a *agent.Agent, s *agent.AnswerSchema, t *task, said func() string, end func() error) (ans answer) {
	for try := 0; s != nil && t.err == nil && answered(end()); try++ {
		reply := said()
		if reply != "" { // else this run gave none, and the one before it (-c) is not its answer
			reply = lastReply(a, reply)
		}
		ans.json, ans.wrong = s.Check(reply)
		if len(ans.wrong) == 0 || try > 0 || ctx.Err() != nil {
			break
		}
		wrong := strings.Join(ans.wrong, "; ")
		a.Notice("The answer does not fit the schema, so Kyro asks for it once more: "+wrong, "info")
		t.err = a.Run(ctx, "[Kyro] Your last message does not fit the JSON Schema of this run: "+wrong+
			". Send the answer again, all of it, with this put right: one JSON value that fits the schema and nothing else, no words around it and no code fence.")
	}
	return ans
}

// answered reports an end with an answer: checks that fail (2) have one.
func answered(end error) bool {
	var ec *exitCode
	return end == nil || errors.As(end, &ec) && ec.code == 2
}

// end is how the run ends with this answer: code 8 when it does not fit,
// which a script needs to know before that the checks fail.
func (r answer) end(end error) error {
	if len(r.wrong) == 0 || !answered(end) {
		return end
	}
	return &exitCode{code: 8, reported: true}
}

// into adds the answer to a JSON result.
func (r answer) into(out map[string]any) {
	switch {
	case len(r.wrong) > 0:
		out["schema_errors"] = r.wrong
	case r.json != nil:
		out["answer"] = r.json
	}
}

// lastReply is the last answer as the session has it, clean of reasoning
// marks: what the last turn delivers (Answer), else its last reply;
// streamed is what the run printed, for one that has none.
func lastReply(a *agent.Agent, streamed string) string {
	if s := a.Answer(); s != "" {
		return s
	}
	msgs := a.Messages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if s, ok := msgs[i].Content.(string); ok && msgs[i].Role == "assistant" && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return streamed
}
