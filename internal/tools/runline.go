package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// RunLine runs one command line with shell in dir as verify runs a check:
// with the environment Kyro gives commands, CI set, in a process group of
// its own and for at most timeout. It returns what the command wrote (its
// first 2 MB), and an error when it failed or ran out of time.
func RunLine(ctx context.Context, shell, dir, scratch, command string, timeout time.Duration) (string, error) {
	if shell == "" {
		shell = DefaultShell()
	}
	if scratch != "" {
		os.MkdirAll(scratch, 0o700)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := shellCmd(cctx, shell, command)
	cmd.Dir = dir
	cmd.Env = commandEnv(scratch, nil, command, "CI=1")
	setProcGroup(cmd)
	var buf bytes.Buffer
	cmd.Stdout = &capped{w: &buf, max: 2 << 20}
	cmd.Stderr = cmd.Stdout
	err := cmd.Run()
	if errors.Is(cctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return buf.String(), fmt.Errorf("stopped after %s: timeout", Took(timeout))
	}
	return buf.String(), err
}
