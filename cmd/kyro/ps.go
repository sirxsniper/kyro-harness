package main

import (
	"bufio"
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
	"time"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// kyro ps, kyro logs, kyro stop and kyro --kill: the background sessions
// and every other Kyro Code process. The work is in internal/bg; this file
// prints it.

// killScope is KYRO_KILL_SCOPE: for tests only, it keeps kyro --kill, kyro
// stop all and kyro ps --all to processes whose program file lies inside
// that folder, so a test never touches a process it did not start.
func killScope() string { return os.Getenv("KYRO_KILL_SCOPE") }

// psFlags parses the options of ps, logs and stop.
func psFlags(name string, args []string, setup func(fs *flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	setup(fs)
	// Options may come after the id too.
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("kyro %s: %v (kyro help lists the options)", name, err)
		}
		if fs.NArg() == 0 {
			break
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
	return rest, nil
}

// runPS is kyro ps: the background sessions, and with --all every other
// Kyro Code running.
func runPS(args []string) error {
	var all bool
	var output string
	rest, err := psFlags("ps", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&all, "all", false, "")
		fs.BoolVar(&all, "a", false, "")
		fs.StringVar(&output, "output", "text", "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("kyro ps takes no words (only --all and --output json): %q", strings.Join(rest, " "))
	}
	bg.Sweep()
	sessions, procs := bg.Clean()
	ended := bg.EndedSince(time.Now().Add(-24 * time.Hour))
	var found []bg.Target
	if all {
		targets, _ := bg.Survey(killScope())
		for _, t := range targets {
			if t.Entry == nil && t.Leave != bg.LeaveNotKyro && t.Leave != bg.LeaveSelf {
				found = append(found, t)
			}
		}
		if scope := killScope(); scope != "" {
			sessions, procs = inScope(sessions, scope), inScope(procs, scope)
		}
	}
	if output == "json" {
		out := []any{}
		for _, e := range sessions {
			out = append(out, e)
		}
		if all {
			for _, e := range procs {
				if e.PID != os.Getpid() {
					out = append(out, e)
				}
			}
			for _, t := range found {
				out = append(out, map[string]any{"kind": "unregistered", "pid": t.PID, "exe": t.Image, "version": t.Version, "created": t.Created})
			}
		}
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
		return nil
	}
	width := 100
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		width = w
	}
	w := os.Stdout
	if len(sessions) == 0 {
		fmt.Fprintln(w, "  Nothing runs in the background. kyro --rc starts a session here, kyro bg \"task\" a task.")
	} else {
		fmt.Fprintln(w, "  "+tui.Bold("Kyro Code in the background"))
		for _, e := range sessions {
			printSession(w, e, width)
		}
	}
	if len(ended) > 0 {
		fmt.Fprintln(w, "  "+tui.Bold("Ended in the last day"))
		for _, en := range ended {
			fmt.Fprintf(w, "  %-6s  ended %s  %s  %s\n", en.ID, en.At.Local().Format("15:04"), en.Why, tui.Dim("kyro logs "+en.ID))
		}
	}
	if all {
		var others []bg.Entry
		for _, e := range procs {
			if e.PID != os.Getpid() {
				others = append(others, e)
			}
		}
		if len(others) > 0 {
			fmt.Fprintln(w, "  "+tui.Bold("Kyro Code in other windows"))
			for _, e := range others {
				line := fmt.Sprintf("  PID %-6d %-7s %s", e.PID, e.Kind, e.Folder)
				if e.Conversation.Title != "" {
					line += " · “" + e.Conversation.Title + "”"
				}
				if e.Remote != nil && e.Remote.URL != "" {
					line += " · " + e.Remote.URL
				}
				fmt.Fprintln(w, line)
			}
		}
		if len(found) > 0 {
			fmt.Fprintln(w, "  "+tui.Bold("Found by the process list"))
			for _, t := range found {
				v := versionShown(t.Version)
				if v == "" {
					v = "version not known"
				}
				line := fmt.Sprintf("  PID %-6d %s · %s", t.PID, t.Image, v)
				if t.Err != nil {
					line += " · " + t.Err.Error()
				}
				fmt.Fprintln(w, line)
			}
		}
	}
	fmt.Fprintln(w, "  "+tui.Dim("kyro logs <id> · kyro stop <id|all> · kyro --kill ends every Kyro Code"))
	return nil
}

// inScope keeps the entries whose program file lies inside scope.
func inScope(es []bg.Entry, scope string) []bg.Entry {
	var out []bg.Entry
	for _, e := range es {
		if rel, err := filepath.Rel(scope, e.Exe); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			out = append(out, e)
		}
	}
	return out
}

// printSession is one background session in kyro ps.
func printSession(w io.Writer, e bg.Entry, width int) {
	model := e.ModelName
	if model == "" {
		model = e.Model
	}
	head := fmt.Sprintf("  %-6s  %-9s %-18s %s · %s   since %s", e.ID, e.State, e.Folder, model, modeWordOf(e.Mode), sinceWords(e.Started))
	if e.Version != "" && e.Version != version.Version {
		head += fmt.Sprintf(" · %s, %s installed", e.Version, version.Version)
	}
	if e.Job == "inside" {
		head += " · ends with its terminal"
	}
	fmt.Fprintln(w, head)
	var parts []string
	if e.Conversation.Title != "" {
		parts = append(parts, "“"+e.Conversation.Title+"”")
	}
	if e.State == bg.StateWaiting {
		parts = append(parts, "an answer is waiting on the page")
	}
	url := ""
	if r := e.Remote; r != nil {
		url = r.URL
		switch {
		case r.State == "retrying" && r.RetryAt != nil:
			parts = append(parts, "not connected, again at "+r.RetryAt.Local().Format("15:04:05"))
		case r.Viewers == 1:
			parts = append(parts, "1 watching")
		case r.Viewers > 1:
			parts = append(parts, fmt.Sprintf("%d watching", r.Viewers))
		}
	}
	const indent = "          "
	line := strings.Join(parts, " · ")
	switch {
	case url == "":
	case line == "":
		line = url
	case len([]rune(indent+line))+len(url)+3 <= width:
		line += " · " + url
	default:
		// A narrow window: the address on a row of its own.
		fmt.Fprintln(w, indent+line)
		line = url
	}
	if line != "" {
		fmt.Fprintln(w, indent+line)
	}
}

// modeWordOf is a saved mode as people say it.
func modeWordOf(m string) string {
	switch m {
	case "bypass", "full":
		return "Bypass"
	case "auto":
		return "Auto"
	}
	return "Ask"
}

// sinceWords is when something started: the time today, else with the day.
func sinceWords(t time.Time) string {
	t = t.Local()
	now := time.Now()
	switch {
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case now.Sub(t) < 48*time.Hour && t.YearDay() == now.Add(-24*time.Hour).YearDay():
		return t.Format("15:04") + " yesterday"
	}
	return t.Format("15:04 Mon 2 Jan")
}

// findSession is the background session id names (a prefix of 4 or more
// characters), running or ended; running is its live entry.
func findSession(id string) (runID string, running *bg.Entry, err error) {
	sessions, _ := bg.Clean()
	var ids []string
	byID := map[string]bg.Entry{}
	for _, e := range sessions {
		ids = append(ids, e.ID)
		byID[e.ID] = e
	}
	if des, err := os.ReadDir(bg.Dir()); err == nil {
		for _, de := range des {
			if de.IsDir() && bg.IsRunID(de.Name()) {
				if _, ok := byID[de.Name()]; !ok {
					ids = append(ids, de.Name())
				}
			}
		}
	}
	got, many := bg.Match(id, ids)
	switch {
	case got != "":
		if e, ok := byID[got]; ok {
			return got, &e, nil
		}
		return got, nil, nil
	case len(many) > 1:
		return "", nil, fmt.Errorf("“%s” matches %d sessions: %s. Give more of the id.", id, len(many), strings.Join(many, ", "))
	}
	return "", nil, fmt.Errorf("No session %s here. kyro ps lists them.", id)
}

// folderSession is this folder's background session when there is exactly
// one running (newest: its newest, running or ended).
func folderSession(newest bool) (string, error) {
	root, _ := os.Getwd()
	sessions, _ := bg.Clean()
	var here []bg.Entry
	for _, e := range sessions {
		if samePathName(e.Folder, root) {
			here = append(here, e)
		}
	}
	switch {
	case len(here) == 1:
		return here[0].ID, nil
	case len(here) > 1 && newest:
		return here[len(here)-1].ID, nil
	case len(here) > 1:
		var ids []string
		for _, e := range here {
			ids = append(ids, e.ID)
		}
		return "", fmt.Errorf("%d sessions run in this folder (%s): name one.", len(here), strings.Join(ids, ", "))
	}
	if newest {
		for _, en := range bg.EndedSince(time.Time{}) {
			if samePathName(en.Folder, root) {
				return en.ID, nil
			}
		}
	}
	return "", errors.New("No background session runs in this folder. kyro ps lists them.")
}

// runLogs is kyro logs: what a session did.
func runLogs(args []string) error {
	var follow bool
	n := 200
	rest, err := psFlags("logs", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&follow, "f", false, "")
		fs.BoolVar(&follow, "follow", false, "")
		fs.IntVar(&n, "n", 200, "")
	})
	if err != nil {
		return err
	}
	if n < 0 {
		return errors.New("kyro logs: -n takes a number of lines, 0 or more")
	}
	if len(rest) > 1 {
		return fmt.Errorf("kyro logs takes one session id: %q", strings.Join(rest, " "))
	}
	id := ""
	if len(rest) > 0 {
		id = rest[0]
	}
	if id == "" {
		if id, err = folderSession(true); err != nil {
			return err
		}
	}
	runID, running, err := findSession(id)
	if err != nil {
		return err
	}
	dir := bg.RunFolder(runID)
	logPath := filepath.Join(dir, "session.log")
	task := isTask(runID) // its log is what it printed
	if task {
		logPath = filepath.Join(dir, "output.log")
	}
	f, err := openShared(logPath)
	if err != nil {
		return fmt.Errorf("No log for %s yet.", runID)
	}
	defer func() { f.Close() }()
	b, _ := io.ReadAll(f)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	if n == 0 {
		lines = nil
	}
	for _, l := range lines {
		if l != "" {
			fmt.Println(l)
		}
	}
	if task && running == nil {
		printResult(runID)
		printEnd(runID)
		return nil
	}
	if !follow {
		if task {
			if len(b) == 0 {
				fmt.Println("Nothing printed yet.")
			}
			return nil
		}
		if out := lastLines(filepath.Join(dir, "output.log"), 50); out != "" {
			fmt.Println("Printed by the program:")
			fmt.Println(out)
		}
		return nil
	}
	if running == nil {
		printEnd(runID)
		return nil
	}
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			fmt.Print(line)
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if moved(f, logPath) {
			// The session moved its log aside at 10 MB: the rest of the
			// old file was read above, the new one is read from its start.
			if nf, err := openShared(logPath); err == nil {
				f.Close()
				f, r = nf, bufio.NewReader(nf)
				continue
			}
		}
		if !bg.Alive(running.PID, running.Created) {
			// What it wrote last, then how it ended.
			rest, _ := io.ReadAll(r)
			fmt.Print(string(rest))
			printResult(runID)
			printEnd(runID)
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// moved reports whether the file at path is no longer the one f has open:
// the session moved session.log aside and started a new one.
func moved(f *os.File, path string) bool {
	open, err1 := f.Stat()
	now, err2 := os.Stat(path)
	return err1 == nil && err2 == nil && !os.SameFile(open, now)
}

// printEnd prints how a session ended.
func printEnd(runID string) {
	if en, err := bg.ReadEnded(runID); err == nil {
		fmt.Printf("%s ended at %s: %s\n", runID, en.At.Local().Format("15:04:05"), en.Why)
	}
}

// runStop is kyro stop: one session, or all of them, gracefully.
func runStop(args []string) error {
	timeout := 10
	rest, err := psFlags("stop", args, func(fs *flag.FlagSet) {
		fs.IntVar(&timeout, "timeout", 10, "")
	})
	if err != nil {
		return err
	}
	if timeout < 0 {
		return errors.New("kyro stop: --timeout takes seconds, 0 or more (0 never ends one by force)")
	}
	if len(rest) > 1 {
		return fmt.Errorf("kyro stop takes one session id, or all: %q. To give Kyro Code a first message, put it in quotes: kyro %q", strings.Join(rest, " "), "stop "+strings.Join(rest, " "))
	}
	id := ""
	if len(rest) > 0 {
		id = rest[0]
	}
	var targets []bg.Target
	if id == "all" {
		sessions, _ := bg.Clean()
		if scope := killScope(); scope != "" {
			sessions = inScope(sessions, scope)
		}
		for _, e := range sessions {
			if t, err := provedTarget(e); err == nil {
				targets = append(targets, t)
			}
		}
		if len(targets) == 0 {
			fmt.Println("  Nothing runs in the background.")
			return nil
		}
	} else {
		if id == "" {
			if id, err = folderSession(false); err != nil {
				return err
			}
		}
		runID, running, err := findSession(id)
		if err != nil {
			return err
		}
		if running == nil {
			why := "it is not running"
			if en, err := bg.ReadEnded(runID); err == nil {
				why = strings.TrimSuffix(en.Why, ".")
			}
			fmt.Printf("  %s had already ended: %s.\n", runID, why)
			return nil
		}
		t, err := provedTarget(*running)
		if err != nil {
			return fmt.Errorf("%s cannot be stopped: %v", runID, err)
		}
		targets = append(targets, t)
	}
	for _, t := range targets {
		if jobs := t.Entry.Jobs; len(jobs) > 0 {
			fmt.Printf("  %s leaves %s it started running: %s\n", t.Entry.ID, plural(len(jobs), "job"), strings.Join(jobs, ", "))
		}
	}
	res := bg.Stop(targets, bg.StopOptions{Timeout: time.Duration(timeout) * time.Second, NoForce: timeout == 0, By: "kyro stop"})
	failed := 0
	for _, r := range res {
		e := r.Target.Entry
		if !r.Ended {
			failed++
			fmt.Printf("  %s %s did not stop: %s\n", tui.Warn("!"), e.ID, stopErr(r))
			continue
		}
		how := "the conversation is saved"
		en, enErr := bg.ReadEnded(e.ID)
		switch {
		case r.Forced:
			how = fmt.Sprintf("ended by force after %s, as it did not stop when asked; the conversation is saved as far as it got", tookWords(r.Took))
		case enErr == nil && en.By != "stop":
			how = strings.TrimSuffix(en.Why, ".") + "; the conversation is saved"
		case enErr == nil && en.Bye:
			how = "said bye to the console; the conversation is saved"
		case enErr == nil && e.Kind == bg.KindRemote:
			how = "not connected to the console, so no bye; the conversation is saved"
		}
		if e.Kind == bg.KindTask {
			fmt.Printf("  Stopped %s (%s): %s. kyro --resume %s goes on with it.\n", e.ID, e.Folder, how, e.ID)
		} else {
			fmt.Printf("  Stopped %s (%s): %s. kyro --rc --resume %s goes on in the same chat.\n", e.ID, e.Folder, how, e.ID)
		}
		if len(r.Children) > 0 {
			fmt.Printf("  %s\n", tui.Dim(childrenLine(e.ID, r.Children)))
		}
	}
	if failed > 0 {
		return &exitCode{code: 1, err: fmt.Errorf("%s did not stop", plural(failed, "session")), reported: true}
	}
	return nil
}

// provedTarget is a registry entry proved to be Kyro Code now.
func provedTarget(e bg.Entry) (bg.Target, error) {
	v, err := bg.Prove(e.PID, e.Created)
	if err != nil {
		return bg.Target{}, err
	}
	return bg.Target{PID: e.PID, Created: e.Created, Image: e.Exe, Version: v, Entry: &e}, nil
}

// stopErr says why a process could not be ended.
func stopErr(r bg.Result) string {
	return errWords(r.Target.PID, r.Err)
}

// errWords says why process pid cannot be ended from here.
func errWords(pid int, err error) string {
	switch {
	case errors.Is(err, bg.ErrNotOurs) && strings.Contains(err.Error(), "another user"):
		return fmt.Sprintf("PID %d runs as another user: it is left alone", pid)
	case errors.Is(err, bg.ErrNotOurs):
		if runtime.GOOS == "windows" {
			return fmt.Sprintf("PID %d runs as administrator or as another user: run kyro --kill from an administrator terminal to end one of yours", pid)
		}
		return fmt.Sprintf("PID %d belongs to another user", pid)
	case err != nil:
		return err.Error()
	}
	return "it did not end within the wait"
}

// childrenLine names the programs a process started that still run.
func childrenLine(who string, procs []bg.Proc) string {
	var s []string
	for _, p := range procs {
		name := p.Name
		if name == "" && p.Image != "" {
			name = filepath.Base(p.Image)
		}
		if name == "" {
			s = append(s, "PID "+strconv.Itoa(p.PID))
			continue
		}
		s = append(s, fmt.Sprintf("%s (PID %d)", name, p.PID))
	}
	what := "1 program"
	if len(procs) > 1 {
		what = fmt.Sprintf("%d programs", len(procs))
	}
	return fmt.Sprintf("Left running: %s %s started: %s. A stop never ends what a session started; end them yourself if they should go.", what, strings.TrimSpace(who), strings.Join(s, ", "))
}

// tookWords is a wait in whole seconds.
func tookWords(d time.Duration) string {
	return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
}

// pseudoVersion is a Go pseudo-version, as a build from a git checkout
// records it: v0.0.0-20261220155624-842babfc7f7d, or
// v0.1.68-0.20261220191427-437d546e5f8b+dirty after a tag.
var pseudoVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+-(?:[0-9A-Za-z.-]*\.)?\d{14}-([0-9a-f]{12})(?:\+dirty)?$`)

// versionShown is the version of a Kyro Code found by the process list, as
// people read it. A -trimpath build keeps no -ldflags in its build info, so
// a release built from a git checkout gives only Go's pseudo-version
// (v0.1.67 says v0.0.0-20261220155624-842babfc7f7d): it is shown as the
// commit it was built from. "" when it is not known.
func versionShown(v string) string {
	if m := pseudoVersion.FindStringSubmatch(v); m != nil {
		return "build " + m[1][:7]
	}
	return v
}

// runKill is kyro --kill: every Kyro Code process but this one and the
// ones that ran it, asked first, by force after the wait. Only processes
// proved to be Kyro Code are touched.
func runKill(args []string) error {
	timeout := 10
	rest, err := psFlags("--kill", args, func(fs *flag.FlagSet) {
		fs.IntVar(&timeout, "timeout", 10, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("kyro --kill takes no words (only --timeout <s>): %q. To give Kyro Code a first message, put it in quotes: kyro %q", strings.Join(rest, " "), "kill "+strings.Join(rest, " "))
	}
	if timeout < 0 {
		return errors.New("kyro --kill: --timeout takes seconds, 0 or more (0 never ends one by force)")
	}
	return killReport(os.Stdout, timeout, killScope())
}

// killReport surveys, stops and prints; its error is the exit code.
func killReport(w io.Writer, timeout int, scope string) error {
	targets, note := bg.Survey(scope)
	var stop, alone []bg.Target
	for _, t := range targets {
		if t.Leave == "" {
			stop = append(stop, t)
		} else {
			alone = append(alone, t)
		}
	}
	if note != "" {
		fmt.Fprintln(w, "  "+tui.Dim(note+": the registered ones are ended."))
	}
	if len(stop) == 0 {
		fmt.Fprintln(w, "  No other Kyro Code is running.")
		printAlone(w, alone)
		return nil
	}
	what := "1 Kyro Code process"
	if len(stop) > 1 {
		what = fmt.Sprintf("%d Kyro Code processes", len(stop))
	}
	fmt.Fprintf(w, "  Stopping %s…\n", what)
	for _, t := range stop {
		if t.Entry != nil && len(t.Entry.Jobs) > 0 {
			fmt.Fprintf(w, "  %s leaves %s it started running: %s\n", strings.TrimSpace(who(t)), plural(len(t.Entry.Jobs), "job"), strings.Join(t.Entry.Jobs, ", "))
		}
	}
	res := bg.Stop(stop, bg.StopOptions{Timeout: time.Duration(timeout) * time.Second, NoForce: timeout == 0, By: "kyro --kill"})
	failed := 0
	for _, r := range res {
		if !r.Ended {
			failed++
			fmt.Fprintf(w, "  %s %s · %s\n", tui.Warn("!"), who(r.Target), stopErr(r))
			continue
		}
		fmt.Fprintf(w, "  %s %s %s\n", tui.Accent("✓"), who(r.Target), killHow(r))
		if len(r.Children) > 0 {
			fmt.Fprintln(w, "    "+tui.Dim(childrenLine(who(r.Target), r.Children)))
		}
	}
	printAlone(w, alone)
	if failed > 0 {
		return &exitCode{code: 1, err: fmt.Errorf("%d Kyro Code processes could not be ended", failed), reported: true}
	}
	return nil
}

// who names a target: its run id for a background session, else its PID.
func who(t bg.Target) string {
	if t.Entry != nil && t.Entry.HasRun() {
		return fmt.Sprintf("%-8s", t.Entry.ID)
	}
	return fmt.Sprintf("PID %d", t.PID)
}

// killHow says what a target was and how it ended.
func killHow(r bg.Result) string {
	t := r.Target
	what := ""
	switch t.Kind() {
	case bg.KindRemote:
		what = "background · " + t.Entry.Folder
	case bg.KindScreen:
		what = "screen · " + t.Entry.Folder
	case bg.KindTask:
		what = "task · " + t.Entry.Folder
	case bg.KindRPC:
		what = "rpc · " + t.Entry.Folder
	default:
		v := versionShown(t.Version)
		if v == "" {
			v = "(version not known)"
		}
		what = "kyro " + v
	}
	how := "saved"
	switch {
	case r.Forced && !r.Asked && t.Entry == nil && runtime.GOOS == "windows":
		how = "ended by force after " + tookWords(r.Took) + " (it cannot be asked to stop on Windows)"
	case r.Forced && !r.Asked:
		how = "ended by force after " + tookWords(r.Took) + " (it could not be asked to stop)"
	case r.Forced:
		how = "ended by force after " + tookWords(r.Took) + ", as it did not stop when asked"
	case t.Kind() == bg.KindRemote:
		if en, err := bg.ReadEnded(t.Entry.ID); err == nil {
			switch {
			case en.By != "stop":
				how = strings.TrimSuffix(en.Why, ".") + ", saved"
			case en.Bye:
				how = "said bye to the console, saved"
			default:
				how = "not connected, so no bye, saved"
			}
		}
	case t.Entry == nil:
		how = "ended"
	}
	return what + " · " + how
}

// printAlone lists the processes left alone on purpose.
func printAlone(w io.Writer, alone []bg.Target) {
	for _, t := range alone {
		switch t.Leave {
		case bg.LeaveNotKyro:
			fmt.Fprintf(w, "  · Left alone: %s (PID %d): not Kyro Code.\n", t.Image, t.PID)
		case bg.LeaveSelf:
			// this very command: nothing to say
		case bg.LeaveAncestor:
			fmt.Fprintf(w, "  · Left alone: the Kyro Code that ran this command (PID %d).\n", t.PID)
		case bg.LeaveUpdate:
			fmt.Fprintf(w, "  · Left alone: PID %d, which is updating or removing Kyro Code.\n", t.PID)
		default:
			why := t.Leave
			if t.Err != nil {
				why = errWords(t.PID, t.Err)
			}
			fmt.Fprintf(w, "  · Left alone: %s (PID %d): %s.\n", t.Image, t.PID, why)
		}
	}
}
