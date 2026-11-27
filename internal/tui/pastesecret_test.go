package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// longSecret is a token too long to go in as text: pasted, it is a token in
// the box.
var longSecret = "eyJhbGciOiJSUzI1NiJ9." + strings.Repeat("aB3dE5fG7h", 110)

// sendPastedSecret types "my token is ", pastes the long token and sends
// the message.
func sendPastedSecret(t *testing.T, m *model, typed string) tea.Cmd {
	t.Helper()
	typeIn(m, typed)
	m.Update(pasted(longSecret))
	if v := m.ta.Value(); !strings.HasPrefix(v, typed+"[pasted text 1 · 1 line · ") {
		t.Fatalf("the box holds %q", v)
	}
	_, cmd := m.Update(press1(tea.KeyEnter))
	return cmd
}

// saidKept reports whether a line says the token was kept out of the chat.
func saidKept(m *model) bool {
	return strings.Contains(printed(m), "1 secret kept out of the chat as $KYRO_SECRET_1")
}

// A token whose name is typed and whose value is pasted is kept out of the
// history, the message and the screen's band, and a line says so; the paste
// stays one chip in the band.
func TestPastedSecretValueIsKept(t *testing.T) {
	m := memoryModel(t)
	m.histPath = filepath.Join(t.TempDir(), "h.jsonl")
	sendPastedSecret(t, m, "my token is ")
	b, _ := os.ReadFile(m.histPath)
	if strings.Contains(string(b), "aB3dE5fG7h") || !strings.Contains(string(b), "my token is $KYRO_SECRET_1") {
		t.Fatalf("history: %.200s", b)
	}
	if got := m.sentInput.Text; got != "my token is $KYRO_SECRET_1" {
		t.Fatalf("the model got %.200q", got)
	}
	if strings.Contains(m.sentInput.Prompt, "aB3dE5fG7h") {
		t.Fatalf("the prompt holds the token: %.200q", m.sentInput.Prompt)
	}
	if !saidKept(m) {
		t.Fatalf("no line says the token was kept:\n%s", printed(m))
	}
	if strings.Contains(printed(m), "aB3dE5fG7h") {
		t.Fatal("the screen shows the token")
	}
	if line, _ := bandOf(t, m, "› my token is"); !strings.Contains(line, "› my token is ▸ pasted text · 1 line · ") || strings.Contains(line, "[pasted text") {
		t.Fatalf("the band is %q", line)
	}
}

// Sent while Kyro works, the same message reaches its inbox and the history
// with the token's name only, and a line says the token was kept.
func TestPastedSecretValueIsKeptWhileKyroWorks(t *testing.T) {
	m := pasteWorkModel(t)
	m.histPath = filepath.Join(t.TempDir(), "h.jsonl")
	sendPastedSecret(t, m, "my token is ")
	b, _ := os.ReadFile(m.histPath)
	if strings.Contains(string(b), "aB3dE5fG7h") || !strings.Contains(string(b), "my token is $KYRO_SECRET_1") {
		t.Fatalf("history: %.200s", b)
	}
	if got := m.a.TakeInbox(); got != "my token is $KYRO_SECRET_1" {
		t.Fatalf("Kyro reads %.200q", got)
	}
	if !saidKept(m) {
		t.Fatalf("no line says the token was kept:\n%s", printed(m))
	}
}

// Kept for after the turn while Kyro works, the message waits with the
// token's name only.
func TestPastedSecretValueIsKeptInTheQueue(t *testing.T) {
	m := pasteWorkModel(t)
	m.agentTurn = false // a command runs: the message waits for the turn's end
	sendPastedSecret(t, m, "my token is ")
	if len(m.queued) != 1 || strings.Contains(expandPastes(m.queued[0], m.pastes), "aB3dE5fG7h") {
		t.Fatalf("queued %.200q", m.queued)
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if got := m.sentInput.Text; got != "my token is $KYRO_SECRET_1" {
		t.Fatalf("went on as %.200q", got)
	}
}

// A work command gets the token's name in its arguments, never the token,
// and so do its turn and what the model is sent.
func TestPastedSecretValueIsKeptFromACommand(t *testing.T) {
	m, a := answeringModel(t)
	m.o.Commands = reviewCommand()
	cmd := sendPastedSecret(t, m, "/review the call with my token is ")
	if !saidKept(m) {
		t.Fatalf("no line says the token was kept:\n%s", printed(m))
	}
	cmdMsgs(t, cmd)
	turns := a.Turns()
	if len(turns) != 1 || turns[0].Text != "/review the call with my token is $KYRO_SECRET_1" {
		t.Fatalf("the command ran with %.300v", turns)
	}
	if sent, _ := json.Marshal(a.Messages()); len(a.Messages()) == 0 || strings.Contains(string(sent), "aB3dE5fG7h") {
		t.Fatalf("the model is sent %.300s", sent)
	}
	if line, _ := bandOf(t, m, "› /review"); !strings.Contains(line, "/review the call with my token is ▸ pasted text · 1 line · ") || strings.Contains(line, "[pasted text") || strings.Contains(line, "aB3dE5fG7h") {
		t.Fatalf("the command's line is %q", line)
	}
}

// A password whose name ends a paste and whose value is typed after it is
// kept too: the value's name stands where it was typed, and the paste stays
// one chip.
func TestTypedSecretAfterAPasteIsKept(t *testing.T) {
	m := memoryModel(t)
	m.histPath = filepath.Join(t.TempDir(), "h.jsonl")
	notes := strings.Repeat("step\n", 13) + "password:"
	m.Update(pasted(notes))
	typeIn(m, " Hunter2!x")
	m.Update(press1(tea.KeyEnter))
	b, _ := os.ReadFile(m.histPath)
	if strings.Contains(string(b), "Hunter2") || !strings.Contains(string(b), "$KYRO_SECRET_1") {
		t.Fatalf("history: %s", b)
	}
	if want := notes + " $KYRO_SECRET_1"; m.sentInput.Text != want {
		t.Fatalf("the model got %q, want %q", m.sentInput.Text, want)
	}
	if out := printed(m); strings.Contains(out, "Hunter2") || !strings.Contains(out, "1 password kept out of the chat as $KYRO_SECRET_1") {
		t.Fatalf("the screen:\n%s", out)
	}
	if line, _ := bandOf(t, m, "› ▸ pasted text · 14 lines · "); !regexp.MustCompile(`› ▸ pasted text · 14 lines · [\d.]+ (B|KB) \$KYRO_SECRET_1`).MatchString(line) || strings.Contains(line, "step") {
		t.Fatalf("the band is %q", line)
	}
}

// A password begun in the box and ended in a paste lies in neither alone:
// the message goes with the password's name, so no part of it reaches the
// history or the model. The box keeps it as one paste, so recalled and sent
// again it is the same message, tabs and all.
func TestSecretSplitAcrossAPasteIsKept(t *testing.T) {
	m := memoryModel(t)
	m.histPath = filepath.Join(t.TempDir(), "h.jsonl")
	typeIn(m, "password: Hun")
	rest := "ter2!xyz\nbuild:\n\tgo build ./..." + strings.Repeat("\nstep", 13)
	m.Update(pasted(rest))
	if v := m.ta.Value(); !strings.HasPrefix(v, "password: Hun[pasted text 1 · 16 lines · ") {
		t.Fatalf("the box holds %q", v)
	}
	m.Update(press1(tea.KeyEnter))
	want := "password: $KYRO_SECRET_1\nbuild:\n\tgo build ./..." + strings.Repeat("\nstep", 13)
	if m.sentInput.Text != want {
		t.Fatalf("the model got %q, want %q", m.sentInput.Text, want)
	}
	b, _ := os.ReadFile(m.histPath)
	if strings.Contains(string(b), "ter2!xyz") || strings.Contains(string(b), "Hun") || !strings.Contains(string(b), "$KYRO_SECRET_1") {
		t.Fatalf("history: %s", b)
	}
	if out := printed(m); strings.Contains(out, "ter2!xyz") || strings.Contains(out, "go build") || !strings.Contains(out, "1 password kept out of the chat as $KYRO_SECRET_1") {
		t.Fatalf("the screen:\n%s", out)
	}
	if m.pastes[1] != rest {
		t.Fatalf("the paste is now %q", m.pastes[1])
	}
	m.endRun()
	m.Update(press1(tea.KeyUp))
	if v := m.ta.Value(); !pasteTokenRe.MatchString(v) || strings.Contains(v, "go build") || strings.Contains(v, "Hun") {
		t.Fatalf("recalled as %q", v)
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != want {
		t.Fatalf("sent again as %q, want %q", m.sentInput.Text, want)
	}
}

// A paste with no secret in it, typed around with none, stays a token and
// reaches the model whole, with no line about secrets.
func TestPasteWithNoSecretIsNotKept(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "my token is ")
	m.Update(pasted(strings.Repeat("log line\n", 20)))
	m.Update(press1(tea.KeyEnter))
	if want := "my token is " + strings.Repeat("log line\n", 20); m.sentInput.Text != want {
		t.Fatalf("the model got %q", m.sentInput.Text)
	}
	if strings.Contains(printed(m), "kept out of the chat") {
		t.Fatal("a line says a secret was kept")
	}
}

// Kept for after the turn with Tab, the message waits with the token's
// name only, a line says the token was kept, and the next turn gets the
// name. A password typed in is not drawn in the band either.
func TestPastedSecretValueIsKeptOnTab(t *testing.T) {
	m := pasteWorkModel(t)
	typeIn(m, "my token is ")
	m.Update(pasted(longSecret))
	m.Update(press1(tea.KeyTab))
	if len(m.queued) != 1 || strings.Contains(expandPastes(m.queued[0], m.pastes), "aB3dE5fG7h") || !strings.Contains(expandPastes(m.queued[0], m.pastes), "$KYRO_SECRET_1") {
		t.Fatalf("queued %.200q", m.queued)
	}
	if !saidKept(m) {
		t.Fatalf("no line says the token was kept:\n%s", printed(m))
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if got := m.sentInput.Text; got != "my token is $KYRO_SECRET_1" {
		t.Fatalf("went on as %.200q", got)
	}

	m = pasteWorkModel(t)
	typeIn(m, "the password is Hunter2!xyz")
	m.Update(press1(tea.KeyTab))
	if out := printed(m); len(m.queued) != 1 || strings.Contains(m.queued[0], "Hunter2") || strings.Contains(out, "Hunter2") || !strings.Contains(out, "kept out of the chat as $KYRO_SECRET_1") {
		t.Fatalf("queued %q, the screen:\n%s", m.queued, out)
	}
}
