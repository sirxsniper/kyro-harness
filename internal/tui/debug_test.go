package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// debugModel is a full window with a conversation and settings that hold
// keys in every place one can hide.
func debugModel(t *testing.T) (*model, map[string]string) {
	t.Setenv("KYRO_HOME", t.TempDir())
	inColour(t)
	m := fullModel(t, 100, 30)
	m.o.Version = "0.1.55"
	m.o.Settings = &config.Settings{
		Theme:     "kyro",
		Providers: []config.Provider{{Name: "spark", Kind: "openai", BaseURL: "https://sam:Pa55word!x@models.example.test/v1?key=qwertyuiop123", KeyEnv: "SPARK_KEY"}},
		MCPServers: map[string]config.MCPServer{"github": {
			Command: "github-mcp", Args: []string{"--api-key", "argsecret-1234", "--verbose", "--log", "x.log"}, Env: map[string]string{"GH_HOST_TOKEN": "plainvalue-9f8e7d"},
			Headers: map[string]string{"Authorization": "Bearer hdr-0a1b2c3d4e5f"},
		}},
		StatusCommand: "deploy --token=tk-77665544332211",
		Hooks:         config.Hooks{Stop: []config.Hook{{Command: "notify --auth 'hk-99887766'"}}},
	}
	typed, _ := m.a.KeepSecrets("the password is Hunter2!go")
	m.a.LoadMessages([]provider.Message{
		{Role: "user", Content: typed},
		{Role: "assistant", Content: "The file says OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwxyz0123 and the login is Hunter2!go."},
		{Role: "tool", Content: "header Bearer hdr-0a1b2c3d4e5f, spark key envkey-55aa66bb"},
	})
	env := map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "iTerm.app", "SPARK_KEY": "envkey-55aa66bb", "HOME": "/home/sam"}
	return m, env
}

// The secrets debugModel holds, none of which may reach a file.
var debugSecrets = []string{"Pa55word!x", "qwertyuiop123", "plainvalue-9f8e7d", "hdr-0a1b2c3d4e5f", "tk-77665544332211", "Hunter2!go", "sk-proj-abcdefghijklmnopqrstuvwxyz0123", "envkey-55aa66bb", "argsecret-1234", "hk-99887766"}

// /debug saves the last frame exactly, escape codes and all, the window,
// theme, colours, version, system and terminal, the conversation and the
// settings, in a new folder under Kyro's home, and never a key.
func TestDebugSavesTheFrameAndNoKeys(t *testing.T) {
	m, env := debugModel(t)
	m.View()
	frame := m.lastFrame
	if !strings.Contains(frame, "\x1b[") {
		t.Fatal("the frame should carry escape codes")
	}
	dir, err := m.saveDebug(time.Date(2026, 12, 4, 15, 30, 12, 0, time.Local), func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(dir) != config.Path("debug") || filepath.Base(dir) != "2026-12-04-153012" {
		t.Fatalf("saved in %s", dir)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("frame.ans"); got != frame {
		t.Fatalf("frame.ans is not the frame drawn:\n%q\nwant\n%q", got, frame)
	}
	if got := read("frame.txt"); got != ansi.Strip(frame) {
		t.Fatal("frame.txt is not the frame without its colours")
	}
	var info debugInfo
	if err := json.Unmarshal([]byte(read("info.json")), &info); err != nil {
		t.Fatal(err)
	}
	if info.Width != 100 || info.Height != 30 || info.Version != "0.1.55" || info.OS != runtime.GOOS || info.Theme != activeTheme || info.Screen != "full" || info.Profile == "" || info.Background == "" {
		t.Fatalf("info: %+v", info)
	}
	if info.Terminal["TERM"] != "xterm-256color" || info.Terminal["COLORTERM"] != "truecolor" || info.Terminal["TERM_PROGRAM"] != "iTerm.app" {
		t.Fatalf("terminal: %v", info.Terminal)
	}
	if _, ok := info.Terminal["HOME"]; ok {
		t.Fatal("only the terminal's variables are saved")
	}
	convo := read("conversation.json")
	var msgs []provider.Message
	if err := json.Unmarshal([]byte(convo), &msgs); err != nil || len(msgs) != 3 {
		t.Fatalf("conversation: %v, %d messages", err, len(msgs))
	}
	if !strings.Contains(convo, "$KYRO_SECRET_1") || !strings.Contains(convo, "[hidden]") {
		t.Fatalf("the secrets should stand as their names or [hidden]:\n%s", convo)
	}
	settings := read("settings.json")
	for _, want := range []string{`"name": "spark"`, "models.example.test/v1", `"key_env": "SPARK_KEY"`, `"GH_HOST_TOKEN": "[hidden]"`, `"Authorization": "[hidden]"`, `"command": "github-mcp"`, `"--verbose"`, `"x.log"`, `"notify --auth [hidden]"`} {
		if !strings.Contains(settings, want) {
			t.Errorf("settings.json leaves out %s:\n%s", want, settings)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 5 {
		t.Fatalf("%d files saved", len(entries))
	}
	for _, e := range entries {
		b := read(e.Name())
		for _, s := range debugSecrets {
			if strings.Contains(b, s) {
				t.Errorf("%s holds %q:\n%s", e.Name(), s, b)
			}
		}
	}
	if left, _ := os.ReadDir(m.o.Root); len(left) != 0 {
		t.Fatalf("the project got files: %v", left)
	}
}

// A secret that reaches the screen is hidden in the frame too, where its
// colours split it as well as where they do not.
func TestDebugHidesSecretsInTheFrame(t *testing.T) {
	m, env := debugModel(t)
	m.lastFrame = "\x1b[1mkey ghp_abcdefghijklmnopqrstuvwxyz0123456789\x1b[0m\nplain row\n\x1b[2mghp_abcdefghij\x1b[0mklmnopqrstuvwxyz0123456789 end"
	dir, err := m.saveDebug(time.Now(), func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "frame.ans"))
	got := string(b)
	if strings.Contains(ansi.Strip(got), "ghp_") || strings.Contains(got, "klmnopqrstuvwxyz") {
		t.Fatalf("the frame holds the token: %q", got)
	}
	if !strings.HasPrefix(got, "\x1b[1mkey [hidden]") || !strings.Contains(got, "\nplain row\n") {
		t.Fatalf("the rows around the token: %q", got)
	}
}

// /debug says where it saved, and a second report in the same second gets
// a folder of its own.
func TestDebugCommandSaysWhere(t *testing.T) {
	m, _ := debugModel(t)
	m.View()
	m.slash("/debug")
	m.slash("/debug")
	out := strings.Join(printedText(m), "\n")
	entries, _ := os.ReadDir(config.Path("debug"))
	if len(entries) != 2 {
		t.Fatalf("%d folders for two reports", len(entries))
	}
	for _, e := range entries {
		if !strings.Contains(strings.Join(strings.Fields(out), ""), filepath.Join(config.Path("debug"), e.Name())) {
			t.Errorf("the notice does not name %s:\n%s", e.Name(), out)
		}
	}
	if !strings.Contains(out, "Saved for a bug report in") {
		t.Fatalf("no notice:\n%s", out)
	}
}

// readDebug saves a report of m and reads one of its files.
func readDebug(t *testing.T, m *model, env map[string]string) func(string) string {
	t.Helper()
	dir, err := m.saveDebug(time.Now(), func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	return func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

// A key too long for its row goes on over the rows below, where nothing
// says it is a key: every row of it is hidden, in both frames.
func TestDebugHidesAKeyThatWrapsAcrossRows(t *testing.T) {
	m, env := debugModel(t)
	key := "sk-proj-" + strings.Repeat("Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7", 6)
	m.say("The file says "+key+" is the key.", "info")
	m.View()
	if strings.Contains(ansi.Strip(m.lastFrame), key) {
		t.Fatal("the key should wrap across rows")
	}
	read := readDebug(t, m, env)
	for _, name := range []string{"frame.ans", "frame.txt"} {
		got := ansi.Strip(read(name))
		for i := 8; i+8 <= len(key); i++ {
			if strings.Contains(got, key[i:i+8]) {
				t.Fatalf("%s holds part of the key, %q:\n%s", name, key[i:i+8], got)
			}
		}
		if !strings.Contains(got, "The file says") || !strings.Contains(got, "is the key.") {
			t.Fatalf("%s lost the text around the key:\n%s", name, got)
		}
	}

	// A token whose first row holds too little of it to be one, its
	// colours kept, and a word after a token that ends a row kept; a piece
	// of the conversation's key beside a border on the right.
	m.lastFrame = "\x1b[1m  the token ghp_ZYXWVUTSRQ\x1b[0m  \n\x1b[2m  PONMLKJIHGFEDCBA9876543210zyx \x1b[0mend   \n" +
		"  ghp_ZYXWVUTSRQPONMLKJIHGFEDCBA9876543210\n  plain row\n" +
		"  in a column abcdefghijklmnopq   │ side\n  side by side   │ rstuvwxyz0123 more"
	got := readDebug(t, m, env)("frame.ans")
	want := "\x1b[1m  the token [hidden]\x1b[0m  \n\x1b[2m  [hidden] \x1b[0mend   \n" +
		"  [hidden]\n  plain row\n" +
		"  in a column [hidden]   │ side\n  side by side   │ [hidden] more"
	if got != want {
		t.Fatalf("the frame:\n%q\nwant\n%q", got, want)
	}
}

// An MCP server's address is saved as its scheme and host: some carry
// their key in the path. The address and its key are hidden in the frame
// and the conversation too.
func TestDebugHidesTheMCPAddressPath(t *testing.T) {
	m, env := debugModel(t)
	const path = "NGQ1ZjM5YTItMmI0Ny00YzVhLWE3NDQtNWQ3OGFhNzA1ODky"
	addr := "https://mcp.zapier.com/api/mcp/s/" + path + "/mcp"
	m.o.Settings.MCPServers["zapier"] = config.MCPServer{URL: addr}
	m.o.Settings.MCPServers["local"] = config.MCPServer{URL: "http://127.0.0.1:8931"}
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "connect to " + addr + " please, the key is " + path}})
	m.lastFrame = "  zapier " + addr + "\n  key " + path
	read := readDebug(t, m, env)
	settings := read("settings.json")
	if !strings.Contains(settings, `"url": "https://mcp.zapier.com/[hidden]"`) || !strings.Contains(settings, `"url": "http://127.0.0.1:8931"`) {
		t.Fatalf("the addresses in settings.json:\n%s", settings)
	}
	for _, name := range []string{"settings.json", "conversation.json", "frame.ans", "frame.txt"} {
		if got := read(name); strings.Contains(got, path) || strings.Contains(got, "/api/mcp/s/") {
			t.Errorf("%s holds the address's key:\n%s", name, got)
		}
	}
}

// Ordinary values of an MCP server's environment and headers, such as
// LOG_LEVEL=debug, are hidden in settings.json only: the frame and the
// conversation keep those words.
func TestDebugKeepsOrdinaryWordsOfMCPSettings(t *testing.T) {
	m, env := debugModel(t)
	m.o.Settings.MCPServers["files"] = config.MCPServer{
		Command: "files-mcp", Env: map[string]string{"LOG_LEVEL": "debug", "READ_ONLY": "true", "NODE_ENV": "production", "FILES_TOKEN": "short-tok"},
		Headers: map[string]string{"Content-Type": "application/json", "X-Session": "a1b2c3d4e5f6g7h8"},
	}
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "/debug with replace_all: true in production, application/json, session a1b2c3d4e5f6g7h8, short-tok"}})
	frame := "\x1b[1m> /debug\x1b[0m\nreplace_all: true, production, application/json"
	m.lastFrame = frame
	read := readDebug(t, m, env)
	if got := read("frame.ans"); got != frame {
		t.Fatalf("frame.ans is not the frame drawn:\n%q\nwant\n%q", got, frame)
	}
	convo := read("conversation.json")
	if !strings.Contains(convo, "/debug with replace_all: true in production, application/json") {
		t.Fatalf("the conversation lost its words:\n%s", convo)
	}
	if strings.Contains(convo, "a1b2c3d4e5f6g7h8") || strings.Contains(convo, "short-tok") {
		t.Fatalf("the conversation holds a value that names or looks like a key:\n%s", convo)
	}
	settings := read("settings.json")
	for _, want := range []string{`"LOG_LEVEL": "[hidden]"`, `"READ_ONLY": "[hidden]"`, `"Content-Type": "[hidden]"`} {
		if !strings.Contains(settings, want) {
			t.Errorf("settings.json leaves out %s:\n%s", want, settings)
		}
	}
}
