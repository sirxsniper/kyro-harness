package provider

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

// Kyro Cloud's service lists its picture and song models beside Sparky (the
// rows of 28 Dec 2026, testdata/cloud-models.json): only Sparky chats. Its
// row reads as the 1M-context, seeing, tool-calling model it is.
func TestChatOnTheCloudRows(t *testing.T) {
	b, err := os.ReadFile("testdata/cloud-models.json")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	chat := map[string]bool{}
	modes := map[string]string{}
	for _, row := range list.Data {
		m := parseModel(row)
		chat[m.ID] = m.Chat()
		modes[m.ID] = m.Mode
		if m.ID == "Sparky" && (m.Context != 1048576 || !m.Vision || !m.ToolsNative || !m.Reasons || m.DefaultEffort != "xhigh") {
			t.Errorf("Sparky reads as %+v", m)
		}
	}
	want := map[string]bool{"Sparky": true, "Sparky-Image": false, "Sparky-Image-Edit": false, "sparky-music-flash": false}
	for id, w := range want {
		if chat[id] != w {
			t.Errorf("%s: Chat() = %v, want %v (mode %q)", id, chat[id], w, modes[id])
		}
	}
	// A row that says it does not chat, with no mode, does not either; a
	// plain row does.
	if parseModel(map[string]any{"id": "x", "capabilities": map[string]any{"completion_chat": false}}).Chat() {
		t.Error("completion_chat false chats")
	}
	if !parseModel(map[string]any{"id": "y"}).Chat() {
		t.Error("a plain row does not chat")
	}
}

// Kyro Cloud's errors are plain words of the console's ("Kyro Cloud is
// busy …"): said as they are, not as "HTTP 503: …"; another code keeps the
// usual reading.
func TestCloudCodeLine(t *testing.T) {
	body := `{"error":{"type":"server_error","code":"cloud_busy","message":"Kyro Cloud is busy right now. Try again in a minute.","param":null}}`
	e := &APIError{Status: 503, Body: body, Header: http.Header{}}
	if e.Error() != "Kyro Cloud is busy right now. Try again in a minute." {
		t.Errorf("cloud_busy: %q", e.Error())
	}
	limit := &APIError{Status: 429, Body: `{"error":{"code":"cloud_limit","message":"Kyro Cloud allows 3600 answers an hour for your account. Try again in 12 minutes."}}`,
		Header: http.Header{"X-Should-Retry": {"false"}}}
	if limit.Error() != "Kyro Cloud allows 3600 answers an hour for your account. Try again in 12 minutes." {
		t.Errorf("cloud_limit: %q", limit.Error())
	}
	other := &APIError{Status: 503, Body: `{"error":{"code":"busy","message":"The console is short of memory."}}`, Header: http.Header{}}
	if other.Error() != "HTTP 503: The console is short of memory." {
		t.Errorf("another code: %q", other.Error())
	}
}

// A Kyro Cloud client runs its calls side by side: Sparky takes many at once.
func TestMarkSideBySide(t *testing.T) {
	c := New("http://127.0.0.1:9/v1/cloud-sbs", "")
	if gateFor(c.BaseURL).multi {
		t.Fatal("side by side before it was marked")
	}
	c.MarkSideBySide()
	if !gateFor(c.BaseURL).multi {
		t.Fatal("not side by side")
	}
}
