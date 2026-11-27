package agent

import (
	"context"
	"encoding/json"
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
