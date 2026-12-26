package tui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// ErrCancelled means the user backed out of a prompt.
var ErrCancelled = errors.New("cancelled")

type chooseModel struct {
	title, detail string
	options       []string
	details       []string
	sel           int
	done          bool
	cancel        bool
}

func (c *chooseModel) Init() tea.Cmd { return nil }

func (c *chooseModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "up", "k", "shift+tab":
			c.sel = clampSel(c.sel-1, len(c.options))
		case "down", "j", "tab":
			c.sel = clampSel(c.sel+1, len(c.options))
		case "enter":
			c.done = true
			return c, tea.Quit
		case "esc", "ctrl+c", "q":
			c.cancel = true
			return c, tea.Quit
		default:
			s := k.String()
			if len(s) == 1 && s[0] >= '1' && s[0] <= '9' && int(s[0]-'1') < len(c.options) {
				c.sel = int(s[0] - '1')
				c.done = true
				return c, tea.Quit
			}
		}
	}
	return c, nil
}

func (c *chooseModel) View() string {
	if c.done || c.cancel {
		return ""
	}
	var b strings.Builder
	b.WriteString(sBold.Render(c.title) + "\n")
	if c.detail != "" {
		b.WriteString(c.detail + "\n")
	}
	b.WriteString("\n")
	for i, o := range c.options {
		d := ""
		if i < len(c.details) && c.details[i] != "" {
			d = "   " + sDim.Render(c.details[i])
		}
		if i == c.sel {
			b.WriteString(withBG(" "+sAccent.Render(glyphSel)+" "+o, cSelBG, 0) + d + "\n")
		} else {
			b.WriteString("   " + o + d + "\n")
		}
	}
	b.WriteString(sDim.Render("\n ↑↓ choose · enter confirm · esc cancel"))
	return lipgloss.NewStyle().PaddingLeft(2).Render(b.String()) + "\n"
}

// Choose shows a list and returns the chosen index.
func Choose(title, detail string, options, details []string) (int, error) {
	prepareTerminal()
	m := &chooseModel{title: title, detail: detail, options: options, details: details}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		return -1, err
	}
	if m.cancel {
		return -1, ErrCancelled
	}
	fmt.Printf("  %s %s %s\n", sAccent.Render(glyphSel), title, sBold.Render(options[m.sel]))
	return m.sel, nil
}

var stdin = bufio.NewReader(os.Stdin)

// fieldModel is one question of kyro setup in a field of its own, edited
// as the fields on the Kyro screen are: the arrows, Home and End move the
// cursor, and typing and pasting go in where it is.
type fieldModel struct {
	prompt string
	in     inputState
	width  int
	done   bool
	cancel bool
}

func (f *fieldModel) Init() tea.Cmd { return nil }

func (f *fieldModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyEnter:
			f.done = true
			return f, tea.Quit
		case tea.KeyEsc, tea.KeyCtrlC:
			f.cancel = true
			return f, tea.Quit
		}
		f.in.key(msg)
	}
	return f, nil
}

func (f *fieldModel) View() string {
	if f.done || f.cancel {
		return ""
	}
	room := 0
	if f.width > 0 {
		room = max(f.width-cells(f.prompt)-1, 8)
	}
	return f.prompt + f.in.line(room)
}

// askField asks in a fieldModel and returns what was typed, trimmed.
func askField(prompt string, mask bool) (string, error) {
	f := &fieldModel{prompt: prompt, in: inputState{mask: mask}}
	if _, err := tea.NewProgram(f).Run(); err != nil || f.cancel {
		return "", ErrCancelled
	}
	return strings.TrimSpace(f.in.text), nil
}

// readField reads the answer to prompt: in a field when the input is a
// terminal, which leaves the question and the answer on the screen as a
// typed line does (a key masked, on a line of its own), else a line as it
// comes.
func readField(prompt string, mask bool, fd int, isTerminal func(int) bool, ask func(string, bool) (string, error)) (string, error) {
	if !isTerminal(fd) {
		fmt.Print(prompt)
		l, err := stdin.ReadString('\n')
		if err != nil && l == "" {
			return "", ErrCancelled
		}
		return strings.TrimSpace(l), nil
	}
	line, err := ask(prompt, mask)
	if err != nil {
		return "", ErrCancelled
	}
	if !mask {
		fmt.Println(prompt + line)
		return line, nil
	}
	fmt.Println(prompt)
	if line != "" {
		fmt.Println("  " + sDim.Render(config.Mask(line)))
	}
	return line, nil
}

// Input reads one line, showing def as the default.
func Input(labelText, def string) (string, error) {
	prepareTerminal()
	hint := ""
	if def != "" {
		hint = sDim.Render(" (" + def + ")")
	}
	line, err := readField("  "+labelText+hint+": ", false, int(os.Stdin.Fd()), term.IsTerminal, askField)
	if err != nil {
		return "", err
	}
	if line == "" {
		return def, nil
	}
	return line, nil
}

// Secret reads one line that is not shown as it is typed (an API key), so
// it stays out of the terminal and its scrollback: it shows as dots, and
// once typed masked. When the input is not a terminal it reads a line as
// Input does.
func Secret(labelText string) (string, error) {
	prepareTerminal()
	return readField("  "+labelText+": ", true, int(os.Stdin.Fd()), term.IsTerminal, askField)
}

// SayTo, when set, takes the lines Say would print, by kind: a program
// that answers in data rather than on a terminal (Kyro Desktop's requests
// for what kyro plugin, kyro mcp and kyro doctor do).
var SayTo func(kind, text string)

// Say prints a styled line during setup.
func Say(kind, text string) {
	if SayTo != nil {
		SayTo(kind, text)
		return
	}
	prepareTerminal()
	switch kind {
	case "title":
		fmt.Println("\n  " + sAccent.Render(glyphAgent) + " " + sBold.Render(text))
	case "ok":
		fmt.Println("  " + sOK.Render(glyphOK) + " " + text)
	case "warn":
		fmt.Println("  " + sWarn.Render("!") + " " + text)
	case "error":
		fmt.Println("  " + sBad.Render(glyphFail) + " " + text)
	case "dim":
		fmt.Println("  " + sDim.Render(text))
	default:
		fmt.Println("  " + text)
	}
}

// headerTerminal reports whether Header writes to a terminal (tests set it).
var headerTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

// Header clears the terminal and prints the start screen. In a terminal
// where the screen may move, the logo plays its opening first, each frame
// drawn over the last.
func Header(info []string, tips string, width int) {
	prepareTerminal()
	fmt.Print("\x1b[H\x1b[2J\x1b[3J")
	fmt.Println()
	if motionOK() && headerTerminal() {
		start := time.Now()
		for {
			t := int(time.Since(start)/(100*time.Millisecond)) * 100
			if t >= logoIntro {
				break
			}
			frame := strings.Split(BannerAt(info, width, logoStart, t), "\n")
			for _, row := range frame {
				fmt.Print("\x1b[2K" + row + "\n")
			}
			time.Sleep(100 * time.Millisecond)
			fmt.Printf("\x1b[%dA\r", len(frame)) // back to its first row, first column
		}
	}
	fmt.Println(Banner(info, width))
	fmt.Println()
	if tips != "" {
		fmt.Println("  " + tips)
		fmt.Println()
	}
}

// Styles exposed for the main program's start screen.
func Bold(s string) string   { prepareTerminal(); return sBold.Render(s) }
func Dim(s string) string    { prepareTerminal(); return sDim.Render(s) }
func Accent(s string) string { prepareTerminal(); return sAccent.Render(s) }
func Warn(s string) string   { prepareTerminal(); return sWarn.Render(s) }
