package bench

import (
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// PickCaseRuns is one case with all its runs in a toolpick result.
type PickCaseRuns struct {
	ID     string
	Tags   []string
	Runs   []PickResult
	Passed int
}

// Rate is the share of the runs that picked right.
func (c PickCaseRuns) Rate() float64 { return float64(c.Passed) / float64(max(len(c.Runs), 1)) }

// PickByCase groups a run's results by case, in the order the cases come.
func PickByCase(rs []PickResult) []PickCaseRuns {
	var out []PickCaseRuns
	at := map[string]int{}
	for _, r := range rs {
		i, ok := at[r.ID]
		if !ok {
			i = len(out)
			at[r.ID] = i
			out = append(out, PickCaseRuns{ID: r.ID, Tags: r.Tags})
		}
		out[i].Runs = append(out[i].Runs, r)
		if r.Pass {
			out[i].Passed++
		}
	}
	return out
}

// Wilson is the 95% Wilson score interval of k successes in n trials.
func Wilson(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.959964
	p, nf := float64(k)/float64(n), float64(n)
	d := 1 + z*z/nf
	c := (p + z*z/(2*nf)) / d
	h := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / d
	return math.Max(0, c-h), math.Min(1, c+h)
}

// bootstrapRounds is how many resamples the bootstrap intervals take; the
// seed is fixed, so the same results always give the same interval.
const bootstrapRounds = 4000

// BootstrapMean is the 95% percentile bootstrap interval of the mean of xs,
// resampling the values themselves (the cases, so runs of one case stay
// together).
func BootstrapMean(xs []float64) (lo, hi float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	rng := rand.New(rand.NewPCG(1, 2))
	means := make([]float64, bootstrapRounds)
	for b := range means {
		s := 0.0
		for range xs {
			s += xs[rng.IntN(len(xs))]
		}
		means[b] = s / float64(len(xs))
	}
	sort.Float64s(means)
	return means[int(0.025*bootstrapRounds)], means[int(0.975*bootstrapRounds)-1]
}

// SignTest is the two-sided exact sign test's p-value for wins against
// losses (ties left out): how likely a split at least this uneven is by
// luck alone when neither side is better.
func SignTest(wins, losses int) float64 {
	n := wins + losses
	if n == 0 {
		return 1
	}
	k := min(wins, losses)
	p := 0.0
	for i := 0; i <= k; i++ {
		p += math.Exp(lchoose(n, i) - float64(n)*math.Ln2)
	}
	return math.Min(1, 2*p)
}

func lchoose(n, k int) float64 {
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}

// PickTotals sum a toolpick run.
type PickTotals struct {
	Runs, Right   int
	Lo, Hi        float64 // Wilson interval of Right of Runs
	CaseMean      float64 // mean over cases of each case's rate
	CaseLo        float64 // its bootstrap interval over cases
	CaseHi        float64
	Outcomes      map[string]int
	MeanMS        float64
	MedianMS      int64
	MeanPrompt    float64
	MeanComplete  float64
	MeanReasoning float64
	TextRight     int // right tool, written as text
}

// SumPick adds up a run.
func SumPick(rs []PickResult) PickTotals {
	t := PickTotals{Outcomes: map[string]int{}}
	var ms []int64
	for _, r := range rs {
		t.Runs++
		if r.Pass {
			t.Right++
		}
		t.Outcomes[r.Outcome]++
		if r.Outcome == "text_call" && r.RightTool {
			t.TextRight++
		}
		if r.Outcome != "error" {
			ms = append(ms, r.WallMS)
			t.MeanPrompt += float64(r.PromptTokens)
			t.MeanComplete += float64(r.CompletionTokens)
			t.MeanReasoning += float64(r.ReasoningChars)
		}
	}
	t.Lo, t.Hi = Wilson(t.Right, t.Runs)
	var rates []float64
	for _, c := range PickByCase(rs) {
		rates = append(rates, c.Rate())
	}
	for _, x := range rates {
		t.CaseMean += x
	}
	if len(rates) > 0 {
		t.CaseMean /= float64(len(rates))
		t.CaseLo, t.CaseHi = BootstrapMean(rates)
	}
	if n := float64(len(ms)); n > 0 {
		slices.Sort(ms)
		var sum int64
		for _, m := range ms {
			sum += m
		}
		t.MeanMS = float64(sum) / n
		t.MedianMS = ms[len(ms)/2]
		t.MeanPrompt /= n
		t.MeanComplete /= n
		t.MeanReasoning /= n
	}
	return t
}

// PickComparison sets a toolpick run against another on the cases both
// have: each case's rate counts once, however often it ran, and the
// difference's interval comes from resampling the cases, so the runs of
// one case stay together.
type PickComparison struct {
	Previous   string
	Before     string
	Now        string
	Common     int
	RateBefore float64 // mean over the common cases
	RateNow    float64
	Diff       float64 // now - before
	DiffLo     float64 // 95% bootstrap interval of Diff
	DiffHi     float64
	Better     []string // cases that picked right more often now
	Worse      []string
	P          float64 // the sign test's p-value over Better against Worse
	MSBefore   float64
	MSNow      float64
	TokBefore  float64 // completion tokens, mean of a reply
	TokNow     float64
	Added      []string
	Removed    []string
}

// ComparePick sets now against before.
func ComparePick(before, now *PickRun, name string) *PickComparison {
	c := &PickComparison{Previous: name, Before: before.what(), Now: now.what()}
	old := map[string]PickCaseRuns{}
	for _, x := range PickByCase(before.Cases) {
		old[x.ID] = x
	}
	cur := map[string]bool{}
	var diffs []float64
	var ob, on []PickResult
	for _, x := range PickByCase(now.Cases) {
		cur[x.ID] = true
		o, ok := old[x.ID]
		if !ok {
			c.Added = append(c.Added, x.ID)
			continue
		}
		c.Common++
		c.RateBefore += o.Rate()
		c.RateNow += x.Rate()
		d := x.Rate() - o.Rate()
		diffs = append(diffs, d)
		label := fmt.Sprintf("%s (%d of %d, now %d of %d)", x.ID, o.Passed, len(o.Runs), x.Passed, len(x.Runs))
		switch {
		case d > 1e-9:
			c.Better = append(c.Better, label)
		case d < -1e-9:
			c.Worse = append(c.Worse, label)
		}
		ob = append(ob, o.Runs...)
		on = append(on, x.Runs...)
	}
	for _, x := range PickByCase(before.Cases) {
		if !cur[x.ID] {
			c.Removed = append(c.Removed, x.ID)
		}
	}
	if c.Common > 0 {
		c.RateBefore /= float64(c.Common)
		c.RateNow /= float64(c.Common)
		c.Diff = c.RateNow - c.RateBefore
		c.DiffLo, c.DiffHi = BootstrapMean(diffs)
	}
	c.P = SignTest(len(c.Better), len(c.Worse))
	tb, tn := SumPick(ob), SumPick(on)
	c.MSBefore, c.MSNow, c.TokBefore, c.TokNow = tb.MeanMS, tn.MeanMS, tb.MeanComplete, tn.MeanComplete
	return c
}

// what names a run beside another.
func (r *PickRun) what() string {
	s := fmt.Sprintf("`%s`, Kyro %s", r.Model, r.Version)
	if r.Label != "" {
		s = r.Label + ": " + s
	}
	if r.Effort != "" {
		s += ", effort " + r.Effort
	}
	if r.Codemode {
		s += ", codemode on"
	}
	if r.Guidance == "off" {
		s += ", guidance off"
	}
	return s
}

// PickReport writes a toolpick run as Markdown, with the comparison when
// there is one.
func PickReport(r *PickRun, cmp *PickComparison) string {
	t := SumPick(r.Cases)
	cases := PickByCase(r.Cases)
	var b strings.Builder
	fmt.Fprintf(&b, "# Toolpick %s\n\n", r.Started.Format("2006-01-02 15:04"))
	if r.Label != "" {
		fmt.Fprintf(&b, "Arm **%s**. ", r.Label)
	}
	fmt.Fprintf(&b, "Model `%s`", r.Model)
	if r.Effort != "" {
		fmt.Fprintf(&b, " (effort %s", r.Effort)
		if len(r.Levels) > 0 {
			fmt.Fprintf(&b, "; it lists %s", strings.Join(r.Levels, ", "))
		}
		b.WriteString(")")
	}
	fmt.Fprintf(&b, ", Kyro %s, %d cases", r.Version, len(cases))
	if r.Repeat > 1 {
		fmt.Fprintf(&b, " run %d times each", r.Repeat)
	}
	fmt.Fprintf(&b, ", %d at once, %s in all, skills %s", max(r.Parallel, 1), dur(r.WallMS), r.Skills)
	if r.Codemode {
		b.WriteString(", codemode on")
	}
	if r.Guidance == "off" {
		b.WriteString(", guidance off")
	}
	b.WriteString(".\n\n")

	fmt.Fprintf(&b, "**Right first pick: %d of %d runs (%s, 95%% interval %s to %s).**", t.Right, t.Runs, pct(float64(t.Right)/float64(max(t.Runs, 1))), pct(t.Lo), pct(t.Hi))
	if len(cases) < t.Runs {
		fmt.Fprintf(&b, " Mean of the cases' rates %s (95%% interval %s to %s, resampling the cases).", pct(t.CaseMean), pct(t.CaseLo), pct(t.CaseHi))
	}
	b.WriteString("\n\n")
	if t.TextRight > 0 {
		fmt.Fprintf(&b, "%s picked the right tool but wrote the call as text: with those, %d of %d.\n\n", countWords(t.TextRight, "run", "runs"), t.Right+t.TextRight, t.Runs)
	}
	fmt.Fprintf(&b, "A reply took %.1f s on average (median %.1f s), read %s prompt tokens and wrote %s completion tokens (%s characters of reasoning).\n\n",
		t.MeanMS/1000, float64(t.MedianMS)/1000, short(int(t.MeanPrompt)), short(int(t.MeanComplete)), short(int(t.MeanReasoning)))

	b.WriteString("| Outcome | Runs | What it means |\n| --- | --- | --- |\n")
	for _, o := range PickOutcomes {
		if n := t.Outcomes[o[0]]; n > 0 {
			fmt.Fprintf(&b, "| %s | %d | %s |\n", o[0], n, o[1])
		}
	}

	b.WriteString("\n## By tag\n\n| Tag | Cases | Right | Rate | 95% interval |\n| --- | --- | --- | --- | --- |\n")
	tags := map[string][2]int{}
	tagCases := map[string]int{}
	for _, c := range cases {
		for _, tg := range c.Tags {
			v := tags[tg]
			tags[tg] = [2]int{v[0] + c.Passed, v[1] + len(c.Runs)}
			tagCases[tg]++
		}
	}
	names := make([]string, 0, len(tags))
	for k := range tags {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := tags[k]
		lo, hi := Wilson(v[0], v[1])
		fmt.Fprintf(&b, "| %s | %d | %d of %d | %s | %s to %s |\n", k, tagCases[k], v[0], v[1], pct(float64(v[0])/float64(max(v[1], 1))), pct(lo), pct(hi))
	}

	b.WriteString("\n## Cases\n\n| Case | Right | Outcomes | First calls | Right is | Time |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, c := range cases {
		outs := map[string]int{}
		firsts := map[string]int{}
		var ms int64
		for _, x := range c.Runs {
			outs[x.Outcome]++
			f := "none"
			if len(x.Calls) > 0 {
				f = x.Calls[0].Tool
			}
			firsts[f]++
			ms += x.WallMS
		}
		fmt.Fprintf(&b, "| %s | %d of %d | %s | %s | %s | %s |\n", c.ID, c.Passed, len(c.Runs), countList(outs), countList(firsts),
			mdCell(c.Runs[0].Expected), dur(ms/int64(len(c.Runs))))
	}

	var fails []PickResult
	for _, x := range r.Cases {
		if !x.Pass {
			fails = append(fails, x)
		}
	}
	if len(fails) > 0 {
		b.WriteString("\n## What the wrong picks were\n\n")
		for _, x := range fails {
			got := "no call"
			if len(x.Calls) > 0 {
				got = "`" + x.Calls[0].Tool + "` " + mdCell(cutText(x.Calls[0].What, 120))
			}
			run := ""
			if x.Run > 0 {
				run = fmt.Sprintf(" (run %d)", x.Run)
			}
			fmt.Fprintf(&b, "- **%s**%s, %s: %s", x.ID, run, x.Outcome, got)
			if x.Error != "" {
				fmt.Fprintf(&b, "; %s", mdCell(firstLine(x.Error, 160)))
			} else if x.Reply != "" && len(x.Calls) == 0 {
				fmt.Fprintf(&b, "; it said: %s", mdCell(cutText(x.Reply, 160)))
			}
			b.WriteString("\n")
		}
	}

	if cmp != nil {
		fmt.Fprintf(&b, "\n## Compared with %s\n\n", strings.TrimSuffix(filepath.Base(cmp.Previous), ".json"))
		if cmp.Common == 0 {
			b.WriteString("The two runs have no case in common.\n")
		} else {
			fmt.Fprintf(&b, "Before: %s. Now: %s.\n\n", cmp.Before, cmp.Now)
			fmt.Fprintf(&b, "On the %d cases both have, the mean rate went from %s to %s: %+.0f points (95%% interval %+.0f to %+.0f, resampling the cases).",
				cmp.Common, pct(cmp.RateBefore), pct(cmp.RateNow), cmp.Diff*100, cmp.DiffLo*100, cmp.DiffHi*100)
			if cmp.DiffLo <= 0 && cmp.DiffHi >= 0 {
				b.WriteString(" The interval holds 0: no difference shown.")
			}
			fmt.Fprintf(&b, " %s better, %s worse (sign test p = %.2f).\n\n",
				countWords(len(cmp.Better), "case", "cases"), countWords(len(cmp.Worse), "case", "cases"), cmp.P)
			fmt.Fprintf(&b, "A reply took %.1f s before and %.1f s now, with %s and %s completion tokens.\n", cmp.MSBefore/1000, cmp.MSNow/1000, short(int(cmp.TokBefore)), short(int(cmp.TokNow)))
			if len(cmp.Better) > 0 {
				b.WriteString("\nBetter: " + strings.Join(cmp.Better, ", ") + ".\n")
			}
			if len(cmp.Worse) > 0 {
				b.WriteString("\nWorse: " + strings.Join(cmp.Worse, ", ") + ".\n")
			}
			if len(cmp.Added)+len(cmp.Removed) > 0 {
				fmt.Fprintf(&b, "\nOnly now: %s. Only before: %s.\n", orNone(cmp.Added), orNone(cmp.Removed))
			}
		}
	}

	b.WriteString("\n## How sure\n\n")
	b.WriteString("The interval after the rate is where the true rate lies, 95 times in 100, for these cases on this model (Wilson's interval over the runs). " +
		"Runs of one case are alike, so with repeats the mean of the cases' rates, with an interval from resampling the cases, is the fairer figure. " +
		"Two arms differ only when the interval of their difference leaves out 0; the sign test counts the cases that moved either way.\n")
	return b.String()
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}

// mdCell keeps text to one table cell: no bar, no line break.
func mdCell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ", "\r", "").Replace(s)
}
