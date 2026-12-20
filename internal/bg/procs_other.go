//go:build !(windows || linux || darwin)

package bg

import "errors"

const caseless = false

// errNoTable: other systems have no process list here; kyro --kill ends
// the registered Kyro Code only.
var errNoTable = errors.New("kyro --kill finds other processes only on Windows, macOS and Linux")

// Processes is not known here.
func Processes() ([]Proc, error) { return nil, errNoTable }

// CreatedOf is not known here.
func CreatedOf(pid int) (string, error) { return "", errNoTable }

// ImageOf is not known here.
func ImageOf(pid int) (string, error) { return "", errNoTable }

// OwnedByMe is not known here.
func OwnedByMe(pid int) error { return errNoTable }

// SelfCreated is not known here.
func SelfCreated() string { return "" }
