//go:build !windows

package tui

import "time"

// Only Windows shows its notifications this way: see notify_windows.go.

func windowsNotice(title, body string) {}

func endNotice(wait time.Duration) {}
