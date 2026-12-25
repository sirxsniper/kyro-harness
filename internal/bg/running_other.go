//go:build !(windows || linux || darwin)

package bg

// everyProc is not known here: the stop check leaves every stop to the
// mode.
func everyProc() ([]Running, error) { return nil, errNoTable }

func selfSession() int { return 0 }
