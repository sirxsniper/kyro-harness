package tool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// desktopHomes makes a fake Kyro Code home and an empty Kyro Desktop home,
// and runs as Kyro Desktop.
func desktopHomes(t *testing.T) (code, desk string) {
	t.Helper()
	code, desk = t.TempDir(), t.TempDir()
	// Kyro Code is on this computer: its first start wrote settings.json
	// (Kyro Desktop shares with a Kyro Code home only then).
	if err := os.WriteFile(filepath.Join(code, "settings.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KYRO_HOME", code)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	product.Set(product.KyroDesktop)
	t.Cleanup(func() { product.Set(product.KyroCode) })
	return code, desk
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// treeSum is every file under dir with its content's hash and mode.
func treeSum(t *testing.T, dir string) string {
	var lines []string
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		fi, _ := e.Info()
		if e.IsDir() {
			lines = append(lines, "d "+rel)
			return nil
		}
		b, _ := os.ReadFile(p)
		h := sha256.Sum256(b)
		lines = append(lines, rel+" "+hex.EncodeToString(h[:])+" "+fi.ModTime().String())
		return nil
	})
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func TestImportReadsKyroCodeAndNeverChangesIt(t *testing.T) {
	code, desk := desktopHomes(t)
	write(t, filepath.Join(code, "settings.json"), `{
  "providers": [
    {"name": "spark", "kind": "openai", "base_url": "http://10.0.0.20:9000/v1", "key_name": "spark-key"},
    {"name": "kyro", "kind": "openai", "base_url": "https://kyro.example/v1", "preset": "kyro"}
  ],
  "model": {"provider": "spark", "model": "flash"},
  "mode": "auto",
  "effort": "high",
  "screen": "classic",
  "permissions": {"allow": ["Bash(go test:*)"]},
  "mcp_servers": {"files": {"command": "files-mcp"}},
  "exa_key_name": "exa",
  "searxng_url": "http://10.0.0.30:8888"
}`)
	write(t, filepath.Join(code, "keys.json"), `{"spark-key": "sk-spark-123", "exa": "exa-456"}`)
	write(t, filepath.Join(code, "KYRO.md"), "<!-- hint -->\nAlways answer in British English.\n")
	write(t, filepath.Join(code, "skills", "deploy", "SKILL.md"), "---\nname: deploy\n---\nDeploy it.\n")
	write(t, filepath.Join(code, "commands", "review.md"), "Review the diff.\n")
	write(t, filepath.Join(code, "agents", "tester.md"), "You test.\n")
	write(t, filepath.Join(code, "signin", "kyro.json"), `{"console":"https://kyro.example","access_token":"a","refresh_token":"r","name":"Dana"}`)
	before := treeSum(t, code)

	off, err := Offer(false)
	if err != nil {
		t.Fatal(err)
	}
	if !off.Available || off.From != code || len(off.Servers) != 2 || !off.Servers[0].HasKey || off.Servers[1].HasKey ||
		!off.Servers[1].SignedIn || off.Servers[1].Account != "Dana" || !off.Instructions || off.Skills != 1 || off.Commands != 1 ||
		off.Agents != 1 || off.MCPServers != 1 || !off.ExaKey || !off.Settings {
		t.Fatalf("offer = %+v", off)
	}
	if declined, _ := Offer(true); declined.Available || !declined.Declined || len(declined.Servers) != 2 {
		t.Fatalf("a declined offer = %+v", declined)
	}

	res, err := Import(ImportChoice{Servers: []string{"spark", "kyro"}, Instructions: true, Skills: true, Commands: true, Agents: true,
		MCPServers: true, ExaKey: true, Settings: true})
	if err != nil {
		t.Fatal(err)
	}
	if after := treeSum(t, code); after != before {
		t.Fatalf("Kyro Code's folder changed:\nbefore\n%s\nafter\n%s", before, after)
	}
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if config.Dir() != desk || len(s.Providers) != 2 || s.Model.Provider != "spark" || s.Mode != "auto" || s.Effort != "high" ||
		s.Screen != "" || len(s.MCPServers) != 1 || s.ExaKeyName != "exa" || len(s.Permissions.Allow) != 1 || s.SearxngURL != "http://10.0.0.30:8888" {
		t.Fatalf("Kyro Desktop's settings = %+v (home %s)", s, config.Dir())
	}
	if got := config.GetKey("spark-key", ""); got != "sk-spark-123" {
		t.Fatalf("the server's key = %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(desk, "KYRO.md")); !strings.Contains(string(b), "British English") {
		t.Fatalf("instructions = %q", b)
	}
	for _, f := range []string{"skills/deploy/SKILL.md", "commands/review.md", "agents/tester.md"} {
		if _, err := os.Stat(filepath.Join(desk, f)); err != nil {
			t.Errorf("%s was not copied", f)
		}
	}
	if _, err := os.Stat(filepath.Join(desk, "signin", "kyro.json")); err == nil {
		t.Fatal("a sign-in was copied: it would sign Kyro Code out")
	}
	joined := strings.Join(res.Problems, "\n")
	if !strings.Contains(joined, "kyro: sign in to it again") {
		t.Fatalf("problems = %q", res.Problems)
	}
	// one file is "1 file", never "1 files"
	if copied := strings.Join(res.Copied, "\n"); !strings.Contains(copied, "Skills (1 file).") || !strings.Contains(copied, "Your commands (1 file).") || strings.Contains(copied, "1 files") {
		t.Fatalf("copied = %q", res.Copied)
	}
	// Again: everything is there already, nothing is replaced.
	res2, _ := Import(ImportChoice{Servers: []string{"spark"}, Skills: true})
	if len(res2.Problems) == 0 || !strings.Contains(strings.Join(res2.Problems, "\n"), "Skills: 1 file Kyro Desktop has already was kept.") {
		t.Fatalf("a second import = %+v", res2)
	}
	if after := treeSum(t, code); after != before {
		t.Fatal("Kyro Code's folder changed on the second import")
	}
}

func TestNoKyroCodeNoOffer(t *testing.T) {
	_, _ = desktopHomes(t)
	t.Setenv("KYRO_HOME", filepath.Join(t.TempDir(), "none"))
	off, err := Offer(false)
	if err != nil || off.Available || off.From != "" {
		t.Fatalf("offer = %+v, %v", off, err)
	}
	if _, err := Import(ImportChoice{Skills: true}); err == nil {
		t.Fatal("an import without Kyro Code worked")
	}
}

// writeLog makes a saved conversation with the engine's own log, named
// as one started at name.
func writeLog(t *testing.T, folder, name string, msgs ...string) string {
	t.Helper()
	dir := config.Path("sessions", config.ProjectSlug(folder))
	l, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		l.Message(provider.Message{Role: role, Content: m})
	}
	l.Close()
	p := filepath.Join(dir, name+".jsonl")
	if err := os.Rename(l.Path, p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConversationsSearchAndRename(t *testing.T) {
	_, _ = desktopHomes(t)
	folder := t.TempDir()
	a := writeLog(t, folder, "2026-12-20T10-00-00", "fix the login page", "done, the form posts now")
	b := writeLog(t, folder, "2026-12-21T10-00-00", "add dark mode", "dark mode is on")
	empty := writeLog(t, folder, "2026-12-22T10-00-00")
	var got []Conversation
	res, err := Do(Request{Op: "conversations", Files: []string{a, b, empty, filepath.Join(os.TempDir(), "elsewhere.jsonl")}})
	if err != nil {
		t.Fatal(err)
	}
	got = res.([]Conversation)
	if len(got) != 3 || !got[0].OK || got[0].Title != "fix the login page" || got[0].Turns != 1 || got[2].OK || got[0].Size == 0 {
		t.Fatalf("conversations = %+v", got)
	}
	found, err := Search(folder, "DARK mode")
	if err != nil || len(found) != 1 || found[0].Path != b || !strings.Contains(found[0].Match, "dark mode") {
		t.Fatalf("search = %+v, %v", found, err)
	}
	if _, err := Do(Request{Op: "rename", Path: a, Title: "Login fix"}); err != nil {
		t.Fatal(err)
	}
	if info, _ := session.Read(a); info.Title != "Login fix" || !info.Named {
		t.Fatalf("renamed = %+v", info)
	}
	if _, err := Do(Request{Op: "rename", Path: filepath.Join(t.TempDir(), "x.jsonl"), Title: "no"}); err == nil {
		t.Fatal("a file outside the sessions folder was renamed")
	}
	var out bytes.Buffer
	if err := Serve(strings.NewReader(`{"op":"search","folder":`+strconvQuote(folder)+`,"query":"login"}`), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"result":[`) || !strings.Contains(out.String(), "Login fix") {
		t.Fatalf("served %s", out.String())
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
