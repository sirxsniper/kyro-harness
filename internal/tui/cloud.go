package tui

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Kyro Cloud on the screen: what its calls made (a line each under the
// call, linked to the file; a picture drawn as a screenshot is where the
// terminal draws pictures), and its state asked again at the start, after
// a sign-in or sign-out, on /reload and after a call of its tools failed,
// so /model and Kyro Desktop's picker follow at once. The tool list of the
// conversation running stays as it began (the agent's SetCloud).

// cloudRefresh asks the console about Kyro Cloud again, in the background
// (Options.CloudRefresh, which hands the answer to the agent); announce
// says, after a sign-in, that it is on when it was not.
func (m *model) cloudRefresh(announce bool) tea.Cmd {
	ask := m.o.CloudRefresh
	if ask == nil {
		return nil
	}
	was := m.cloudSt.State
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st := ask(ctx)
		return funcMsg(func(m *model) tea.Cmd { return m.cloudTook(st, announce && st.State == "on" && was != "on") })
	}
}

// cloudTook keeps the state the console gave and has the model lists
// follow it: the window's picker (remote_models.go) and, for Kyro Desktop,
// its desktop.cloud state part (published here, KC-C).
func (m *model) cloudTook(st cloud.Status, say bool) tea.Cmd {
	m.cloudSt = st
	cmds := []tea.Cmd{m.rcModelsRefresh()}
	if say {
		cmds = append(cmds, m.say(cloud.OnLine, "ok"))
	}
	return tea.Batch(cmds...)
}

// emitMedia prints what a call made under its line: "⎿ saved <path> ·
// 1024×1024 · 2.1 MB" (a song: its length, and its lyrics' file), each
// path linked to its file, and draws the pictures as a screenshot's are
// drawn (inline_pictures, picture_rows): a PNG or a JPEG; an animation its
// still; a WebP only its line.
func (m *model) emitMedia(ms []tools.Media) tea.Cmd {
	if len(ms) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	var pics []tools.Image
	for _, md := range ms {
		line := savedLine(md)
		cmds = append(cmds, m.emit(func(w int) string { return line(w) }))
		switch {
		case md.Kind != "image":
		case md.Poster != nil:
			pics = append(pics, tools.Image{MIME: "image/png", Data: md.Poster, Note: md.Path})
		case md.Data != nil && (md.MIME == "image/png" || md.MIME == "image/jpeg"):
			pics = append(pics, tools.Image{MIME: md.MIME, Data: md.Data, Note: md.Path})
		}
	}
	return tea.Sequence(append(cmds, m.emitPictures(pics))...)
}

// savedLine is a made file's line for a width.
func savedLine(md tools.Media) func(w int) string {
	facts := ""
	switch {
	case md.Kind == "audio":
		facts += " · " + cloud.Length(md.Seconds)
	case md.Width > 0:
		facts += " · " + strconv.Itoa(md.Width) + "×" + strconv.Itoa(md.Height)
	}
	if md.Bytes > 0 {
		facts += " · " + cloud.Size(md.Bytes)
	}
	var also []string
	for _, p := range md.Also {
		word := "and "
		if strings.HasSuffix(strings.ToLower(p), ".txt") {
			word = "lyrics: "
		}
		also = append(also, sDim.Render(" · "+word)+hyperlink(linkTarget(p), sDim.Render(filepath.Base(p))))
	}
	return func(w int) string {
		head := "  ⎿ saved "
		path := md.Path
		if room := w - cellWidth(head+facts) - 1; room > 8 && cellWidth(path) > room {
			path = "…" + keepRight(path, room-1) // the name is what matters
		}
		s := sDim.Render(head) + hyperlink(linkTarget(md.Path), sDim.Render(path)) + sDim.Render(facts)
		return s + strings.Join(also, "")
	}
}

// keepRight is the end of s that fits in cells terminal cells, cut by
// cells, not runes: a wide character (a CJK or emoji folder name) takes two.
func keepRight(s string, cells int) string {
	if cells <= 0 {
		return ""
	}
	for cut := max(cellWidth(s)-cells, 0); ; cut++ {
		out := ansi.TruncateLeft(s, cut, "")
		if out == "" || cellWidth(out) <= cells {
			return out
		}
	}
}
