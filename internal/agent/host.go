package agent

import (
	"context"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/sandbox"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// SetHost makes read_file, write_file, edit, glob, grep_search and
// run_shell_command work on h, a host already connected, or on this
// machine again with nil. The model is told at its next turn.
func (a *Agent) SetHost(h *tools.Host) {
	old := a.env.Remote.Get()
	a.perm.Lock()
	a.checker.Host, a.checker.HostRoot, a.checker.HostHome, a.checker.HostScratch = "", "", "", ""
	if h != nil {
		a.checker.Host, a.checker.HostRoot, a.checker.HostHome, a.checker.HostScratch = h.Target, h.Dir, h.Home, h.Scratch
	}
	a.perm.Unlock()
	a.env.Remote.Set(h)
	if old != nil && old != h {
		go old.Close()
	}
	note := "[Kyro] Host mode is off: the tools work on this machine again, in " + a.cfg.Root + "."
	label := ""
	if h != nil {
		note, label = hostOnNote(h), h.Label()
		// The machine is recorded as worked on, and what memory knows of
		// it joins the note.
		if known := a.memoryHostOn(h); known != "" {
			note += "\n\n" + known
		}
	}
	a.mu.Lock()
	if old != nil || h != nil {
		a.hostNote = note
	}
	a.mu.Unlock()
	a.cfg.Log.Event("host", label)
}

// Host is the host the tools work on, nil for this machine.
func (a *Agent) Host() *tools.Host { return a.env.Remote.Get() }

// takeHostNote is what the model is told about a change of host mode,
// once.
func (a *Agent) takeHostNote() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := a.hostNote
	a.hostNote = ""
	return n
}

// hostOnNote tells the model the tools work on h.
func hostOnNote(h *tools.Host) string {
	scratch := " That machine has no scratch folder of Kyro's, so $KYRO_TMP is not set there."
	if h.Scratch != "" {
		scratch = " $KYRO_TMP is " + h.Scratch + " on that machine, a folder of your own there for throwaway files."
	}
	return "[Kyro] Host mode is on: read_file, write_file, edit, glob, grep_search and run_shell_command work on the machine " + h.Target +
		" through ssh, in the folder " + h.Dir + ". Give paths as that machine has them, and run commands there with run_shell_command, never through ssh yourself. " +
		"Every write keeps a copy of the file it replaces on that machine, under " + h.BackupDir() + "." + scratch +
		" The other tools (verify, the language servers, screenshots) still work on this machine."
}

// hostPreview works out the change a write_file or edit would make on the
// host, for the question that asks about it.
func hostPreview(ctx context.Context, h *tools.Host, name string, args map[string]any) *ChangePreview {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	diff, add, del, isNew, path, err := tools.HostPreview(ctx, h, name, args)
	return &ChangePreview{Diff: diff, Added: add, Removed: del, IsNew: isNew, Path: path, Err: err}
}

// hostChanges are the files changed on hosts, as the list of changed files
// shows them.
func hostChanges(list []tools.HostChange) []snapshot.Change {
	var out []snapshot.Change
	for _, c := range list {
		out = append(out, snapshot.Change{Path: c.Path, Added: c.Added, Removed: c.Removed})
	}
	return out
}

// ConnectHost reads spec (user@host[:/path]), logs in there and makes the
// tools work on it.
func (a *Agent) ConnectHost(ctx context.Context, spec string) (*tools.Host, error) {
	h, err := tools.ParseHost(spec, a.cfg.TmpDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := h.Connect(ctx); err != nil {
		h.Close()
		return nil, err
	}
	a.SetHost(h)
	return h, nil
}

// SandboxLine says whether the system holds the model's commands to the
// folders they may write to, and what it cannot hold here; "" with the
// sandbox off.
func (a *Agent) SandboxLine() string {
	if a.cfg.Sandbox == nil {
		return ""
	}
	if h := a.Host(); h != nil {
		return "not on " + h.Target + ": commands there run as without it"
	}
	_, line := sandbox.Status(true)
	return strings.TrimPrefix(line, "sandbox: ")
}
