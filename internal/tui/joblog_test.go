package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// requestLog writes a job's log of n lines, each naming its number.
func requestLog(t *testing.T, n int) string {
	t.Helper()
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "GET /api/notes/%d 200 OK in 3ms\n", i)
	}
	p := filepath.Join(t.TempDir(), "job-3.log")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func paneText(rows []string) string { return ansi.Strip(strings.Join(rows, "\n")) }

// A long job log is shown and copied whole, not with its middle cut out.
func TestWorkViewShowsAndCopiesTheWholeJobLog(t *testing.T) {
	var copied string
	old := copyText
	copyText = func(s string) string { copied = s; return "pbcopy" }
	defer func() { copyText = old }()
	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	j := tools.BackgroundItem{ID: 3, Kind: tools.KindShell, State: "exited 0", Command: "npm run dev", Log: requestLog(t, 3000)}
	text := paneText(m.jobDetail(j, 100))
	for _, want := range []string{"GET /api/notes/1 200", "GET /api/notes/1500 200", "GET /api/notes/3000 200"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the pane holds %q:\n%.300s", want, text)
		}
	}
	if strings.Contains(text, "characters cut") || strings.Contains(text, "earlier lines are in") {
		t.Fatalf("nothing of the log is left out:\n%.300s", text)
	}
	m.copyWork(workItem{kind: "job", job: j})
	if !strings.Contains(copied, "GET /api/notes/1500 200") || strings.Count(copied, "\n")+1 != 3000 || strings.Contains(copied, "characters cut") {
		t.Fatalf("c copies the whole log: %d lines", strings.Count(copied, "\n")+1)
	}
	if m.work.note != "Copied the output (3000 lines)" || !m.work.noteOK {
		t.Fatalf("the copy is said: %q", m.work.note)
	}
}

// A log longer than the view reads is read from its end, and the pane
// and the copy say its start is left out.
func TestWorkViewReadsTheEndOfAHugeJobLog(t *testing.T) {
	p := requestLog(t, 8000)
	text, cut := jobLog(p)
	lines := strings.Split(text, "\n")
	if !cut || len(lines) != jobLines || lines[0] != "GET /api/notes/3001 200 OK in 3ms" || lines[len(lines)-1] != "GET /api/notes/8000 200 OK in 3ms" {
		t.Fatalf("the last %d lines, cut: %v, %d lines from %q", jobLines, cut, len(lines), lines[0])
	}

	// Over wholeMax: the end is read, without the part line it starts in.
	big := filepath.Join(t.TempDir(), "job-4.log")
	line := strings.Repeat("x", 1999) + "\n"
	body := strings.Repeat(line, wholeMax/len(line)+50) + "the last line\n"
	if err := os.WriteFile(big, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	text, cut = jobLog(big)
	lines = strings.Split(text, "\n")
	if !cut || lines[len(lines)-1] != "the last line" || len(lines[0]) != 1999 || len(text) > wholeMax {
		t.Fatalf("the end of a long log, whole lines only: cut %v, first line %d long, %d bytes", cut, len(lines[0]), len(text))
	}

	var copied string
	old := copyText
	copyText = func(s string) string { copied = s; return "terminal" }
	defer func() { copyText = old }()
	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	j := tools.BackgroundItem{ID: 5, Kind: tools.KindShell, State: "exited 0", Command: "npm run dev", Log: p}
	if pane := paneText(m.jobDetail(j, 100)); !strings.Contains(pane, "… the earlier lines are in the file above") {
		t.Fatalf("the pane says where the earlier lines are:\n%.300s", pane)
	}
	m.copyWork(workItem{kind: "job", job: j})
	if !strings.HasPrefix(copied, "GET /api/notes/3001 ") || m.work.note != "Sent the end of the output (5000 lines) to your terminal's clipboard" || m.work.noteOK {
		t.Fatalf("c copies the end and says so: %q", m.work.note)
	}
}

// The log is wrapped once per read and width, not on every frame, and
// read again when its file changes, whether the job runs or has ended.
func TestWorkViewWrapsAJobLogOnce(t *testing.T) {
	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	p := requestLog(t, 3000)
	j := tools.BackgroundItem{ID: 3, Kind: tools.KindShell, Running: true, State: "running", Command: "npm run dev", Log: p, Started: time.Now().Add(-time.Hour)}
	m.jobDetail(j, 100)
	rows := m.work.jobRows
	m.work.jobAt = time.Now().Add(-time.Second) // past the time between reads
	m.jobDetail(j, 100)
	if len(rows) == 0 || &m.work.jobRows[0] != &rows[0] {
		t.Fatal("a log read again unchanged keeps the rows already wrapped")
	}
	m.jobDetail(j, 60)
	if &m.work.jobRows[0] == &rows[0] || m.work.jobRowsW != 60 {
		t.Fatal("a new width wraps the log again")
	}

	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("one more line\n")
	f.Close()
	m.work.jobAt = time.Now().Add(time.Hour) // read just now, whatever the clock does next
	if strings.Contains(paneText(m.jobDetail(j, 60)), "one more line") {
		t.Fatal("the log is read at most twice a second")
	}
	m.work.jobAt = time.Now().Add(-time.Second)
	if !strings.Contains(paneText(m.jobDetail(j, 60)), "one more line") {
		t.Fatal("a running job's log is read again")
	}

	// Ended a minute ago and read since: a line written later, by a
	// process the job left behind, is still shown.
	j.Running, j.Ended, j.State = false, time.Now().Add(-time.Minute), "exited 0"
	f, err = os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("a later line\n")
	f.Close()
	m.work.jobAt = time.Now().Add(-time.Second)
	if !strings.Contains(paneText(m.jobDetail(j, 60)), "a later line") {
		t.Fatal("an ended job's log that grows is read again")
	}

	// A file of the same size and time is not read or wrapped again,
	// whatever it holds now.
	rows = m.work.jobRows
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(body), "a later line", "a new line!!", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	m.work.jobAt = time.Now().Add(-time.Second)
	pane := paneText(m.jobDetail(j, 60))
	if &m.work.jobRows[0] != &rows[0] || strings.Contains(pane, "a new line!!") || !strings.Contains(pane, "a later line") {
		t.Fatal("an unchanged log keeps the rows already wrapped")
	}
}
