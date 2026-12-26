//go:build !setup

package main

import (
	"io/fs"
	"testing/fstest"
)

// Built without -tags setup (go vet, go test): no app inside.
func payload() fs.FS { return fstest.MapFS{} }
