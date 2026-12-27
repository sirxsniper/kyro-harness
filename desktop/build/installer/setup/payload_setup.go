//go:build setup

package main

import (
	"embed"
	"io/fs"
)

// The app, compressed: scripts/package.ps1 writes payload\ (the programs
// as .gz, version.txt) and builds with -tags setup.
//
//go:embed payload
var embedded embed.FS

func payload() fs.FS {
	sub, _ := fs.Sub(embedded, "payload")
	return sub
}
