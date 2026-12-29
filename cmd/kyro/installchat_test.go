package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// A link the user pastes in the chat, through the whole start (main.go's
// wiring: the import engine as the skill tool's installer, the skills
// loaded again after it, their fingerprint), in rpc mode: the model calls
// the skill tool's install, the question with what it adds comes as an
// ask event, the answer installs it; the next turn loads it, the start of
// the prompt stays the same bytes until rpc's new, whose list holds it.
// The GitHub link is fetched by git from a repository here (insteadOf in
// the test's own git settings); nothing reaches the network.
func TestInstallFromChatThroughTheStart(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	const link = "https://github.com/anthropics/skills/tree/main/skills/pdf"
	type req struct{ start, system, last, role string }
	var mu sync.Mutex
	var reqs []req
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data": [{"id": "m", "context_length": 65536}]}`)
			return
		}
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    json.RawMessage    `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		n := len(body.Messages)
		if n == 0 {
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		sys := session.FlatText(body.Messages[0].Content)
		sum := sha256.Sum256([]byte(sys + "\x00" + string(body.Tools)))
		last := body.Messages[n-1]
		rq := req{hex.EncodeToString(sum[:]), sys, session.FlatText(last.Content), last.Role}
		mu.Lock()
		reqs = append(reqs, rq)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		call := func(id, name string, args map[string]any) {
			a, _ := json.Marshal(args)
			b, _ := json.Marshal(string(a))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":%q,\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%s}}]}}]}\n\n", id, name, b)
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
		}
		typed := rq.last
		if i := strings.Index(typed, "<system-reminder>"); i >= 0 {
			typed = typed[:i]
		}
		switch {
		case rq.role == "user" && strings.Contains(typed, "add this skill"):
			call("c1", "skill", map[string]any{"install": link})
		case rq.role == "user" && strings.Contains(typed, "fill the form"):
			call("c2", "skill", map[string]any{"name": "pdf"})
		default:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done. Not verified: nothing to check.\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	// The repository the link names, here.
	repo := t.TempDir()
	src := filepath.Join("..", "..", "internal", "ext", "testdata", "anthropic", "pdf")
	filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, _ := os.ReadFile(p)
		writeTestFile(t, filepath.Join(repo, "skills", "pdf", rel), string(b))
		return nil
	})
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "-m", "skills"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	writeTestFile(t, global, "[url \""+filepath.ToSlash(repo)+"\"]\n\tinsteadOf = https://github.com/anthropics/skills.git\n[protocol \"file\"]\n\tallow = always\n[uploadpack]\n\tallowFilter = true\n\tallowAnySHA1InWant = true\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	home, project, fake := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("USERPROFILE", fake)
	t.Setenv("HOME", fake)
	writeTestFile(t, filepath.Join(home, "settings.json"), `{"providers": [{"name": "fake", "base_url": "`+srv.URL+`/v1"}], "model": {"provider": "fake", "model": "m"}}`)
	t.Chdir(project)
	inR, inW, _ := os.Pipe()
	outR, outW, _ := os.Pipe()
	oldArgs, oldIn, oldOut := os.Args, os.Stdin, os.Stdout
	os.Args, os.Stdin, os.Stdout = []string{"kyro", "--rpc", "--trust"}, inR, outW
	defer func() { os.Args, os.Stdin, os.Stdout = oldArgs, oldIn, oldOut }()
	ended := make(chan error, 1)
	go func() { ended <- run(); outW.Close() }()
	events := make(chan map[string]any, 100)
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e map[string]any
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				events <- e
			}
		}
		close(events)
	}()
	send := func(cmd map[string]any) {
		b, _ := json.Marshal(cmd)
		fmt.Fprintln(inW, string(b))
	}
	// wait waits for an event of kind, answering each ask with answer.
	var asked []map[string]any
	wait := func(kind string, answer string) map[string]any {
		t.Helper()
		deadline := time.After(60 * time.Second)
		for {
			select {
			case e, ok := <-events:
				if !ok {
					t.Fatalf("ended before %s", kind)
				}
				if e["type"] == "ask" && kind != "ask" {
					asked = append(asked, e)
					send(map[string]any{"type": "answer", "id": e["id"], "text": answer})
					continue
				}
				if e["type"] == kind {
					return e
				}
			case <-deadline:
				t.Fatalf("no %s", kind)
			}
		}
	}
	since := func(n int) []req {
		mu.Lock()
		defer mu.Unlock()
		return append([]req(nil), reqs[n:]...)
	}
	wait("ready", "")
	send(map[string]any{"type": "prompt", "text": "Please add this skill " + link})
	wait("done", "Install")
	if len(asked) != 1 {
		t.Fatalf("asked %d times", len(asked))
	}
	show, _ := asked[0]["show"].(string)
	if asked[0]["header"] != "Install" || !strings.Contains(show, `Install "pdf" from github.com/anthropics/skills`) || !strings.Contains(show, "It adds instructions only") {
		t.Fatalf("the question: %v", asked[0])
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "pdf", "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatalf("not installed: %v", err)
	}
	all := since(0)
	start := all[0].start
	var told string
	for _, r := range all {
		if r.role == "tool" {
			told = r.last
		}
	}
	if !strings.Contains(told, "Installed pdf (from github.com/anthropics/skills") {
		t.Fatalf("the model was told %q", told)
	}
	mark := len(all)
	send(map[string]any{"type": "prompt", "text": "Now fill the form in invoice.pdf"})
	wait("done", "")
	loaded := false
	for _, r := range since(mark) {
		if r.start != start {
			t.Fatal("the start of the prompt changed within the conversation")
		}
		loaded = loaded || r.role == "tool" && strings.Contains(r.last, `Skill "pdf"`)
	}
	if !loaded {
		t.Fatal("not loaded the next turn")
	}
	send(map[string]any{"type": "new"})
	wait("new_session", "")
	mark = len(since(0))
	send(map[string]any{"type": "prompt", "text": "hello"})
	wait("done", "")
	next := since(mark)[0]
	if next.start == start || !strings.Contains(next.system, "\n- pdf: Use this skill whenever") {
		t.Fatal("the new conversation does not list pdf")
	}
	inW.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("rpc did not end")
	}
}
