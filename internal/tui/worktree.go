package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/worktree"
)

// Left is how the user left the screen: to quit, or for a session in a new
// git worktree (/worktree new), called Name ("" for a name of Kyro's).
type Left struct {
	Worktree bool
	Name     string
}

const worktreeUsage = "Use /worktree new [name], /worktree list, /worktree merge [name] or /worktree remove <name>."

// cmdWorktree is /worktree: the git worktrees Kyro made of this project.
func (m *model) cmdWorktree(args string) tea.Cmd {
	if h := m.a.Host(); h != nil {
		return m.say("Worktrees are made on this machine, and this session works on "+h.Label()+": /host off first.", "warn")
	}
	words := strings.Fields(args)
	verb, name := "list", ""
	if len(words) > 0 {
		verb = strings.ToLower(words[0])
	}
	if len(words) > 1 {
		name = words[1]
	}
	if len(words) > 2 || name != "" && (verb == "list" || verb == "ls") {
		return m.say(worktreeUsage, "warn")
	}
	if m.running && verb != "list" && verb != "ls" {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	switch verb {
	case "list", "ls":
		return m.worktreeList()
	case "new", "add":
		return m.worktreeNew(name)
	case "merge":
		return m.worktreeNamed(name, (*model).worktreeMerge)
	case "remove", "rm":
		if name == "" {
			return m.say("Name the worktree to remove: /worktree remove <name>. /worktree list shows them.", "warn")
		}
		return m.worktreeNamed(name, (*model).worktreeRemove)
	}
	return m.say(worktreeUsage, "warn")
}

// offScreen runs read, which asks git, in the background, then show on the
// screen with what it found.
func offScreen[T any](read func() (T, error), show func(m *model, v T, err error) tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		v, err := read()
		return funcMsg(func(m *model) tea.Cmd { return show(m, v, err) })
	}
}

// sayWhy says err as a sentence.
func (m *model) sayWhy(err error) tea.Cmd {
	s := err.Error()
	return m.say(strings.ToUpper(s[:1])+strings.TrimSuffix(s[1:], ".")+".", "warn")
}

// worktreeNamed finds the worktree called name, or the one this session
// works in when no name is given, and goes on with it.
func (m *model) worktreeNamed(name string, next func(*model, worktree.Tree) tea.Cmd) tea.Cmd {
	own, _, in := config.WorktreeAt(m.o.Root)
	if name == "" {
		if !in {
			return m.say("Name the worktree: /worktree list shows them.", "warn")
		}
		return next(m, own)
	}
	root := m.o.Root
	return offScreen(func() (worktree.Tree, error) {
		p, err := worktree.Find(root)
		if err != nil {
			return worktree.Tree{}, err
		}
		t, err := config.ReadWorktree(p.Repo, name)
		if err != nil {
			err = fmt.Errorf("this project has no worktree called %s: /worktree list shows them", name)
		}
		return t, err
	}, func(m *model, t worktree.Tree, err error) tea.Cmd {
		if err != nil {
			return m.sayWhy(err)
		}
		return next(m, t)
	})
}

// worktreeNew leaves this session for one in a new worktree. A session's
// folder is fixed when it starts, and with it its conversations, snapshots,
// language servers and permissions, so the running one does not move: it is
// saved and ends, and a new one goes on from a copy of its conversation.
func (m *model) worktreeNew(name string) tea.Cmd {
	root := m.o.Root
	return offScreen(func() (int, error) {
		p, err := worktree.Find(root)
		if err != nil {
			return 0, err
		}
		if name == "" {
			_, err = worktree.Check(root, worktree.FreeName(p.Repo))
		} else if _, had := config.ReadWorktree(p.Repo, name); had == nil {
			err = fmt.Errorf("there is a worktree called %s already: kyro -w %s goes into it", name, name)
		} else {
			_, err = worktree.Check(root, name)
		}
		return worktree.NotCommitted(root), err
	}, func(m *model, files int, err error) tea.Cmd {
		if err != nil {
			return m.sayWhy(err)
		}
		title := "Go on in a new worktree?"
		if name != "" {
			title = "Go on in a new worktree, " + name + "?"
		}
		detail := "this session is saved and closes; a new one goes on there"
		if len(m.a.Messages()) > 0 {
			detail += " from a copy of the conversation"
		}
		note := ""
		if files > 0 {
			note = plural1(files, "file", "files") + " not committed here will not be in it."
		}
		if what, _ := m.workRunning(); what != "" {
			note = strings.TrimSpace(note + " Kyro is working: " + what + ". That stops.")
		}
		m.pick = &picker{title: title, wrap: true, note: note, items: []pickItem{
			{Label: "Start it", Detail: detail, Value: true},
			{Label: "Stay here", Detail: "nothing changes", Value: false},
		}, onPick: func(it pickItem) tea.Cmd {
			if it.Value != true {
				return nil
			}
			if m.running {
				return m.say("Wait for Kyro to finish first.", "warn")
			}
			m.left = &Left{Worktree: true, Name: name}
			return tea.Quit
		}}
		return nil
	})
}

// worktreeList shows the project's worktrees; picking one offers what can be
// done with it.
func (m *model) worktreeList() tea.Cmd {
	root := m.o.Root
	type row struct {
		tree  worktree.Tree
		state string
	}
	return offScreen(func() ([]row, error) {
		p, err := worktree.Find(root)
		if err != nil {
			return nil, err
		}
		var rows []row
		for _, t := range config.Worktrees(p.Repo) {
			rows = append(rows, row{t, worktree.Describe(t)})
		}
		return rows, nil
	}, func(m *model, rows []row, err error) tea.Cmd {
		if err != nil {
			return m.sayWhy(err)
		}
		if len(rows) == 0 {
			return m.say("This project has no worktrees yet. /worktree new starts a session in one.", "info")
		}
		p := &picker{title: "Worktrees of " + filepath.Base(rows[0].tree.From), wrap: true, note: "kyro -w <name> goes into one from the shell"}
		for _, r := range rows {
			p.items = append(p.items, pickItem{Label: r.tree.Name, Detail: r.state, Value: r.tree})
		}
		if own, _, in := config.WorktreeAt(root); in {
			p.curMark = "  ● this session"
			p.markCurrent(func(it pickItem) bool { return it.Value.(worktree.Tree).Name == own.Name })
		}
		p.onPick = func(it pickItem) tea.Cmd { return m.worktreeActions(it.Value.(worktree.Tree)) }
		m.pick = p
		return nil
	})
}

func (m *model) worktreeActions(t worktree.Tree) tea.Cmd {
	p := &picker{title: "The worktree " + t.Name, wrap: true, note: t.Path}
	if t.Base != "" {
		p.items = append(p.items, pickItem{Label: "Merge it", Detail: "its work goes into " + t.Base, Value: "merge"})
	}
	p.items = append(p.items,
		pickItem{Label: "Remove it", Detail: "its folder and its branch " + t.Branch, Value: "remove"},
		pickItem{Label: "Leave it", Detail: "nothing changes", Value: ""})
	p.onPick = func(it pickItem) tea.Cmd {
		switch {
		case it.Value == "":
			return nil
		case m.running:
			return m.say("Wait for Kyro to finish first.", "warn")
		case it.Value == "merge":
			return m.worktreeMerge(t)
		}
		return m.worktreeRemove(t)
	}
	m.pick = p
	return nil
}

// worktreeMerge merges t into the branch it was cut from. What is not
// committed in it goes in only once the user says so.
func (m *model) worktreeMerge(t worktree.Tree) tea.Cmd {
	return offScreen(func() (worktree.Merge, error) { return worktree.CanMerge(t) }, func(m *model, g worktree.Merge, err error) tea.Cmd {
		if err != nil {
			return m.sayWhy(err)
		}
		n := len(g.State.Files)
		if n == 0 {
			return m.worktreeDoMerge(g, "")
		}
		p := &picker{title: "Commit " + plural1(n, "file", "files") + " on " + t.Branch + " first?", wrap: true, note: worktree.Names(g.State.Files),
			items: []pickItem{{Label: "Commit and merge", Detail: "with a message you give", Value: "commit"}}}
		if g.State.Commits > 0 {
			p.items = append(p.items, pickItem{Label: "Merge without", Detail: "only what is committed", Value: "merge"})
		}
		p.items = append(p.items, pickItem{Label: "Stop", Detail: "nothing is merged", Value: ""})
		p.onPick = func(it pickItem) tea.Cmd {
			switch it.Value {
			case "merge":
				return m.worktreeDoMerge(g, "")
			case "commit":
				m.input = &inputState{label: "Commit message", hint: "Enter commits and merges · Esc stops", text: "Work from the worktree " + t.Name,
					onSubmit: func(v string) tea.Cmd {
						if strings.TrimSpace(v) == "" {
							return m.say("Nothing was merged: a commit needs a message.", "warn")
						}
						return m.worktreeDoMerge(g, v)
					}}
			}
			return nil
		}
		m.pick = p
		return nil
	})
}

func (m *model) worktreeDoMerge(g worktree.Merge, message string) tea.Cmd {
	t := g.Tree
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	return tea.Sequence(m.say("Merging "+t.Branch+" into "+t.Base+"…", "info"), offScreen(func() (bool, error) {
		if message != "" {
			if err := worktree.Commit(t, message); err != nil {
				return false, fmt.Errorf("nothing was merged, the commit failed: %w", err)
			}
		}
		return true, g.Do()
	}, func(m *model, _ bool, err error) tea.Cmd {
		if err != nil {
			return m.sayWhy(err)
		}
		return m.say("Merged "+t.Branch+" into "+t.Base+" in "+g.Checkout+".", "ok")
	}))
}

// worktreeRemove removes t. One with work that is nowhere else goes only
// after a second yes, and never the one a session works in.
func (m *model) worktreeRemove(t worktree.Tree) tea.Cmd {
	if own, _, in := config.WorktreeAt(m.o.Root); in && own.Path == t.Path {
		return m.say("This session works in "+t.Name+". Leave with /exit: Kyro then asks what becomes of it.", "warn")
	}
	remove := func(lose bool) tea.Cmd {
		return offScreen(func() (string, error) { return worktree.Remove(t, lose) }, func(m *model, note string, err error) tea.Cmd {
			if err != nil {
				return m.sayWhy(err)
			}
			done := m.say("Removed the worktree "+t.Name+" and its branch "+t.Branch+".", "ok")
			if note != "" {
				return tea.Sequence(done, m.sayWhy(errors.New(note)))
			}
			return done
		})
	}
	return offScreen(func() (worktree.State, error) {
		if in := worktree.Sessions(t); len(in) > 0 {
			return worktree.State{}, fmt.Errorf("%s works in the worktree %s (PID %d): close it there first", product.Name(), t.Name, in[0].PID)
		}
		return worktree.Look(t), nil
	}, func(m *model, st worktree.State, err error) tea.Cmd {
		switch {
		case err != nil:
			return m.sayWhy(err)
		case !st.Work():
			return remove(false)
		}
		m.pick = &picker{title: "Remove " + t.Name + " with work that is nowhere else?", wrap: true, note: worktree.Names(st.Files),
			items: []pickItem{
				{Label: "No, keep it", Detail: "/worktree merge " + t.Name + " merges it", Value: false},
				{Label: "Yes, throw it away", Detail: "it has " + st.Words(), Value: true},
			},
			onPick: func(it pickItem) tea.Cmd {
				if it.Value != true {
					return nil
				}
				return remove(true)
			}}
		return nil
	})
}

// worktreeOf is the worktree the session works in, for the header and the
// goodbye; read once, since the session's folder does not change.
func (m *model) worktreeOf() (worktree.Tree, bool) {
	if !m.treeRead {
		t, _, ok := config.WorktreeAt(m.o.Root)
		m.treeRead = true
		if ok {
			m.tree = &t
		}
	}
	if m.tree == nil {
		return worktree.Tree{}, false
	}
	return *m.tree, true
}
