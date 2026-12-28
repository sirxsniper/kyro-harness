package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// /model has Kyro Cloud under a heading of its own; picking Sparky asks
// nothing and loads nothing (its rows have no load state), even beside a
// console that says what it has loaded.
func TestModelRowsKyroCloud(t *testing.T) {
	sparky := ModelChoice{Provider: "Kyro Cloud", Info: provider.ModelInfo{ID: "Sparky", Name: "Sparky", Context: 1048576, Vision: true, ToolsNative: true,
		Description: "Kyro Cloud · 1M context · sees pictures"}}
	m := rowsScreen(t, 120, 40, sparky)
	rows := pickRows(openModels(t, m))
	heads := ""
	for _, r := range rows {
		if r := strings.TrimSpace(r); r == "KYRO" || r == "KYRO CLOUD" {
			heads += r + ","
		}
	}
	if heads != "KYRO,KYRO CLOUD," {
		t.Fatalf("headings %q:\n%s", heads, strings.Join(rows, "\n"))
	}
	used := false
	m.o.UseModel = func(c ModelChoice) (agent.Model, error) {
		used = true
		return agent.Model{Provider: c.Provider, Info: c.Info}, nil
	}
	m.o.LoadModel = func(ctx context.Context, c ModelChoice, progress func(string)) error {
		t.Fatal("picking Sparky loads a model")
		return nil
	}
	m.pick = nil
	m.useMain(sparky, m.o.ListModels(context.Background()))
	if !used || m.pick != nil {
		t.Fatalf("picking Sparky: used %v, picker %+v", used, m.pick)
	}
}

// A made file's line under its call: the path (linked), the sides or a
// song's length, the size, a song's lyrics file.
func TestSavedLines(t *testing.T) {
	pic := savedLine(tools.Media{Kind: "image", Path: `C:\Users\dc\.kyro\media\proj\2026-12-28-153012-red-fox.png`, Width: 1024, Height: 1024, Bytes: 2154321})
	if got := ansi.Strip(pic(160)); got != `  ⎿ saved C:\Users\dc\.kyro\media\proj\2026-12-28-153012-red-fox.png · 1024×1024 · 2.1 MB` {
		t.Fatalf("picture: %q", got)
	}
	song := savedLine(tools.Media{Kind: "audio", Path: "/home/dc/.kyro/media/proj/2026-12-28-153512-through-your-eyes.mp3", Seconds: 120, Bytes: 4_800_000,
		Also: []string{"/home/dc/.kyro/media/proj/2026-12-28-153512-through-your-eyes.txt"}})
	if got := ansi.Strip(song(200)); got != "  ⎿ saved /home/dc/.kyro/media/proj/2026-12-28-153512-through-your-eyes.mp3 · 2:00 · 4.6 MB · lyrics: 2026-12-28-153512-through-your-eyes.txt" {
		t.Fatalf("song: %q", got)
	}
	// Narrow: the path's start gives way, its name stays.
	if got := ansi.Strip(pic(60)); !strings.HasSuffix(got, "red-fox.png · 1024×1024 · 2.1 MB") || !strings.Contains(got, "…") {
		t.Fatalf("narrow: %q", got)
	}
	// Wide characters in the path (a CJK or emoji folder) take two cells:
	// the cut is by cells, so no width panics and the line fits.
	wide := savedLine(tools.Media{Kind: "image", Path: `D:\项目\我的应用程序\图片\🦊狐狸\2026-12-28-153012-red-fox.png`, Width: 1024, Height: 1024, Bytes: 2154321})
	for w := 30; w <= 120; w++ {
		got := ansi.Strip(wide(w))
		want := "red-fox.png · 1024×1024 · 2.1 MB"
		if w < 60 {
			want = ".png · 1024×1024 · 2.1 MB" // narrower, the name's start gives way too
		}
		if !strings.HasSuffix(got, want) {
			t.Fatalf("wide at %d: %q", w, got)
		}
		if lim := cellWidth("  ⎿ saved  · 1024×1024 · 2.1 MB") + 10; w >= lim && cellWidth(got) > w {
			t.Fatalf("wide at %d is %d cells: %q", w, cellWidth(got), got)
		}
	}
}

// After a sign-in that turned Kyro Cloud on, the screen says so once;
// the state is kept for the window.
func TestCloudTookSaysOn(t *testing.T) {
	m := memoryModel(t)
	m.cloudSt = cloud.Status{State: "signed_out"}
	asked := 0
	m.o.CloudRefresh = func(ctx context.Context) cloud.Status { asked++; return cloud.Status{State: "on", Console: "kyro"} }
	msg := m.cloudRefresh(true)()
	fm, ok := msg.(funcMsg)
	if !ok || asked != 1 {
		t.Fatalf("refresh: %T, asked %d", msg, asked)
	}
	if cmd := fm(m); cmd == nil || m.cloudSt.State != "on" {
		t.Fatalf("took: %+v", m.cloudSt)
	}
	m.o.CloudRefresh = nil
	if m.cloudRefresh(false) != nil {
		t.Fatal("a refresh with nothing to ask")
	}
}
