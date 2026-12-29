package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// The engine's work outside a session (reading saved conversations,
// searching them, naming one, the import from Kyro Code) runs in the
// session core's program, once per request (kyro-desktop-core
// --desktop-tool, internal/desktop/tool): the window never links the
// engine, so it stays small and starts fast.

// toolWait is the longest one request may take; toolWaitFor a skill
// request's, which fetches a link (the engine's own limit for that is 3
// minutes, SPEC 5.4: the window waits past it, so the engine stops first,
// says why and cleans up after itself).
const (
	toolWait      = 2 * time.Minute
	toolWaitSkill = 4 * time.Minute
)

// toolWaitFor is the longest the request op may take.
func toolWaitFor(op any) time.Duration {
	if op == "skill" {
		return toolWaitSkill
	}
	return toolWait
}

// toolEnv is the environment of the core's program when it answers
// Settings: a core's, with a test's user folder (Paths.ToolProfile) last,
// so it wins.
func (d *Desktop) toolEnv() []string {
	env := d.coreEnv()
	if d.Paths.ToolProfile != "" {
		env = append(env, "USERPROFILE="+d.Paths.ToolProfile, "HOME="+d.Paths.ToolProfile)
	}
	return env
}

// runTool asks the core's program one thing: req goes on its stdin, the
// answer's result is decoded into out.
func (d *Desktop) runTool(req map[string]any, out any) error {
	if d.toolHook != nil {
		return d.toolHook(req, out)
	}
	if _, err := os.Stat(d.Paths.CoreExe); err != nil {
		return fmt.Errorf("the session core is missing (%s): reinstall Kyro Desktop", d.Paths.CoreExe)
	}
	in, err := json.Marshal(req)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolWaitFor(req["op"]))
	defer cancel()
	cmd := exec.CommandContext(ctx, d.Paths.CoreExe, "--desktop-tool")
	cmd.Env = d.toolEnv()
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	hideConsole(cmd)
	if err := cmd.Run(); err != nil && stdout.Len() == 0 {
		d.log.warn("the engine's %v request failed: %v %s", req["op"], err, firstLine(stderr.String()))
		return fmt.Errorf("the engine could not answer: %v", err)
	}
	var ans struct {
		Error  string          `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &ans); err != nil {
		return fmt.Errorf("the engine's answer could not be read: %v", err)
	}
	if ans.Error != "" {
		return errors.New(ans.Error)
	}
	if out != nil && len(ans.Result) > 0 {
		return json.Unmarshal(ans.Result, out)
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
