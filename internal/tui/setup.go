package tui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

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

// Input reads one line, showing def as the default.
func Input(labelText, def string) (string, error) {
	prepareTerminal()
	hint := ""
	if def != "" {
		hint = sDim.Render(" (" + def + ")")
	}
	fmt.Printf("  %s%s: ", labelText, hint)
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		return "", ErrCancelled
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}

// Secret reads one line that is not shown as it is typed (an API key), so
// it stays out of the terminal and its scrollback; once typed it shows
// masked. When the input is not a terminal it reads a line as Input does.
func Secret(labelText string) (string, error) {
	prepareTerminal()
	fmt.Printf("  %s: ", labelText)
	return readSecret(int(os.Stdin.Fd()), term.IsTerminal, term.ReadPassword)
}

// readSecret is Secret's reading, with the terminal's functions passed in.
func readSecret(fd int, isTerminal func(int) bool, readHidden func(int) ([]byte, error)) (string, error) {
	var line string
	if isTerminal(fd) {
		b, err := readHidden(fd)
		fmt.Println() // the Enter that ended it was not shown either
		if err != nil {
			return "", ErrCancelled
		}
		line = strings.TrimSpace(string(b))
		if line != "" {
			fmt.Println("  " + sDim.Render(config.Mask(line)))
		}
		return line, nil
	}
	l, err := stdin.ReadString('\n')
	if err != nil && l == "" {
		return "", ErrCancelled
	}
	return strings.TrimSpace(l), nil
}

// Say prints a styled line during setup.
func Say(kind, text string) {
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

// Header clears the terminal and prints the start screen.
func Header(info []string, tips string, width int) {
	prepareTerminal()
	fmt.Print("\x1b[H\x1b[2J\x1b[3J")
	fmt.Println()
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
