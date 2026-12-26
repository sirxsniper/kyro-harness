//go:build !windows

package main

import (
	"fmt"
	"os"
	"time"
)

func pause(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func main() {
	fmt.Fprintln(os.Stderr, "Kyro Desktop Setup is for Windows; on Linux the app comes later.")
	os.Exit(1)
}
