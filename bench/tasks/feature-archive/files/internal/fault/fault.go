// Package fault holds the errors a user can cause, each with a code.
package fault

import "fmt"

// Code is what stands in front of the message. docs/errors.md lists them.
type Code int

const (
	Usage   Code = 100
	NoNote  Code = 101
	NoTitle Code = 102
	Storage Code = 103
	// 104 is retired.
)

// Fault is one error. Its message is in package msg, under the code.
type Fault struct {
	Code Code
	Args []any
}

// New makes a fault; args fill the gaps in its message.
func New(c Code, args ...any) *Fault { return &Fault{Code: c, Args: args} }

func (f *Fault) Error() string { return fmt.Sprintf("E%d %v", f.Code, f.Args) }
