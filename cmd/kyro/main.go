// Command kyro is Kyro Code: a terminal coding agent.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// restoreVT puts the console back as it was before kyro started (Windows;
// nil elsewhere and when nothing was changed).
var restoreVT func() error

func main() {
	if os.Getenv(tools.AskpassEnv) == "1" && len(os.Args) == 2 {
		// Started by ssh, sudo or git to answer a password question.
		if v, ok := tools.Askpass(os.Args[1], os.Getenv); ok {
			fmt.Println(v)
			os.Exit(0)
		}
		os.Exit(1)
	}
	// The old Windows console shows escape codes raw unless asked not to;
	// the screen does that only while it runs, and output before and after
	// it (the goodbye line, setup, update) has colours too.
	if restore, err := termenv.EnableVirtualTerminalProcessing(termenv.DefaultOutput()); err == nil {
		restoreVT = restore
	}
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			tools.AskpassExe = exe
		}
	}
	if len(os.Args) > 1 {
		if cmd, ok := subcommand(os.Args[1], os.Args[2:]); ok {
			exit(cmd())
		}
	}
	exit(afterScreen(run()))
}

// subcommand returns the kyro command called name, or false when name is
// not one.
func subcommand(name string, args []string) (func() error, bool) {
	switch name {
	case "version", "--version", "-v":
		return func() error { fmt.Println(versionLine()); return nil }, true
	case "setup":
		return runSetup, true
	case "update":
		return func() error { return runUpdate(args) }, true
	case "doctor":
		return runDoctor, true
	case "login":
		return func() error { return runLogin(args) }, true
	case "logout":
		return func() error { return runLogout(args) }, true
	case "sessions":
		return runSessions, true
	case "diff":
		return func() error { return runDiff(args) }, true
	case "worktree", "worktrees":
		return func() error { return runWorktree(args) }, true
	case "uninstall":
		return func() error { return runUninstall(args) }, true
	case "bench":
		return func() error { return runBench(args) }, true
	case "plugin", "plugins":
		return func() error { return runPlugin(args) }, true
	case "skill", "skills":
		return func() error { return runSkill(args) }, true
	case "memory":
		return func() error { return runMemory(args) }, true
	case "mcp":
		return func() error { return runMCP(args) }, true
	case "bg":
		return func() error { return runBG(args) }, true
	case "wait":
		return func() error { return runWait(args) }, true
	case "ps":
		return func() error { return runPS(args) }, true
	case "logs":
		return func() error { return runLogs(args) }, true
	case "stop":
		return func() error { return runStop(args) }, true
	case "--kill", "-kill", "kill":
		return func() error { return runKill(args) }, true
	case "help", "--help", "-h":
		return func() error { usage(); return nil }, true
	}
	return nil, false
}

// startFlags are the flags kyro starts with.
type startFlags struct {
	mode, model, prompt, dir, effort, output string
	subModel                                 string // --sub-model: the subagent model for this run
	host                                     string // --host: user@host[:/path], the machine the tools work on
	first                                    string // words after the flags: the screen's first message
	cont, trust, resume, rpc                 bool
	sandbox                                  bool // --sandbox: on for this run, whatever the setting says
	// resumeName is the conversation --resume names (--resume X); with
	// resume alone set, the picker opens.
	resumeName string
	// worktree: -w, a session in a git worktree of its own, called
	// worktreeName ("" for a name of Kyro's). copyOf is the conversation of
	// the project it goes on from in a copy.
	worktree             bool
	worktreeName, copyOf string

	agents    int
	goalTurns int // -1: the setting
	// rc: kyro --rc (--remote-control), a session with remote control on,
	// in the background unless foreground (--fg).
	rc, foreground, bypass, newConv bool
	// noMemory: --no-memory, a session that neither finds nor saves memory.
	noMemory bool
	// bgChild is the run id of the background session this process is
	// (--bg-child, given by the starting process), bgLog its conversation.
	bgChild, bgLog string
	// bg: kyro bg, a kyro -p run in the background. bgEnd is what its
	// ended record says of the conversation, known once it runs.
	bg     bool
	bgEnd  bg.Ended
	script scripted // the options of kyro -p for scripts (scripted.go)
	// For a program that drives Kyro (kyro --rpc, or -p): sessionDir keeps
	// the sessions in a folder of the program's own (--session-dir);
	// unattended answers every question and permission as -p does
	// (--unattended, with --rpc); untrusted reads nothing of the folder's
	// own configuration and trusts it for nothing (--untrusted).
	sessionDir            string
	unattended, untrusted bool
	// command is a kyro command written after the flags, as in
	// `kyro -C ~/proj sessions`; it runs in that folder instead of a task.
	command func() error
}

// resumeValue is --resume: alone, the picker; --resume=X or --resume X, the
// conversation X names.
type resumeValue struct{ f *startFlags }

func (r resumeValue) String() string   { return "" }
func (r resumeValue) IsBoolFlag() bool { return true }
func (r resumeValue) Set(v string) error {
	r.f.resume = true
	if v != "true" {
		r.f.resumeName = v
	}
	return nil
}

// joinResume writes --resume X as --resume=X, when X is a word that does
// not start with -, so --resume takes it as the conversation's name.
func joinResume(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "--resume" || a == "-resume") && i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "-") {
			out = append(out, a+"="+args[i+1])
			i++
			continue
		}
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		out = append(out, a)
	}
	return out
}

func parseFlags(args []string) (*startFlags, error) { return parseInto(&startFlags{}, args) }

// parseInto reads args into f, which kyro bg gives with bg set.
func parseInto(f *startFlags, args []string) (*startFlags, error) {
	args = joinResume(args)
	fs := flag.NewFlagSet("kyro", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.mode, "mode", "", "ask, auto or bypass")
	fs.StringVar(&f.model, "model", "", "model to use")
	fs.StringVar(&f.subModel, "sub-model", "", "model every subagent runs on, for this run")
	fs.StringVar(&f.prompt, "p", "", "run one task and print the result")
	fs.BoolVar(&f.cont, "continue", false, "reopen the last session")
	fs.BoolVar(&f.cont, "c", false, "reopen the last session")
	fs.BoolVar(&f.trust, "trust", false, "trust this folder without asking (headless)")
	fs.BoolVar(&f.sandbox, "sandbox", false, "commands write only to the project, for this run")
	fs.Var(resumeValue{f}, "resume", "pick an earlier session to reopen, or name one")
	fs.Var(worktreeValue{f}, "w", "a session in a git worktree of its own")
	fs.Var(worktreeValue{f}, "worktree", "a session in a git worktree of its own")
	fs.StringVar(&f.dir, "C", "", "start in this folder")
	fs.StringVar(&f.dir, "dir", "", "start in this folder")
	fs.BoolVar(&f.rc, "rc", false, "a session with remote control on, in the background")
	fs.BoolVar(&f.rc, "remote-control", false, "a session with remote control on, in the background")
	fs.BoolVar(&f.foreground, "foreground", false, "with --rc: stay in the terminal")
	fs.BoolVar(&f.foreground, "fg", false, "with --rc: stay in the terminal")
	fs.BoolVar(&f.bypass, "bypass", false, "--mode bypass")
	fs.BoolVar(&f.newConv, "new", false, "a new conversation")
	fs.BoolVar(&f.noMemory, "no-memory", false, "this session neither finds nor saves memory")
	fs.StringVar(&f.bgChild, "bg-child", "", "")
	fs.StringVar(&f.bgLog, "bg-log", "", "")
	fs.StringVar(&f.effort, "effort", "", "reasoning level for this session, as the model offers")
	fs.IntVar(&f.agents, "agents", -1, "the most subagents at once for this session (0 turns them off)")
	fs.StringVar(&f.host, "host", "", "work on another machine over ssh: user@host[:/path]")
	fs.IntVar(&f.goalTurns, "goal-turns", -1, "with -p: automatic turns a goal may take (default 20)")
	fs.StringVar(&f.output, "output", "text", "with -p: text, json, or stream-json (events as JSON lines)")
	fs.BoolVar(&f.rpc, "rpc", false, "serve JSON commands on stdin, events on stdout")
	fs.StringVar(&f.sessionDir, "session-dir", "", "with --rpc or -p: keep the sessions in this folder")
	fs.BoolVar(&f.unattended, "unattended", false, "with --rpc: nobody is asked; questions and permissions are answered as -p answers them")
	fs.BoolVar(&f.untrusted, "untrusted", false, "with --rpc or -p: read none of the folder's own configuration")
	f.script.flags(fs)
	// --kill is an option like the others, so it is never read out of a
	// task's words ("kyro explain the --kill flag"): the flags stop at the
	// first word that is not one.
	kill := false
	killTimeout := -1
	fs.BoolVar(&kill, "kill", false, "end every other Kyro Code process")
	fs.IntVar(&killTimeout, "timeout", -1, "with --kill: seconds to wait before ending by force")
	err := fs.Parse(args)
	named := false // -w's name is the word after it
	for err == nil && fs.NArg() > 0 {
		if f.worktree && worktreeWord(args, fs.Args()) {
			named, f.worktreeName = true, fs.Arg(0)
		} else if f.bg && f.prompt == "" { // kyro bg "task": options may follow it
			f.prompt = fs.Arg(0)
		} else {
			break
		}
		args = fs.Args()[1:]
		err = fs.Parse(args)
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			f.command = func() error { usage(); return nil }
			return f, nil
		}
		return nil, fmt.Errorf("%v (kyro help lists the options)", err)
	}
	if err := f.script.parsed(fs, f); err != nil {
		return nil, err
	}
	switch {
	case kill && f.worktree:
		return nil, errors.New("--kill goes alone (with --timeout <s>): leave out -w.")
	case named && f.prompt == "" && fs.NArg() > 1:
		if _, ok := subcommand(fs.Arg(0), nil); !ok { // a command says its own
			return nil, fmt.Errorf("the word after -w is the worktree's name (%s). Put the first message in quotes: kyro -w %s %q", f.worktreeName, f.worktreeName, strings.Join(fs.Args(), " "))
		}
	case kill && fs.NArg() > 0:
		return nil, fmt.Errorf("kyro --kill takes no words (only --timeout <s>): %q. To give Kyro Code a first message, put it in quotes: kyro %q", strings.Join(fs.Args(), " "), strings.Join(fs.Args(), " "))
	case kill && (f.rc || f.prompt != "" || f.rpc || f.bg):
		return nil, errors.New("--kill goes alone (with --timeout <s>): leave out --rc, -p and --rpc.")
	case kill:
		var rest []string
		if killTimeout >= 0 {
			rest = []string{"--timeout", strconv.Itoa(killTimeout)}
		}
		f.command = func() error { return runKill(rest) }
		return f, nil
	case killTimeout >= 0:
		return nil, errors.New("--timeout goes with --kill (or kyro stop <id> --timeout <s>).")
	}
	switch {
	case f.rc && fs.NArg() > 0:
		// kyro --rc "task": the first message; an option after the words
		// is refused, as for -p.
		words := fs.Args()
		for i, w := range words {
			if strings.HasPrefix(w, "-") {
				task := strings.Join(words[:i], " ")
				return nil, fmt.Errorf("put the first message in quotes when options follow it: kyro --rc %q %s", task, strings.Join(words[i:], " "))
			}
		}
		f.first = strings.Join(words, " ")
	case f.prompt == "" && fs.NArg() > 0:
		if cmd, ok := subcommand(fs.Arg(0), fs.Args()[1:]); ok {
			if fs.Arg(0) == "bg" {
				early := ""
				fs.Visit(func(g *flag.Flag) {
					if g.Name != "C" && g.Name != "dir" {
						early = g.Name
					}
				})
				if early != "" {
					return nil, fmt.Errorf("put the options after bg, as in kyro bg --mode auto \"task\": --%s is before it.", early)
				}
			}
			f.command = cmd
		} else {
			// kyro "fix the tests": the screen opens with it as the first
			// message (-p runs a task without the screen).
			f.first = strings.Join(fs.Args(), " ")
		}
	case fs.NArg() > 0: // kyro -p fix the bug: the words after the first are the task too
		words := fs.Args()
		for i, w := range words {
			if strings.HasPrefix(w, "-") { // an option after the words: the task's end is unclear
				task := strings.Join(append([]string{f.prompt}, words[:i]...), " ")
				how := "-p"
				if f.bg {
					how = "bg"
				}
				return nil, fmt.Errorf("put the task in quotes when options follow it: kyro %s %q %s", how, task, strings.Join(words[i:], " "))
			}
		}
		f.prompt += " " + strings.Join(words, " ")
	}
	if err := checkStartFlags(f); err != nil {
		return nil, err
	}
	if err := f.script.check(f); err != nil {
		return nil, err
	}
	return f, nil
}

// checkStartFlags refuses options that say different things.
func checkStartFlags(f *startFlags) error {
	if err := checkProgramFlags(f); err != nil {
		return err
	}
	if f.bypass {
		switch m, ok := permission.ParseMode(f.mode); {
		case f.mode == "":
			f.mode = "bypass"
		case ok && m != permission.Full:
			return fmt.Errorf("--bypass and --mode %s say different things: give one.", strings.ToLower(f.mode))
		}
	}
	if err := checkWorktreeFlags(f); err != nil {
		return err
	}
	if !f.rc {
		if f.foreground {
			return errors.New("--foreground goes with --rc: kyro --rc --fg runs a session with remote control on in this terminal.")
		}
		if f.newConv && f.cont {
			return errors.New("Give one of --new, --continue and --resume.")
		}
		return nil
	}
	n := 0
	for _, on := range []bool{f.newConv, f.cont, f.resume} {
		if on {
			n++
		}
	}
	switch {
	case n > 1:
		return errors.New("Give one of --new, --continue and --resume.")
	case f.prompt != "":
		return errors.New("--remote-control runs a session of its own: leave out -p.")
	case f.rpc:
		return errors.New("--remote-control runs a session of its own: leave out --rpc.")
	case f.resume && f.resumeName == "" && f.bgChild == "":
		return errors.New("Name the conversation: kyro --rc --resume <n, id or name>. kyro sessions lists them.")
	}
	return nil
}

// checkProgramFlags refuses --session-dir, --unattended and --untrusted
// where they do not apply: they are for a program that drives Kyro.
func checkProgramFlags(f *startFlags) error {
	program := f.rpc || f.prompt != ""
	switch {
	case f.sessionDir != "" && (f.rc || !program):
		return errors.New("--session-dir goes with --rpc or -p.")
	case f.sessionDir != "" && f.resume:
		return errors.New("--session-dir goes on with the last conversation in its folder (-c), or starts one: leave out --resume.")
	case f.unattended && (f.rc || !f.rpc):
		return errors.New("--unattended goes with --rpc (-p never asks anyone).")
	case f.untrusted && (f.rc || !program):
		return errors.New("--untrusted goes with --rpc or -p.")
	case f.untrusted && f.trust:
		return errors.New("--untrusted and --trust say different things: give one.")
	case f.untrusted && f.worktree:
		return errors.New("--untrusted works in the folder as it is: leave out -w.")
	}
	return nil
}

func exit(err error) {
	code, show := exitStatus(err)
	if show {
		reportError(os.Stdout, errorFormat(os.Args[1:]), err)
	}
	if restoreVT != nil {
		restoreVT()
	}
	os.Exit(code)
}

// exitCode ends kyro with a code of its own once everything is cleaned up:
// 2 when the project's checks fail, 3 when the server refused the run for
// the weekly limit, 4 when a goal the run worked on is not met, 5 when the
// model declined to answer, 6 and 7 when kyro diff has nothing to print
// (diff.go), 8 when the answer does not fit --schema, 9 when kyro wait gave
// up waiting (bgtask.go). docs/headless.md lists them all. reported is set when the error is already in the output (the
// JSON result says it).
type exitCode struct {
	code     int
	err      error
	reported bool
}

func (e *exitCode) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("exit code %d", e.code)
}

func (e *exitCode) Unwrap() error { return e.err }

// exitStatus is the code an error ends kyro with and whether it still needs
// to be shown.
func exitStatus(err error) (code int, show bool) {
	if err == nil || errors.Is(err, tui.ErrCancelled) {
		return 0, false
	}
	var ec *exitCode
	if errors.As(err, &ec) {
		return ec.code, !ec.reported && ec.err != nil
	}
	return 1, true
}

// errorFormat is how the command line wants errors: "json" (--output json),
// "events" (--output stream-json or --rpc: a line like the other events)
// or "text".
func errorFormat(args []string) string {
	for i, a := range args {
		v := ""
		switch {
		case a == "--rpc" || a == "-rpc" || a == "--rpc=true" || a == "-rpc=true":
			return "events"
		case strings.HasPrefix(a, "--output=") || strings.HasPrefix(a, "-output="):
			_, v, _ = strings.Cut(a, "=")
		case (a == "--output" || a == "-output") && i+1 < len(args):
			v = args[i+1]
		}
		switch v {
		case "json":
			return "json"
		case "stream-json":
			return "events"
		}
	}
	return "text"
}

// reportError writes an error the way the command line asked: for a script,
// one JSON object on one line.
func reportError(w io.Writer, format string, err error) {
	switch format {
	case "json":
		b, _ := json.Marshal(map[string]any{"error": err.Error()})
		fmt.Fprintln(w, string(b))
	case "events":
		b, _ := json.Marshal(map[string]any{"type": "error", "error": err.Error()})
		fmt.Fprintln(w, string(b))
	default:
		tui.Say("error", err.Error())
	}
}

func usage() {
	fmt.Print(`Kyro Code ` + version.Version + `

Usage:
  kyro                    start in the current folder
  kyro -p "task"          run one task without the screen and print the result
  kyro --continue, -c     reopen the last session in this folder
  kyro --resume           pick an earlier session in this folder
  kyro --resume <n|id|name>  open that session (kyro sessions lists them)
  kyro -C <folder>, --dir <folder>  start in another folder
  kyro --trust            trust this folder without asking (for -p in a new folder)
  kyro --effort <level>   reasoning level for this session: default, or one the model offers
  kyro --agents <n>       the most subagents at once for this session (0 turns them off)
  kyro --host <user@host[:/path]>  the tools work on that machine over ssh
  kyro --sandbox          commands write only to the project, temp folders and build caches
                          (Linux and macOS; always: /settings, Sandbox)
  kyro --goal-turns <n>   with -p: automatic turns a goal may take (default 20)
  kyro "task"                    opens the screen with that as the first message
  kyro -p "task" --output json   one task, result as JSON for scripts
  kyro -p "task" --output stream-json   its events as JSON lines while it runs
  kyro -p "task" --allow <rule>  a permission rule for this run, as "run_shell_command(npm test*)"
                          (--deny <rule> refuses; both may be given several times)
  kyro -p "task" --instructions <file|text>  more for the model to follow in this run
  kyro -p "task" --mcp <file>    more MCP servers for this run
  kyro -p "task" --schema <file>  the answer is JSON that fits this JSON Schema (else exit code 8)
  kyro -p "task" --name <name>   name the session (--no-save: leave no session file)
  kyro --rpc                     JSON commands on stdin, events on stdout (for editors)
  kyro --rpc --unattended --untrusted --session-dir <folder> -c
                          for a program that drives Kyro: nobody is asked, the folder's own
                          configuration is not read, the sessions are in that folder (docs/headless.md)
  kyro sessions           list the sessions in this folder
  kyro diff [turn|session|uncommitted]  what the latest session changed, as a patch
                          (turn, its latest one, is the default; uncommitted is git's)
  kyro -w, --worktree [name]  start in a git worktree of its own, on a new branch, so two
                          sessions can work on one project (the same name goes back into it)
  kyro worktree list|merge|remove  those worktrees, and their work back into the project
  kyro --rc [--bypass] ["task"]  a session with remote control on, in the background
                          (goes on with the folder's last remote conversation, in the same chat;
                          --new, --continue or --resume <n|id|name> picks another; --fg stays here)
  kyro bg "task"          a kyro -p run in the background, with its options: it prints the run's id
  kyro wait <id>          wait for it: prints its answer and ends with its exit code (--timeout <s>)
  kyro ps                 the sessions running in the background (--all: every Kyro Code)
  kyro logs <id>          what a background session did (-f follows it)
  kyro stop <id|all>      end a background session: it says bye to the console, saved
  kyro --kill             end every other Kyro Code process (never the engine)
  kyro --mode auto|bypass start in it (bypass: commands and edits run unasked)
  kyro --model name       use another model (provider/model or model)
  kyro --sub-model name   the model subagents run on, for this run (provider/model or model)
  kyro setup              connect a model server
  kyro login [server]     sign in to your Kyro console with your Kyro account
  kyro logout [server]    sign out of it, here and on the console
  kyro update             install the latest version (kyro update v0.1.72: that one; --previous: the one before)
  kyro doctor             check the install and connections
  kyro uninstall          remove Kyro (--all also removes settings and keys; -y skips the question)
  kyro bench              run the eval tasks, measure speed (kyro bench help)
  kyro plugin add <src>   install a plugin from a git URL or a folder (shows what it adds first)
  kyro plugin list        the plugins; also update, remove, enable, disable (kyro plugin help)
  kyro skill add <link>   install skills from a link, a folder or another app (kyro skill help)
  kyro skill list         the skills, on or off; also on, off, update, remove, find (kyro skill help)
  kyro memory list        what Kyro remembers between conversations; also search, hosts, on, off (kyro memory help)
  kyro --no-memory        start a session that neither finds nor saves memory
  kyro mcp add <name> ... add an MCP server: a command after -- or --url <address>
  kyro mcp list           the MCP servers; also remove, doctor, login, logout (kyro mcp help)

Inside: type / for commands, @ to attach a file, ! to run a shell command,
shift+tab to switch Ask, Auto and Bypass, esc to stop, esc twice to go back.
`)
}

func run() error {
	f, err := parseFlags(os.Args[1:])
	if err != nil {
		return err
	}
	return start(f)
}

// start does what the flags ask for.
func start(f *startFlags) (err error) {
	mode, modelFlag, prompt, cont, trust, resume, dir, effort, agents, output :=
		&f.mode, &f.model, &f.prompt, &f.cont, &f.trust, &f.resume, &f.dir, &f.effort, &f.agents, &f.output
	rpcMode := &f.rpc
	if f.sessionDir != "" {
		// Named from where kyro was started, before -C moves it.
		if abs, err := filepath.Abs(f.sessionDir); err == nil {
			f.sessionDir = abs
		}
	}
	if *dir != "" {
		if err := os.Chdir(*dir); err != nil {
			return fmt.Errorf("cannot start in %s: %v", *dir, err)
		}
	}
	if f.command != nil {
		return f.command()
	}
	// kyro -w: into the worktree first, so the rest finds the session's
	// folder there. A start that fails leaves no new one behind.
	begun, worktreeWords := false, ""
	if f.worktree {
		words, undo, werr := enterWorktree(f)
		defer func() {
			if err != nil && !begun {
				undo()
			}
		}()
		if werr != nil {
			return werr
		}
		worktreeWords = words
		if f.prompt != "" || f.rpc || f.rc {
			fmt.Fprintln(os.Stderr, "  · "+words)
		}
	}
	// kyro --rc: the session runs in the background; this process settles
	// everything it may ask, starts it and gives the terminal back.
	if f.rc && f.bgChild == "" && !f.foreground {
		return runRemoteStart(f)
	}
	// A session without a screen: a background one (the child kyro --rc
	// started), or kyro --rc --fg in this terminal.
	rcChild := f.bgChild != "" && !f.bg // a kyro bg task's child is a -p run
	rcHeadless := rcChild || f.rc && f.foreground
	var plan *rcPlan
	runID := f.bgChild
	if rcChild {
		bg.IgnoreHangups() // a hang-up is never its end; SIGTERM is a stop request
		if b, err := os.ReadFile(filepath.Join(bg.RunFolder(runID), "first.txt")); err == nil {
			f.first = string(b)
			os.Remove(filepath.Join(bg.RunFolder(runID), "first.txt"))
		}
		defer func() {
			if err == nil {
				return
			}
			// The starting process prints why from this; never over the
			// folder of a session of the same conversation that runs (a
			// start that lost the race to it).
			if e, rerr := bg.Read(runID); rerr == nil && e.PID != os.Getpid() && bg.Live(e) {
				return
			}
			bg.WriteEnded(runID, bg.Ended{Why: err.Error(), By: "error", At: time.Now(), Exit: 1, Conversation: f.bgLog})
		}()
	} else if rcHeadless {
		if plan, err = prepareRemote(f); err != nil {
			return err
		}
		if plan.already != nil {
			return printAlready(os.Stdout, plan, f)
		}
		if err = plan.makeNew(); err != nil {
			return err
		}
		runID = plan.runID
		bg.Sweep()
		os.MkdirAll(bg.RunFolder(runID), 0o700)
		os.Remove(filepath.Join(bg.RunFolder(runID), "ended.json"))
		os.Remove(filepath.Join(bg.RunFolder(runID), "stop.json"))
		f.mode = plan.mode.String()
	}
	headless := *prompt != "" || *rpcMode || rcHeadless // no screen: trust settled up front, the model connected first
	if err := f.script.load(f.host); err != nil {
		return err
	}

	root, err := os.Getwd()
	if err != nil {
		return err
	}
	moveKeys()
	endOldHold()
	s, err := config.Load()
	if err != nil {
		return err
	}
	if err := f.script.clash(s.MCPServers); err != nil {
		return err
	}
	// --effort is for this session only: it goes to the agent, never into
	// the settings a later save writes.
	flagEffort, err := effortFor(s, *effort)
	if err != nil {
		return err
	}
	if *effort == "" {
		flagEffort = "" // none given
	}

	// Folder trust: headless needs it settled up front; the screen asks inside.
	// --untrusted reads none of the folder's own configuration and never
	// trusts it: a file the model writes there changes no later run.
	isTrusted := func() bool { return !f.untrusted && config.IsTrusted(root) }
	trusted := isTrusted()
	if headless && !trusted && !f.untrusted {
		if !*trust {
			return fmt.Errorf("this folder is not trusted yet: run kyro here once, or pass --trust")
		}
		config.Trust(root)
		trusted = true
	}

	// Model: the screen opens without one and connects inside.
	ref := s.Model
	if *modelFlag != "" {
		ref = parseModelFlag(*modelFlag, s)
	}
	// Kyro Cloud: a run without the screen asks the console beside
	// connecting the model (3 s at most), and waits for it only when no
	// fresh state is kept; the screen starts on the kept state and asks
	// right after.
	cloudAsked := make(chan cloudStart, 1)
	if headless {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cloudAsked <- cloudService(ctx, s, root)
		}()
	}
	// The screen opens at once and connects in the background; headless
	// runs connect first.
	needsModel := len(s.Providers) == 0
	var main agent.Model
	if needsModel {
		if headless {
			return errors.New("no model server is set up yet: run kyro once and connect one")
		}
	} else if headless {
		if main, err = startModel(s, *modelFlag); err != nil {
			return headlessConnectError(err)
		}
	}

	permMode := permission.Ask
	if m, ok := permission.ParseMode(s.Mode); ok {
		permMode = m
	}
	if *mode != "" {
		m, ok := permission.ParseMode(*mode)
		if !ok {
			return fmt.Errorf("unknown mode %q (ask, auto, bypass)", *mode)
		}
		permMode = m
	}

	config.MoveProjectData(root) // Windows: from the slug of the case it was first typed in
	config.EnsureFiles()         // Kyro's own files, made once
	slug := config.ProjectSlug(root)
	// Memory between conversations: <home>/memory (Kyro Desktop: Kyro
	// Code's when it shares with it), never in the system prompt. This
	// project's notes are in a folder of its own inside it; a worktree of
	// Kyro's has the memory of its project.
	memRoot := config.MemoryRoot(s)
	memProject := config.ProjectSlug(config.ProjectFolder(root))
	memDir := filepath.Join(memRoot, memProject)
	mergeDesktopMemory(memRoot)
	memStore := memory.Open(memRoot, memory.Options{Guard: func(text string) error { return tools.MemoryGuard(text) }})
	memoryMode := func() (on, auto bool) {
		on = s.MemoryOn() && !f.noMemory
		return on, on && s.MemoryAutoOn()
	}
	// takeMemorySwitches reads the memory switches as settings.json has them
	// now, at each new conversation (/new, a reopened one, rpc's new): kyro
	// memory on|off and kyro memory auto on|off in another terminal, or
	// Kyro Desktop's switches, reach a running session there. Memory is in
	// no prompt, so this changes none.
	takeMemorySwitches := func() {
		if fresh, err := config.Load(); err == nil {
			s.TakeMemorySettings(fresh)
		}
	}
	memCount := func() int { // yours and this project's, for the screen, by the files' names (nothing read)
		u, p := memStore.CountFiles(memProject)
		return u + p
	}
	oldNotes := ""
	if on, _ := memoryMode(); on {
		go memStore.Warm(memProject) // read beside the model's connect, not before the screen
		oldNotes = plainNotesLine(memory.PlainNotesOnce(memRoot))
	}
	shell := tools.DefaultShell()
	tools.ProbePlatform(shell) // found while the rest loads; the first prompt waits for it
	// MCP servers, skills, hooks and plugins: the user's always, the
	// project's once the folder is trusted. Servers connect in the background.
	ex := ext.New(root, config.Path("logs", slug), shell)
	defer ex.Close()
	importer := newImporter(s)
	ex.Installer = skillInstaller(importer)
	// The folder's own files count only once it is trusted.
	var customAgents []agent.CustomAgent
	agentsPrompt := func() string { return agent.AgentsPrompt(customAgents) }
	// loadSkills loads the plugins, skills, commands, guides and custom
	// agents, as a start, /reload, a trust and a skill turned on or off do:
	// it starts no MCP server and changes no hook. Loads one at a time.
	var skillsMu sync.Mutex
	var curCmds map[string]*commands.Command // the commands as last loaded
	loadSkills := func() map[string]*commands.Command {
		skillsMu.Lock()
		defer skillsMu.Unlock()
		trusted := isTrusted()
		projSkills, projCommands, projPlugins, projGuides, projAgents := "", "", "", "", ""
		if trusted {
			projSkills = filepath.Join(root, ".kyro", "skills")
			projGuides = filepath.Join(root, ".kyro", "guides")
			projCommands = filepath.Join(root, ".kyro", "commands")
			projPlugins = config.ProjectPluginsDir(root)
			projAgents = filepath.Join(root, ".kyro", "agents")
		}
		ex.Plugins.LoadWith(ext.LoadOptions{UserDir: config.PluginsDir(), ProjectDir: projPlugins, Shared: config.SharedPluginsDir(s),
			Disabled: s.PluginsDisabled, ProgramsOn: s.ProgramsOn, ProgramsFor: s.ProgramsOnFor})
		// Skills in the shared .agents/ folder of a trusted project load
		// too, below Kyro's own.
		cmdDirs := ex.Plugins.CommandDirs()
		skillSrcs := ex.Plugins.SkillSources()
		if trusted {
			skillSrcs = append([]ext.SkillSource{{Dir: filepath.Join(root, ".agents", "skills"), Source: "project (.agents)"}}, skillSrcs...)
		}
		// The other_skills folders come first, so every other place wins
		// over one of the same name there.
		skillSrcs = append(ext.OtherSkillSources(s.OtherSkills), skillSrcs...)
		cmds := commands.Load(config.Path("commands"), projCommands, cmdDirs...)
		ex.Skills.Load(config.SkillsDir(), projSkills, skillSrcs...)
		ex.Skills.SetDisabled(s.SkillsDisabled)
		ex.Guides.Load(config.GuidesDir(), projGuides, ex.Plugins.GuideSources()...)
		var agentProblems []string
		customAgents, agentProblems = agent.LoadAgents(append(ex.Plugins.AgentDirs(), config.Path("agents"), projAgents)...)
		for _, p := range agentProblems {
			ex.MCP.AddNotice("Agent file not loaded: " + p)
		}
		curCmds = cmds
		return cmds
	}
	lastNotes := "" // the instructions' name, as the screen shows it
	project := func() (notesName, notes, system string, rules config.Rules, cmds map[string]*commands.Command) {
		var userNotes string
		var projServers map[string]config.MCPServer
		var projHooks config.Hooks
		parents := ""
		if isTrusted() {
			notesName, notes, userNotes = agent.ProjectNotes(root, config.Path("KYRO.md"))
			parents = agent.ParentNotes(root)
			rules = config.WorktreeRules(root, config.ProjectRules(root))
			var perr error
			projServers, projHooks, perr = config.ProjectExtensions(root)
			if perr != nil { // the same files hold the rules: one notice says it
				ex.MCP.AddNotice(projectFileNotice(perr))
			}
		} else if b, err := os.ReadFile(config.Path("KYRO.md")); err == nil {
			userNotes = strings.TrimSpace(string(b))
		}
		rules.Allow = append(rules.Allow, s.Permissions.Allow...)
		rules.Ask = append(rules.Ask, s.Permissions.Ask...)
		rules.Deny = append(rules.Deny, s.Permissions.Deny...)
		// --allow and --deny: more rules, judged as the saved ones are.
		rules.Allow = append(rules.Allow, f.script.allow...)
		rules.Deny = append(rules.Deny, f.script.deny...)
		cmds = loadSkills()
		ex.Hooks.Set(s.Hooks.Append(projHooks).Append(ex.Plugins.Hooks()))
		ex.MCP.Start(s.MCPServers, "user")
		ex.MCP.Start(f.script.servers, "--mcp")
		ex.MCP.Start(projServers, "project")
		ex.Plugins.StartServers(ex.MCP)
		system = systemFor(root, shell, notesName, notes, parents, userNotes) + ex.Skills.Prompt() + agentsPrompt() + f.script.system()
		lastNotes = notesName
		return
	}
	// The system prompt again, when an instruction file changed: the notes
	// read afresh, nothing else restarted.
	rebuild := func() string {
		var nn, nt, un, parents string
		if isTrusted() {
			nn, nt, un = agent.ProjectNotes(root, config.Path("KYRO.md"))
			parents = agent.ParentNotes(root)
		} else if b, err := os.ReadFile(config.Path("KYRO.md")); err == nil {
			un = strings.TrimSpace(string(b))
		}
		return systemFor(root, shell, nn, nt, parents, un) + ex.Skills.Prompt() + agentsPrompt() + f.script.system()
	}
	// reloadSkills loads the skills again with the skill settings as
	// settings.json has them now (another process may have changed them),
	// for an agent whose skills' fingerprint changed or that was told of a
	// change here; it gives the system prompt they make.
	reloadSkills := func(ag *agent.Agent) string {
		if fresh, err := config.Load(); err == nil {
			s.TakeSkillSettings(fresh)
		}
		loadSkills()
		if ag != nil {
			ag.SetAgents(customAgents)
		}
		return rebuild()
	}
	// skillsPrint is what decides the skills a new conversation lists: the
	// skill settings, the folders of skills and of plugins, the SKILL.md
	// files loaded (names and times only).
	skillsPrint := func() string {
		skillRoots := []string{config.SkillsDir()}
		pluginRoots := []string{config.PluginsDir()}
		if d := config.SharedPluginsDir(s); d != "" {
			pluginRoots = append(pluginRoots, d)
		}
		if isTrusted() {
			skillRoots = append(skillRoots, filepath.Join(root, ".kyro", "skills"), filepath.Join(root, ".agents", "skills"))
			pluginRoots = append(pluginRoots, config.ProjectPluginsDir(root))
		}
		for _, src := range ext.OtherSkillSources(s.OtherSkills) {
			skillRoots = append(skillRoots, src.Dir)
		}
		for _, src := range ex.Plugins.SkillSources() {
			skillRoots = append(skillRoots, src.Dir)
		}
		return ext.SkillsFingerprint(config.SkillSettingsText(), skillRoots, pluginRoots, ex.Skills.List())
	}
	notesName, notes, system, rules, cmds := project()

	sessDir := config.Path("sessions", slug)
	if f.sessionDir != "" {
		sessDir = f.sessionDir // the program's own folder for this conversation
	}
	var log *session.Log
	var resumed []provider.Message
	startNotice, copyOf := "", ""
	switch {
	case rcHeadless:
		// The conversation the start chose: never a copy, never one open
		// elsewhere.
		path := f.bgLog
		if plan != nil {
			path = plan.log
		}
		if path == "" || path == "new" {
			return errors.New("no conversation was given to the background session")
		}
		if msgs, _ := session.Load(path); len(msgs) > 0 {
			resumed = msgs
		}
		if log, err = session.Append(path); err != nil {
			if errors.Is(err, session.ErrInUse) {
				return errors.New("this conversation is open in another Kyro Code: close it there, or kyro --rc --new for a fresh conversation")
			}
			return err
		}
	case f.resumeName != "":
		// kyro --resume <n|id|name>: that conversation, as /resume opens it.
		info, err := findConversation(sessDir, f.resumeName)
		if err != nil {
			return err
		}
		resumed, _ = session.Load(info.Path)
		if log, err = session.Append(info.Path); err != nil {
			if errors.Is(err, session.ErrInUse) {
				if e, ok := bg.HolderOf(info.Path); ok && e.Kind == bg.KindTask && e.ID != "" {
					return taskRuns(e)
				}
				return fmt.Errorf("“%s” is open in another Kyro window: close it there first, or kyro -c goes on in a copy", info.Title)
			}
			return err
		}
		copyOf = f.copyOf
	case *cont && f.sessionDir != "":
		// The folder's last conversation, or a new one when it has none;
		// never a copy of one another Kyro Code has open.
		if log, resumed, err = openInFolder(sessDir); err != nil {
			return err
		}
	case *cont:
		o, err := openLast(sessDir)
		if err != nil {
			return err
		}
		log, resumed, copyOf, startNotice = o.log, o.resumed, o.copyOf, o.notice
		if startNotice == copyNotice {
			startNotice = copyNoticeFor(copyOf)
		}
		if startNotice != "" && headless {
			fmt.Fprintln(os.Stderr, "  · "+startNotice)
		}
	}
	if log == nil && !f.script.noSave { // --no-save: a nil log, which writes nothing
		if log, err = session.New(sessDir); err != nil {
			return err
		}
	}
	if f.script.name != "" {
		log.Event("name", map[string]any{"name": f.script.name}) // as /name does
	}
	// A reopened session goes on at the reasoning level it last used.
	sessionEffort, effortNote := effortOnOpen(log, s.Effort, flagEffort)
	if effortNote != "" && headless {
		fmt.Fprintln(os.Stderr, "  · "+effortNote)
	}
	cur := log // the conversation's log: /new and /resume change it
	defer func() { cur.Close() }()
	defer tools.StopAllJobs()
	defer tools.CloseBrowsers()
	defer lsp.StopAll()

	// This process in the registry of Kyro Code processes, so kyro ps,
	// kyro --rc and kyro --kill know what runs and where.
	entry := bg.Entry{Kind: bg.KindScreen, Folder: root, Host: f.host, State: bg.StateIdle}
	if log != nil {
		entry.Conversation.Log = absPath(log.Path)
	}
	switch {
	case rcHeadless:
		entry.Kind, entry.ID, entry.Foreground, entry.State = bg.KindRemote, runID, f.foreground, bg.StateStarting
	case *rpcMode:
		entry.Kind = bg.KindRPC
	case headless:
		entry.Kind = bg.KindTask
	}
	if f.bg {
		entry.ID, entry.State, entry.Mode = runID, bg.StateWorking, permMode.String()
		entry.Model, entry.ModelName = main.Provider+"/"+main.Info.ID, main.Info.Shown()
		entry.Conversation.Title = taskTitle(f)
		f.bgEnd = bg.Ended{Conversation: entry.Conversation.Log, Title: entry.Conversation.Title, Folder: root}
	}
	if rcHeadless || f.bg {
		if bg.ConsoleHidden() {
			entry.Console = "hidden"
		}
		if os.Getenv("KYRO_BG_JOB") == "inside" {
			entry.Job = "inside"
		}
	}
	// The marks the start gave a background session are its own: the
	// programs it starts (a kyro --rc a tool runs among them) never take them.
	os.Unsetenv("KYRO_BG")
	os.Unsetenv("KYRO_BG_JOB")
	reg, _ := bg.Register(entry, version.Version)
	defer reg.Close()
	begun = true
	if headless {
		// Nobody is asked what becomes of its worktree: it stays.
		defer func() {
			if w := keptWords(root); w != "" {
				fmt.Fprintln(os.Stderr, "  · "+w)
			}
		}()
	}
	if rcChild {
		// A start that fails from here says why in the entry too.
		defer func() {
			if err != nil {
				reg.Set(func(e *bg.Entry) { e.State, e.Error = bg.StateError, err.Error() })
			}
		}()
	}

	webClient := web.New(webOptions(s))
	var cloudNow cloudStart
	if headless {
		// The state last answered, when it is fresh, as the screen starts
		// on it: a slow or unreachable console never holds up a run whose
		// model is elsewhere. Only with nothing kept does the run wait
		// (3 s at most) for the console's answer.
		if kept, ok := cloudKept(s, root); ok {
			cloudNow = kept
		} else {
			cloudNow = <-cloudAsked
		}
	} else {
		cloudNow = cloudCached(s, root)
	}
	cfg := agent.Config{
		Root: root, Main: main, Effort: sessionEffort, ContextLimit: s.ContextLimit,
		Mode: permMode, Rules: permission.Rules{Allow: rules.Allow, Ask: rules.Ask, Deny: rules.Deny},
		AllowDisasters: s.AllowDisasters, Web: webClient,
		Snap: snapshot.OpenWith(root, config.Path("snapshots", slug), snapshot.Options{Exclude: s.SnapshotExclude, MaxFile: int64(s.SnapshotMaxFileMB) << 20}), Log: log, Commands: cmds,
		// RPC asks the program, unless nobody answers there (--unattended).
		Headless: headless && (!*rpcMode || f.unattended), StaysOpen: *rpcMode && f.unattended, Untrusted: f.untrusted,
		System: system, Checks: agent.ChecksFromNotes(notes),
		MemDir: memDir, SessionsDir: sessDir, TmpDir: config.Path("tmp", slug), Shell: shell, KyroHome: config.Dir(),
		InstructionFiles: func() []string {
			if f.untrusted {
				return []string{config.Path("KYRO.md")} // only the user's own
			}
			return agent.InstructionFiles(root, config.Path("KYRO.md"))
		},
		Format: s.FormatAfterEdit, Formatters: s.Formatters,
		MCPTools: s.MCPTools, MCPConfigured: len(ex.MCP.Status()) > 0,
		Rebuild:      rebuild,
		MaxSubagents: s.Subagents(), Ext: ex,
		ApprovalsFile: config.Path("approvals", slug+".json"), CopyOf: copyOf, PlanReview: s.PlanReview, ReservedPorts: s.ReservedPorts,
		GoalTurns: s.GoalTurns, Options: s.Options, Codemode: s.Codemode, Answer: f.script.answer,
		Memory: memStore, MemProject: memProject, MemoryMode: memoryMode,
		SkillsFingerprint: skillsPrint, ReloadSkills: reloadSkills,
		Cloud: newCloudLive(cloudNow, s), CloudCaps: cloudNow.caps,
		// Language servers start on first use, and only in a trusted folder.
		LSP: lsp.NewManager(root, lsp.Options{Allow: isTrusted}),
	}
	// Jobs left running when this process is asked to stop go in the
	// project's left file, for the next Kyro Code here to take over; with
	// --session-dir in that folder's own (each console chat of the
	// kyro-agent service keeps its jobs: review S2).
	tools.SetLeftFile(tools.LeftFileFor(config.Path("run", "left"), slug, f.sessionDir))
	go tools.SweepScratch(cfg.TmpDir)
	defer tools.CloseHosts()
	if f.host != "" {
		h, err := tools.ParseHost(f.host, cfg.TmpDir)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = h.Connect(ctx)
		cancel()
		if err != nil {
			h.Close()
			return fmt.Errorf("cannot work on %s: %v", f.host, err)
		}
		cfg.Host = h
	}
	if oldNotes != "" {
		if headless {
			fmt.Fprintln(os.Stderr, "  · "+oldNotes)
		}
		startNotice = joinNotes(startNotice, oldNotes)
	}
	var sandboxNotes []string
	cfg.Sandbox, sandboxNotes = sandboxFor(s, f, root, cfg.TmpDir)
	for _, n := range sandboxNotes {
		if headless {
			fmt.Fprintln(os.Stderr, "  ! "+n)
		}
		startNotice = joinNotes(startNotice, n)
	}
	if *agents >= 0 {
		cfg.MaxSubagents = min(*agents, 8)
		limit := cfg.MaxSubagents // a Kyro console's number is held to it too
		cfg.AgentsCap = &limit
	}
	if f.goalTurns >= 0 && headless {
		cfg.GoalTurns = &f.goalTurns
	}
	// The subagent model: --sub-model for this run, else the saved one; one
	// chosen in the session takes their place. A model name alone, there
	// or in a custom agent's file, is on the main model's server.
	subs := newSubChoice(s, f.subModel, ref.Provider)
	cfg.SubagentRef = subs.get().String()
	cfg.Connect = func(ctx context.Context, name string) (agent.Model, error) {
		return connectModel(s, parseModelFlag(name, s))
	}
	cfg.Qualify = func(name, server string) string { return parseModelOn(name, s, server).String() }

	if *rpcMode {
		cfg.Vision, cfg.Subagent, _, _ = helperModels(s, subs, main)
		return runRPC(cfg, customAgents, resumed, func() (*session.Log, error) {
			takeMemorySwitches() // a new conversation: the memory switches as they are now
			l, err := session.New(sessDir)
			if err == nil {
				cur = l // closed at the end, as the screen's /new is (the one before it is closed by SetLog)
			}
			return l, err
		}, os.Stdin, os.Stdout)
	}
	if headless && !rcHeadless {
		cfg.Vision, cfg.Subagent, _, _ = helperModels(s, subs, main)
		if *output == "stream-json" {
			err = runStreamJSON(cfg, *prompt, resumed, customAgents, os.Stdout)
		} else {
			err = runHeadless(cfg, *prompt, resumed, *output == "json", customAgents)
		}
		if f.bg { // nobody watches it, so its end is news
			title := "Kyro finished a background task"
			if err != nil {
				title = "A background task did not finish well"
			}
			ex.Hooks.Attention(title, taskTitle(f), nil)
		}
		return err
	}

	if rcHeadless {
		cfg.Vision, cfg.Subagent, _, _ = helperModels(s, subs, main)
		cfg.Headless = false // the page answers its questions
	}
	bridge := tui.NewBridge()
	cfg.Wakes = true // the screen wakes Kyro when background work ends
	a := agent.New(cfg, bridge)
	a.SetAgents(customAgents)
	a.TakeLeftJobs() // what an earlier Kyro Code here left running is this one's to read and stop
	resumeNote, resumeSuggest := "", ""
	if resumed != nil {
		a.LoadMessages(resumed)
		r := a.Resume()
		resumeNote = r.Notice()
		resumeNote = joinNotes(resumeNote, effortNote)
		if r.Phase != "" && !r.Elsewhere {
			// The suggestion under it shows the key that takes it.
			resumeSuggest = "carry on with the workflow"
		}
	}
	var locals []tui.LocalServer
	if needsModel {
		for _, f := range provider.DetectLocal(800 * time.Millisecond) {
			locals = append(locals, tui.LocalServer{Name: f.Preset.Name, URL: f.Preset.BaseURL, ID: f.Preset.ID, Models: len(f.Models)})
		}
	}
	// What was at work when the screen closed is kept in the log, before
	// the deferred calls stop it: a reopened workflow says what stopped.
	defer func() {
		if c, busy := a.AtClose(); busy {
			cur.Event("closed", c)
		}
	}()
	opts := tui.Options{
		ResumeNote: resumeNote, ResumeSuggest: resumeSuggest,
		FullWindow: s.Screen != "classic",
		Agent:      a, Root: root, Settings: s, Commands: cmds, Version: version.Version,
		NotesName: notesName, MemoryCount: memCount(), MemDir: memDir, Memory: memStore, MemProject: memProject, NoMemory: f.noMemory, Importer: importer, MCPCount: 1, Ext: ex, FirstMessage: f.first,
		Untrusted: !trusted, NeedsModel: needsModel, Locals: locals, Resumed: resumed != nil, StartNotice: startNotice, WorktreeNote: worktreeWords,
		OpenResume: *resume && f.resumeName == "", UpdateCheck: updateCheck(newUpdater(s)), AgentsFlag: *agents >= 0,
		Registry: reg,
		OnTrust: func() (tui.TrustResult, error) {
			if err := config.Trust(root); err != nil {
				return tui.TrustResult{}, err
			}
			nn, nt, sys, rl, cm := project()
			a.SetAgents(customAgents)
			a.UpdateProject(sys, permission.Rules{Allow: rl.Allow, Ask: rl.Ask, Deny: rl.Deny}, agent.ChecksFromNotes(nt))
			return tui.TrustResult{Commands: cm, NotesName: nn, MemoryCount: memCount()}, nil
		},
		Reload: func() (tui.Reloaded, error) {
			// What a fresh start would load: settings.json's servers, hooks,
			// rules and plugin choices, then every folder again.
			fresh, err := config.Load()
			if err != nil {
				return tui.Reloaded{}, err
			}
			s.TakeExtensions(fresh)
			ex.MCP.BeginReload()
			nn, nt, sys, rl, cm := project()
			rep := ex.MCP.EndReload()
			a.DropTools(rep.ToolsGone)
			a.SetAgents(customAgents)
			a.UpdateProject(sys, permission.Rules{Allow: rl.Allow, Ask: rl.Ask, Deny: rl.Deny}, agent.ChecksFromNotes(nt))
			return tui.Reloaded{Commands: cm, NotesName: nn, MemoryCount: memCount(), MCP: rep}, nil
		},
		// A skill turned on or off or installed here (saved first): loaded
		// again, no server or hook changed; the next new conversation lists it.
		ReloadSkills: func() (tui.Reloaded, error) {
			a.SkillsChanged()
			skillsMu.Lock()
			cm := curCmds
			skillsMu.Unlock()
			return tui.Reloaded{Commands: cm, NotesName: lastNotes, MemoryCount: memCount()}, nil
		},
		Reconnect:       func() (agent.Model, error) { return startModel(s, *modelFlag) },
		Connect:         connectOrNil(needsModel, func() (agent.Model, error) { return startModel(s, *modelFlag) }),
		ConnectName:     startServerName(s, *modelFlag),
		Helpers:         func(m agent.Model) { refreshHelpers(a, s, subs, m) },
		ConnectSubagent: func(c *tui.ModelChoice) (*agent.Model, error) { return chooseSubagent(s, subs, c) },
		ListModels:      func(ctx context.Context) []tui.ModelChoice { return listModels(ctx, s) },
		UseModel: func(c tui.ModelChoice) (agent.Model, error) {
			m, err := connectModel(s, config.ModelRef{Provider: c.Provider, Model: c.Info.ID})
			if err == nil {
				s.Model = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
				s.Save()
			}
			return m, err
		},
		LoadModel: func(ctx context.Context, c tui.ModelChoice, progress func(string)) error {
			return loadModel(ctx, s, c, progress)
		},
		SetVision: func(c tui.ModelChoice) error {
			s.VisionModel = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
			return s.Save()
		},
		Connections: func(ctx context.Context) []tui.ConnRow { return connections(ctx, s, webClient) },
		// Kyro Cloud asked again (a sign-in, a sign-out, /reload, a call
		// that found it off): the calls follow at once, the tool list at
		// the next fresh start.
		Cloud: cloudNow.status,
		CloudRefresh: func(ctx context.Context) cloud.Status {
			c := cloudService(ctx, s, root)
			a.SetCloud(c.svc, c.st, c.caps)
			return c.status
		},
		Web:         webClient,
		SessionsDir: sessDir,
		NewSession: func() error {
			takeMemorySwitches() // a new conversation: the memory switches as they are now
			l, err := session.New(sessDir)
			if err != nil {
				return err
			}
			a.SetLog(l)
			cur = l
			if e := a.Effort(); e != s.Effort {
				l.Effort(e) // the new conversation goes on at it, reopened as well
			}
			return nil
		},
		Resume: func(path string) (string, error) {
			takeMemorySwitches() // the reopened conversation goes on with the switches as they are now
			msgs, err := session.Load(path)
			if err != nil {
				return "", err
			}
			// The reopened conversation goes on in its own file.
			l, err := session.Append(path)
			if err != nil {
				return "", err
			}
			a.Reset()
			a.SetLog(l)
			cur = l
			a.LoadMessages(msgs)
			r := a.ResumeFrom(path)
			level, effortNote := effortOnOpen(l, s.Effort, flagEffort)
			a.RestoreEffort(level)
			title := "the session"
			for _, m := range msgs {
				if t, ok := m.Content.(string); ok && m.Role == "user" && !strings.HasPrefix(t, "[") {
					title = "“" + strings.SplitN(strings.TrimSpace(t), "\n", 2)[0] + "”"
					break
				}
			}
			if r := []rune(title); len(r) > 70 {
				title = string(r[:69]) + "…”"
			}
			line := reopenedLine(title, len(msgs), r)
			if effortNote != "" {
				line += " " + effortNote
			}
			return line, nil
		},
		TestServer: func(ctx context.Context, kind, base, key string) ([]provider.ModelInfo, error) {
			return provider.NewKind(kind, base, key).Models(ctx)
		},
		SaveAgents: func(n int) {
			s.SetSubagents(n)
			s.Save()
		},
		SaveMode: func(m permission.Mode) { saveMode(s, m) },
		Left: func(w tui.Left) {
			left = &leaving{root: root}
			if w.Worktree {
				left.next = nextArgs(f, w, a, s, cur.Path)
			}
		},
	}
	if rcHeadless {
		return runHeadlessRemote(bridge, opts, f, runID, plan)
	}
	// The screen quits on a hang-up; the ones after it must not stop the
	// calls above.
	catchHangups()
	return runScreen(bridge, opts)
}

// runScreen shows the session: the terminal's screen, or Kyro Desktop's
// window for a session core (desktop.go, built with the desktop tag).
var runScreen = tui.Run

// absPath is path made absolute, as the registry keeps it.
func absPath(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return path
}

// headlessConnectError is why a run without the screen has no model, in
// words for where it runs: no screen to pick a model in, or to sign in.
func headlessConnectError(err error) error {
	switch {
	case errors.Is(err, config.ErrNoModel):
		var nm *config.NoModel
		if errors.As(err, &nm) && error(nm) != config.ErrNoModel {
			return fmt.Errorf("%s Run kyro and pick a model with /model, or pass --model.", nm.Text)
		}
		return errors.New("No model is chosen. Run kyro and pick one with /model, or pass --model.")
	case strings.HasPrefix(provider.SignInLine(err), "Kyro Cloud"):
		return err // the console's own line: nothing to sign in to
	case provider.SignInLine(err) != "":
		return fmt.Errorf("%v Without the screen, kyro login signs in.", err)
	}
	return err
}

// saveMode keeps m as the default mode. Bypass is for one session only:
// choosing it leaves the default, in memory and on file, as the Ask or
// Auto it was, so /settings never shows Bypass as the default.
func saveMode(s *config.Settings, m permission.Mode) {
	if m == permission.Full {
		return
	}
	s.Mode = m.String()
	s.Save()
}

// effortFor is the session's reasoning level: the --effort flag, else the
// saved one. The settings are not changed. The flag takes "default" or a
// level's plain name, lower-cased and sent as it is: each model names its
// own levels, so only an empty or malformed one is refused.
func effortFor(s *config.Settings, flagValue string) (string, error) {
	if flagValue == "" {
		return s.Effort, nil
	}
	level := strings.ToLower(strings.TrimSpace(flagValue))
	if !reLevel.MatchString(level) {
		return "", fmt.Errorf("%q is not a reasoning level: give default, or one word of letters, digits, - or _ (/effort lists the model's own levels)", flagValue)
	}
	return level, nil
}

// reLevel is a reasoning level's plain name.
var reLevel = regexp.MustCompile(`^[a-z0-9_-]+$`)

// parseModelFlag reads a model the user named, "provider/model" or a model
// alone on the saved model's server.
func parseModelFlag(v string, s *config.Settings) config.ModelRef {
	return parseModelOn(v, s, s.Model.Provider)
}

// parseModelOn reads a model the user named, "provider/model" or a model
// alone on server ("": the saved model's). A name whose first part is no
// server of the settings is a model alone: "Qwen/Qwen3-8B".
func parseModelOn(v string, s *config.Settings, server string) config.ModelRef {
	if p, m, ok := strings.Cut(v, "/"); ok {
		if _, found := s.Provider(p); found {
			return config.ModelRef{Provider: p, Model: m}
		}
	}
	if server == "" {
		server = s.Model.Provider
	}
	if _, ok := s.Provider(server); !ok || server == "" {
		// Not a server set up: the one a start takes a model from, when
		// there is one.
		if p, ok := startServer(s); ok {
			server = p.Name
		}
	}
	return config.ModelRef{Provider: server, Model: v}
}

func clientFor(p config.Provider, s *config.Settings) *provider.Client {
	key, _ := p.Key()
	c := provider.NewKind(p.Kind, p.BaseURL, key)
	c.IdleTimeout = time.Duration(s.IdleTimeoutSec) * time.Second
	c.Preset = p.Preset // a Kyro console's requests leave the reply the rest of the context
	if usesSignIn(p) {
		c.HTTP.Transport = signin.For(p.Name).Wrap(c.HTTP.Transport, c.BaseURL)
	}
	if isCloud(p) {
		// Kyro Cloud: its console's sign-in; Sparky runs many at once.
		c.HTTP.Transport = signin.For(p.Via).Wrap(c.HTTP.Transport, c.BaseURL)
		c.MarkSideBySide()
	}
	return c
}

// usesSignIn reports a Kyro console whose requests carry its sign-in with
// a Kyro account: one with no key, signed in or not yet (it may sign in
// while Kyro runs, and says to sign in until it has). A key, where one is
// set, is what it uses.
func usesSignIn(p config.Provider) bool {
	return p.Preset == kyroPreset && p.KeyName == "" && p.KeyEnv == ""
}

// kyroPreset is the Kyro console's preset id.
const kyroPreset = "kyro"

// connectModel connects to a provider and reads the model's details. No
// server named is no model chosen (config.ErrNoModel); a server named that
// is not set up any more says so in the same kind of words: neither is
// mended by kyro setup, which a start with no server at all opens anyway.
func connectModel(s *config.Settings, ref config.ModelRef) (agent.Model, error) {
	if ref.Provider == "" {
		return agent.Model{}, config.ErrNoModel
	}
	p, ok := s.Provider(ref.Provider)
	if !ok {
		return agent.Model{}, serverGone(ref.Provider)
	}
	c := clientFor(p, s)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	models, err := c.Models(ctx)
	if err != nil {
		if provider.SignInLine(err) != "" {
			return agent.Model{}, err // it answered: the sign-in is what to fix
		}
		if e := cloudModelsError(p, err); isCloud(p) && e != nil {
			return agent.Model{}, e
		}
		return agent.Model{}, fmt.Errorf("%s does not answer (%w).", p.Name, err)
	}
	info := provider.ModelInfo{ID: ref.Model}
	found := false
	for _, m := range models {
		if m.ID == ref.Model {
			info, found = m, true
		}
	}
	if !found {
		if ref.Model == "" {
			// No model named: the one the server runs now, never one it
			// would load for the first message.
			m, ok := provider.RunningModel(models)
			if !ok {
				return agent.Model{}, config.ErrNoModel
			}
			info = m
		} else if len(models) > 0 {
			var ids []string
			for _, m := range models {
				ids = append(ids, m.ID)
			}
			return agent.Model{}, fmt.Errorf("%s has no model %q; it has: %s", p.Name, ref.Model, strings.Join(ids, ", "))
		}
	}
	// Reasoning goes back as reasoning_content to an OpenAI-compatible server
	// only, from the first call when the model's row says it thinks;
	// Anthropic's signed thinking goes back in its own blocks.
	c.SendReasoning = c.Kind != provider.KindAnthropic && provider.ReasoningBack(info)
	// A Kyro console says whose key this is: a member's requests run one at
	// a time on every model, so helpers wait in Kyro. Read on every
	// connection, a reconnection included; without an answer the plan is
	// the card's.
	c.ReadRole(ctx)
	return agent.Model{Provider: p.Name, Client: c, Info: info}, nil
}

// serverGone is the saved model's server not set up any more: a model is
// to be chosen, in the words that say why.
func serverGone(name string) error {
	return &config.NoModel{Text: name + " is not set up any more.", Hint: "Pick a model with /model."}
}

// startServer is the server a start takes a model from when none is
// usable: the one the saved model names, while it is set up, else the only
// server, else the only Kyro console. ok is false when there are several
// to choose from.
func startServer(s *config.Settings) (config.Provider, bool) {
	if p, ok := s.Provider(s.Model.Provider); ok && s.Model.Provider != "" {
		return p, true
	}
	if len(s.Providers) == 1 {
		return s.Providers[0], true
	}
	if ks := kyroServers(s); len(ks) == 1 {
		return ks[0], true
	}
	return config.Provider{}, false
}

// chooseStart is the model a start connects when the saved one is not
// usable (config.UsableModel): the model loaded now on startServer's
// server, read from its list. With none loaded, or several servers to
// choose from, it is config.ErrNoModel, and the screen asks which; a model
// is never loaded by a start. A saved model whose server is gone says so.
func chooseStart(s *config.Settings) (config.ModelRef, error) {
	none := config.ErrNoModel
	if n := s.Model.Provider; n != "" {
		if _, ok := s.Provider(n); !ok {
			none = serverGone(n)
		}
	}
	p, ok := startServer(s)
	if !ok {
		return config.ModelRef{}, none
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	models, err := clientFor(p, s).Models(ctx)
	if err != nil {
		if provider.SignInLine(err) != "" {
			return config.ModelRef{}, err
		}
		return config.ModelRef{}, fmt.Errorf("%s does not answer (%w).", p.Name, err)
	}
	m, ok := provider.RunningModel(models)
	if !ok {
		return config.ModelRef{}, none
	}
	return config.ModelRef{Provider: p.Name, Model: m.ID}, nil
}

// startModel connects the model a start uses: flag's (--model), else the
// saved one when it is usable, else chooseStart's, which is saved so the
// next start has it.
func startModel(s *config.Settings, flag string) (agent.Model, error) {
	if flag != "" {
		return connectModel(s, parseModelFlag(flag, s))
	}
	if config.UsableModel(s) {
		return connectModel(s, s.Model)
	}
	ref, err := chooseStart(s)
	if err != nil {
		return agent.Model{}, err
	}
	m, err := connectModel(s, ref)
	if err != nil {
		return m, err
	}
	s.Model = ref
	s.Save()
	return m, nil
}

// startServerName is the server a start connects, for the screen's
// "connecting to" ("" when it is not known before the start chooses).
func startServerName(s *config.Settings, flag string) string {
	if flag != "" {
		return parseModelFlag(flag, s).Provider
	}
	if config.UsableModel(s) {
		return s.Model.Provider
	}
	if p, ok := startServer(s); ok {
		return p.Name
	}
	return ""
}

// subChoice is the subagent model of a run: --sub-model, else the saved
// one, until one is chosen in the session. The flag is never saved.
type subChoice struct {
	mu  sync.Mutex
	ref config.ModelRef
}

// newSubChoice starts a run's choice; server is the server of the run's
// main model, where a model named alone by --sub-model is.
func newSubChoice(s *config.Settings, flagValue, server string) *subChoice {
	c := &subChoice{ref: s.SubagentModel}
	if flagValue != "" {
		c.ref = parseModelOn(flagValue, s, server)
	}
	return c
}

func (c *subChoice) get() config.ModelRef {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ref
}

func (c *subChoice) set(ref config.ModelRef) {
	c.mu.Lock()
	c.ref = ref
	c.mu.Unlock()
}

// whileChosen runs f while ref is still the choice, reporting whether it
// did; a choice made meanwhile waits for f to end.
func (c *subChoice) whileChosen(ref config.ModelRef, f func()) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ref != ref {
		return false
	}
	f()
	return true
}

// helperModels connects the models helpers use beside main: the vision
// model, for a main model that cannot see, and ref, the run's subagent
// model as it is chosen now; err says why that one could not be connected.
func helperModels(s *config.Settings, subs *subChoice, main agent.Model) (vision, sub *agent.Model, ref config.ModelRef, err error) {
	if main.Client != nil {
		vision = pickVision(s, main)
	}
	ref = subs.get()
	if ref.Model == "" {
		return vision, nil, ref, nil
	}
	sm, err := connectModel(s, ref)
	if err != nil {
		return vision, nil, ref, err
	}
	return vision, &sm, ref, nil
}

// refreshHelpers connects the helpers' models for main (helperModels) and
// hands them to a. The subagent model goes in only while it is still the
// run's choice: one chosen while it was being connected, Same as main
// included, is handed in by that choice, and no model goes in under
// another's name.
func refreshHelpers(a *agent.Agent, s *config.Settings, subs *subChoice, main agent.Model) {
	v, sub, ref, err := helperModels(s, subs, main)
	a.SetVisionModel(v)
	subs.whileChosen(ref, func() { a.SetSubagent(ref.String(), sub, err) })
}

// chooseSubagent makes c the run's subagent model (nil: the main model's)
// and connects it.
func chooseSubagent(s *config.Settings, subs *subChoice, c *tui.ModelChoice) (*agent.Model, error) {
	if c == nil {
		subs.set(config.ModelRef{})
		return nil, nil
	}
	ref := config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
	subs.set(ref)
	m, err := connectModel(s, ref)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func pickVision(s *config.Settings, main agent.Model) *agent.Model {
	if main.Info.Vision {
		return nil
	}
	if s.VisionModel.Model != "" {
		if v, err := connectModel(s, s.VisionModel); err == nil {
			return &v
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var own []config.Provider
	for _, p := range s.AllProviders() {
		if !isCloud(p) {
			own = append(own, p) // Kyro Cloud sees pictures only when chosen for it: its models are not even asked
		}
	}
	for _, c := range modelsOf(ctx, s, own) {
		if c.Info.Vision && !c.Info.NotLoaded() {
			if v, err := connectModel(s, config.ModelRef{Provider: c.Provider, Model: c.Info.ID}); err == nil {
				return &v
			}
		}
	}
	return nil
}

func listModels(ctx context.Context, s *config.Settings) []tui.ModelChoice {
	return modelsOf(ctx, s, s.AllProviders())
}

// modelsOf are the chat models of the providers given, as /model lists them.
func modelsOf(ctx context.Context, s *config.Settings, providers []config.Provider) []tui.ModelChoice {
	var out []tui.ModelChoice
	for _, p := range providers {
		c := clientFor(p, s)
		ms, err := c.Models(ctx)
		if err != nil {
			continue // Kyro Cloud signed out or switched off is not listed
		}
		console := p.Preset == kyroPreset && p.Kind != provider.KindAnthropic
		member := c.Role() == provider.RoleMember // the role GET /me last gave, for this console's address
		for _, m := range ms {
			if !m.Chat() {
				continue // a row of pictures or songs
			}
			if isCloud(p) {
				console, member = false, false
				if !strings.HasPrefix(m.Description, kyroCloudName) {
					m.Description = strings.TrimSuffix(kyroCloudName+" · "+m.Description, " · ")
				}
			}
			out = append(out, tui.ModelChoice{Provider: p.Name, Info: m, Console: console, Member: member})
		}
	}
	return out
}

func connections(ctx context.Context, s *config.Settings, w *web.Client) []tui.ConnRow {
	var rows []tui.ConnRow
	for _, p := range s.AllProviders() {
		if isCloud(p) {
			rows = append(rows, cloudRow(ctx, p, s))
			continue
		}
		c := clientFor(p, s)
		kind := "OpenAI-compatible"
		if pre, ok := provider.PresetByID(p.Preset); ok && p.Preset != provider.CustomPreset.ID {
			kind = pre.Name
		} else if p.Kind == provider.KindAnthropic {
			kind = "Anthropic"
		}
		row := tui.ConnRow{Name: p.Name, Kind: kind, Address: p.BaseURL, Account: keyState(p)}
		if d, err := c.Ping(ctx); err == nil {
			row.OK, row.Ping = true, fmt.Sprintf("%d ms", d.Milliseconds())
			if usesSignIn(p) && signin.SignedIn(p.Name) {
				signin.For(p.Name).Me(ctx, c.HTTP) // who is signed in, as the console says now
				row.Account = keyState(p)
			}
			if ms, err := c.Models(ctx); err == nil {
				var ids []string
				for _, m := range ms {
					ids = append(ids, m.ID)
				}
				row.Detail = "models: " + strings.Join(ids, ", ")
				if len(ms) > 0 && ms[0].Context > 0 {
					row.Detail += fmt.Sprintf(" · context %d read from the server", ms[0].Context)
				}
			}
		} else {
			row.Ping = "—"
			row.Detail = err.Error()
		}
		if p.Preset == kyroPreset && !usesSignIn(p) {
			row.Detail += " · Kyro Cloud: sign in with your Kyro account instead of a key to use it"
		}
		rows = append(rows, row)
	}
	// Web search: the console's free search first, Exa only as the fallback.
	rows = append(rows, tui.ConnRow{Name: "Web search", Kind: "free, Exa only as the fallback", Address: strings.Join(w.Sources(), " → "),
		Account: "no key needed", OK: true, Ping: "—", Detail: "pages are read directly; Exa only for a page that will not load or a public PDF"})
	state, ping, err := w.Status(ctx)
	er := tui.ConnRow{Name: "Exa", Kind: "web search and fetch fallback", Address: web.DefaultExaURL, Account: state, OK: err == nil}
	if err == nil {
		er.Ping = fmt.Sprintf("%d ms", ping.Milliseconds())
	} else {
		er.Ping = "—"
		er.Detail = "search and web_fetch still work without it"
	}
	return append(rows, er)
}

// keyState says which key a server uses, masked, or which one is missing;
// for a Kyro console signed in, who is signed in and when the sign-in ends.
func keyState(p config.Provider) string {
	if isCloud(p) {
		return keyState(config.Provider{Name: p.Via, Preset: kyroPreset}) // its console's sign-in
	}
	if usesSignIn(p) {
		if st := signin.Status(p.Name); st != "" {
			return st
		}
		return "not signed in and no key: sign in with /connect or kyro login"
	}
	k, held := p.Key()
	if k != "" {
		return "key " + config.Mask(k)
	}
	switch {
	case held != "":
		return "no key: $" + held + " is not sent in plain text to a host off the local network; set a key for this server under Servers and keys"
	case p.KeyEnv != "":
		return "no key: " + p.KeyEnv + " is not set"
	case p.KeyName != "":
		return "no key: " + p.KeyName + " is not in the key store"
	}
	return "no key needed"
}

func askTrust(root string) error {
	detail := tui.Dim(root) + "\n\n" +
		"  Kyro will read files and run commands here, and edit them when you allow it.\n" +
		"  Files in this folder (KYRO.md, AGENTS.md, CLAUDE.md, .kyro/settings.json, .kyro/commands) can change what Kyro does."
	if r := config.RiskyRoot(root); r != "" {
		detail += "\n\n  " + tui.Warn("! "+r+" Better to start Kyro inside a project folder.")
	}
	fmt.Println()
	i, err := tui.Choose("Do you trust the files in this folder?", detail, []string{"Yes, trust this folder", "No, exit"}, nil)
	if err != nil {
		return err
	}
	if i != 0 {
		return tui.ErrCancelled
	}
	return config.Trust(root)
}

// projectFileNotice says that a project settings file is not used.
func projectFileNotice(err error) string {
	return "Not used until fixed: " + strings.ReplaceAll(err.Error(), "\n", "; ") + ". Its rules, MCP servers and hooks are left out"
}

// connectOrNil gives the background connection only when a server is set up.
func connectOrNil(needsModel bool, f func() (agent.Model, error)) func() (agent.Model, error) {
	if needsModel {
		return nil
	}
	return f
}

// plainNotesLine tells, once, that the notes saved before v0.1.81 are no
// longer read in every conversation ("" for none).
func plainNotesLine(n int) string {
	if n == 0 {
		return ""
	}
	what := "1 memory note saved before Kyro 0.1.81 is"
	if n > 1 {
		what = fmt.Sprintf("%d memory notes saved before Kyro 0.1.81 are", n)
	}
	where := "/memory moves a note there"
	if product.Get().ID == product.KyroDesktop.ID {
		where = "Settings › Memory lists them"
	}
	return what + " no longer read in every conversation, only when a message names what one is about: a rule among them (\"use pnpm\") belongs in KYRO.md, and " + where + "."
}

// mergeDesktopMemory copies Kyro Desktop's own memory notes into the memory
// it shares with Kyro Code, once (memory.Merge marks its folder .shared when
// done); only Kyro Desktop, and only when it shares. The originals stay.
func mergeDesktopMemory(memRoot string) {
	own := config.Path("memory")
	if product.Terminal() || filepath.Clean(own) == filepath.Clean(memRoot) {
		return
	}
	if _, err := os.Stat(filepath.Join(own, ".shared")); err == nil {
		return
	}
	if st, err := os.Stat(own); err != nil || !st.IsDir() {
		return
	}
	n, err := memory.Merge(own, memRoot)
	switch {
	case err != nil:
		fmt.Fprintln(os.Stderr, "  ! Kyro Desktop's memory notes could not join Kyro Code's: "+err.Error())
	case n > 0:
		fmt.Fprintf(os.Stderr, "  · %d memory notes of Kyro Desktop joined Kyro Code's memory (%s).\n", n, memRoot)
	}
}

// systemFor is the system prompt with the project's instructions and those
// of the folders above it.
func systemFor(root, shell, notesName, notes, parents, userNotes string) string {
	if parents != "" {
		if notes == "" {
			notesName, notes = "the folders above", parents
		} else {
			notes = parents + "\n\n## This project's own (" + notesName + ")\n" + notes
		}
	}
	return agent.SystemPrompt(root, shell, notesName, notes, userNotes, scratchNote(root)+tools.PlatformNote(shell))
}

// scratchNote names this session's scratch folder, so a file tool given a
// throwaway path writes it there and not to a guessed folder. With forward
// slashes on Windows too: its shell drops the others from a bare path.
func scratchNote(root string) string {
	return "$KYRO_TMP, the scratch folder, is " + filepath.ToSlash(tools.ScratchPath(config.Path("tmp", config.ProjectSlug(root)))) + " here; write_file, edit and read_file take $KYRO_TMP/name as a path.\n"
}

// reopenedLine is what the screen says when /resume reopens a session
// titled title with n messages: where its workflow stood, how to carry it
// on when it was running, and the goal still set.
func reopenedLine(title string, n int, r agent.Resumed) string {
	head := fmt.Sprintf("Reopened %s · %d messages. ", title, n)
	var parts []string
	switch flow := r.FlowNotice(); {
	case r.Phase != "":
		parts = append(parts, flow+": say \"carry on with the workflow\" to go on.")
	case flow != "":
		parts = append(parts, tools.FullStop(flow))
	}
	if g := r.GoalNotice(); g != "" {
		parts = append(parts, tools.FullStop(g))
	}
	if len(parts) == 0 {
		return head + "Carry on where you left off."
	}
	return head + strings.Join(parts, " ")
}
