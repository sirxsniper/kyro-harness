package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// kyro mcp login and logout: signing in to an MCP server that asks for it.

// signInMCP opens the page and waits for the user; tests replace it.
var signInMCP = tui.WaitMCPSignIn

// errNoServer is for a name that is no server's here.
func errNoServer(name string, untrusted bool) error {
	t := "no MCP server called " + ext.PlainLine(name) + " (kyro mcp list shows them)"
	if untrusted {
		t += ". " + saidUntrusted
	}
	return errors.New(t)
}

func mcpLogin(name string, o mcpOpts) error {
	list, untrusted, err := mcpServers(o.root)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(e mcpEntry) bool { return e.name == name && e.usedFrom == "" })
	if i < 0 {
		return errNoServer(name, untrusted)
	}
	shown := ext.PlainLine(name)
	at, err := ext.SignInServer(name, list[i].cfg)
	if err != nil {
		return err
	}
	tui.Say("title", "Sign in to the MCP server "+shown)
	f, err := beginMCP(at)
	if err != nil {
		return fmt.Errorf("could not start the sign-in to %s: %s", shown, ext.PlainLine(err.Error()))
	}
	defer f.Close()
	switch err := signInMCP(f); {
	case errors.Is(err, tui.ErrCancelled):
		tui.Say("dim", "Sign-in stopped. Nothing was saved.")
		return tui.ErrCancelled
	case err != nil:
		return fmt.Errorf("not signed in to %s: %s", shown, ext.PlainLine(err.Error()))
	}
	tui.Say("ok", "Signed in to "+shown+". The sign-in is kept in "+config.KeyStore()+"; kyro mcp logout "+shown+" ends it.")
	if !list[i].cfg.IsEnabled() {
		tui.Say("dim", "The server is off: /mcp on "+shown+" turns it on.")
		return nil
	}
	tui.Say("dim", "kyro mcp doctor "+shown+" tries it. A running Kyro Code uses it after /mcp reconnect "+shown+".")
	return nil
}

// beginMCP asks the server where to sign in; ctrl+c stops it.
func beginMCP(at mcpauth.Server) (*mcpauth.Flow, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, mcpauth.BeginWait)
	defer cancel()
	return mcpauth.Begin(ctx, at)
}

// mcpLogout goes by the name alone, so it also ends the sign-in of a server
// that is no longer in the settings.
func mcpLogout(name string) error {
	shown := ext.PlainLine(name)
	had, err := mcpauth.Forget(name)
	if err != nil {
		return fmt.Errorf("could not remove the sign-in to %s: %w", shown, err)
	}
	if !had {
		tui.Say("", "You are not signed in to an MCP server called "+shown+".")
		return nil
	}
	tui.Say("ok", "Signed out of "+shown+": its sign-in is deleted. A running Kyro Code drops it with /mcp reconnect "+shown+".")
	return nil
}
