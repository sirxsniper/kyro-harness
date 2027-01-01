package bench

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
)

// Report writes a run as Markdown, with the comparison when there is one.
func Report(r *RunResult, cmp *Comparison) string {
	t := Sum(r.Tasks)
	tasks := ByTask(r.Tasks)
	repeated := len(tasks) < len(r.Tasks)
	var b strings.Builder
	fmt.Fprintf(&b, "# Bench %s\n\n", r.Started.Format("2006-01-02 15:04"))
	fmt.Fprintf(&b, "Model `%s`", r.Model)
	if r.Effort != "" {
		fmt.Fprintf(&b, " (effort %s)", r.Effort)
	}
	fmt.Fprintf(&b, ", Kyro %s, %d tasks", r.Version, len(tasks))
	if repeated {
		fmt.Fprintf(&b, " run %d times each", len(tasks[0].Runs))
	}
	fmt.Fprintf(&b, ", %d at once, %s in all", max(r.Parallel, 1), dur(r.WallMS))
	if r.Guidance == "off" {
		b.WriteString(", guidance off")
	} else {
		fmt.Fprintf(&b, ", %d guidance notes", t.Guides)
	}
	if r.Codemode {
		fmt.Fprintf(&b, ", codemode on (%s, %s in them)", countWords(t.Scripts, "script", "scripts"), countWords(t.ScriptCalls, "tool call", "tool calls"))
	}
	if r.Skills != "" {
		fmt.Fprintf(&b, ", skills %s", r.Skills)
	}
	b.WriteString(".\n\n")
	if line := toolsLine(r.Tasks); line != "" {
		b.WriteString(line + "\n\n")
	}

	b.WriteString("| Passed | Ended verified (of runs that changed files) | Steps | Tool calls | Tool errors | Read from text | Bad JSON | Gate prompts | Timed out | Prompt tokens | Completion tokens | Cached tokens | Agent time |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	fmt.Fprintf(&b, "| %d of %d (%s) | %d of %d | %d | %d | %d | %d | %d | %d | %d | %s | %s | %s | %s |\n\n",
		t.Passed, t.Tasks, pct(t.PassRate), t.Verified, t.Changed, t.Steps, t.ToolCalls, t.ToolErrors, t.TextToolCalls,
		t.BadJSON, t.GatePrompts, t.TimedOut, short(t.PromptTokens), short(t.CompletionTokens), short(t.CachedTokens), dur(t.AgentMS))
	if t.ProofAsks+t.ShotsWide+t.ShotsNarrow+t.NotVerified > 0 {
		fmt.Fprintf(&b, "Proof: Kyro asked %s to prove or picture a change; the model took %s and %s; %s said not verified.\n\n",
			countWords(t.ProofAsks, "time", "times"), countWords(t.ShotsWide, "wide screenshot", "wide screenshots"),
			countWords(t.ShotsNarrow, "narrow one", "narrow ones"), countWords(t.NotVerified, "last reply", "last replies"))
	}

	sets := BySet(r.Tasks)
	if len(sets) > 1 {
		b.WriteString("## By set\n\n")
		rates(&b, "Set", sets)
		b.WriteString("\n")
	}
	b.WriteString("## By category\n\n")
	rates(&b, "Category", ByCategory(r.Tasks))

	for _, set := range sets {
		title := "Tasks"
		if len(sets) > 1 || set.Name != SetBasic {
			title = "Tasks, " + set.Name + " set"
		}
		b.WriteString("\n## " + title + "\n\n")
		if repeated {
			b.WriteString("Passed is over all the runs of a task; the other figures are the mean of one run.\n\n")
		}
		b.WriteString("| Task | Category | Mode | Result | Steps | Tools | Tool errors | Read from text | Bad JSON | Gates · guidance | Verified | Prompt | Completion | Cached | Time |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, x := range tasks {
			if x.Runs[0].SetName() == set.Name {
				b.WriteString(taskRow(x))
			}
		}
	}

	if cmp != nil {
		fmt.Fprintf(&b, "\n## Compared with %s\n\n", strings.TrimSuffix(filepath.Base(cmp.Previous), ".json"))
		if cmp.Common == 0 {
			b.WriteString("The two runs have no task in common.\n")
		} else {
			if cmp.Before != "" {
				fmt.Fprintf(&b, "Before: %s. Now: %s.\n\n", cmp.Before, cmp.Now)
			}
			b.WriteString("| | Before | Now | Change |\n| --- | --- | --- | --- |\n")
			fmt.Fprintf(&b, "| Pass rate | %s | %s | %s |\n", pct(cmp.PassBefore), pct(cmp.PassNow), points(cmp.PassNow-cmp.PassBefore))
			for _, s := range cmp.Sets {
				fmt.Fprintf(&b, "| Pass rate, %s set (%d tasks) | %s | %s | %s |\n", s.Name, s.Common, pct(s.Before), pct(s.Now), points(s.Now-s.Before))
			}
			fmt.Fprintf(&b, "| Agent time | %s | %s | %s |\n", dur(cmp.MSBefore), dur(cmp.MSNow), change(float64(cmp.MSBefore), float64(cmp.MSNow)))
			fmt.Fprintf(&b, "| Tokens | %s | %s | %s |\n\n", short(cmp.TokBefore), short(cmp.TokNow), change(float64(cmp.TokBefore), float64(cmp.TokNow)))
			fmt.Fprintf(&b, "Worked out over the %d tasks both runs have.", cmp.Common)
			if cmp.Dropped() {
				b.WriteString(" **The pass rate dropped.**")
			}
			if d := math.Abs(cmp.PassNow - cmp.PassBefore); d > 1e-9 {
				near := cmp.ByChance()
				if d <= near {
					fmt.Fprintf(&b, " That is no proof of a difference: with %d and %d runs, luck alone gives up to %.0f points.", cmp.RunsBefore, cmp.RunsNow, near*100)
				} else {
					fmt.Fprintf(&b, " That is more than luck gives: with %d and %d runs, up to %.0f points.", cmp.RunsBefore, cmp.RunsNow, near*100)
				}
			}
			b.WriteString("\n")
		}
		list := func(label string, names []string) {
			if len(names) > 0 {
				fmt.Fprintf(&b, "\n%s: %s.\n", label, strings.Join(names, ", "))
			}
		}
		if cmp.RunsBefore > cmp.Common || cmp.RunsNow > cmp.Common {
			list("Passing less often", cmp.NewFails)
			list("Passing more often", cmp.NewPasses)
		} else {
			list("Now failing", cmp.NewFails)
			list("Now passing", cmp.NewPasses)
		}
		list("New tasks", cmp.Added)
		list("Not run this time", cmp.Removed)
	}

	var failed []TaskResult
	for _, x := range r.Tasks {
		if !x.Pass {
			failed = append(failed, x)
		}
	}
	if len(failed) > 0 {
		b.WriteString("\n## Failures\n")
		for _, x := range failed {
			fmt.Fprintf(&b, "\n### %s", x.Name)
			if x.Run > 0 {
				fmt.Fprintf(&b, ", run %d", x.Run)
			}
			b.WriteString("\n\n")
			if x.TimedOut {
				b.WriteString("Timed out.\n\n")
			}
			if x.StepLimit {
				b.WriteString("Stopped at the step limit.\n\n")
			}
			if x.Error != "" {
				fmt.Fprintf(&b, "Error: %s\n\n", x.Error)
			}
			if x.CheckOutput != "" {
				fmt.Fprintf(&b, "```\n%s\n```\n", strings.ReplaceAll(x.CheckOutput, "```", "'''"))
			}
		}
	}
	return b.String()
}

// rates writes a table of pass rates, one row a group.
func rates(b *strings.Builder, head string, groups []Category) {
	fmt.Fprintf(b, "| %s | Passed | Rate |\n| --- | --- | --- |\n", head)
	for _, c := range groups {
		fmt.Fprintf(b, "| %s | %d of %d | %s |\n", c.Name, c.Passed, c.Tasks, pct(float64(c.Passed)/float64(max(c.Tasks, 1))))
	}
}

// taskRow is a task's line in the report: its one run, or how many of its
// runs passed with the mean of the other figures.
func taskRow(t TaskRuns) string {
	x := t.Runs[0]
	res, ver := "pass", verified(x)
	switch {
	case x.Pass:
	case x.TimedOut:
		res = "**fail** (timed out)"
	case x.Error != "":
		res = "**fail** (error)"
	default:
		res = "**fail**"
	}
	var ids []string
	for _, r := range t.Runs {
		for _, id := range r.GuideIDs {
			if len(t.Runs) == 1 || !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	if len(t.Runs) > 1 {
		s := Sum(t.Runs)
		if res = t.Score(); t.Passed < len(t.Runs) {
			res = "**" + res + "**"
		}
		if s.TimedOut > 0 {
			res += fmt.Sprintf(" (%d timed out)", s.TimedOut)
		}
		if ver = "no change"; s.Changed > 0 {
			ver = fmt.Sprintf("%d of %d", s.Verified, s.Changed)
		}
	}
	mean := func(f func(TaskResult) int) int {
		return int(t.mean(func(r TaskResult) int64 { return int64(f(r)) }))
	}
	gates := fmt.Sprint(mean(func(r TaskResult) int { return r.GatePrompts }))
	if len(ids) > 0 {
		gates += " · " + strings.Join(ids, ", ")
	}
	return fmt.Sprintf("| %s | %s | %s | %s | %d | %d | %d | %d | %d | %s | %s | %s | %s | %s | %s |\n",
		x.Name, x.Category, x.Mode, res,
		mean(func(r TaskResult) int { return r.Steps }),
		mean(func(r TaskResult) int { return r.ToolCalls }),
		mean(func(r TaskResult) int { return r.ToolErrors }),
		mean(func(r TaskResult) int { return r.TextToolCalls }),
		mean(func(r TaskResult) int { return r.BadJSON }),
		gates, ver,
		short(mean(func(r TaskResult) int { return r.PromptTokens })),
		short(mean(func(r TaskResult) int { return r.CompletionTokens })),
		short(mean(func(r TaskResult) int { return r.CachedTokens })),
		dur(t.mean(func(r TaskResult) int64 { return r.WallMS })))
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

func points(d float64) string {
	p := d * 100
	switch {
	case p > 0.05:
		return fmt.Sprintf("+%.0f points", p)
	case p < -0.05:
		return fmt.Sprintf("%.0f points", p)
	}
	return "same"
}

func change(before, now float64) string {
	if before == 0 {
		if now == 0 {
			return "same"
		}
		return "new"
	}
	d := (now - before) / before * 100
	if d > -0.5 && d < 0.5 {
		return "same"
	}
	return fmt.Sprintf("%+.0f%%", d)
}

// verified says whether a run that changed files ended verified.
func verified(r TaskResult) string {
	switch {
	case !r.Changed:
		return "no change"
	case r.Verified:
		return "yes"
	}
	return "no"
}

// dur writes milliseconds as 850 ms, 12.3 s or 6 min 12 s.
func dur(ms int64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%d ms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	s := (ms + 500) / 1000
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

// toolsLine says which tools the runs called and how often, most used
// first, and the skills they loaded: "" for runs with no calls recorded.
func toolsLine(rs []TaskResult) string {
	count := map[string]int{}
	skills := map[string]int{}
	for _, r := range rs {
		for _, c := range r.Calls {
			count[c.Tool]++
		}
		for _, s := range r.Skills {
			skills[s]++
		}
	}
	if len(count) == 0 {
		return ""
	}
	line := "Tools called: " + countList(count) + "."
	if len(skills) > 0 {
		line += " Skills loaded: " + countList(skills) + "."
	} else {
		line += " No skill loaded."
	}
	return line
}

// countList writes counts as "read_file 12, edit 3", most first, then by name.
func countList(m map[string]int) string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	slices.SortFunc(names, func(a, b string) int {
		if m[a] != m[b] {
			return m[b] - m[a]
		}
		return strings.Compare(a, b)
	})
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = fmt.Sprintf("%s %d", n, m[n])
	}
	return strings.Join(parts, ", ")
}
