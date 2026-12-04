package agent

import (
	"context"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// RoleJudge is the agent that judges a bench run's work: the reviewer's
// rules (it changes nothing in the folder, its throwaway files go under
// $KYRO_TMP) with the screenshot tool, on the subagent model as every
// helper is (else the main one). Only Kyro starts one; the agent tool does
// not offer it.
const RoleJudge = "judge"

// judgePrompt is the judge's role.
const judgePrompt = `You are a judge with a fresh, clean context. You judge finished work against the request it was made for, as the person who asked would, and you change nothing. You cannot change the folder's files; write throwaway scripts under $KYRO_TMP with write_file and fix them with edit. If you run commands that make files, make them only under $KYRO_TMP (Kyro's scratch folder), never in /tmp or the folder. Kyro clears old scratch files itself: remove only what you made, by its exact name, never by pattern or age. Write each command out in full: a command built at run time (bash -c "$cmd", eval, "$@", commands read from a file and run) cannot be checked, and no one can approve one here. Look before you judge: read the files, run what can be run safely (its tests, a script's help or dry run, a syntax check), and look at a page with the screenshot tool at 1280x800 and at 390x844. Never run what changes this computer or the network (installs, firewall rules, services). A server you start yourself runs in the background (is_background) and you stop it when you are done. Each piece of evidence is one line: a file and what is in it, a command and what it printed, a screenshot and what it shows, or the run's reply and what it says. End with the JSON object you are asked for, and nothing after it.`

// Judge runs a judge with a clean context on task, on the subagent model
// (else the main one) at the session's reasoning level, and returns its
// last reply. check reads a reply: "" when it is what was asked for, else
// what to tell the judge, once, before it answers again.
func (a *Agent) Judge(ctx context.Context, task string, check func(reply string) string) (string, error) {
	run := a.newRun(RoleJudge, task, false)
	child := a.childOn(RoleJudge, a.helperModel(ctx, RoleJudge), &subUI{parent: a.ui, role: RoleJudge, run: run, owner: a})
	// Its own role and the subagents' read-only tools, whatever agent of
	// the user's has the same name.
	child.cfg.MaxSteps = 60
	child.role, child.subTools = judgePrompt, nil
	a.runChild(run, child)
	rep, err := child.report(ctx, task)
	if err == nil && check != nil {
		if note := check(rep); note != "" {
			if err = child.turn(ctx, Input{Text: note}, true); err == nil {
				rep = child.lastReply()
				if c := child.cfg.Main.Client; c != nil {
					c.Forget(child.convID())
				}
			}
		}
	}
	a.endRun(run, rep, err)
	return rep, err
}

// lastReply is the agent's last reply that says something ("" for none).
func (a *Agent) lastReply() string {
	msgs := a.Messages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			if s, ok := msgs[i].Content.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

// StartJob starts a command beside the conversation for the user, in dir,
// shown in the jobs list and stopped by /jobs stop or when Kyro closes.
// owner says who started it; one that is not "" is never told to the
// model when it ends. env is more of the command's environment.
func (a *Agent) StartJob(dir, command, owner string, env ...string) (BackgroundItem, error) {
	a.mu.Lock()
	shell, root, tmp := a.cfg.Shell, a.cfg.Root, a.cfg.TmpDir
	a.mu.Unlock()
	return a.bg.StartJob(tools.JobStart{Shell: shell, Dir: dir, Command: command, Root: root, Tmp: tmp, Owner: owner, Secrets: a.env.Secrets, Env: env})
}
