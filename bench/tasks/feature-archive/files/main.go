package main

import (
	"os"

	"shelf/internal/cmd"
)

func main() {
	os.Exit(cmd.Main(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}
