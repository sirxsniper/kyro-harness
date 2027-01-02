package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

const toolpickUsage = `Usage:
  kyro bench toolpick run [--cases a,b | --tags jobs,git] [--repeat 3]
                          [--model provider/model] [--effort level]
                          [--codemode] [--guides off] [--label name]
                          [--arms default,low,codemode] [--parallel 1]
                          ask the model at each case's point which tool it
                          picks (one model call a case, no call run) and
                          save the results; --arms runs several settings
                          case by case together, a result each
  kyro bench toolpick list [--tags jobs,git]
                          list the cases
  kyro bench toolpick report [file] [--against file]
                          show a saved result (default: the latest), compared
                          with the one you name
  kyro bench toolpick rescore file...
                          score saved results again with the cases as they
                          are now (no model call); writes <file>-rescored

The cases are bench/toolpick/cases/*.json; results go to
bench/results/toolpick/. --dir bench names the bench folder, --work DIR
where the cases' folders go (or KYRO_BENCH_WORK), --keep keeps them.
`

func benchToolpick(args []string) error {
	if len(args) == 0 {
		fmt.Print(toolpickUsage)
		return nil
	}
	switch args[0] {
	case "run":
		return toolpickRun(args[1:])
	case "list":
		return toolpickList(args[1:])
	case "report":
		return toolpickReport(args[1:])
	case "rescore":
		return toolpickRescore(args[1:])
	case "help", "--help", "-h":
		fmt.Print(toolpickUsage)
		return nil
	}
	return fmt.Errorf("unknown toolpick command %q (run, list, report, rescore)", args[0])
}

func toolpickFlagError(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(toolpickUsage)
		return nil
	}
	return fmt.Errorf("%v (kyro bench toolpick help lists the options)", err)
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func toolpickRun(args []string) error {
	fs, dir := benchFlags("toolpick run")
	ids := fs.String("cases", "", "comma-separated case ids (default: all)")
	tags := fs.String("tags", "", "comma-separated tags: the cases with any of them")
	repeat := fs.Int("repeat", 1, "runs of each case")
	modelFlag := fs.String("model", "", "model to use (provider/model or model)")
	par := fs.Int("parallel", 1, "cases at once")
	work := fs.String("work", "", "folder for the cases' folders")
	keep := fs.Bool("keep", false, "keep the cases' folders")
	effort := fs.String("effort", "", "reasoning effort (default: none sent, the model's own default, whatever the settings say)")
	guides := fs.String("guides", "on", "guidance notes: on, or off")
	codemode := fs.Bool("codemode", false, "give the model the codemode tool")
	label := fs.String("label", "", "a name for this arm, kept in the result")
	armsFlag := fs.String("arms", "", "settings run case by case together, a result each: default, a level (low, xhigh ...), codemode, or level+codemode")
	if _, err := parseInterspersed(fs, args); err != nil {
		return toolpickFlagError(err)
	}
	if *repeat < 1 {
		return errors.New("--repeat needs 1 or more")
	}
	pickDir := filepath.Join(*dir, "toolpick")
	all, err := bench.LoadPickCases(pickDir)
	if err != nil {
		return err
	}
	cases, err := bench.SelectPick(all, splitList(*ids), splitList(*tags))
	if err != nil {
		return err
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	if len(s.Providers) == 0 {
		return errors.New("no model server is set up yet: run kyro once and connect one")
	}
	main, err := startModel(s, *modelFlag)
	if err != nil {
		return headlessConnectError(err)
	}
	// The saved level is the user's choice for sessions, not the bench's:
	// without --effort, none is sent and the model's own default applies.
	eff := provider.DefaultEffort
	if *effort != "" {
		if eff, err = effortFor(s, *effort); err != nil {
			return err
		}
	}
	arms, err := parseArms(*armsFlag)
	if err != nil {
		return err
	}
	if len(arms) > 0 && (*effort != "" || *codemode || *label != "") {
		return errors.New("--arms names each arm's level and codemode: leave out --effort, --codemode and --label")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	times := ""
	if *repeat > 1 {
		times = fmt.Sprintf(" %d times each", *repeat)
	}
	armsText := ""
	if len(arms) > 0 {
		armsText = fmt.Sprintf(" for %d arms together", len(arms))
	}
	fmt.Fprintf(os.Stderr, "Asking %s at %d cases%s%s, %d at once.\n", main.Info.ID, len(cases), times, armsText, max(*par, 1))
	runs, err := bench.RunPickArms(ctx, cases, bench.PickOptions{
		Model: main, Effort: eff, Codemode: *codemode, GuidesOff: strings.EqualFold(*guides, "off"), Arms: arms,
		Dir: pickDir, WorkDir: benchWorkDir(*work), Repeat: *repeat, Parallel: *par, Keep: *keep, Label: *label,
		Progress: os.Stderr, Redact: []string{main.Client.BaseURL, main.Client.APIKey}, ReservedPorts: s.ReservedPorts,
	})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errors.New("stopped: nothing was saved")
	}
	resultsDir := filepath.Join(*dir, "results", "toolpick")
	fmt.Println()
	var first string
	for _, res := range runs {
		path, md, err := savePickRun(resultsDir, res, runs[0], first)
		if err != nil {
			return err
		}
		if first == "" {
			first = path
		}
		fmt.Println(pickSummary(res) + "; " + msText(res.WallMS) + ".")
		fmt.Printf("Results: %s\nReport:  %s\n", path, md)
	}
	return nil
}

// savePickRun saves a run and its report, the report compared with the
// first arm's (saved at firstPath) when the run is a later arm of the same
// run.
func savePickRun(dir string, res, firstRun *bench.PickRun, firstPath string) (path, md string, err error) {
	if path, err = bench.SavePick(dir, res); err != nil {
		return "", "", err
	}
	var cmp *bench.PickComparison
	if firstPath != "" && res != firstRun {
		cmp = bench.ComparePick(firstRun, res, firstPath)
	}
	md = strings.TrimSuffix(path, ".json") + ".md"
	return path, md, os.WriteFile(md, []byte(bench.PickReport(res, cmp)), 0o644)
}

// pickSummary is a run's rate in a line: with repeats, the mean of the
// cases' rates and its interval from resampling the cases.
func pickSummary(res *bench.PickRun) string {
	t := bench.SumPick(res.Cases)
	head := "Right pick"
	if res.Label != "" {
		head = res.Label + ": right pick"
	}
	line := fmt.Sprintf("%s: %d of %d (%.0f%%)", head, t.Right, t.Runs, float64(t.Right)/float64(max(t.Runs, 1))*100)
	if len(bench.PickByCase(res.Cases)) < t.Runs {
		line += fmt.Sprintf(", mean of the cases' rates %.0f%% (95%% interval %.0f%% to %.0f%%, resampling the cases)", t.CaseMean*100, t.CaseLo*100, t.CaseHi*100)
	} else {
		line += fmt.Sprintf(", 95%% interval %.0f%% to %.0f%%", t.Lo*100, t.Hi*100)
	}
	return line + fmt.Sprintf("; the right call first %d", t.FirstRight)
}

// parseArms reads --arms: each arm is default, a reasoning level, codemode
// or a level+codemode, named as written.
func parseArms(s string) ([]bench.PickArm, error) {
	var out []bench.PickArm
	seen := map[string]bool{}
	for _, name := range splitList(s) {
		name = strings.ToLower(name)
		if seen[name] {
			return nil, fmt.Errorf("--arms names %s twice", name)
		}
		seen[name] = true
		arm := bench.PickArm{Label: name, Effort: provider.DefaultEffort}
		level := name
		if l, ok := strings.CutSuffix(name, "+codemode"); ok {
			level, arm.Codemode = l, true
		} else if name == "codemode" {
			level, arm.Codemode = provider.DefaultEffort, true
		}
		if level != provider.DefaultEffort {
			if !reLevel.MatchString(level) {
				return nil, fmt.Errorf("--arms: %q is not default, a level, codemode or level+codemode", name)
			}
			arm.Effort = level
		}
		out = append(out, arm)
	}
	if len(out) == 1 {
		return nil, errors.New("--arms needs two arms or more (for one: --effort, --codemode)")
	}
	return out, nil
}

func toolpickRescore(args []string) error {
	fs, dir := benchFlags("toolpick rescore")
	files, err := parseInterspersed(fs, args)
	if err != nil {
		return toolpickFlagError(err)
	}
	if len(files) == 0 {
		return errors.New("name the results to score again: kyro bench toolpick rescore bench/results/toolpick/<file>.json")
	}
	cases, err := bench.LoadPickCases(filepath.Join(*dir, "toolpick"))
	if err != nil {
		return err
	}
	for _, f := range files {
		res, err := bench.LoadPick(f)
		if err != nil {
			return err
		}
		if res.Rescored != "" {
			return fmt.Errorf("%s was scored again already: score the result it came from", filepath.Base(f))
		}
		orig, err := bench.LoadPick(f)
		if err != nil {
			return err
		}
		before := bench.SumPick(res.Cases)
		changed, missing := bench.RescorePick(cases, res)
		res.Rescored = fmt.Sprintf("by Kyro %s on %s with the cases as they are now, from %s", version.Version, time.Now().Format("2006-01-02"), filepath.Base(f))
		path, err := bench.SavePick(filepath.Dir(f), res)
		if err != nil {
			return err
		}
		md := strings.TrimSuffix(path, ".json") + ".md"
		if err := os.WriteFile(md, []byte(bench.PickReport(res, bench.ComparePick(orig, res, f))), 0o644); err != nil {
			return err
		}
		after := bench.SumPick(res.Cases)
		fmt.Printf("%s: %d outcomes changed; right %d of %d, was %d", filepath.Base(f), changed, after.Right, after.Runs, before.Right)
		if after.Unsure > 0 {
			fmt.Printf("; %d scored from arguments cut short (not sure)", after.Unsure)
		}
		if len(missing) > 0 {
			fmt.Printf("; cases no longer there, left as they were: %s", strings.Join(missing, ", "))
		}
		fmt.Printf("\n  %s\n", path)
	}
	return nil
}

func toolpickList(args []string) error {
	fs, dir := benchFlags("toolpick list")
	tags := fs.String("tags", "", "comma-separated tags: the cases with any of them")
	if _, err := parseInterspersed(fs, args); err != nil {
		return toolpickFlagError(err)
	}
	all, err := bench.LoadPickCases(filepath.Join(*dir, "toolpick"))
	if err != nil {
		return err
	}
	cases, err := bench.SelectPick(all, nil, splitList(*tags))
	if err != nil {
		return err
	}
	count := map[string]int{}
	fmt.Printf("%-28s %-34s %s\n", "Case", "Right is", "Tags")
	for _, c := range cases {
		exp := c.Expected()
		if len(exp) > 34 {
			exp = exp[:33] + "…"
		}
		fmt.Printf("%-28s %-34s %s\n", c.ID, exp, strings.Join(c.Tags, ","))
		for _, t := range c.Tags {
			count[t]++
		}
	}
	var names []string
	for k := range count {
		names = append(names, k)
	}
	sort.Strings(names)
	var parts []string
	for _, k := range names {
		parts = append(parts, fmt.Sprintf("%s %d", k, count[k]))
	}
	fmt.Printf("\n%d cases; tags: %s\n", len(cases), strings.Join(parts, ", "))
	return nil
}

func toolpickReport(args []string) error {
	fs, dir := benchFlags("toolpick report")
	against := fs.String("against", "", "the result to compare with")
	rest, err := parseInterspersed(fs, args)
	if err != nil {
		return toolpickFlagError(err)
	}
	var path string
	if len(rest) > 0 {
		path = rest[0]
	} else {
		files := bench.ResultFiles(filepath.Join(*dir, "results", "toolpick"))
		if len(files) == 0 {
			return errors.New("no toolpick results yet: run kyro bench toolpick run first")
		}
		path = files[len(files)-1]
	}
	res, err := bench.LoadPick(path)
	if err != nil {
		return err
	}
	var cmp *bench.PickComparison
	if *against != "" {
		before, err := bench.LoadPick(*against)
		if err != nil {
			return err
		}
		cmp = bench.ComparePick(before, res, *against)
	}
	fmt.Print(bench.PickReport(res, cmp))
	return nil
}
