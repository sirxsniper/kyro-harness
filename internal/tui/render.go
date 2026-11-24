package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/sirxsniper/kyro-harness/internal/agent"
)

var (
	reBold = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reCode = regexp.MustCompile("`([^`]+)`")
)

// wrap folds text to width, keeping existing line breaks.
func wrap(s string, width int) string {
	if width < 20 {
		width = 20
	}
	return lipgloss.NewStyle().Width(width).Render(s)
}

func inline(s string) string {
	s = reCode.ReplaceAllStringFunc(s, func(m string) string { return sLight.Render(strings.Trim(m, "`")) })
	s = reBold.ReplaceAllStringFunc(s, func(m string) string { return sBold.Render(strings.Trim(m, "*")) })
	return s
}

// renderReply turns the model's Markdown into terminal text.
func renderReply(text string, width int) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	var out []string
	inCode := false
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			out = append(out, sLight.Render("  "+line))
			continue
		}
		switch {
		case strings.HasPrefix(t, "#"):
			out = append(out, sBold.Render(strings.TrimSpace(strings.TrimLeft(t, "#"))))
		case t == "---" || t == "***":
			out = append(out, sDim.Render(strings.Repeat("─", min(width-4, 40))))
		default:
			out = append(out, wrap(inline(line), width-2))
		}
	}
	body := strings.Join(out, "\n")
	lines := strings.Split(body, "\n")
	for i := range lines {
		if i == 0 {
			lines[i] = sAccent.Render(glyphAgent) + " " + lines[i]
		} else {
			lines[i] = "  " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func renderUser(text string, width int) string {
	lines := strings.Split(wrap(text, width-4), "\n")
	for i, l := range lines {
		prefix := "  "
		if i == 0 {
			prefix = sAccent.Bold(true).Render("›") + " "
		}
		pad := width - lipgloss.Width(l) - 3
		if pad < 0 {
			pad = 0
		}
		lines[i] = sUser.Render(" " + prefix + l + strings.Repeat(" ", pad))
	}
	return strings.Join(lines, "\n")
}

var toolLabel = map[string]string{
	"read_file": "Read", "write_file": "Write", "edit": "Edit", "glob": "Find", "grep_search": "Search",
	"run_shell_command": "Shell", "todo_write": "Tasks", "workflow": "Workflow", "ask_user": "Ask",
	"web_search": "Web", "web_fetch": "Fetch", "screenshot": "Screenshot", "view_image": "Image",
	"verify": "Verify", "save_memory": "Memory", "agent": "Agent",
}

func label(tool string) string {
	if l, ok := toolLabel[tool]; ok {
		return l
	}
	return tool
}

// renderToolEnd prints a finished tool call with a short preview.
func renderToolEnd(e agent.Event, width int, expanded bool) string {
	indent := "  "
	if e.Sub != "" {
		indent = "  " + sDim.Render(glyphPipe+" "+e.Sub) + " "
	}
	mark := sAccent.Render(glyphTool)
	if e.IsError {
		mark = sBad.Render(glyphTool)
	}
	lbl := sBold.Render(fmt.Sprintf("%-10s", label(e.Tool)))
	head := indent + mark + " " + lbl + " " + toolSummaryLine(e, width-16)
	var b strings.Builder
	b.WriteString(head)
	pipe := sDim.Render("  " + glyphPipe + " ")
	if e.Sub != "" {
		return b.String()
	}
	switch {
	case e.Diff != "":
		lines := strings.Split(e.Diff, "\n")
		max := 14
		if expanded {
			max = 400
		}
		for i, l := range lines {
			if i == max {
				b.WriteString("\n" + pipe + sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", len(lines)-max)))
				break
			}
			b.WriteString("\n" + diffLine(l, width))
		}
	case e.Tool == "run_shell_command" || e.Tool == "verify":
		prev := outputPreview(e.Output, e.IsError, expanded)
		for _, l := range prev {
			b.WriteString("\n" + pipe + truncate(l, width-6))
		}
	case e.IsError && e.Output != "":
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n") {
			b.WriteString("\n" + pipe + sBad.Render(truncate(l, width-6)))
			break
		}
	case e.Tool == "todo_write" || (e.Tool == "workflow" && expanded):
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n")[1:] {
			b.WriteString("\n" + pipe + taskLine(l))
		}
	case expanded && e.Output != "":
		for _, l := range strings.Split(strings.TrimSpace(e.Output), "\n") {
			b.WriteString("\n" + pipe + truncate(l, width-6))
		}
	}
	return b.String()
}

func toolSummaryLine(e agent.Event, width int) string {
	s := e.Summary
	d := e.Display
	if d != "" && d != s {
		if s != "" && strings.HasPrefix(d, s) {
			d = strings.TrimPrefix(d, s)
			d = strings.TrimLeft(d, " ·")
		}
		if d != "" {
			col := sDim
			if e.IsError {
				col = sBad
			}
			if s == "" {
				return truncate(col.Render(d), width)
			}
			return truncate(s, width*2/3) + " " + col.Render("· "+d)
		}
	}
	return truncate(s, width)
}

func taskLine(l string) string {
	switch {
	case strings.HasPrefix(l, "[x] "):
		return sOK.Render(glyphOK) + " " + sDim.Strikethrough(true).Render(l[4:])
	case strings.HasPrefix(l, "[>] "):
		return sAccent.Render("◼") + " " + sBold.Render(l[4:])
	case strings.HasPrefix(l, "[ ] "):
		return sDim.Render("☐ " + l[4:])
	}
	return l
}

func diffLine(l string, width int) string {
	pipe := sDim.Render("  " + glyphPipe + " ")
	if l == "" {
		return pipe
	}
	switch l[0] {
	case '-':
		n, rest := splitNum(l[1:])
		return pipe + sDel.Render(truncate(fmt.Sprintf("%4s - %s", n, rest), width-6))
	case '+':
		n, rest := splitNum(l[1:])
		return pipe + sAdd.Render(truncate(fmt.Sprintf("%4s + %s", n, rest), width-6))
	default:
		n, rest := splitNum(strings.TrimPrefix(l, " "))
		return pipe + sDim.Render(fmt.Sprintf("%4s   ", n)) + truncate(rest, width-14)
	}
}

func splitNum(s string) (string, string) {
	if i := strings.IndexByte(s, ' '); i > 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// outputPreview picks a few lines of command output to show.
func outputPreview(out string, isErr bool, expanded bool) []string {
	var lines []string
	section := ""
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "exit_code:"):
			continue
		case l == "stdout:" || l == "stderr:":
			section = l
			continue
		case strings.HasPrefix(l, "The command failed.") || strings.HasPrefix(l, "[output was long"):
			continue
		}
		if strings.TrimSpace(l) == "" {
			continue
		}
		if section == "stderr:" && isErr {
			l = sBad.Render(l)
		}
		lines = append(lines, l)
	}
	if expanded || len(lines) <= 4 {
		return lines
	}
	if isErr {
		return append(lines[len(lines)-3:], sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", len(lines)-3)))
	}
	return append(lines[:3], sDim.Render(fmt.Sprintf("… %d more lines · ctrl+o", len(lines)-3)))
}

func truncate(s string, w int) string {
	if w < 8 {
		w = 8
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func renderNotice(e agent.Event, width int) string {
	st := sDim
	mark := "·"
	switch e.Level {
	case "warn":
		st, mark = sWarn, "!"
	case "error":
		st, mark = sBad, glyphFail
	case "ok":
		st, mark = sOK, glyphOK
	}
	prefix := "  "
	if e.Sub != "" {
		prefix = "  " + sDim.Render(glyphPipe+" "+e.Sub) + " "
	}
	return prefix + st.Render(mark+" "+wrap(e.Text, width-6))
}

// gitBranch reads the current branch without running git.
func gitBranch(root string) string {
	b, err := os.ReadFile(filepath.Join(root, ".git", "HEAD"))
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, "ref: refs/heads/") {
		return strings.TrimPrefix(s, "ref: refs/heads/")
	}
	if len(s) >= 7 {
		return s[:7]
	}
	return s
}

func kfmt(n int) string {
	switch {
	case n >= 1000000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprint(n)
}

// glyphs draw [K]YRO in a 6-pixel-high block font. Two pixel rows share one
// terminal row (▀ ▄ █), so the logo is three lines tall and renders cleanly
// in any font.
var glyphs = []struct {
	rows  [6]string
	style lipgloss.Style
}{
	{[6]string{"###", "#..", "#..", "#..", "#..", "###"}, lipgloss.NewStyle().Foreground(cAccent)},
	{[6]string{"#...#", "#..#.", "###..", "#.#..", "#..#.", "#...#"}, lipgloss.NewStyle().Bold(true)},
	{[6]string{"###", "..#", "..#", "..#", "..#", "###"}, lipgloss.NewStyle().Foreground(cAccent)},
	{[6]string{"#...#", ".#.#.", "..#..", "..#..", "..#..", "..#.."}, lipgloss.NewStyle().Foreground(cAccent)},
	{[6]string{"####.", "#...#", "####.", "#.#..", "#..#.", "#...#"}, lipgloss.NewStyle().Foreground(cAccent)},
	{[6]string{".###.", "#...#", "#...#", "#...#", "#...#", ".###."}, lipgloss.NewStyle().Foreground(cAccent)},
}

// Logo returns the three lines of the [K]YRO logo.
func Logo() []string {
	lines := make([]string, 3)
	for gi, g := range glyphs {
		for r := 0; r < 3; r++ {
			top, bot := g.rows[r*2], g.rows[r*2+1]
			var b strings.Builder
			for c := 0; c < len(top); c++ {
				t, u := top[c] == '#', bot[c] == '#'
				switch {
				case t && u:
					b.WriteString("█")
				case t:
					b.WriteString("▀")
				case u:
					b.WriteString("▄")
				default:
					b.WriteString(" ")
				}
			}
			sep := " "
			if gi == len(glyphs)-1 {
				sep = ""
			}
			lines[r] += g.style.Render(b.String()) + sep
		}
	}
	return lines
}

// Banner puts the logo beside up to three lines of details.
func Banner(info []string, width int) string {
	logo := Logo()
	var rows []string
	for i := 0; i < 3; i++ {
		line := "  " + logo[i] + "    "
		if i < len(info) {
			line += info[i]
		}
		rows = append(rows, line)
	}
	return strings.Join(rows, "\n")
}
