package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not checks: scenes of replies and tool lines drawn into recordings for
// screenshots (KYRO_SHOTS_GCA=dir). Each writes name.log, the frame, and
// name.size, its columns and rows.

const shotMarkdown = "# Release check\n\n" +
	"## What changed in `render.go`\n\n" +
	"The parser now keeps **bold**, *italic*, `inline code`, ~~struck~~ text and [a link](https://example.com/docs/page). See https://go.dev/doc/effective_go for more, and __underscored bold__ or _underscored italic_.\n\n" +
	"### Steps\n\n" +
	"1. Run the tests with `go test ./...`\n" +
	"2. Fix what fails:\n" +
	"   - nested item one\n" +
	"   - nested item two with a long line that should wrap neatly under its own first word and not under the marker\n" +
	"     - third level item\n" +
	"3. Ship it\n\n" +
	"- [ ] task not done\n" +
	"- [x] task done\n\n" +
	"> **Note:** a quote with `code` inside it, long enough to need wrapping across more than one line of the terminal at narrow widths, really.\n\n" +
	"| File | Lines | Status |\n" +
	"|------|------:|:------:|\n" +
	"| internal/tui/render.go | 813 | `ok` |\n" +
	"| internal/tui/model.go | 2446 | **changed** |\n\n" +
	"```go\n" +
	"func main() {\n" +
	"\tfmt.Println(\"hello, world\") // a comment\n" +
	"\tfor i := 0; i < 10; i++ { if i%2 == 0 { fmt.Printf(\"%d is even and this line is quite long to see what happens when it overflows the width\\n\", i) } }\n" +
	"\t/* a comment that runs\n" +
	"\t   over two lines */\n" +
	"}\n" +
	"```\n\n" +
	"```diff\n" +
	"--- a/notes/store.py\n" +
	"+++ b/notes/store.py\n" +
	"@@ -40,3 +40,4 @@ def tag(path, n, word):\n" +
	"- old line\n" +
	"+ new line\n" +
	"```\n\n" +
	"```json\n" +
	"{\"name\": \"kyro\", \"version\": \"0.1.46\", \"tags\": [\"a\", \"b\"], \"count\": 42, \"ok\": true}\n" +
	"```\n\n" +
	"A wide table:\n\n" +
	"| Phase | Agent | What it did | Time | Tokens | Result | Notes |\n" +
	"|---|---|---|---|---|---|---|\n" +
	"| Plan | main | wrote the plan file and the smoke check script | 3m 31s | 88k | approved | one review round with eight findings |\n" +
	"| Build | builder | store and CLI tags, 31 tests, README | 1m 50s | 515k | passed | none |\n\n" +
	"---\n\n" +
	"Done. **Next:** commit it.\n"

func shotDir(t *testing.T) string {
	dir := os.Getenv("KYRO_SHOTS_GCA")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_GCA")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	return dir
}

func shotModel(t *testing.T, w, h int) *model {
	m := fullModel(t, w, h)
	m.o.Version = "v0.1.47"
	m.o.Root = "/home/sam/code/notes"
	m.sideAt = time.Time{}
	return m
}

func shotWrite(t *testing.T, dir, name string, m *model) {
	v := m.View()
	os.WriteFile(filepath.Join(dir, name+".log"), []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
	os.WriteFile(filepath.Join(dir, name+".size"), []byte(fmt.Sprintf("%d %d", m.width, m.height)), 0o644)
}

// shotReply streams a reply in uneven chunks, as a model does.
func shotReply(m *model, text string) {
	for i := 0; i < len(text); i += 7 {
		m.onEvent(agent.Event{Kind: agent.EvText, Text: text[i:min(i+7, len(text))]})
	}
	m.onEvent(agent.Event{Kind: agent.EvReplyDone})
}

func TestShotsMarkdown(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{80, 120}, {100, 110}, {120, 110}, {160, 110}, {200, 100}, {160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string {
			return renderUser("Show me every kind of `markdown` you can draw, with **bold** too.", w)
		})
		shotReply(m, shotMarkdown)
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
		shotWrite(t, dir, fmt.Sprintf("md_%dx%d", sz[0], sz[1]), m)
	}
}

const shotGoFail = "exit_code: 1\nstdout:\n--- FAIL: TestAdd (0.00s)\n    calc_test.go:7: Add(2, 3) = -1, want 5\nFAIL\nexit status 1\nFAIL\texample.com/calc\t0.002s\n" +
	"The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n"

const shotUnittestFail = "exit_code: 1\nstdout:\n..F.....\nstderr:\n" +
	"======================================================================\n" +
	"FAIL: test_untag_missing (test_notes.TagTests.test_untag_missing)\n" +
	"----------------------------------------------------------------------\n" +
	"Traceback (most recent call last):\n" +
	"  File \"/home/sam/code/notes/test_notes.py\", line 812, in test_untag_missing\n" +
	"    self.assertEqual(rc, 1)\n" +
	"AssertionError: 0 != 1\n" +
	"\n" +
	"----------------------------------------------------------------------\n" +
	"Ran 111 tests in 0.402s\n" +
	"\n" +
	"FAILED (failures=1)\n" +
	"The command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n"

const shotVerifyFail = "FAIL  python3 -m unittest -q  (400ms)\n" +
	"FAIL: test_untag_missing (test_notes.TagTests.test_untag_missing)\n" +
	"Traceback (most recent call last):\n" +
	"  File \"/home/sam/code/notes/test_notes.py\", line 812, in test_untag_missing\n" +
	"    self.assertEqual(rc, 1)\n" +
	"AssertionError: 0 != 1\n" +
	"Ran 111 tests in 0.402s\n" +
	"FAILED (failures=1)\n" +
	"\n" +
	"PASS  bash .kyro/checks/tags-smoke.sh  (800ms) · tags: ok\n" +
	"PASS  go vet ./...  (1.2s)\n" +
	"\nVerify failed. Fix the failures above, then run verify again."

const shotVerifyPass = "PASS  python3 -m unittest -q  (400ms) · Ran 111 tests in 0.402s · OK\n" +
	"PASS  bash .kyro/checks/tags-smoke.sh  (800ms) · tags: ok\n" +
	"PASS  bash .kyro/checks/untag.sh  (300ms)\n" +
	"PASS  bash .kyro/checks/list-tag.sh  (300ms)\n" +
	"PASS  ruff check .  (200ms) · All checks passed!\n" +
	"PASS  python3 -m notes --version  (100ms) · notes 0.3.0\n" +
	"\nAll checks passed."

const shotEditDiff = " 40 def tag(path, n, word):\n" +
	"-41     notes = load(path)\n" +
	"-42     note = notes[n]\n" +
	"+41     notes = load(path)\n" +
	"+42     note = find(notes, n)\n" +
	"+43     if note is None:\n" +
	"+44         raise KeyError(f\"no note {n}\")\n" +
	" 45     tags = note.setdefault(\"tags\", [])\n" +
	" … \n" +
	" 88 def untag(path, n, word):\n" +
	"-89     note[\"tags\"].remove(word)\n" +
	"+89     tags = tags_of(note)\n" +
	"+90     if word not in tags:\n" +
	"+91         return False\n" +
	"+92     note[\"tags\"] = [t for t in tags if t != word]   # keep the order of the others, and drop every copy of the word\n" +
	" 93     save(path, notes)"

const shotNewScript = "+1 #!/bin/sh\n" +
	"+2 # The tags round trip: tag, list --tag, untag.\n" +
	"+3 set -eu\n" +
	"+4 d=$(TMPDIR=\"${KYRO_TMP:-/tmp}\" mktemp -d)\n" +
	"+5 trap 'rm -rf \"$d\"' EXIT\n" +
	"+6 export NOTES_FILE=\"$d/notes.json\"\n" +
	"+7 python3 -m notes add \"buy milk\" >/dev/null\n" +
	"+8 python3 -m notes tag 1 shopping\n" +
	"+9 test \"$(python3 -m notes list --tag shopping | wc -l)\" = 1\n" +
	"+10 if python3 -m notes untag 1 missing; then exit 1; fi\n" +
	"+11 echo \"tags: ok\""

const shotPlanEdit = " 12 ## Decisions\n" +
	"-13 - Storage: a note gets a list of tags.\n" +
	"+13 - Storage: a note gets `\"tags\": [str, ...]`, kept in the order they were added, and a tag given twice is stored once, so untag removes it in one call.\n" +
	" 14 - Matching: whole tag, exact."

func shotTools(m *model) {
	ev := func(e agent.Event) { m.onEvent(e) }
	grep := map[string]any{"pattern": `def test_|class \w+Test`, "path": "test_notes.py"}
	builder := map[string]any{"role": "builder", "task": "You are the build step of a workflow in the notes CLI project. Build exactly the plan in .kyro/plans/notes-tags.md", "background": "true"}
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "glob", Summary: "**/*.py", Display: "4 files"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/store.py", Display: "notes/store.py · 109 lines"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "grep_search", Summary: agent.Summarise("grep_search", grep), Display: "81 matches"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/missing.py", Display: "no such file: notes/missing.py", IsError: true, Output: "no such file: notes/missing.py. Use glob to find it."})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/store.py", Display: "notes/store.py · +7 -3", Diff: shotEditDiff})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/cli.py", Display: "old_string not found in notes/cli.py: the text you gave appears nowhere in the file, not even with its spaces evened out; read the lines again", IsError: true,
		Output: "old_string not found in notes/cli.py: the text you gave appears nowhere in the file, not even with its spaces evened out; read the lines again and copy them exactly as they are, then try the edit once more."})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m unittest -q", Display: "exit 1 · 0.4s", IsError: true, Output: shotUnittestFail})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 1 · 0.6s", IsError: true, Output: shotGoFail})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "git status --short", Display: "exit 0 · 0.0s", Output: "exit_code: 0\nstdout:\n M notes/cli.py\n M notes/store.py\n M test_notes.py\n?? .kyro/plans/notes-tags.md\n?? .kyro/checks/tags-smoke.sh\n"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", map[string]any{"checks": []any{"bash .kyro/checks/tags-smoke.sh", "go vet ./..."}}), Display: "2 of 3 checks passed", IsError: true, Output: shotVerifyFail})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", nil), Display: "6 checks passed", Output: shotVerifyPass})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", builder), Display: "agent 2 · background"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "todo_write", Summary: "task list", Display: "1 of 3 done", Output: "Tasks:\n[x] Add tags to the store\n[>] Add the CLI commands\n[ ] Run the tests"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "notes/notes.py", Display: "notes/notes.py · 3 lines", Diff: "+1 import json\n+2 \n+3 TAGS = \"tags\"  # the key a note keeps its tags under"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "ask_user", Summary: "When `notes list --tag WORD` shows only the tagged notes, what numbers should they carry?", Display: "→ Real list numbers"})
	shotReply(m, "Builder finished; let me run the checks myself before advancing.")
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "→ review", Display: "build → review"})
	ev(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "→ done", Display: "final_checks → done · 9m 52s"})
}

func TestShotsTools(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{80, 120}, {120, 110}, {160, 110}, {160, 45}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Fix the failing tag test.", w) })
		m.turnStart = time.Now().Add(-38 * time.Second)
		shotReply(m, "Let me look.")
		shotTools(m)
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
		shotWrite(t, dir, fmt.Sprintf("tools_%dx%d", sz[0], sz[1]), m)
	}
}

// A failing go test and a failing verify, alone, at the sizes they are
// checked at.
func TestShotsFailures(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Run the tests and the checks.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./...", Display: "exit 1 · 0.6s", IsError: true, Output: shotGoFail})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m unittest -q", Display: "exit 1 · 0.4s", IsError: true, Output: shotUnittestFail})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", nil), Display: "2 of 3 checks passed", IsError: true, Output: shotVerifyFail})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", nil), Display: "6 checks passed", Output: shotVerifyPass})
		shotWrite(t, dir, fmt.Sprintf("fail_%dx%d", sz[0], sz[1]), m)
	}
}

func TestShotsDiffs(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Add the tags smoke check.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: ".kyro/checks/tags-smoke.sh", Display: ".kyro/checks/tags-smoke.sh · 11 lines", Diff: shotNewScript})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: ".kyro/plans/notes-tags.md", Display: ".kyro/plans/notes-tags.md · +1 -1", Diff: shotPlanEdit})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/store.py", Display: "notes/store.py · +7 -3", Diff: shotEditDiff})
		shotWrite(t, dir, fmt.Sprintf("diff_%dx%d", sz[0], sz[1]), m)
	}
}

func TestShotsUserBand(t *testing.T) {
	dir := shotDir(t)
	m := shotModel(t, 160, 45)
	m.emit(func(w int) string {
		return renderUser("Use a workflow: add tags to notes (`notes tag N WORD`, `notes untag N WORD`, `notes list --tag WORD`), stored with each note in the JSON file.", w)
	})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/store.py", Display: "notes/store.py · 109 lines"})
	shotReply(m, "Read the store. Here is what I found.")
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	m.emit(func(w int) string {
		return renderUserWith("Why does this rule fail? [pasted text 1 · 3,000 lines · 260 KB] It worked yesterday.", "@Makefile 2 KB", w)
	})
	var long []string
	for i := 1; i <= 60; i++ {
		long = append(long, fmt.Sprintf("line %d of the pasted log: worker %d finished its batch", i, i))
	}
	m.emit(func(w int) string { return renderUser("What went wrong here?\n"+strings.Join(long, "\n"), w) })
	shotWrite(t, dir, "user_160x45", m)
	m2 := shotModel(t, 160, 70)
	m2.emit(func(w int) string { return renderUser("What went wrong here?\n"+strings.Join(long, "\n"), w) })
	m2.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "worker.log", Display: "worker.log · 60 lines"})
	shotWrite(t, dir, "userfold_160x70", m2)
}

func TestShotsThinking(t *testing.T) {
	dir := shotDir(t)
	m := shotModel(t, 140, 70)
	m.emit(func(w int) string { return renderUser("Why does untag fail?", w) })
	m.reason.open = true
	m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: "The user wants to know why untag fails. Let me think about the store.\n\nThe store keeps `tags` as a list; untag calls **remove**, which only drops the first copy.\n- so duplicates stay\n- and the test expects rc 1 when the word is missing\n\n```python\nnote['tags'].remove(word)\n```\n"})
	m.reason.start = time.Now().Add(-14 * time.Second)
	shotReply(m, "Because `remove` only drops the first copy.")
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	shotWrite(t, dir, "think_140x70", m)
}

const shotPlan = "# Plan: tags for notes\n\n## Goal\n`notes tag N WORD` adds tag WORD to the note shown as N by `list`.\n\n## Decisions (fixed)\n- **Storage**: a note gets `\"tags\": [str, ...]`.\n- **Matching**: whole tag, exact.\n\n> Risk: the README snapshot may drift.\n\n| Check | Proves |\n|---|---|\n| `python3 -m unittest -q` | the suite passes |\n| `sh .kyro/checks/tags.sh` | the round trip works |\n\n```bash\npython3 -m unittest -q\n```\n"

func TestShotsPlanAndHistory(t *testing.T) {
	dir := shotDir(t)
	m := shotModel(t, 160, 80)
	m.emit(func(w int) string { return renderShown("Plan", shotPlan, w, false) })
	m.emit(static(""))
	m.emit(historyBlock(shotHistory(shotPlan), true))
	shotWrite(t, dir, "plan_160x80", m)
}

// shotHistory is a reopened session whose one exchange was the plan.
func shotHistory(reply string) []provider.Message {
	return []provider.Message{{Role: "user", Content: "Plan tags for notes."}, {Role: "assistant", Content: reply}}
}

func TestShotsWorkflow(t *testing.T) {
	dir := shotDir(t)
	m := shotModel(t, 160, 45)
	m.a.State().Workflow = nil
	m.emit(func(w int) string { return renderUser("Use a workflow: add tags to notes.", w) })
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: ".kyro/plans/notes-tags.md", Display: ".kyro/plans/notes-tags.md · 40 lines", Diff: "+1 # Plan: tags for notes\n+2 \n+3 ## Goal\n+4 `notes tag N WORD` adds the tag WORD to the note shown as N by `list`, and `untag` takes it off again; both keep the other tags in their order."})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "todo_write", Summary: "task list", Display: "0 of 3 done", Output: "Tasks:\n[>] Add tags to the store\n[ ] Add the CLI commands\n[ ] Run the tests"})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "start", Display: "build · .kyro/plans/notes-tags.md"})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/store.py", Display: "notes/store.py · +7 -3", Diff: shotEditDiff})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "→ done", Display: "final_checks → done · " + tools.Took(9*time.Minute+52*time.Second)})
	shotReply(m, "Tags work: `tag`, `untag` and `list --tag`, with 31 tests.")
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	shotWrite(t, dir, "wf_160x45", m)
}

// A verify with two long failures, as the conversation keeps it, then a
// message written while Kyro works and the reply after it.
func TestShotsLongVerify(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Run the checks.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", nil), Display: "2 of 4 checks passed", IsError: true, Output: twoLongFailures()})
		m.emit(func(w int) string {
			return renderUserWith("Fix the vet problems first.", "· Kyro reads it at its next step", w)
		})
		shotReply(m, "I will fix the vet problems first, then the failing test cases.")
		shotWrite(t, dir, fmt.Sprintf("longverify_%dx%d", sz[0], sz[1]), m)
	}
}

// A new 82-line check script, in the conversation and whole (ctrl+o).
func TestShotsLongNewFile(t *testing.T) {
	dir := shotDir(t)
	var lines []string
	for i := 1; i <= 80; i++ {
		lines = append(lines, fmt.Sprintf("+%d echo \"step %d: notes tag %d urgent\" # check %d", i, i, i, i))
	}
	lines = append(lines, " … 2 more changed lines")
	m := shotModel(t, 160, 110)
	m.emit(func(w int) string { return renderUser("Add the tags check script.", w) })
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: ".kyro/checks/tags.sh", Display: ".kyro/checks/tags.sh · new, +82 lines", Diff: strings.Join(lines, "\n")})
	m.openOutput()
	shotWrite(t, dir, "newfile_160x110", m)
}

// Addresses inside bold, italic and struck text, and code in a link.
func TestShotsEmphasisAddress(t *testing.T) {
	dir := shotDir(t)
	m := shotModel(t, 120, 40)
	m.emit(func(w int) string { return renderUser("Where are the docs?", w) })
	shotReply(m, "Open **https://example.com/docs** now. See *https://example.com*.\n\n"+
		"It was ~~https://old.example.com~~ before, and ~~`old.go` at https://old.example.com/src~~ is gone.\n\n"+
		"Read [the `tags` docs](https://go.dev/doc) first.\n\n"+
		"**Open https://localhost:8080 in your browser and sign in as admin.**\n\n"+
		"*See https://example.com/docs for the rest of the setup steps.*\n\n"+
		"**Run `make check` before you push the branch.**\n\n"+
		"*Keep **every** note as it is.* **A ~~struck~~ word stays bold after it.**\n")
	shotWrite(t, dir, "emph_120x40", m)
}

// Failures whose hidden lines are counted, one as a line, and agents whose
// tasks open with a numbered list or a bold heading.
func TestShotsFailureCounts(t *testing.T) {
	dir := shotDir(t)
	five := "exit_code: 1\nstdout:\nFAIL: test_a (t.T)\nValueError: bad\nt.py:3: in test_a\nx\nFAILED (failures=1)\n"
	short := "FAIL  go test ./...  (1.2s)\n--- FAIL: TestAdd (0.00s)\n    calc_test.go:7: Add(2, 3) = -1, want 5\nFAIL\n\n" +
		"PASS  go vet ./...  (0.8s) · ok\n\nVerify failed. Fix the failures above, then run verify again."
	nine := "FAIL  python3 -m unittest -q  (0.4s)\n" + strings.Join([]string{"..F.....", "FAIL: test_untag_missing (test_notes.TagTests.test_untag_missing)",
		"Traceback (most recent call last):", "  File \"test_notes.py\", line 812, in test_untag_missing", "    self.assertEqual(rc, 1)",
		"AssertionError: 0 != 1", "Ran 111 tests in 0.402s", "FAILED (failures=1)", "exit status 1"}, "\n") + "\n\nVerify failed. Fix the failures above, then run verify again."
	for _, sz := range [][2]int{{120, 40}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Run the tests and the checks.", w) })
		ev := func(e agent.Event) { m.onEvent(e) }
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m unittest t", Display: "exit 1 · 0.1s", IsError: true, Output: five})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", nil), Display: "1 of 2 checks passed", IsError: true, Output: short})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: agent.Summarise("verify", nil), Display: "0 of 1 checks passed", IsError: true, Output: nine})
		for _, task := range []string{"Do the following:\n1. Read notes/cli.py and list every command.\n2. Report.", "**Task**\nReview the diff."} {
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": "reviewer", "task": task, "background": "true"}), Display: "agent 3 · background"})
		}
		shotWrite(t, dir, fmt.Sprintf("counts_%dx%d", sz[0], sz[1]), m)
	}
}

// Italic text and code inside bold text in a reply and in a thought, and
// agents whose tasks are one bold sentence, italic text or a task box.
func TestShotsNestedEmphasis(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{120, 40}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Can I push the branch now?", w) })
		m.reason.open = true
		m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: "**Checking `render.go` first**\n\nThe bold span **holds *italic* text** and **a `code` chip**, and plain **bold** stays bold."})
		m.reason.start = time.Now().Add(-6 * time.Second)
		shotReply(m, "**Do *not* push the branch.** The checks still fail.\n\n"+
			"**Note: *this* matters**, and **a** and **b** stay two bold words.\n\n"+
			"***Every*** note keeps its tags; *see **this** first*. Globs such as *.go and *.py stay as typed.\n")
		ev := func(e agent.Event) { m.onEvent(e) }
		for _, task := range []string{"**Fix the failing test in calc_test.go.**", "Review the diff and *only* report real bugs.", "- [ ] Review the diff"} {
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": "reviewer", "task": task, "background": "true"}), Display: "agent 3 · background"})
		}
		shotWrite(t, dir, fmt.Sprintf("nested_%dx%d", sz[0], sz[1]), m)
	}
}

// Code that holds stars inside bold text in a thought, a bold heading that
// holds an italic word, and agents whose tasks put a code block or a table
// under a lead-in, or an abbreviation inside the sentence.
func TestShotsCodeInBold(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("What does View draw?", w) })
		m.reason.open = true
		m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: "**Look at `func (m *model) View()`**\n\n**Check `**kwargs` handling**, then **run `ls *.go` now**."})
		m.reason.start = time.Now().Add(-5 * time.Second)
		shotReply(m, "View draws the frame from the model.\n**Next *steps***\nRun the tests, then read the frame.\n")
		ev := func(e agent.Event) { m.onEvent(e) }
		for _, task := range []string{
			"Review this function for bugs:\n```go\nfunc add(a, b int) int { return a - b }\n```",
			"| a | b |\n|---|---|\nReview the table above.",
			"Review the new flags (e.g. --json) and report what breaks.",
			"**Next *steps***\nRun the tests.",
		} {
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": "reviewer", "task": task, "background": "true"}), Display: "agent 4 · background"})
		}
		shotWrite(t, dir, fmt.Sprintf("codebold_%dx%d", sz[0], sz[1]), m)
	}
}

// Italic words in a thought, globs that keep their stars, and agents whose
// tasks hold stars inside code.
func TestShotsStarsInCode(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Why does the move skip pinned notes?", w) })
		m.reason.open = true
		m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: "M is a position in the *displayed* list, so only reorder the *unpinned* notes.\n\n" +
			"Check `*Store` and *see `cfg.go`* first; globs such as *.go and *.py stay, and 2 * 3 * 4 is a sum."})
		m.reason.start = time.Now().Add(-7 * time.Second)
		shotReply(m, "The move counts pinned notes, so it lands one place off.\n")
		ev := func(e agent.Event) { m.onEvent(e) }
		for _, task := range []string{
			"Find uses of `*Store` and `*State` in agent.go.",
			"Review `internal/**/*.go` for bugs.",
			"Fix the `**kwargs` handling in cli.py.",
			"Review the new flags (e.g. --json) and report what breaks.",
		} {
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": "reviewer", "task": task, "background": "true"}), Display: "agent 5 · background"})
		}
		shotWrite(t, dir, fmt.Sprintf("stars_%dx%d", sz[0], sz[1]), m)
	}
}

// Italic text in a thought that holds bold text, and agents whose task
// sentence ends in code made of dots, beside a short display.
func TestShotsCodeAtSentenceEnd(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Which packages fail?", w) })
		m.reason.open = true
		m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: "The store is *only **one** file*, so the tests are quick.\n\n" +
			"Then *run **`go vet`** before the tests* and read what fails."})
		m.reason.start = time.Now().Add(-4 * time.Second)
		shotReply(m, "Two packages fail; the store's tests pass.\n")
		ev := func(e agent.Event) { m.onEvent(e) }
		for _, c := range []struct{ role, task string }{
			{"builder", "Run the tests with `go test ./...`."},
			{"reviewer", "Review every package under `internal/...`."},
			{"checker", "Check the output of `ls ..`."},
			{"reviewer", "Find uses of `*Store` and `*State` in agent.go."},
		} {
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": c.role, "task": c.task, "background": "true"}), Display: "agent 6 · background"})
		}
		shotWrite(t, dir, fmt.Sprintf("codeend_%dx%d", sz[0], sz[1]), m)
	}
}

// Agents whose task quotes the user's words, or names Go package patterns
// without backticks.
func TestShotsQuotedTasks(t *testing.T) {
	dir := shotDir(t)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := shotModel(t, sz[0], sz[1])
		m.emit(func(w int) string { return renderUser("Use a workflow: add tags to notes.", w) })
		shotReply(m, "The plan is approved, so the build starts now.\n")
		ev := func(e agent.Event) { m.onEvent(e) }
		for _, c := range []struct{ role, task string }{
			{"critic", "The user's exact request:\n«Use a workflow: add tags to notes. `notes tag N WORD` adds a tag to note N, `notes untag N WORD` removes it.»\n\nThe plan they approved is at .kyro/plans/tag-command.md."},
			{"critic", "The user asked:\n\"Add tags to notes. Make it fast.\""},
			{"critic", "The user's exact request:\n“Add a tags command.”"},
			{"builder", "Run go test ./... and fix what fails."},
			{"builder", "Leave TestAdd untouched; verify with go vet ./... and go test ./...."},
			{"reviewer", "Review internal/... for races."},
		} {
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": c.role, "task": c.task, "background": "true"}), Display: "agent 6 · background"})
		}
		shotWrite(t, dir, fmt.Sprintf("quoted_%dx%d", sz[0], sz[1]), m)
	}
}
