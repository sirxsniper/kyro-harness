package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth/mcpauthtest"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// mcpLoginEnv is a home with a server, "docs", that wants a sign-in, keys
// kept in memory, and a browser that signs in.
func mcpLoginEnv(t *testing.T) (project string, f *mcpauthtest.Fake, keys *mcpauthtest.Keys, opened *int) {
	t.Helper()
	_, project, _, _ = pluginEnv(t)
	f, keys, opened = mcpauthtest.New(t), &mcpauthtest.Keys{}, new(int)
	oldKeys, oldSign := mcpauth.Keys, signInMCP
	mcpauth.Keys = mcpauth.KeyStore{Get: keys.Get, Set: keys.Set, Delete: keys.Delete}
	signInMCP = func(flow *mcpauth.Flow) error {
		*opened++
		f.Browse(flow.AuthURL)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return flow.Wait(ctx)
	}
	t.Cleanup(func() { mcpauth.Keys, signInMCP = oldKeys, oldSign })
	if _, err := mcpCmd(t, "add", "docs", "-y", "--url", f.URL); err != nil {
		t.Fatal(err)
	}
	return project, f, keys, opened
}

// noTokens fails when a kept sign-in shows in what was printed or saved.
func noTokens(t *testing.T, keys *mcpauthtest.Keys, texts ...string) {
	t.Helper()
	b, _ := os.ReadFile(config.SettingsPath())
	for _, name := range keys.Names() {
		for _, s := range append(texts, string(b)) {
			if strings.Contains(s, keys.Get(name)) {
				t.Fatalf("%s shows in:\n%s", name, s)
			}
		}
	}
}

func TestMCPLoginAndLogout(t *testing.T) {
	_, _, keys, opened := mcpLoginEnv(t)
	out, err := mcpCmd(t, "doctor", "docs")
	if err == nil || !strings.Contains(out, "it needs you to sign in: kyro mcp login docs") || *opened != 0 {
		t.Fatalf("before: %v, opened %d\n%s", err, *opened, out)
	}
	out, err = mcpCmd(t, "login", "docs")
	if err != nil || *opened != 1 || len(keys.Names()) == 0 || !strings.Contains(out, "Signed in to docs.") {
		t.Fatalf("%v, opened %d, kept %v\n%s", err, *opened, keys.Names(), out)
	}
	noTokens(t, keys, out)
	if out, err := mcpCmd(t, "doctor", "docs"); err != nil || !strings.Contains(out, "docs__search") {
		t.Fatalf("after: %v\n%s", err, out)
	}
	if out, err := mcpCmd(t, "logout", "docs"); err != nil || len(keys.Names()) != 0 || !strings.Contains(out, "Signed out of docs") {
		t.Fatalf("%v, left %v\n%s", err, keys.Names(), out)
	}
	if out, err := mcpCmd(t, "logout", "docs"); err != nil || !strings.Contains(out, "You are not signed in") {
		t.Errorf("twice: %v\n%s", err, out)
	}
	if *opened != 1 {
		t.Errorf("the browser was opened %d times", *opened)
	}
}

func TestMCPRemoveEndsTheSignIn(t *testing.T) {
	_, _, keys, _ := mcpLoginEnv(t)
	mcpCmd(t, "login", "docs")
	if len(keys.Names()) == 0 {
		t.Fatal("not signed in")
	}
	out, err := mcpCmd(t, "remove", "docs", "-y")
	if err != nil || len(keys.Names()) != 0 || !strings.Contains(out, "Removed docs and your sign-in to it.") {
		t.Fatalf("%v, left %v\n%s", err, keys.Names(), out)
	}
}

func TestMCPLoginStopped(t *testing.T) {
	_, _, keys, _ := mcpLoginEnv(t)
	signInMCP = func(*mcpauth.Flow) error { return tui.ErrCancelled }
	out, err := mcpCmd(t, "login", "docs")
	if !errors.Is(err, tui.ErrCancelled) || !strings.Contains(out, "Nothing was saved.") || len(keys.Names()) != 0 {
		t.Fatalf("%v, kept %v\n%s", err, keys.Names(), out)
	}
}

// A server that gives out no id takes the one from the settings.
func TestMCPLoginWithAClientID(t *testing.T) {
	_, f, _, opened := mcpLoginEnv(t)
	f.Set(mcpauthtest.Rules{NoRegistration: true})
	if _, err := mcpCmd(t, "login", "docs"); err == nil || !strings.Contains(err.Error(), "client_id") || *opened != 0 {
		t.Fatalf("%v, opened %d", err, *opened)
	}
	mcpCmd(t, "remove", "docs", "-y")
	if out, err := mcpCmd(t, "add", "docs", "-y", "--url", f.URL, "--client-id", "known"); err != nil || savedServers(t)["docs"].ClientID != "known" || !strings.Contains(out, `"client_id": "known"`) {
		t.Fatalf("saved %+v, %v\n%s", savedServers(t)["docs"], err, out)
	}
	if out, err := mcpCmd(t, "login", "docs"); err != nil || *opened != 1 {
		t.Fatalf("%v, opened %d\n%s", err, *opened, out)
	}
}

// What cannot be signed in to is said, and no page is opened. A project's
// server is one only once the folder is trusted.
func TestMCPLoginRefused(t *testing.T) {
	project, f, _, opened := mcpLoginEnv(t)
	writeTestFile(t, filepath.Join(project, ".kyro", "settings.json"), `{"mcp_servers": {"team": {"url": "`+f.URL+`"}}}`)
	mcpCmd(t, "add", "files", "-y", "--", "files-server")
	mcpCmd(t, "add", "keyed", "-y", "--url", f.URL, "--header", "Authorization=Bearer "+mcpKey)
	for name, want := range map[string]string{
		"none":  "no MCP server called none",
		"team":  "not trusted yet",
		"files": "is a command on this computer",
		"keyed": "take the header out first",
	} {
		if _, err := mcpCmd(t, "login", name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if *opened != 0 || len(f.Asked()) != 0 {
		t.Errorf("opened %d pages, asked %v", *opened, f.Asked())
	}
	if err := config.Trust(project); err != nil {
		t.Fatal(err)
	}
	if out, err := mcpCmd(t, "login", "team"); err != nil || *opened != 1 {
		t.Errorf("trusted: %v\n%s", err, out)
	}
}
