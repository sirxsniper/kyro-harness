package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// A password typed into the chat never reaches the model: it sees the
// name, a command that names it gets the value, and what the command prints
// shows the name again.
func TestATypedPasswordNeverReachesTheModel(t *testing.T) {
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		{toolDelta("c1", "run_shell_command", `{"command":"printf 'login ok: %s' \"$KYRO_SECRET_1\""}`), `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`},
	}, &bodies)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "server 10.0.0.5 user root password: Hunter2!x, set up my key"); err != nil {
		t.Fatal(err)
	}
	if len(bodies) < 2 {
		t.Fatalf("want the tool call and its result, got %d calls", len(bodies))
	}
	for i, b := range bodies {
		if txt := messagesText(b); strings.Contains(txt, "Hunter2") {
			t.Fatalf("call %d sent the password:\n%s", i, txt)
		}
	}
	first := messagesText(bodies[0])
	if !strings.Contains(first, "password: $KYRO_SECRET_1") || !strings.Contains(first, "Kyro took 1 secret") || !strings.Contains(first, "KYRO_ASKPASS=KYRO_SECRET_1") {
		t.Fatalf("the model must see the name and how to use it:\n%s", first)
	}
	// Asked to remember it, the model says it is kept for this session
	// only (the RC live run's model said "Remembered").
	if !strings.Contains(first, "memory never keeps it: if the user asked you to remember it, tell them it is kept for this session only.") {
		t.Fatalf("the model must hear that memory never keeps it:\n%s", first)
	}
	if !strings.Contains(messagesText(bodies[1]), "login ok: $KYRO_SECRET_1") {
		t.Fatalf("the command must get the value and its output show the name:\n%s", messagesText(bodies[1]))
	}
	b, _ := json.Marshal(a.Messages())
	if strings.Contains(string(b), "Hunter2") {
		t.Fatal("the conversation kept the password")
	}
	// Told once: a later message naming it gets no second note.
	a.Run(context.Background(), "again with $KYRO_SECRET_1")
	if strings.Count(messagesText(bodies[len(bodies)-1]), "Kyro took 1 secret") != 1 {
		t.Fatal("the note must be given once")
	}
}

// A file holding the typed password reads as its name; what the model
// writes back gets the password itself, never the name.
func TestAFileKeepsThePasswordTheModelSawAsItsName(t *testing.T) {
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		{toolDelta("c1", "read_file", `{"file_path":"config.yml"}`), `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`},
		{toolDelta("c2", "write_file", `{"file_path":"config.yml","content":"db_password: $KYRO_SECRET_1\nhost: db2\n"}`), `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`},
	}, &bodies)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "config.yml"), []byte("db_password: Hunter2!x\nhost: db1\n"), 0o644)
	if err := a.Run(context.Background(), "the db password is Hunter2!x; point config.yml at db2"); err != nil {
		t.Fatal(err)
	}
	for i, b := range bodies {
		if strings.Contains(messagesText(b), "Hunter2") {
			t.Fatalf("call %d sent the password:\n%s", i, messagesText(b))
		}
	}
	if !strings.Contains(messagesText(bodies[1]), "db_password: $KYRO_SECRET_1") {
		t.Fatalf("the file must read with the name:\n%s", messagesText(bodies[1]))
	}
	if b, _ := os.ReadFile(filepath.Join(root, "config.yml")); string(b) != "db_password: Hunter2!x\nhost: db2\n" {
		t.Fatalf("the file must keep the password: %q", b)
	}
}
