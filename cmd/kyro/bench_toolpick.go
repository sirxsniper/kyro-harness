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

	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

const toolpickUsage = `Usage:
  kyro bench toolpick run [--cases a,b | --tags jobs,git] [--repeat 3]
                          [--model provider/model] [--effort level]
                          [--codemode] [--guides off] [--label name]
                          [--parallel 1]
                          ask the model at each case's point which tool it
                          picks (one model call a case, no call run) and
                          save the results
  kyro bench toolpick list [--tags jobs,git]
                          list the cases
  kyro bench toolpick report [file] [--against file]
                          show a saved result (default: the latest), compared
                          with the one you name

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
	case "help", "--help", "-h":
		fmt.Print(toolpickUsage)
		return nil
	}
	return fmt.Errorf("unknown toolpick command %q (run, list, report)", args[0])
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
	effort := fs.String("effort", "", "reasoning effort (default: the setting)")
	guides := fs.String("guides", "on", "guidance notes: on, or off")
	codemode := fs.Bool("codemode", false, "give the model the codemode tool")
	label := fs.String("label", "", "a name for this arm, kept in the result")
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
	eff, err := effortFor(s, *effort)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	times := ""
	if *repeat > 1 {
		times = fmt.Sprintf(" %d times each", *repeat)
	}
	fmt.Fprintf(os.Stderr, "Asking %s at %d cases%s, %d at once.\n", main.Info.ID, len(cases), times, max(*par, 1))
	res, err := bench.RunPick(ctx, cases, bench.PickOptions{
		Model: main, Effort: eff, Codemode: *codemode, GuidesOff: strings.EqualFold(*guides, "off"),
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
	path, err := bench.SavePick(resultsDir, res)
	if err != nil {
		return err
	}
	md := strings.TrimSuffix(path, ".json") + ".md"
	if err := os.WriteFile(md, []byte(bench.PickReport(res, nil)), 0o644); err != nil {
		return err
	}
	t := bench.SumPick(res.Cases)
	fmt.Printf("\nRight first pick: %d of %d (%.0f%%, 95%% interval %.0f%% to %.0f%%); %s.\n",
		t.Right, t.Runs, float64(t.Right)/float64(max(t.Runs, 1))*100, t.Lo*100, t.Hi*100, msText(res.WallMS))
	fmt.Printf("Results: %s\nReport:  %s\n", path, md)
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
