//go:build !(unix || windows)

package bg

import "errors"

// ListenStop does nothing here.
func ListenStop(f func()) (cancel func()) { return func() {} }

var errCannotAsk = errors.New("it cannot be asked to stop here")

func requestStop(pid int, created string) error { return errCannotAsk }

func hardEnd(pid int, created string) error { return errNoTable }

// ListenStopEvent does nothing here.
func ListenStopEvent(f func()) (cancel func()) { return func() {} }
