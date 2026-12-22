// Package audit keeps the log of what was changed.
package audit

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"shelf/internal/fault"
)

// Log adds one line: when, the verb, and the note's id.
func Log(dir string, now time.Time, verb string, id int) error {
	f, err := os.OpenFile(filepath.Join(dir, "audit.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fault.New(fault.Storage, err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s %s %d\n", now.UTC().Format(time.RFC3339), verb, id); err != nil {
		return fault.New(fault.Storage, err)
	}
	return nil
}
