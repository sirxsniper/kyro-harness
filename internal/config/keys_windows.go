package config

import (
	"errors"

	"golang.org/x/sys/windows"
)

// sharingError reports a file another program holds open: Windows refuses
// to remove or replace it until it is closed.
func sharingError(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
