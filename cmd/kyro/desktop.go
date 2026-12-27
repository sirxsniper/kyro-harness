//go:build desktop

// Built with the desktop tag, this command is a session core of Kyro
// Desktop (kyro-desktop-core): the desktop app starts one per open session,
// with the session's folder and conversation as flags, and talks to it on
// its stdin and stdout (internal/desktop/wire). Everything up to the screen
// is Kyro Code's own start; the screen is the window instead (runScreen),
// and the app is Kyro Desktop: its name, its home folder, its key store
// entries (product.KyroDesktop).

package main

import (
	"os"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/desktop/core"
	"github.com/sirxsniper/kyro-harness/internal/desktop/tool"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// The window's ends of the protocol: the process's own stdin and stdout,
// kept before anything can write there. Anything else written to standard
// output goes to standard error, which the window keeps in the session's
// log, so no stray line breaks a frame.
var protoIn, protoOut *os.File

// firstMessage is the session's first message, which the window hands over
// in a file (--desktop-first <file>, read and removed at start), never as
// words on the command line: a message such as "help" would be taken for
// a command there, and the programs the session starts never see it.
var firstMessage string

func init() {
	product.Set(product.KyroDesktop)
	if len(os.Args) > 1 && os.Args[1] == "--desktop-tool" {
		// One request of the window's outside a session (read saved
		// conversations, search them, name one, the import from Kyro
		// Code), answered, and the program ends.
		code := 0
		if tool.Serve(os.Stdin, os.Stdout) != nil {
			code = 1
		}
		os.Exit(code)
	}
	protoIn, protoOut = os.Stdin, os.Stdout
	os.Stdout = os.Stderr
	if null, err := os.Open(os.DevNull); err == nil {
		os.Stdin = null
	}
	for i := 1; i < len(os.Args)-1; i++ {
		if os.Args[i] == "--desktop-first" {
			if b, err := os.ReadFile(os.Args[i+1]); err == nil {
				firstMessage = string(b)
				os.Remove(os.Args[i+1])
			}
			os.Args = append(os.Args[:i:i], os.Args[i+2:]...)
			break
		}
	}
	runScreen = func(b *tui.Bridge, o tui.Options) error {
		if firstMessage != "" {
			o.FirstMessage = firstMessage
		}
		return core.Run(b, o, core.Options{
			In: protoIn, Out: protoOut, Blobs: config.Path("cache", "blobs"),
			Root: o.Root, Home: config.Dir(), Version: version.Version,
			// /worktree new: the window opens the session that goes on in
			// the worktree; this process starts nothing itself.
			Next: func() (string, []string) {
				if left == nil || left.next == nil {
					return "", nil
				}
				next := left.next
				left.next = nil
				return left.root, next
			},
		})
	}
}
