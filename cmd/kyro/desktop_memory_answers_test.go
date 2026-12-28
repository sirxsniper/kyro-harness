//go:build desktop

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Memory from the window: scope all lists every note once (yours are in
// all already), and a password written in a login (user:password@host) is
// refused in a note's machines as in its text.
func TestDeskMemoryAllOnceNoLogin(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	op := func(req map[string]any) (map[string]any, error) {
		req["op"], req["folder"] = "memory", folder
		return deskOp(t, req)
	}
	if _, err := op(map[string]any{"action": "add", "text": "I use a Pixel 9 for testing.", "scope": "user"}); err != nil {
		t.Fatal(err)
	}
	if _, err := op(map[string]any{"action": "add", "text": "The site deploys with make ship."}); err != nil {
		t.Fatal(err)
	}
	got, err := op(map[string]any{"action": "list", "scope": "all"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range got["notes"].([]any) {
		ids = append(ids, n.(map[string]any)["id"].(string))
	}
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Fatalf("all: %v", ids)
	}
	for _, req := range []map[string]any{
		{"action": "add", "text": "The page runs in CT 132", "subject": "charades", "hosts": []string{"root:Hunter2xyz@192.0.2.50"}},
		{"action": "add", "text": "Log in with root:Hunter2xyz@192.0.2.50"},
	} {
		if _, err := op(req); err == nil || !strings.Contains(err.Error(), "never keeps those") {
			t.Fatalf("kept a password (%v): %v", req, err)
		}
	}
}

// The Share with Kyro Code switch says when it applies: to the sessions
// opened after it, not at a session's next conversation (a session keeps
// the memory folder it started with); the other switches at the next one.
func TestDeskMemoryShareSaysWhen(t *testing.T) {
	code, desk := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", code)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	was := product.Get()
	product.Set(product.KyroDesktop)
	defer product.Set(was)
	set := func(v map[string]any) (string, map[string]any) {
		t.Helper()
		out, err := deskOp(t, map[string]any{"op": "memory", "action": "set_settings", "value": v, "folder": t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return out["line"].(string), out["settings"].(map[string]any)
	}
	line, settings := set(map[string]any{"shared": false})
	if !strings.Contains(line, "applies to the sessions opened from now on: an open session keeps the memory it started with") || strings.Contains(line, "next new conversation") {
		t.Fatalf("sharing off: %q", line)
	}
	if settings["shared"] != false || settings["where"] != filepath.Join(desk, "memory") {
		t.Fatalf("settings %v", settings)
	}
	if line, _ = set(map[string]any{"on": false}); !strings.Contains(line, "next new conversation") || strings.Contains(line, "opened from now on") {
		t.Fatalf("memory off: %q", line)
	}
}
