package tui

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

func TestShortPathKeepsTheProjectName(t *testing.T) {
	p := "~/work/clients/acme/services/billing-api"
	for n, want := range map[int]string{
		60: p,
		30: "~/…/acme/services/billing-api",
		26: "~/…/services/billing-api",
		20: "~/…/billing-api",
		13: "…/billing-api",
		10: "…/billing…",
	} {
		if got := shortPath(p, n); got != want {
			t.Errorf("shortPath(%d) = %q, want %q", n, got, want)
		}
	}
	for n := 1; n <= 45; n++ {
		if got := shortPath("~/code/customer-portal-web-and-admin-dashboard", n); lipgloss.Width(got) > n {
			t.Errorf("shortPath(%d) = %q is %d wide", n, got, lipgloss.Width(got))
		}
	}
	if got := shortPath("/srv/apps/web/frontend", 16); got != "/…/web/frontend" {
		t.Errorf("an absolute path: %q", got)
	}
	if got := shortPath(`C:\Users\dan\work\clients\billing-api`, 24); got != `C:\…\clients\billing-api` {
		t.Errorf("a Windows path: %q", got)
	}
	if got := shortPath("~/code/notes", 12); got != "~/code/notes" {
		t.Errorf("a path that fits: %q", got)
	}
}

// setHome makes dir the home folder Kyro finds: $HOME, and on Windows
// %USERPROFILE%, where os.UserHomeDir looks there.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", dir)
	}
}

func headerRows(t *testing.T, w, h int, project string) []string {
	t.Helper()
	return namedHeaderRows(t, w, h, project, "")
}

// namedHeaderRows is headerRows for a session given a name with /name.
func namedHeaderRows(t *testing.T, w, h int, project, name string) []string {
	t.Helper()
	// The folders are written with / on every system, as the rows below
	// are read.
	home := filepath.ToSlash(t.TempDir())
	setHome(t, home)
	m := fullModel(t, w, h)
	m.o.Version = "v0.1.47"
	m.o.Root = home + "/" + project
	m.a.SetMode(permission.Auto)
	m.sessName = name
	m.fv.headAt = time.Time{}
	return strings.Split(ansi.Strip(m.View()), "\n")
}

// A short window's one-line header keeps the project and the mode before
// the version, the context size and the machine.
func TestOneLineHeaderKeepsProjectAndMode(t *testing.T) {
	rows := headerRows(t, 80, 24, "code/notes")
	if !strings.Contains(rows[0], "~/code/notes") || !strings.Contains(rows[0], "Auto") {
		t.Fatalf("row 1: %q", rows[0])
	}
	if strings.Index(rows[0], "notes") > strings.Index(rows[0], "Auto") {
		t.Errorf("the folder comes before the mode: %q", rows[0])
	}
	deep := headerRows(t, 80, 24, "work/clients/acme/services/billing-api")
	if !strings.Contains(deep[0], "billing-api") || !strings.Contains(deep[0], "Auto") {
		t.Fatalf("a deep folder: %q", deep[0])
	}
	for _, r := range [][]string{rows, deep} {
		if lipgloss.Width(r[0]) > 80 {
			t.Errorf("row 1 is %d wide", lipgloss.Width(r[0]))
		}
	}
	// A longer project name sends the machine away before it loses any of
	// itself or the mode.
	for _, p := range []string{"code/nexus-os-frontend", "code/customer-portal-web"} {
		r := headerRows(t, 80, 24, p)
		name := filepath.Base(p)
		if !strings.Contains(r[0], name) || !strings.Contains(r[0], "Auto") || strings.Contains(r[0], "CPU") {
			t.Errorf("%s: row 1 %q", name, r[0])
		}
	}
	// A name too long for any room is cut, and the mode stays.
	long := headerRows(t, 60, 24, "averyveryverylongprojectnamethatgoesonandonandon")
	if !strings.Contains(long[0], "Auto") || lipgloss.Width(long[0]) > 60 {
		t.Errorf("a very long name: %q", long[0])
	}
}

// The tall header keeps the project's name and the mode on its third row.
func TestTallHeaderKeepsProjectAndMode(t *testing.T) {
	rows := headerRows(t, 120, 40, "work/clients/acme/services/billing-api")
	found := false
	for _, r := range rows[:5] {
		if strings.Contains(r, "billing-api") {
			found = true
			if !strings.Contains(r, "Auto") {
				t.Errorf("the mode is cut: %q", r)
			}
		}
	}
	if !found {
		t.Fatalf("no project name in the header:\n%s", strings.Join(rows[:5], "\n"))
	}
	long := headerRows(t, 120, 40, "code/customer-portal-web-and-admin-dashboard")
	found = false
	for _, r := range long[:5] {
		if strings.Contains(r, "…/customer-portal") {
			found = true
			if !strings.Contains(r, "Auto") {
				t.Errorf("a long name cuts the mode: %q", r)
			}
		}
	}
	if !found {
		t.Fatalf("no project name in the header:\n%s", strings.Join(long[:5], "\n"))
	}
	// A session's name comes after the project and the mode, in the room
	// they leave: cut or left out, never taking the project's room.
	for _, sc := range []struct {
		w, h          int
		project, name string
	}{
		{120, 40, "work/clients/acme/services/billing-api", "tags feature"},
		{120, 40, "code/notes", "tags feature work"},
		{120, 40, "work/clients/acme/services/billing-api", strings.Repeat("tags feature ", 4)},
		{100, 30, "work/clients/acme/services/billing-api", strings.Repeat("tags feature ", 4)},
		{160, 45, "work/clients/acme/services/billing-api", "tags feature"},
	} {
		rows := namedHeaderRows(t, sc.w, sc.h, sc.project, sc.name)
		want := sc.project[strings.LastIndex(sc.project, "/")+1:]
		found := false
		for _, r := range rows[:5] {
			if strings.Contains(r, "/"+want+" · Auto") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%dx%d with the name %q: the project and the mode:\n%s", sc.w, sc.h, sc.name, strings.Join(rows[:5], "\n"))
		}
	}
	// With room, the name shows whole.
	rows = namedHeaderRows(t, 160, 45, "code/notes", "tags feature")
	if !strings.Contains(strings.Join(rows[:5], "\n"), "~/code/notes · Auto · tags feature") {
		t.Fatalf("the name whole:\n%s", strings.Join(rows[:5], "\n"))
	}
}
