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

// permutationExact is the most cases that moved for which PermutationTest
// tries every way their signs could fall; above it, it draws
// permutationDraws of them (with a fixed seed).
const (
	permutationExact = 20
	permutationDraws = 200000
)

// PermutationTest is the two-sided p-value of the paired sign-flip test of
// the cases' differences: how often a sum of them at least as far from 0
// comes out when each difference's sign is left to chance, as it is when
// neither arm is better. Unlike the sign test it weighs how far each case
// moved; unlike a bootstrap interval it is not made too narrow by the many
// cases that did not move.
func PermutationTest(diffs []float64) float64 {
	var d []float64
	obs := 0.0
	for _, x := range diffs {
		if math.Abs(x) > 1e-12 {
			d = append(d, math.Abs(x))
			obs += x
		}
	}
	if len(d) == 0 {
		return 1
	}
	obs = math.Abs(obs) - 1e-9
	hits, total := 0, 0
	if len(d) <= permutationExact {
		for mask := 0; mask < 1<<len(d); mask++ {
			s := 0.0
			for i, x := range d {
				if mask&(1<<i) != 0 {
					s += x
				} else {
					s -= x
				}
			}
			if math.Abs(s) >= obs {
				hits++
			}
			total++
		}
	} else {
		rng := rand.New(rand.NewPCG(3, 4))
		for range permutationDraws {
			s := 0.0
			for _, x := range d {
				if rng.IntN(2) == 0 {
					s += x
				} else {
					s -= x
				}
			}
			if math.Abs(s) >= obs {
				hits++
			}
			total++
		}
	}
	return float64(hits) / float64(total)
}

// PickTotals sum a toolpick run.
type PickTotals struct {
	Runs, Right   int
	Lo, Hi        float64 // Wilson interval of Right of Runs (runs taken as apart)
	CaseMean      float64 // mean over cases of each case's rate
	CaseLo        float64 // its bootstrap interval over cases
	CaseHi        float64
	FirstRight    int // right, with the right call first
	Looked        int // look_first, right where the case allows it
	Unsure        int // worked out again from arguments saved cut short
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
		if r.Outcome == "right" && r.RightAt == 1 {
			t.FirstRight++
		}
		if r.Outcome == "look_first" {
			t.Looked++
		}
		if r.Unsure {
			t.Unsure++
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
// have: each case's rate counts once, however often it ran. Whether they
// differ is told by the sign test over the cases that moved and the
// paired permutation test over how far they moved; the difference's
// bootstrap interval, from resampling the cases, comes out narrow when
// most cases do not move, so it is shown but not relied on alone.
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
	PermP      float64 // the paired permutation test's p-value
	Fixed      int     // cases right in every run of both, or in none of either: they cannot tell the arms apart
	MSBefore   float64
	MSNow      float64
	TokBefore  float64 // completion tokens, mean of a reply
	TokNow     float64
	// TokRatio and TimeRatio are now against before: the geometric mean
	// of the cases' ratios, with a 95% bootstrap interval over the cases.
	TokRatio, TokLo, TokHi    float64
	TimeRatio, TimeLo, TimeHi float64
	// Together: the two ran beside each other, case by case (RunPickArms),
	// so the server's load fell alike on both and their times compare.
	Together bool
	Added    []string
	Removed  []string
}

// ComparePick sets now against before.
func ComparePick(before, now *PickRun, name string) *PickComparison {
	c := &PickComparison{Previous: name, Before: before.what(), Now: now.what()}
	old := map[string]PickCaseRuns{}
	for _, x := range PickByCase(before.Cases) {
		old[x.ID] = x
	}
	cur := map[string]bool{}
	var diffs, tokLogs, timeLogs []float64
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
		if r0, r1 := o.Rate(), x.Rate(); r0 == r1 && (r0 == 0 || r0 == 1) {
			c.Fixed++
		}
		tb, tn := SumPick(o.Runs), SumPick(x.Runs)
		if tb.MeanComplete > 0 && tn.MeanComplete > 0 {
			tokLogs = append(tokLogs, math.Log(tn.MeanComplete/tb.MeanComplete))
		}
		if tb.MeanMS > 0 && tn.MeanMS > 0 {
			timeLogs = append(timeLogs, math.Log(tn.MeanMS/tb.MeanMS))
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
	c.PermP = PermutationTest(diffs)
	c.TokRatio, c.TokLo, c.TokHi = geoRatio(tokLogs)
	c.TimeRatio, c.TimeLo, c.TimeHi = geoRatio(timeLogs)
	tb, tn := SumPick(ob), SumPick(on)
	c.MSBefore, c.MSNow, c.TokBefore, c.TokNow = tb.MeanMS, tn.MeanMS, tb.MeanComplete, tn.MeanComplete
	c.Together = before.Started.Equal(now.Started) && slices.Contains(before.Arms, now.Label) && slices.Contains(now.Arms, before.Label)
	return c
}

// geoRatio is the geometric mean of the ratios whose logarithms are logs,
// with its 95% bootstrap interval (0s for none).
func geoRatio(logs []float64) (r, lo, hi float64) {
	if len(logs) == 0 {
		return 0, 0, 0
	}
	m := 0.0
	for _, x := range logs {
		m += x
	}
	m /= float64(len(logs))
	l, h := BootstrapMean(logs)
	return math.Exp(m), math.Exp(l), math.Exp(h)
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
	b.WriteString(".")
	if len(r.Arms) > 1 {
		fmt.Fprintf(&b, " Run case by case beside the arms %s.", strings.Join(r.Arms, ", "))
	}
	if len(r.Controls) > 0 {
		names := make([]string, 0, len(r.Controls))
		for k, on := range r.Controls {
			state := "off"
			if on {
				state = "on"
			}
			names = append(names, k+" "+state)
		}
		sort.Strings(names)
		fmt.Fprintf(&b, " The server's switches for the model, none sent, so at their defaults: %s.", strings.Join(names, ", "))
	}
	if r.Rescored != "" {
		fmt.Fprintf(&b, " Scored again %s.", r.Rescored)
	}
	b.WriteString("\n\n")

	fmt.Fprintf(&b, "**Right pick: %d of %d runs (%s).**", t.Right, t.Runs, pct(float64(t.Right)/float64(max(t.Runs, 1))))
	if len(cases) < t.Runs {
		fmt.Fprintf(&b, " Mean of the cases' rates %s, 95%% interval %s to %s (resampling the cases; the runs of one case are alike, so this is the fair interval).", pct(t.CaseMean), pct(t.CaseLo), pct(t.CaseHi))
		fmt.Fprintf(&b, " Taking every run as apart (Wilson): %s to %s, too narrow.", pct(t.Lo), pct(t.Hi))
	} else {
		fmt.Fprintf(&b, " 95%% interval %s to %s (Wilson).", pct(t.Lo), pct(t.Hi))
	}
	fmt.Fprintf(&b, " The right call first: %d of %d.", t.FirstRight, t.Runs)
	if t.Looked > 0 {
		fmt.Fprintf(&b, " Looked first: %d (right only where the case allows it).", t.Looked)
	}
	b.WriteString("\n\n")
	if t.Unsure > 0 {
		fmt.Fprintf(&b, "%s scored again from arguments saved cut short at 200 characters: a call's end was not seen, so those outcomes are not sure.\n\n", countWords(t.Unsure, "run was", "runs were"))
	}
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
				var parts []string
				for _, cl := range x.Calls {
					parts = append(parts, "`"+cl.Tool+"` "+mdCell(cutText(cl.What, 120)))
				}
				got = strings.Join(parts, "; ")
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
			fmt.Fprintf(&b, "On the %d cases both have, the mean rate went from %s to %s: %+.1f points. %s better, %s worse: sign test p = %.2f, paired permutation test p = %.2f.",
				cmp.Common, pct(cmp.RateBefore), pct(cmp.RateNow), cmp.Diff*100,
				countWords(len(cmp.Better), "case", "cases"), countWords(len(cmp.Worse), "case", "cases"), cmp.P, cmp.PermP)
			if cmp.P >= 0.05 || cmp.PermP >= 0.05 {
				b.WriteString(" No difference shown.")
			}
			fmt.Fprintf(&b, " (Bootstrap interval of the difference %+.1f to %+.1f, resampling the cases: narrow when most cases do not move, so not enough alone.) %d of the %d cases were right in every run of both or in none: they cannot tell the two apart.\n\n",
				cmp.DiffLo*100, cmp.DiffHi*100, cmp.Fixed, cmp.Common)
			fmt.Fprintf(&b, "Completion tokens of a reply: %s before, %s now", short(int(cmp.TokBefore)), short(int(cmp.TokNow)))
			if cmp.TokRatio > 0 {
				fmt.Fprintf(&b, ", x%.2f (95%% interval %.2f to %.2f over the cases)", cmp.TokRatio, cmp.TokLo, cmp.TokHi)
			}
			b.WriteString(". ")
			fmt.Fprintf(&b, "A reply took %.1f s before and %.1f s now", cmp.MSBefore/1000, cmp.MSNow/1000)
			switch {
			case cmp.Together && cmp.TimeRatio > 0:
				fmt.Fprintf(&b, ", x%.2f (95%% interval %.2f to %.2f over the cases; the two ran case by case together, under the same load).\n", cmp.TimeRatio, cmp.TimeLo, cmp.TimeHi)
			default:
				b.WriteString(": the two ran at different times, under whatever else the server had then, so their times do not compare (run arms together with --arms for times that do).\n")
			}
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
	b.WriteString("The runs of one case are alike, so the fair interval of a rate is the one from resampling the cases (with --repeat); Wilson's over the runs takes each run as apart and comes out too narrow. " +
		"Two arms differ only when the sign test (the cases that moved either way) and the paired permutation test (how far they moved) both give p under 0.05: the bootstrap interval of the difference is narrow when most cases do not move, and two runs of the very same setting have come out 3 to 4 points apart. " +
		"Cases right in every run of both arms, or in none, cannot tell arms apart; the rest carry the comparison. " +
		"Token counts do not depend on the server's load; times do, so they compare only for arms run together (--arms).\n")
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
