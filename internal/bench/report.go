package bench

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Report writes a run as Markdown, with the comparison when there is one.
func Report(r *RunResult, cmp *Comparison) string {
	t := Sum(r.Tasks)
	var b strings.Builder
	fmt.Fprintf(&b, "# Bench %s\n\n", r.Started.Format("2006-01-02 15:04"))
	fmt.Fprintf(&b, "Model `%s`", r.Model)
	if r.Effort != "" {
		fmt.Fprintf(&b, " (effort %s)", r.Effort)
	}
	fmt.Fprintf(&b, ", Kyro %s, %d tasks, %d at once, %s in all", r.Version, t.Tasks, max(r.Parallel, 1), dur(r.WallMS))
	if r.Guidance == "off" {
		b.WriteString(", guidance off")
	} else {
		fmt.Fprintf(&b, ", %d guidance notes", t.Guides)
	}
	if r.Codemode {
		fmt.Fprintf(&b, ", codemode on (%s, %s in them)", countWords(t.Scripts, "script", "scripts"), countWords(t.ScriptCalls, "tool call", "tool calls"))
	}
	b.WriteString(".\n\n")

	b.WriteString("| Passed | Ended verified (of runs that changed files) | Steps | Tool calls | Tool errors | Read from text | Bad JSON | Gate prompts | Timed out | Prompt tokens | Completion tokens | Cached tokens | Agent time |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	fmt.Fprintf(&b, "| %d of %d (%s) | %d of %d | %d | %d | %d | %d | %d | %d | %d | %s | %s | %s | %s |\n\n",
		t.Passed, t.Tasks, pct(t.PassRate), t.Verified, t.Changed, t.Steps, t.ToolCalls, t.ToolErrors, t.TextToolCalls,
		t.BadJSON, t.GatePrompts, t.TimedOut, short(t.PromptTokens), short(t.CompletionTokens), short(t.CachedTokens), dur(t.AgentMS))

	b.WriteString("## By category\n\n| Category | Passed | Rate |\n| --- | --- | --- |\n")
	for _, c := range ByCategory(r.Tasks) {
		fmt.Fprintf(&b, "| %s | %d of %d | %s |\n", c.Name, c.Passed, c.Tasks, pct(float64(c.Passed)/float64(max(c.Tasks, 1))))
	}

	b.WriteString("\n## Tasks\n\n")
	b.WriteString("| Task | Category | Mode | Result | Steps | Tools | Tool errors | Read from text | Bad JSON | Gates · guidance | Verified | Prompt | Completion | Cached | Time |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, x := range r.Tasks {
		res := "pass"
		switch {
		case x.Pass:
		case x.TimedOut:
			res = "**fail** (timed out)"
		case x.Error != "":
			res = "**fail** (error)"
		default:
			res = "**fail**"
		}
		gates := fmt.Sprint(x.GatePrompts)
		if len(x.GuideIDs) > 0 {
			gates += " · " + strings.Join(x.GuideIDs, ", ")
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %d | %d | %d | %d | %s | %s | %s | %s | %s | %s |\n",
			x.Name, x.Category, x.Mode, res, x.Steps, x.ToolCalls, x.ToolErrors, x.TextToolCalls, x.BadJSON,
			gates, verified(x), short(x.PromptTokens), short(x.CompletionTokens), short(x.CachedTokens), dur(x.WallMS))
	}

	if cmp != nil {
		fmt.Fprintf(&b, "\n## Compared with %s\n\n", strings.TrimSuffix(filepath.Base(cmp.Previous), ".json"))
		if cmp.Common == 0 {
			b.WriteString("The two runs have no task in common.\n")
		} else {
			b.WriteString("| | Before | Now | Change |\n| --- | --- | --- | --- |\n")
			fmt.Fprintf(&b, "| Pass rate | %s | %s | %s |\n", pct(cmp.PassBefore), pct(cmp.PassNow), points(cmp.PassNow-cmp.PassBefore))
			fmt.Fprintf(&b, "| Agent time | %s | %s | %s |\n", dur(cmp.MSBefore), dur(cmp.MSNow), change(float64(cmp.MSBefore), float64(cmp.MSNow)))
			fmt.Fprintf(&b, "| Tokens | %s | %s | %s |\n\n", short(cmp.TokBefore), short(cmp.TokNow), change(float64(cmp.TokBefore), float64(cmp.TokNow)))
			fmt.Fprintf(&b, "Worked out over the %d tasks both runs have.", cmp.Common)
			if cmp.Dropped() {
				b.WriteString(" **The pass rate dropped.**")
			}
			b.WriteString("\n")
		}
		list := func(label string, names []string) {
			if len(names) > 0 {
				fmt.Fprintf(&b, "\n%s: %s.\n", label, strings.Join(names, ", "))
			}
		}
		list("Now failing", cmp.NewFails)
		list("Now passing", cmp.NewPasses)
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
			fmt.Fprintf(&b, "\n### %s\n\n", x.Name)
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
