package tui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not a check: a long workflow session in Bypass, as in the report from a Mac,
// drawn through the renderer into recordings for screenshots
// (KYRO_RENDER_SCREEN=dir): screen_WxH.log, everything the terminal was
// sent, and screen_WxH.size, at 203x52, 160x45 and 80x24. The game's data,
// a task, a queued message and the input hold joined emoji with VS16 on a
// later character, which the terminal counts part by part; a command prints
// a progress line, and the builder runs a script written over several
// lines.
func TestRenderScreens(t *testing.T) {
	dir := os.Getenv("KYRO_RENDER_SCREEN")
	if dir == "" {
		t.Skip("set KYRO_RENDER_SCREEN")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	for _, sz := range [][2]int{{203, 52}, {160, 45}, {80, 24}} {
		w, h := sz[0], sz[1]
		m := frameScene(t, w, h, "/Users/sam/Downloads/NexusOS")
		m.o.Version = "v0.1.52"
		m.hw = hwInfo{Host: "mac", OS: "macOS", CPU: "Apple M5", Threads: 10, CPUPct: 20, MemUsed: 14 << 30, MemTotal: 32 << 30}
		var rec bytes.Buffer
		f := tea.NewFrames(&rec, w, h)
		draw := func() { f.Draw(m.View()) }
		now := time.Now()
		start := now.Add(-5*time.Minute - 43*time.Second)
		m.a.State().Workflow = &tools.Workflow{Goal: "Build a double-clickable browser game in game/ that plays the Zombies Aren't Real loop, milestones M0 to M2", Phase: "build",
			Started: start, PhaseStart: map[string]time.Time{"build": start}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}
		activity := "Shell cd /Users/sam/Downloads/NexusOS && python3 - <<'PY'\nimport json, glob\nfor p in glob.glob('build/data/*.json'):"
		m.fr.runs = func() []agent.Run {
			return []agent.Run{{ID: 2, Role: "builder", Phase: "build", Background: true, BgID: 2, State: "running", Started: start, Tokens: 376_000, Activity: activity, StepCount: 41}}
		}
		m.fr.bgItems = func() []tools.BackgroundItem {
			return []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Label: "builder · Build step", Role: "builder", Phase: "build", Started: start, Running: true, State: "running", Activity: activity, Tools: 41}}
		}
		m.fr.wfTokens = func() int64 { return 55_000 }
		var changes []snapshot.Change
		for i, name := range []string{"00-fact-sheet.md", "01-game-design-overview.md", "02-units-and-buildings.md", "03-battle-abilities.md", "04-zombies-and-infection.md", "05-civilians-and-evacuation.md", "06-economy-and-progression.md", "07-modes-campaign-coop.md", "build/data/game/units.json", ".kyro/checks/data.sh"} {
			changes = append(changes, snapshot.Change{Path: name, Added: 30 + 9*i})
		}
		m.addChanges(changes)
		m.setMode(permission.Full)
		m.running, m.agentTurn, m.started, m.turnStart = true, true, now.Add(-6*time.Minute-37*time.Second), now
		m.mainTool = "workflow"
		m.stats.Model, m.stats.Stage, m.stats.LiveTPS = "kyro", "waiting", 160.6
		m.stats.CtxUsed, m.stats.CtxMax, m.stats.CompactAt = 376_000, 1_048_576, 943_718
		m.setSuggest("build the html game now, milestone M0 to M2")
		// The zombie at the end of a task and of the input, rows nothing is
		// drawn after, and later of a queued message.
		m.a.State().Todos = []tools.Todo{{Content: "Add the zombie unit 🧟\u200d♂\ufe0f", Status: "in_progress", Started: now}, {Content: "Check the detective 🕵\ufe0f\u200d♂\ufe0f and the eye 👁\ufe0f\u200d🗨\ufe0f", Status: "pending"}}
		m.ta.SetValue("and the zombie icon 🧟\u200d♂\ufe0f, thumbs up 👍🏽 and the flag 🇬🇧 " + strings.Repeat("👍🏽", 30))
		m.fitInput()
		draw()

		ev := func(e agent.Event) { m.Update(evMsg(e)) }
		reply := func(text string) {
			for i := 0; i < len(text); {
				j := min(i+9, len(text))
				for j < len(text) && !utf8.RuneStart(text[j]) {
					j++
				}
				ev(agent.Event{Kind: agent.EvText, Text: text[i:j]})
				m.frame++
				draw()
				i = j
			}
			ev(agent.Event{Kind: agent.EvReplyDone})
			draw()
		}
		units := func(sign string, n int, extra string) string {
			return fmt.Sprintf("%s%d\t{ \"id\": \"mortar\", \"icon\": \"🧟\u200d♂\ufe0f\", \"slot\": 2, \"name\": \"Mortar\", \"category\": \"artillery\", \"cost\": 75, \"cost_outside\": 90, \"cost_seen_in_store_screenshot\": 80%s }", sign, n, extra)
		}
		for round := 0; round < 3; round++ {
			ev(agent.Event{Kind: agent.EvReasoning, Text: "So why did zombies glob fail? Because resolve() in assetlib: hits = glob.glob(p) if any(c in p for c in '*?['), the pattern contains * ✓ so glob: pattern *_NESW.png should match.\n"})
			m.thinking = true
			draw()
			reply("Venice nodes 682 / edges 773, much less than the geojson's 1,640/1,419 because components < 40 nodes were dropped. Reasonable.\n\nLet me fix the two things and re-run checks (data.sh + rules_parity.sh), then start writing the game.\n")
			diff := units(" ", 58, "") + "\n" + units("-", 59, "") + "\n" + units("+", 59, ", \"cost_escalation\": 1") + "\n" +
				" 60\t  \"damage\": 10, \"fire_rate_per_min\": 5, \"range_min_m\": 160, \"range_max_m\": 600, \"range_max_m_in_store_screenshot\": 630,"
			ev(agent.Event{Kind: agent.EvToolStart, Tool: "edit", Summary: "build/data/game/units.json"})
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "build/data/game/units.json", Display: "+1 −1", Diff: diff})
			draw()
			ev(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "cd /Users/sam/Downloads/NexusOS && python3 - <<'PY'"})
			ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "cd /Users/sam/Downloads/NexusOS && python3 - <<'PY'", Display: "exit 1 · 0.8s", IsError: true,
				Output: "exit_code: 1\nstdout:\nchecking packs \x1b[2K\x1b[1G[####------] 41%\x1b[1A\nstderr:\nAssertionError: do-not-ship pack appears in CREDITS.md: pixel-art-cannon-and-artillery-lpc\n"})
			draw()
			reply("Also update export_web_data's manifest counts for cards the same way ✅, then re-run export + data.sh + rules_parity.sh.\n\nThen write the game code. Time to move fast but carefully.\n")
		}
		queued := "make 🧟\u200d♂\ufe0f🧟\u200d♂\ufe0f walk slower 🤷\u200d♂\ufe0f"
		m.queued = []string{queued}
		m.emit(func(w int) string { return renderUserWith(queued, "· after this turn", w) })
		draw()
		// Kyro's own repair: ctrl+l.
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
		draw()
		save := func(name string) {
			os.WriteFile(filepath.Join(dir, name+".log"), rec.Bytes(), 0o644)
			os.WriteFile(filepath.Join(dir, name+".size"), []byte(fmt.Sprintf("%d %d", w, h)), 0o644)
		}
		save(fmt.Sprintf("screen_%dx%d", w, h))

		// The input's last row exactly as wide as its room, the cursor after
		// it, shown and then hidden as it blinks (screen_cursor_on_WxH,
		// screen_cursor_off_WxH): the box is as tall in both.
		typed := m.ta.Value()
		room := max(w-4, 22) - 4
		m.ta.SetValue(strings.Repeat("👍🏽", room/4) + strings.Repeat("d", room%4))
		m.fitInput()
		for _, phase := range []string{"on", "off"} {
			m.ta.Cursor.Blink = phase == "off"
			m.dirty()
			draw()
			save(fmt.Sprintf("screen_cursor_%s_%dx%d", phase, w, h))
		}
		m.ta.Cursor.Blink = false
		m.ta.SetValue(typed)
		m.fitInput()
		draw()

		// The permission box and the question with a skin tone, a flag and
		// a joined emoji in their rows (screen_perm_WxH, screen_ask_WxH).
		m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "echo 👍🏽 🇬🇧 🧟\u200d♂\ufe0f done",
			Args:    map[string]any{"command": "echo 👍🏽 🇬🇧 🧟\u200d♂\ufe0f done && rm -rf build/🧟\u200d♂\ufe0f"},
			Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files"}}, reply: make(chan agent.PermissionAnswer, 1)})
		draw()
		save(fmt.Sprintf("screen_perm_%dx%d", w, h))
		m.perm = nil
		m.Update(askMsg{q: tools.Question{Text: "Which icon should the zombie unit 🧟\u200d♂\ufe0f use on the map 🇬🇧?", Header: "Icons",
			Options: []string{"the 🧟\u200d♂\ufe0f one", "the 🇬🇧 flag", "thumbs up 👍🏽"}, Details: []string{"as in the store 👍🏽 🇬🇧 🧟\u200d♂\ufe0f", "", "a skin tone 👍🏽"}, Recommended: 0}, reply: make(chan string, 1)})
		draw()
		save(fmt.Sprintf("screen_ask_%dx%d", w, h))
		m.ask = nil
		draw()

		// A goal the model agreed and then blocked, its words holding moves
		// along the row and a link with no end (screen_goal_WxH), and the
		// output viewer on a command that holds the same (screen_output_WxH).
		s := m.a.State()
		s.StartGoal("The game plays the Zombies loop from M0 to M2")
		s.AgreeGoal("", []tools.Criterion{
			{Check: "sh .kyro/checks/data.sh \x1b[999Gx", Proves: "the data \x1b[999Gholds\u0085"},
			{Check: "python3 -m unittest -q \x1b]8;;http://x and more", Proves: "the rules match"},
		})
		s.RecordCriterion("sh .kyro/checks/data.sh \x1b[999Gx", true, time.Now())
		s.UpdateGoal(func(g *tools.Goal) {
			g.Status, g.Why, g.Tried = "blocked", "the pack \x1b[999Gis missing", "a fresh \x1b[999Gexport"
		})
		m.sideAt, m.statusAt = time.Time{}, time.Time{}
		draw()
		save(fmt.Sprintf("screen_goal_%dx%d", w, h))
		ev(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "python3 build.py \x1b[999Gall"})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 build.py \x1b[999Gall \x1b]8;;http://x", Display: "exit 1 · 0.8s \x1b[999Gtail", IsError: true,
			Output: "exit_code: 1\nstdout:\nbuilding \x1b[999Gpacks\nstderr:\nAssertionError: a pack is missing\n"})
		draw()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		draw()
		save(fmt.Sprintf("screen_output_%dx%d", w, h))
	}
}
