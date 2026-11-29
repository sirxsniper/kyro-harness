package bench

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// HistoryFile is the file in the bench folder that keeps every run of
// /bench, one line each.
const HistoryFile = "history.jsonl"

// AppendHistory adds a run to the history in home.
func AppendHistory(home string, r *PromptResult) error {
	if home == "" {
		return nil
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(home, HistoryFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// History reads every run in home's history, oldest first; a line that
// cannot be read is left out.
func History(home string) []*PromptResult {
	f, err := os.Open(filepath.Join(home, HistoryFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []*PromptResult
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		r := &PromptResult{}
		if json.Unmarshal(sc.Bytes(), r) == nil && r.ID != "" {
			out = append(out, r)
		}
	}
	return out
}

// LastRun is the latest run of the test id in home's history on the
// same start: for a test that starts from a copy of a project, the latest
// on that project; for one in a fresh folder (project ""), the latest in
// a fresh folder. It is nil when there is none.
func LastRun(home, id, project string) *PromptResult {
	if home == "" || id == "" {
		return nil
	}
	var last *PromptResult
	for _, r := range History(home) {
		if r.ID == id && sameProject(r.Project, project) {
			last = r
		}
	}
	return last
}

// Earlier are the runs of test t in home's history on the same start, as
// LastRun finds them, with the same prompt too (a ready-made test whose
// words changed is another test), oldest first.
func Earlier(home string, t Test, project string) []*PromptResult {
	if home == "" || t.ID == "" {
		return nil
	}
	want := strings.Join(strings.Fields(t.Prompt), " ")
	var out []*PromptResult
	for _, r := range History(home) {
		if r.ID == t.ID && sameProject(r.Project, project) && strings.Join(strings.Fields(r.Prompt), " ") == want {
			out = append(out, r)
		}
	}
	return out
}

// RateRun keeps the user's own score, 1 to 10, and note on the run in dir
// (the latest run when dir is ""): in its history line and in its
// report.html, written again. It returns the run as it is now.
func RateRun(home, dir string, score int, note string) (*PromptResult, error) {
	if score < 1 || score > 10 {
		return nil, fmt.Errorf("a score is 1 to 10, not %d", score)
	}
	r, err := UpdateRun(home, dir, func(r *PromptResult) {
		r.Rating = &Rating{Score: score, Note: strings.TrimSpace(note), At: time.Now()}
	})
	if err != nil {
		return nil, err
	}
	// The report is written again with the rating, and with the runs of the
	// test before it as they are now.
	var earlier []*PromptResult
	for _, e := range Earlier(home, Test{ID: r.ID, Prompt: r.Prompt}, r.Project) {
		if !e.Started.Before(r.Started) || e.Dir == r.Dir {
			continue
		}
		earlier = append(earlier, e)
	}
	r.Earlier = earlier
	if n := len(earlier); n > 0 {
		r.Previous = earlier[n-1]
	}
	if r.Dir != "" {
		if _, err := os.Stat(r.Dir); err == nil {
			WriteReport(r)
		}
	}
	return r, nil
}

// UpdateRun changes the run in dir (the latest run when dir is "") in
// home's history and writes its line again; the other lines stay as they
// are. It returns the run as it is now.
func UpdateRun(home, dir string, change func(*PromptResult)) (*PromptResult, error) {
	path := filepath.Join(home, HistoryFile)
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("no bench has run yet")
		}
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	at := -1
	var r *PromptResult
	for i := len(lines) - 1; i >= 0; i-- {
		c := &PromptResult{}
		if json.Unmarshal([]byte(lines[i]), c) != nil || c.ID == "" {
			continue
		}
		if dir == "" || c.Dir == dir || samePath(c.Dir, dir) {
			at, r = i, c
			break
		}
	}
	if r == nil {
		return nil, errors.New("that run is not in the history")
	}
	change(r)
	line, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	lines[at] = string(line)
	tmp, err := os.CreateTemp(home, ".history-*")
	if err != nil {
		return nil, err
	}
	_, werr := tmp.WriteString(strings.Join(lines, "\n") + "\n")
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return nil, werr
	}
	return r, nil
}

// sameProject reports whether two runs started from the same project, or
// both from a fresh folder.
func sameProject(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	return a == b || samePath(a, b)
}
