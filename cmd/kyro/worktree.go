package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/worktree"
)

// worktreeValue is -w: alone, a new worktree Kyro names; -w=X, the one
// called X. The word after a -w is its name too (worktreeWord).
type worktreeValue struct{ f *startFlags }

func (w worktreeValue) String() string   { return "" }
func (w worktreeValue) IsBoolFlag() bool { return true }
func (w worktreeValue) Set(v string) error {
	w.f.worktree = true
	if v != "true" {
		w.f.worktreeName = v
	}
	return nil
}

// worktreeWord says whether the words the flags stopped at start with the
// name of the worktree: they do right after a bare -w, unless the first has
// a space in it, which makes it a message.
func worktreeWord(args, left []string) bool {
	if len(left) == 0 || len(left) == len(args) || left[0] == "" || strings.ContainsAny(left[0], " \t\r\n") {
		return false
	}
	switch args[len(args)-len(left)-1] {
	case "-w", "--w", "-worktree", "--worktree":
		return true
	}
	return false
}

// checkWorktreeFlags refuses what -w cannot go with.
func checkWorktreeFlags(f *startFlags) error {
	switch {
	case !f.worktree:
		return nil
	case f.command != nil:
		return errors.New("-w starts a session, so no kyro command goes with it. kyro worktree lists the worktrees there are.")
	case f.host != "":
		return errors.New("-w makes a worktree on this machine and --host works on another one: give one of them.")
	case f.worktreeName != "":
		return worktree.CheckName(f.worktreeName)
	}
	return nil
}

// enterWorktree makes or opens the worktree -w asks for and goes into it, so
// that everything after it finds the session's folder there: its trust, its
// conversations, and a background session's folder. The words are for the
// person who started it. undo takes a worktree just made away again, for a
// start that fails; one that is in use or holds work stays.
func enterWorktree(f *startFlags) (words string, undo func(), err error) {
	undo = func() {}
	from, err := os.Getwd()
	if err != nil {
		return "", undo, err
	}
	p, err := worktree.Find(from)
	if err != nil {
		return "", undo, err
	}
	known := false
	if f.worktreeName != "" {
		_, err := config.ReadWorktree(p.Repo, f.worktreeName)
		known = err == nil
	}
	// The conversation first: one that is not there is found out before a
	// worktree is made for it.
	var src session.Info
	if !known {
		if src, err = f.conversationIn(from); err != nil {
			return "", undo, err
		}
	}
	// So is the trust: making a worktree runs the project's git hooks.
	if !config.IsTrusted(from) {
		switch {
		case f.trust:
			err = config.Trust(from)
		case f.prompt == "" && !f.rpc && onTerminal():
			err = askTrust(from)
		default:
			err = errors.New(rcUntrusted)
		}
		if err != nil {
			return "", undo, err
		}
	}
	o, err := worktree.Open(from, f.worktreeName)
	if err != nil {
		return "", undo, err
	}
	if o.New {
		undo = func() {
			os.Chdir(from)
			if len(worktree.Sessions(o.Tree)) == 0 {
				worktree.Remove(o.Tree, false)
			}
		}
	}
	if err := os.Chdir(o.Root); err != nil {
		return "", undo, err
	}
	words = openedWords(o)
	if known && !samePathName(from, o.Root) { // in it already, --continue and --resume mean what they always do
		if own, err := f.conversationIn(o.Root); err != nil || own.Path == "" {
			if src, err = f.conversationIn(from); err != nil {
				return "", undo, err
			}
		}
	}
	if src.Path != "" {
		if err := f.goOnIn(o, from, src.Path); err != nil {
			return "", undo, err
		}
		words += " It goes on from a copy of “" + src.Title + "”; the conversation in the project folder stays as it is."
	}
	return words, undo, nil
}

// conversationIn is the conversation of the folder dir that --continue or
// --resume names (none when neither is given, or --continue finds none).
func (f *startFlags) conversationIn(dir string) (session.Info, error) {
	config.MoveProjectData(dir)
	sessDir := config.Path("sessions", config.ProjectSlug(dir))
	switch {
	case f.resumeName != "":
		return session.Find(sessDir, f.resumeName)
	case !f.resume && !f.cont:
		return session.Info{}, nil
	}
	list := session.List(sessDir)
	if f.resume {
		if _, _, in := config.WorktreeAt(dir); in && len(list) > 0 {
			return list[0], nil // it has some: the picker shows them
		}
		return session.Info{}, errors.New("The worktree has no conversation of its own yet. Name one of the project's: kyro -w --resume <n, id or name>. kyro sessions lists them.")
	}
	if len(list) == 0 {
		return session.Info{}, nil
	}
	last := list[0]
	// As kyro -c: the session that holds a workflow or a goal, and not the
	// copy that left it there.
	if from, work, _ := copiedFrom(last.Path); from != "" && work != "" {
		for _, in := range list {
			if in.Path == from {
				last = in
			}
		}
	}
	return last, nil
}

// goOnIn makes the copy of the conversation at src that goes on in the
// worktree, and has the start open it. The conversation itself stays with
// the folder it was held in, and so do a workflow, a goal and what may still
// be at work on them there.
func (f *startFlags) goOnIn(o worktree.Opened, from, src string) error {
	msgs, err := session.Load(src)
	if err != nil {
		return err
	}
	msgs = append(msgs, provider.Message{Role: "user", Content: movedNote(o, from)})
	config.MoveProjectData(o.Root)
	log, err := newCopy(config.Path("sessions", config.ProjectSlug(o.Root)), src, msgs)
	if err != nil {
		return err
	}
	f.resume, f.resumeName, f.cont, f.copyOf = true, session.FileID(log.Path), false, src
	log.Close()
	return nil
}

// movedNote tells the model that the files it knows are now elsewhere.
func movedNote(o worktree.Opened, from string) string {
	return fmt.Sprintf("[Kyro] The user goes on with this conversation in a git worktree of the project. Your working folder is now %s, on the branch %s, and no longer %s. Work on the files under the new folder: the same files under the old one are another checkout, which this session leaves alone. What was not committed there is not here, so read files again before you edit them.",
		o.Root, o.Tree.Branch, from)
}

// openedWords say where a worktree session is and what it does not have.
func openedWords(o worktree.Opened) string {
	w := "Worktree " + o.Tree.Name + " on branch " + o.Tree.Branch
	if o.New {
		w = "New worktree " + o.Tree.Name + " on branch " + o.Tree.Branch
		if o.Tree.Base != "" {
			w += ", cut from " + o.Tree.Base
		}
	}
	w += ", in " + o.Root + "."
	switch n := len(o.LeftBehind); n {
	case 0:
	case 1:
		w += " 1 changed file in the project folder is not committed, so it is not in here."
	default:
		w += fmt.Sprintf(" %d changed files in the project folder are not committed, so they are not in here.", n)
	}
	if o.Note != "" {
		w += " " + o.Note
	}
	if len(worktree.Sessions(o.Tree)) > 0 {
		w += " Another Kyro Code works in it as well."
	}
	return w
}

func onTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// keptWords say where the worktree of a session that asks nothing stays
// ("" when the folder root is not in one of Kyro's).
func keptWords(root string) string {
	t, _, ok := config.WorktreeAt(root)
	if !ok {
		return ""
	}
	st := worktree.Look(t)
	w := "Worktree " + t.Name + " stays, with " + st.Words() + ": " + t.Path + "."
	if st.Work() {
		return w + " kyro worktree merge " + t.Name + " merges it, kyro worktree remove " + t.Name + " removes it."
	}
	return w + " kyro worktree remove " + t.Name + " removes it."
}

// leaving is how the user left the screen, for main to go on from once
// everything of the session is closed.
type leaving struct {
	root string   // the session's folder
	next []string // the options of the session /worktree new starts, nil for none
}

var left *leaving

// afterScreen goes on after a session the user left: into the worktree they
// asked for with /worktree new, or with the question of what becomes of the
// one it was in.
func afterScreen(err error) error {
	switch {
	case left == nil || err != nil:
		return err
	case left.next != nil:
		return startNext(left.root, left.next)
	}
	if t, _, ok := config.WorktreeAt(left.root); ok && onTerminal() {
		os.Chdir(t.From) // Windows removes no folder a process is in
		terminal.end(os.Stdout, t)
	}
	return nil
}

// nextArgs are the options of the session that goes on in a new worktree: the
// conversation, the mode, the model, the reasoning and the sandbox of the one
// that ends.
func nextArgs(f *startFlags, w tui.Left, a *agent.Agent, s *config.Settings, log string) []string {
	args := []string{"-w"}
	if w.Name != "" {
		args = []string{"-w=" + w.Name}
	}
	if len(a.Messages()) > 0 {
		args = append(args, "--resume", session.FileID(log))
	}
	args = append(args, "--mode", strings.ToLower(a.Mode().String()))
	if mm := a.Model(); a.HasModel() {
		if _, ok := s.Provider(mm.Provider); ok {
			args = append(args, "--model", mm.Provider+"/"+mm.Info.ID)
		}
	}
	if e := a.Effort(); e != "" && e != s.Effort {
		args = append(args, "--effort", e)
	}
	if f.subModel != "" {
		args = append(args, "--sub-model", f.subModel)
	}
	if f.agents >= 0 {
		args = append(args, "--agents", strconv.Itoa(f.agents))
	}
	if f.sandbox {
		args = append(args, "--sandbox")
	}
	if f.noMemory {
		args = append(args, "--no-memory")
	}
	return args
}

// startNext starts kyro with args in the folder root, in this terminal, and
// ends as it does. It is a new process, since a session's folder, with its
// conversations, snapshots, language servers and permissions, is fixed when
// it starts.
func startNext(root string, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = root
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// Ctrl+C is for the session, not for the process that waits for it.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	os.Chdir(config.Dir()) // Windows removes no folder a process is in
	err = cmd.Run()
	var end *exec.ExitError
	if errors.As(err, &end) {
		return &exitCode{code: max(end.ExitCode(), 1), reported: true}
	}
	if err != nil {
		return fmt.Errorf("the session in the worktree did not start: %w. The conversation is saved: kyro -c in %s goes on with it", err, root)
	}
	return nil
}

// asker asks the person at the terminal; the zero one asks nothing.
type asker struct {
	choose func(title, detail string, options, details []string) (int, error)
	input  func(label, def string) (string, error)
}

var terminal = asker{tui.Choose, tui.Input}

// end asks what becomes of the worktree of a session that ended. It stays
// unless the answer says otherwise.
func (a asker) end(out io.Writer, t worktree.Tree) {
	say := func(s string) { fmt.Fprintln(out, "  "+s) }
	back := "kyro -w " + t.Name + " goes back into it"
	if len(worktree.Sessions(t)) > 0 {
		say(tui.Dim("The worktree " + t.Name + " stays: another Kyro Code works in it."))
		return
	}
	st := worktree.Look(t)
	const keep, merge, remove = "Keep it", "Merge it", "Remove it"
	opts, details := []string{keep}, []string{back}
	if st.Work() && st.Err == nil && t.Base != "" {
		d := "its commits go into " + t.Base
		if len(st.Files) > 0 {
			d = "Kyro asks before it commits anything"
		}
		opts, details = append(opts, merge+" into "+t.Base), append(details, d)
	}
	d := "nothing would be lost"
	switch {
	case st.Work():
		d = "Kyro asks once more"
	case len(st.Ignored) > 0:
		d = "with what git ignores in it: " + worktree.Names(st.Ignored)
	}
	opts, details = append(opts, remove), append(details, d)
	i, err := a.choose("What becomes of the worktree "+t.Name+"?", "  "+tui.Dim(t.Path)+"\n  "+tui.Dim("It has "+st.Words()+"."), opts, details)
	if err != nil {
		i = 0
	}
	switch {
	case opts[i] == remove:
		err = a.remove(out, t, false)
	case i > 0:
		err = a.merge(out, t, "")
	default:
		say(tui.Dim("It stays: " + back + "."))
		return
	}
	if err != nil {
		w := err.Error()
		say(tui.Warn("!") + " " + strings.ToUpper(w[:1]) + strings.TrimSuffix(w[1:], ".") + ".")
		say(tui.Dim("The worktree stays: " + back + "."))
	}
}

// merge merges t into the branch it was cut from. What is not committed in
// it goes in only with a message, given or typed.
func (a asker) merge(out io.Writer, t worktree.Tree, message string) error {
	m, err := worktree.CanMerge(t)
	if err != nil {
		return err
	}
	if n := len(m.State.Files); n > 0 {
		if message == "" {
			if message, err = a.message(t, m.State); err != nil {
				return err
			}
		}
		if message != "" {
			if err := worktree.Commit(t, message); err != nil {
				return fmt.Errorf("nothing was merged, the commit failed: %w", err)
			}
			fmt.Fprintf(out, "  Committed %s on %s.\n", plural(n, "file"), t.Branch)
		}
	}
	if err := m.Do(); err != nil {
		return err
	}
	fmt.Fprintf(out, "  Merged %s into %s in %s.\n", t.Branch, t.Base, m.Checkout)
	switch {
	case a.choose == nil:
		fmt.Fprintf(out, "  The worktree stays: kyro worktree remove %s removes it.\n", t.Name)
		return nil
	case len(worktree.Sessions(t)) > 0:
		return nil
	}
	if i, err := a.choose("Remove the worktree "+t.Name+" now?", "", []string{"Yes, remove it", "No, keep it"}, nil); err != nil || i != 0 {
		return nil
	}
	return a.remove(out, t, false)
}

// message asks whether what is not committed goes into the merge, and with
// what message: "" for the merge without it.
func (a asker) message(t worktree.Tree, st worktree.State) (string, error) {
	n := plural(len(st.Files), "file")
	if a.choose == nil {
		return "", fmt.Errorf("%s in the worktree not committed (%s): commit there first, or give a message with -m to commit now", n, worktree.Names(st.Files))
	}
	opts := []string{"Commit and merge"}
	if st.Commits > 0 {
		opts = append(opts, "Merge only what is committed")
	}
	opts = append(opts, "Stop, merge nothing")
	i, err := a.choose("Commit "+n+" on "+t.Branch+" first?", "  "+tui.Dim(worktree.Names(st.Files)), opts, nil)
	switch {
	case err != nil || i == len(opts)-1:
		return "", errors.New("nothing was merged")
	case i > 0:
		return "", nil
	}
	return a.input("Commit message", "Work from the worktree "+t.Name)
}

// remove removes t. Work that is nowhere else goes only when lose says so or
// the person says yes to that.
func (a asker) remove(out io.Writer, t worktree.Tree, lose bool) error {
	if in := worktree.Sessions(t); len(in) > 0 {
		return fmt.Errorf("Kyro Code works in the worktree %s (PID %d): close it there first", t.Name, in[0].PID)
	}
	st := worktree.Look(t)
	if st.Work() && !lose {
		if a.choose == nil {
			return fmt.Errorf("the worktree %s has %s. kyro worktree merge %s keeps the work, kyro worktree remove %s --lose-work throws it away", t.Name, st.Words(), t.Name, t.Name)
		}
		detail := "  " + tui.Warn("! It has "+st.Words()+". That would be lost for good.")
		if len(st.Files) > 0 {
			detail += "\n  " + tui.Dim(worktree.Names(st.Files))
		}
		i, err := a.choose("Remove "+t.Name+" with work that is nowhere else?", detail, []string{"No, keep it", "Yes, throw the work away"}, nil)
		if err != nil || i != 1 {
			return errors.New("nothing was removed")
		}
		lose = true
	}
	note, err := worktree.Remove(t, lose)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "  "+removedWords(t, st))
	if note != "" {
		fmt.Fprintln(out, "  "+tui.Warn("!")+" "+note)
	}
	return nil
}

func removedWords(t worktree.Tree, st worktree.State) string {
	w := "Removed the worktree " + t.Name + " and its branch " + t.Branch
	if len(st.Ignored) > 0 {
		w += ", with what git ignored in it (" + worktree.Names(st.Ignored) + ")"
	}
	return w + "."
}

const worktreeHelp = `kyro worktree: the git worktrees Kyro made for sessions of their own

  kyro -w [name]                 start a session in a new one, or go back into the one of that name
  kyro worktree list [--all]     this project's (--all: every project's)
  kyro worktree merge [name] [-m "message"]
                                 merge one into the branch it was cut from; what is not
                                 committed in it is committed with the message, or Kyro asks
  kyro worktree remove <name> [--lose-work]
                                 remove one and its branch; Kyro asks when work would be lost,
                                 --lose-work says yes to that beforehand

In the folder of one, merge needs no name. In a session, /worktree does the same.
`

// runWorktree is kyro worktree.
func runWorktree(args []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	a := terminal
	if !onTerminal() {
		a = asker{}
	}
	return a.command(os.Stdout, dir, args)
}

func (a asker) command(out io.Writer, dir string, args []string) error {
	verb := "list"
	if len(args) > 0 {
		verb, args = args[0], args[1:]
	}
	switch verb {
	case "list", "merge", "remove":
	case "ls":
		verb = "list"
	case "rm":
		verb = "remove"
	case "help", "-h", "--help":
		fmt.Fprint(out, worktreeHelp)
		return nil
	case "new", "add":
		return errors.New("kyro -w [name] starts a session in a new worktree.")
	default:
		return fmt.Errorf("kyro worktree has no %q: list, merge or remove (kyro worktree help).", verb)
	}
	name, message := "", ""
	all, lose := false, false
	for i := 0; i < len(args); i++ {
		arg, value, given := args[i], "", false
		if strings.HasPrefix(arg, "-") {
			arg, value, given = strings.Cut(arg, "=")
		}
		switch {
		case verb == "list" && !given && (arg == "--all" || arg == "-a"):
			all = true
		case verb == "remove" && !given && arg == "--lose-work":
			lose = true
		case verb == "merge" && (arg == "-m" || arg == "--message"):
			if !given && i+1 < len(args) {
				i++
				value = args[i]
			}
			if message = strings.TrimSpace(value); message == "" {
				return errors.New(`-m needs the message of the commit: kyro worktree merge <name> -m "message"`)
			}
		case strings.HasPrefix(arg, "-") || name != "" || verb == "list":
			return fmt.Errorf("kyro worktree %s does not take %q (kyro worktree help).", verb, args[i])
		default:
			name = arg
		}
	}
	switch {
	case verb == "list":
		return listWorktrees(out, dir, all)
	case verb == "remove" && name == "":
		return errors.New("Name the worktree to remove: kyro worktree remove <name>. kyro worktree lists them.")
	}
	t, err := pickWorktree(dir, name)
	if err != nil {
		return err
	}
	if verb == "merge" {
		return a.merge(out, t, message)
	}
	return a.remove(out, t, lose)
}

// pickWorktree is the worktree called name of dir's project, or the one dir
// is in when no name is given. Outside of a repository a name only one
// project has will do, so one whose project is gone can still be removed.
func pickWorktree(dir, name string) (worktree.Tree, error) {
	if name == "" {
		if t, _, ok := config.WorktreeAt(dir); ok {
			return t, nil
		}
		return worktree.Tree{}, errors.New("Name the worktree. kyro worktree lists them.")
	}
	if p, err := worktree.Find(dir); err == nil {
		t, err := config.ReadWorktree(p.Repo, name)
		if err != nil {
			err = fmt.Errorf("this project has no worktree called %s. kyro worktree lists them", name)
		}
		return t, err
	}
	var found []worktree.Tree
	for _, t := range config.Worktrees("") {
		if t.Name == name {
			found = append(found, t)
		}
	}
	switch len(found) {
	case 0:
		return worktree.Tree{}, fmt.Errorf("there is no worktree called %s. kyro worktree list --all lists them", name)
	case 1:
		return found[0], nil
	}
	return worktree.Tree{}, fmt.Errorf("%d projects have a worktree called %s: run this in the folder of the one you mean", len(found), name)
}

func listWorktrees(out io.Writer, dir string, all bool) error {
	repo := ""
	if !all {
		p, err := worktree.Find(dir)
		if err != nil {
			return fmt.Errorf("%w. kyro worktree list --all lists those of every project", err)
		}
		repo = p.Repo
	}
	list := config.Worktrees(repo)
	if len(list) == 0 {
		fmt.Fprintln(out, "  No worktrees. kyro -w [name] starts a session in one.")
		return nil
	}
	from := ""
	for _, t := range list {
		if all && t.From != from {
			from = t.From
			fmt.Fprintln(out, "  "+tui.Dim("of "+from))
		}
		fmt.Fprintf(out, "  %s  %s  %s\n", tui.Bold(t.Name), t.Branch, tui.Dim(worktree.Describe(t)))
		fmt.Fprintln(out, "    "+tui.Dim(filepath.Clean(t.Path)))
	}
	return nil
}
