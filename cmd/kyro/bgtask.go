package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// kyro bg "task" is a kyro -p run in the background, with the same options:
// it prints the run's id and gives the terminal back. The run's folder keeps
// what it prints: result.txt its answer (stdout), output.log the rest
// (stderr), and ended.json how it ended, with its exit code. kyro ps, logs
// and stop know it like any background session, and kyro wait waits for it.

// waitedLong is kyro wait's exit code when --timeout is over first.
const waitedLong = 9

// runBG is kyro bg: the start, and the run itself in the process it starts.
func runBG(args []string) error {
	f, err := parseInto(&startFlags{bg: true}, args)
	switch {
	case err != nil:
		return err
	case f.command != nil: // kyro bg --help
		return f.command()
	case f.rc || f.rpc:
		return errors.New("kyro bg runs one task: leave out --rc and --rpc.")
	case strings.TrimSpace(f.prompt) == "":
		return errors.New("Give the task: kyro bg \"fix the tests\"")
	case f.bgChild != "":
		return runTaskChild(f)
	}
	return startTask(args)
}

// newRunID is a run id nothing has yet. It holds a letter, so that kyro
// --resume never takes it for a number of the list.
func newRunID() string {
	sessions, _ := bg.Clean()
	for {
		b := make([]byte, 16)
		rand.Read(b)
		id := bg.RunID("kyro-"+hex.EncodeToString(b), bg.RunningIDs(sessions))
		if _, err := os.Stat(bg.RunFolder(id)); err != nil && strings.ContainsAny(id, "abcdef") {
			return id
		}
	}
}

// startTask starts the run in a process of its own and prints its id once
// it works. A run that cannot start says why here, and leaves nothing.
func startTask(args []string) error {
	bg.Sweep()
	id := newRunID()
	dir := bg.RunFolder(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var files [2]*os.File
	for i, name := range []string{"result.txt", "output.log"} {
		w, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		files[i] = w
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer null.Close()
	cmd, det, err := bg.StartDetached(func(inside bool) *exec.Cmd {
		c := exec.Command(exe, append([]string{"bg", "--bg-child", id}, args...)...)
		c.Stdin, c.Stdout, c.Stderr = null, files[0], files[1]
		c.Env = append(envWithout(os.Environ(), "KYRO_BG", "KYRO_BG_JOB"), "KYRO_BG="+id)
		if inside {
			c.Env = append(c.Env, "KYRO_BG_JOB=inside")
		}
		return c
	})
	for _, w := range files { // the run has its own; an open file cannot be removed on Windows
		w.Close()
	}
	if err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("cannot start the background task: %v", err)
	}
	if det.Inside {
		fmt.Fprintln(os.Stderr, "  ! This terminal ends the programs it started when it closes, so the task ends with it. Start it from Windows Terminal or PowerShell instead.")
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	over := false
	for t := time.Now(); !over && time.Since(t) < 20*time.Second; {
		if _, err := bg.Read(id); err == nil {
			break // it works
		}
		select {
		case <-exited:
			over = true
		case <-time.After(100 * time.Millisecond):
		}
	}
	if over {
		if en, err := bg.ReadEnded(id); err != nil || en.Folder == "" {
			// It never got as far as the task: what it said is said here.
			printFile(os.Stdout, filepath.Join(dir, "result.txt"))
			printFile(os.Stderr, filepath.Join(dir, "output.log"))
			os.RemoveAll(dir)
			code := cmd.ProcessState.ExitCode()
			if code <= 0 {
				code = 1
			}
			return &exitCode{code: code, err: errors.New("the task did not start"), reported: true}
		}
	}
	fmt.Println(id)
	fmt.Fprintf(os.Stderr, "  · It runs in the background. kyro logs %s -f follows it, kyro wait %s waits for its answer, kyro stop %s ends it.\n", id, id, id)
	return nil
}

func printFile(w io.Writer, path string) {
	if b, err := os.ReadFile(path); err == nil {
		w.Write(b)
	}
}

// runTaskChild is the run itself. Its end is written down for kyro wait
// before the process is gone.
func runTaskChild(f *startFlags) error {
	bg.IgnoreHangups()
	err := start(f)
	code, show := exitStatus(err)
	en := f.bgEnd // without a folder when the task never began
	en.By, en.At, en.Exit, en.Why = "end", time.Now(), code, endWords(code, err)
	if n, ok := bg.ReadStopNote(f.bgChild); ok && code != 0 && time.Since(n.At) < time.Minute {
		en.By, en.Why, show = "stop", "Stopped by "+n.By+".", false
	}
	if show {
		reportError(os.Stdout, errorFormat(os.Args[1:]), err)
	}
	bg.WriteEnded(f.bgChild, en)
	if err == nil {
		return nil
	}
	return &exitCode{code: code, err: err, reported: true}
}

// endWords says how a run with this exit code ended.
func endWords(code int, err error) string {
	switch code {
	case 0:
		return "Done."
	case 2:
		return "The project's checks fail."
	case 3:
		return "The model server refused it for the weekly limit."
	case 4:
		return "The goal is not met."
	case 5:
		return "The model declined to answer."
	case 8:
		return "The answer does not fit --schema."
	}
	return err.Error()
}

// taskTitle names a run in kyro ps: its --name, else how its task begins.
func taskTitle(f *startFlags) string {
	if f.script.name != "" {
		return f.script.name
	}
	line, _, more := strings.Cut(strings.TrimSpace(f.prompt), "\n")
	if r := []rune(strings.TrimSpace(line)); len(r) > 60 {
		line, more = string(r[:60]), true
	}
	if more {
		line = strings.TrimSpace(line) + "…"
	}
	return line
}

// isTask reports whether the background session runID is a kyro bg task.
func isTask(runID string) bool {
	_, err := os.Stat(filepath.Join(bg.RunFolder(runID), "result.txt"))
	return err == nil
}

// printResult prints a task's answer ("" for none, or another session).
func printResult(runID string) {
	b, _ := os.ReadFile(filepath.Join(bg.RunFolder(runID), "result.txt"))
	if s := strings.TrimRight(string(b), "\r\n"); s != "" {
		fmt.Println(s)
	}
}

// runWait is kyro wait: it waits until a background session has ended,
// prints a task's answer and ends with its exit code.
func runWait(args []string) error {
	timeout := -1
	rest, err := psFlags("wait", args, func(fs *flag.FlagSet) {
		fs.IntVar(&timeout, "timeout", -1, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		return fmt.Errorf("kyro wait takes one session id: %q. To give Kyro Code a first message, put it in quotes: kyro %q", strings.Join(rest, " "), "wait "+strings.Join(rest, " "))
	}
	id := ""
	if len(rest) > 0 {
		id = rest[0]
	} else if id, err = folderSession(true); err != nil {
		return err
	}
	runID, running, err := findSession(id)
	if err != nil {
		return err
	}
	start := time.Now()
	var gone time.Time // when its process was first seen to have ended
	for {
		alive := running != nil && bg.Alive(running.PID, running.Created)
		if !alive {
			// Read after the process ended, so the record is this run's.
			if en, err := bg.ReadEnded(runID); err == nil {
				return waited(runID, en)
			}
			switch {
			case gone.IsZero():
				gone = time.Now()
				bg.Clean() // writes the record of one that ended without a word
			case time.Since(gone) > 10*time.Second:
				return fmt.Errorf("%s ended, and left no word of how. kyro logs %s shows what it printed.", runID, runID)
			}
			// kyro bg may still be starting it.
			if e, err := bg.Read(runID); err == nil {
				running = &e
			}
		}
		if timeout >= 0 && time.Since(start) >= time.Duration(timeout)*time.Second {
			fmt.Fprintf(os.Stderr, "  · %s still runs.\n", runID)
			return &exitCode{code: waitedLong, err: errors.New(runID + " still runs"), reported: true}
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// waited prints what an ended session leaves and is its exit code.
func waited(runID string, en bg.Ended) error {
	if !isTask(runID) {
		printEnd(runID)
	}
	printResult(runID)
	code := en.Exit
	if code < 0 {
		code = 1
	}
	if code == 0 {
		return nil
	}
	// An error is in the result already, when the run itself wrote it.
	if isTask(runID) && (code != 1 || en.By != "end") {
		fmt.Fprintln(os.Stderr, "  · "+en.Why)
	}
	return &exitCode{code: code, err: errors.New(en.Why), reported: true}
}

// taskRuns says why a running task's conversation cannot be opened.
func taskRuns(e bg.Entry) error {
	return fmt.Errorf("“%s” runs in the background: kyro logs %s -f follows it, kyro stop %s ends it", e.Conversation.Title, e.ID, e.ID)
}

// findConversation is the conversation --resume names: one of this folder's
// (dir holds them), or that of the background session with this id.
func findConversation(dir, name string) (session.Info, error) {
	info, err := session.Find(dir, name)
	if err == nil {
		return info, nil
	}
	id, running, ferr := findSession(name)
	if ferr != nil {
		return info, err
	}
	conv, folder := "", ""
	if running != nil {
		if running.Kind == bg.KindTask {
			return info, taskRuns(*running)
		}
		conv, folder = running.Conversation.Log, running.Folder
	} else if en, rerr := bg.ReadEnded(id); rerr == nil {
		conv, folder = en.Conversation, en.Folder
	}
	switch {
	case conv == "":
		return info, err
	case !samePathName(filepath.Dir(conv), absPath(dir)):
		return info, fmt.Errorf("%s ran in another folder: kyro -C %q --resume %s", id, folder, id)
	}
	return session.Find(dir, session.FileID(conv))
}
