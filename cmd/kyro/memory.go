package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// memoryUsage is kyro memory's help.
const memoryUsage = `Memory is what Kyro keeps between conversations: notes for every project (about you and your machines),
notes for this project, and the machines it worked on over ssh, scp or pct with what it ran there. It is found
when a message names something it knows, or when the model searches it; it is never read in every conversation.

Usage:
  kyro memory list [--all]        your notes and this project's (--all: every project's)
  kyro memory show <id>           one note whole: when it was saved and changed, what it said before
  kyro memory search <words>      notes and machines for these words, an address or a container (CT 132)
  kyro memory hosts               the machines Kyro worked on, and what it did there
  kyro memory edit <id> [text]    change a note's text (no text: in your editor)
  kyro memory undo <id>           put a note back to what it said before its last change
  kyro memory forget <id|machine> delete a note (u-... yours, p-... this project's) or a machine's record
  kyro memory on|off              memory on or off (off: Kyro neither finds nor saves memory)
  kyro memory auto on|off         automatic saving: machines recorded, reminders to save
  kyro memory export [file]       every note as JSON lines (to the file, or here)
`

// memCLI is what kyro memory works with: the settings, the store, this
// project's slug, and where it writes.
type memCLI struct {
	s       *config.Settings
	store   *memory.Store
	project string
	out     io.Writer
}

// runMemory is kyro memory.
func runMemory(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(memoryUsage)
		return nil
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	c := &memCLI{s: s, out: os.Stdout, project: config.ProjectSlug(config.ProjectFolder(root))}
	c.store = memory.Open(config.MemoryRoot(s), memory.Options{Guard: func(text string) error { return tools.MemoryGuard(text) }})
	c.store.SetFolder(c.project, config.ProjectFolder(root))
	return c.run(args)
}

func (c *memCLI) run(args []string) error {
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "list", "ls":
		return c.list(len(rest) > 0 && (rest[0] == "--all" || rest[0] == "-a"))
	case "show":
		return c.show(rest)
	case "search", "find":
		return c.search(strings.Join(rest, " "))
	case "hosts", "machines":
		return c.hosts()
	case "edit", "change":
		return c.edit(rest)
	case "undo":
		return c.undo(rest)
	case "forget", "delete", "rm":
		return c.forget(rest)
	case "on", "off":
		return c.switchMemory(cmd == "on")
	case "auto":
		if len(rest) != 1 || rest[0] != "on" && rest[0] != "off" {
			return errors.New("kyro memory auto takes on or off")
		}
		return c.switchAuto(rest[0] == "on")
	case "export":
		return c.export(rest)
	}
	fmt.Fprint(os.Stderr, memoryUsage)
	return fmt.Errorf("kyro memory has no command %q", cmd)
}

// state is memory's switches as a line: "Memory: on · Automatic saving: on".
func (c *memCLI) state() string {
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	return "Memory: " + onOff(c.s.MemoryOn()) + " · Automatic saving: " + onOff(c.s.MemoryAutoOn())
}

// noteLine is a note as a list shows it.
func (c *memCLI) noteLine(n memory.Note) string {
	head := memory.KindWord(n.Kind)
	if n.Subject != "" {
		head += " · " + n.Subject
	}
	text := strings.Join(strings.Fields(n.Text), " ")
	if r := []rune(text); len(r) > 100 {
		text = string(r[:100]) + "…"
	}
	return fmt.Sprintf("  [%s] %s: %s   %s", memory.Ref(n, c.project), head, text, n.When().Format("2 Jan 15:04"))
}

func (c *memCLI) list(all bool) error {
	user, proj, hosts := c.store.Count(c.project)
	fmt.Fprintf(c.out, "Memory · %d yours · %d this project · %d machines · %s\n", user, proj, hosts, c.state())
	fmt.Fprintf(c.out, "  in %s\n", c.store.Root())
	section := func(title string, notes []memory.Note) {
		fmt.Fprintf(c.out, "\n%s\n", title)
		if len(notes) == 0 {
			fmt.Fprintln(c.out, "  none")
		}
		for _, n := range notes {
			fmt.Fprintln(c.out, c.noteLine(n))
		}
	}
	section("YOURS (EVERY PROJECT)", c.store.Notes(memory.User, ""))
	section("THIS PROJECT", c.store.Notes(memory.Project, c.project))
	if all {
		others := map[string][]memory.Note{}
		var order []string
		for _, n := range c.store.Notes(memory.All, "") {
			if n.Scope != memory.Project || n.Project == c.project {
				continue
			}
			if _, ok := others[n.Project]; !ok {
				order = append(order, n.Project)
			}
			others[n.Project] = append(others[n.Project], n)
		}
		for _, p := range order {
			name := c.store.Folder(p)
			if name == "" {
				name = p
			}
			section("PROJECT "+name, others[p])
		}
	}
	if hosts > 0 {
		fmt.Fprintf(c.out, "\nMACHINES (kyro memory hosts shows what was done there)\n")
		for _, h := range c.store.Hosts() {
			fmt.Fprintf(c.out, "  %s · last used %s\n", h.Label(), h.Last.Format("2 Jan 15:04"))
		}
	}
	return nil
}

// find is the note a command names.
func (c *memCLI) find(args []string, verb string) (memory.Note, error) {
	if len(args) == 0 {
		return memory.Note{}, fmt.Errorf("kyro memory %s needs a note's id (u-... or p-..., as kyro memory list shows it)", verb)
	}
	scope, project, id, ok := memory.ParseRef(args[0], c.project)
	if !ok {
		return memory.Note{}, fmt.Errorf("%q is not a memory note's id (u-... or p-..., as kyro memory list shows it)", args[0])
	}
	for _, n := range c.store.Notes(scope, project) {
		if n.ID == id {
			return n, nil
		}
	}
	return memory.Note{}, fmt.Errorf("no memory note %s", args[0])
}

func (c *memCLI) show(args []string) error {
	n, err := c.find(args, "show")
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "[%s] %s", memory.Ref(n, c.project), memory.KindWord(n.Kind))
	if n.Subject != "" {
		fmt.Fprintf(c.out, " · %s", n.Subject)
	}
	where := "yours, every project"
	if n.Scope == memory.Project {
		where = "this project's"
		if n.Project != c.project {
			where = "the project " + n.Project + "'s"
		}
	}
	fmt.Fprintf(c.out, " (%s)\n%s\n\n", where, n.Text)
	fmt.Fprintf(c.out, "  saved %s", n.Saved.Format("2 Jan 2006 15:04"))
	if !n.Updated.IsZero() {
		fmt.Fprintf(c.out, " · changed %s", n.Updated.Format("2 Jan 2006 15:04"))
	}
	switch n.Source {
	case "":
	case "model":
		fmt.Fprint(c.out, " · by the model")
	case "user":
		fmt.Fprint(c.out, " · by you")
	default:
		fmt.Fprint(c.out, " · by "+n.Source)
	}
	fmt.Fprintln(c.out)
	if len(n.Hosts) > 0 {
		fmt.Fprintf(c.out, "  machines: %s\n", strings.Join(n.Hosts, ", "))
	}
	if len(n.Tags) > 0 {
		fmt.Fprintf(c.out, "  tags: %s\n", strings.Join(n.Tags, ", "))
	}
	if n.Previous != "" {
		fmt.Fprintf(c.out, "  before its last change it said: %s\n  (kyro memory undo %s puts that back)\n", n.Previous, memory.Ref(n, c.project))
	}
	return nil
}

func (c *memCLI) search(q string) error {
	if strings.TrimSpace(q) == "" {
		return errors.New("kyro memory search needs words, an address or a container (CT 132)")
	}
	hits := c.store.Search(memory.Query{Text: q, Project: c.project, Scope: memory.All, Limit: 20})
	if len(hits) == 0 {
		fmt.Fprintf(c.out, "Nothing in memory matches %q.\n", q)
		return nil
	}
	for _, h := range hits {
		line := memory.SearchLine(h)
		if h.Note != nil { // the kind as a person reads it, as the list says it
			line = strings.Replace(line, "] "+h.Note.Kind, "] "+memory.KindWord(h.Note.Kind), 1)
		}
		fmt.Fprintln(c.out, line)
	}
	return nil
}

func (c *memCLI) hosts() error {
	list := c.store.Hosts()
	if len(list) == 0 {
		fmt.Fprintln(c.out, "No machines yet: Kyro records the ones its commands reach over ssh, scp or pct, and host mode's.")
		return nil
	}
	for i, h := range list {
		if i > 0 {
			fmt.Fprintln(c.out)
		}
		fmt.Fprintln(c.out, strings.TrimPrefix(memory.SearchLine(memory.Hit{Host: &h}), "- machine "))
		fmt.Fprintf(c.out, "    (kyro memory forget %s forgets it)\n", h.Key)
	}
	return nil
}

func (c *memCLI) edit(args []string) error {
	n, err := c.find(args, "edit")
	if err != nil {
		return err
	}
	if n.Scope == memory.Project && n.Project != c.project {
		return fmt.Errorf("%s is another project's note: change it from that project", args[0])
	}
	text := strings.TrimSpace(strings.Join(args[1:], " "))
	switch {
	case text == "-":
		b, err := io.ReadAll(bufio.NewReader(os.Stdin))
		if err != nil {
			return err
		}
		text = strings.TrimSpace(string(b))
	case text == "":
		if text, err = editInEditor(n.Text); err != nil {
			return err
		}
	}
	if text == n.Text {
		fmt.Fprintln(c.out, "Unchanged.")
		return nil
	}
	up, old, err := c.store.Update(n.Scope, n.Project, n.ID, memory.Patch{Text: &text})
	if err != nil {
		return memCLIError(err)
	}
	fmt.Fprintf(c.out, "Changed %s. It said: %s\n", memory.Ref(up, c.project), old)
	return nil
}

// editInEditor has the user change text in their editor ($VISUAL,
// $EDITOR; Notepad on Windows, vi elsewhere) and returns what they saved.
func editInEditor(text string) (string, error) {
	f, err := os.CreateTemp("", "kyro-memory-*.md")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.WriteString(text + "\n")
	f.Close()
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
		if runtime.GOOS == "windows" {
			ed = "notepad"
		}
	}
	parts := strings.Fields(ed)
	cmd := exec.Command(parts[0], append(parts[1:], f.Name())...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("the editor (%s): %w", ed, err)
	}
	b, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func (c *memCLI) undo(args []string) error {
	n, err := c.find(args, "undo")
	if err != nil {
		return err
	}
	up, err := c.store.Undo(n.Scope, n.Project, n.ID)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "%s says again: %s\n", memory.Ref(up, c.project), up.Text)
	return nil
}

func (c *memCLI) forget(args []string) error {
	if len(args) == 0 {
		return errors.New("kyro memory forget needs a note's id (u-... or p-...) or a machine (as kyro memory hosts shows it)")
	}
	if _, _, _, ok := memory.ParseRef(args[0], c.project); ok {
		n, err := c.find(args, "forget")
		if err != nil {
			return err
		}
		if _, err := c.store.Forget(n.Scope, n.Project, n.ID); err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Forgot %s: %s\n", memory.Ref(n, c.project), n.Text)
		return nil
	}
	name := strings.Join(args, " ")
	h, ok := c.store.Host(name)
	if !ok {
		return fmt.Errorf("no memory note or machine %q (kyro memory list and kyro memory hosts show them)", name)
	}
	if err := c.store.ForgetHost(h.Key); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Forgot the machine %s and what was done there.\n", h.Label())
	return nil
}

// memCLIError is a store's error in plain words.
func memCLIError(err error) error {
	switch {
	case errors.Is(err, memory.ErrSecret):
		return errors.New("that looks like a password, key or token, and memory never keeps those")
	case errors.Is(err, memory.ErrTooLong):
		return errors.New("a memory note holds one fact in at most 600 characters: split it into notes of their own")
	}
	return err
}

func (c *memCLI) switchMemory(on bool) error {
	c.s.Memory = "off"
	if on {
		c.s.Memory = "" // on is the default
	}
	if err := c.s.Save(); err != nil {
		return err
	}
	if on {
		fmt.Fprintln(c.out, "Memory is on: Kyro finds what a message names and saves what later conversations need. "+c.state())
	} else {
		fmt.Fprintln(c.out, "Memory is off: Kyro neither finds nor saves memory (the notes stay). "+c.state())
	}
	fmt.Fprintln(c.out, memSessionsNote)
	return nil
}

// memSessionsNote is what a switch says of the Kyros already running: each
// takes memory's switches as they are at its next new conversation.
const memSessionsNote = "Kyro sessions running now take the switch at their next new conversation."

func (c *memCLI) switchAuto(on bool) error {
	c.s.MemoryAuto = "off"
	if on {
		c.s.MemoryAuto = ""
	}
	if err := c.s.Save(); err != nil {
		return err
	}
	if on {
		fmt.Fprintln(c.out, "Automatic saving is on: Kyro records the machines worked on and reminds the model to save what a later conversation needs. "+c.state())
	} else {
		fmt.Fprintln(c.out, "Automatic saving is off: memory is saved only when you ask. "+c.state())
	}
	fmt.Fprintln(c.out, memSessionsNote)
	return nil
}

// exportRow is one note of kyro memory export.
type exportRow struct {
	ID      string    `json:"id"`
	Scope   string    `json:"scope"`
	Project string    `json:"project,omitempty"`
	Kind    string    `json:"kind"`
	Subject string    `json:"subject,omitempty"`
	Hosts   []string  `json:"hosts,omitempty"`
	Tags    []string  `json:"tags,omitempty"`
	Text    string    `json:"text"`
	Source  string    `json:"source,omitempty"`
	Saved   time.Time `json:"saved"`
	Updated time.Time `json:"updated,omitzero"`
}

func (c *memCLI) export(args []string) error {
	out := c.out
	if len(args) > 0 && args[0] != "-" {
		path, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	n := 0
	for _, note := range c.store.Notes(memory.All, "") {
		project := note.Project
		if f := c.store.Folder(project); f != "" {
			project = f
		}
		if err := enc.Encode(exportRow{ID: note.ID, Scope: string(note.Scope), Project: project, Kind: note.Kind, Subject: note.Subject,
			Hosts: note.Hosts, Tags: note.Tags, Text: note.Text, Source: note.Source, Saved: note.Saved, Updated: note.Updated}); err != nil {
			return err
		}
		n++
	}
	if out != c.out {
		fmt.Fprintf(c.out, "Wrote %d notes to %s.\n", n, args[0])
	}
	return nil
}
