package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

const benchUsage = `Usage:
  kyro bench run [--set basic|hard|all] [--tasks a,b] [--repeat 3]
                 [--model provider/model] [--parallel 2]
                          run the eval tasks and save the results
  kyro bench list [--set basic|hard|all]
                          list the tasks (default: all)
  kyro bench report [file] [--against file]
                          show a saved result (default: the latest), compared
                          with the one before or with the file you name
  kyro bench speed [--runs 20] [--json]
                          measure start-up, memory and prompt size
  kyro bench toolpick run|list|report
                          which tool the model picks, case by case (kyro
                          bench toolpick help)

Options for run: --set (basic, the default: small tasks that should all pass;
  hard: tasks that show which version or model is better), --repeat N (run
  each task N times, for a pass rate such as "7 of 9"),
  --dir bench (the folder with tasks/ and results/),
  --work DIR (where task copies go; or KYRO_BENCH_WORK), --keep (keep the
  copies of passed tasks), --effort level, --guides off (no guidance notes,
  to compare a run with them against one without), --codemode (the model
  gets the codemode tool, to compare a run with it against one without),
  --skills built-in (the skill tool with Kyro's built-in skills, as a
  session has it), --tasks @file (the task names in a file, one a line).
The run exits with 1 when the pass rate dropped since the previous result.
`

func runBench(args []string) error {
	if len(args) == 0 {
		fmt.Print(benchUsage)
		return nil
	}
	switch args[0] {
	case "run":
		return benchRun(args[1:])
	case "list":
		return benchList(args[1:])
	case "report":
		return benchReport(args[1:])
	case "speed":
		return benchSpeed(args[1:])
	case "toolpick":
		return benchToolpick(args[1:])
	case "help", "--help", "-h":
		fmt.Print(benchUsage)
		return nil
	}
	return fmt.Errorf("unknown bench command %q (run, list, report, speed, toolpick)", args[0])
}

func benchFlags(name string) (*flag.FlagSet, *string) {
	fs := newBenchFlagSet(name)
	dir := fs.String("dir", "bench", "folder holding tasks/ and results/")
	return fs, dir
}

// newBenchFlagSet is a flag set that reports nothing itself: benchFlagError
// says what went wrong, once.
func newBenchFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("kyro bench "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// benchFlagError turns a flag error into the command's result: -h shows the
// usage and ends well, anything else is an error (a non-zero exit).
func benchFlagError(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(benchUsage)
		return nil
	}
	return fmt.Errorf("%v (kyro bench help lists the options)", err)
}

// parseInterspersed lets options come before or after the plain arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return rest, nil
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func benchWorkDir(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if v := os.Getenv("KYRO_BENCH_WORK"); v != "" {
		return v
	}
	return filepath.Join(os.TempDir(), "kyro-bench")
}

func benchRun(args []string) error {
	fs, dir := benchFlags("run")
	taskList := fs.String("tasks", "", "comma-separated task names (default: all of the set)")
	set := fs.String("set", "", "the set to run: basic, hard or all")
	repeat := fs.Int("repeat", 1, "runs of each task")
	modelFlag := fs.String("model", "", "model to use (provider/model or model)")
	par := fs.Int("parallel", 1, "tasks to run at once")
	work := fs.String("work", "", "folder for the task copies")
	keep := fs.Bool("keep", false, "keep the copies of passed tasks")
	effort := fs.String("effort", "", "reasoning effort (default: the setting)")
	guides := fs.String("guides", "on", "guidance notes: on, or off to compare runs without them")
	codemode := fs.Bool("codemode", false, "give the model the codemode tool, to compare runs with and without it")
	skills := fs.String("skills", "off", "skills: off, or built-in for the skill tool with Kyro's built-in skills")
	if _, err := parseInterspersed(fs, args); err != nil {
		return benchFlagError(err)
	}
	if *repeat < 1 {
		return errors.New("--repeat needs 1 or more")
	}
	skillsOn, err := benchSkills(*skills)
	if err != nil {
		return err
	}
	names, err := taskNames(*taskList)
	if err != nil {
		return err
	}
	tasks, err := benchPick(filepath.Join(*dir, "tasks"), *set, names)
	if err != nil {
		return err
	}
	runnable := tasks[:0:0]
	for _, t := range tasks {
		if n := t.Missing(); n != "" { // a fail would blame the model
			fmt.Fprintf(os.Stderr, "Left out %s: it needs %s, which is not on this computer.\n", t.Name, n)
			continue
		}
		runnable = append(runnable, t)
	}
	if tasks = runnable; len(tasks) == 0 {
		return errors.New("no tasks to run")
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
	var sub *agent.Model
	if s.SubagentModel.Model != "" {
		if sm, err := connectModel(s, s.SubagentModel); err == nil {
			sub = &sm
		}
	}
	eff, err := effortFor(s, *effort) // the flag, else the setting; checked like kyro --effort
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	times := ""
	if *repeat > 1 {
		times = fmt.Sprintf(" %d times each", *repeat)
	}
	fmt.Fprintf(os.Stderr, "Running %d tasks%s on %s, %d at once.\n", len(tasks), times, main.Info.ID, max(*par, 1))
	res, err := bench.Run(ctx, tasks, bench.Options{
		Model: main, Subagent: sub, Effort: eff, Subagents: s.Subagents(),
		WorkDir: benchWorkDir(*work), Parallel: *par, Repeat: *repeat, Keep: *keep, Progress: os.Stderr,
		Redact:    []string{main.Client.BaseURL, main.Client.APIKey},
		GuidesOff: strings.EqualFold(*guides, "off"),
		Codemode:  *codemode, Skills: skillsOn, ReservedPorts: s.ReservedPorts,
	})
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errors.New("stopped: nothing was saved")
	}
	resultsDir := filepath.Join(*dir, "results")
	path, err := bench.Save(resultsDir, res)
	if err != nil {
		return err
	}
	cmp := bench.CompareWithPrevious(resultsDir, path, res)
	md := strings.TrimSuffix(path, ".json") + ".md"
	if err := os.WriteFile(md, []byte(bench.Report(res, cmp)), 0o644); err != nil {
		return err
	}
	t := res.Totals
	fmt.Println()
	if sets := bench.BySet(res.Tasks); len(sets) > 1 {
		for _, c := range sets {
			fmt.Printf("%s set: passed %d of %d (%.0f%%).\n", strings.ToUpper(c.Name[:1])+c.Name[1:], c.Passed, c.Tasks, float64(c.Passed)/float64(c.Tasks)*100)
		}
	}
	fmt.Printf("Passed %d of %d (%.0f%%); %d of the %d runs that changed files ended verified; %s prompt and %s completion tokens; %s.\n",
		t.Passed, t.Tasks, t.PassRate*100, t.Verified, t.Changed, shortCount(t.PromptTokens), shortCount(t.CompletionTokens), msText(res.WallMS))
	if cmp != nil {
		fmt.Printf("Before: %.0f%% on the %d tasks both runs have; now %.0f%%.\n", cmp.PassBefore*100, cmp.Common, cmp.PassNow*100)
	}
	fmt.Printf("Results: %s\nReport:  %s\n", path, md)
	if cmp.Dropped() {
		return fmt.Errorf("the pass rate dropped from %.0f%% to %.0f%%", cmp.PassBefore*100, cmp.PassNow*100)
	}
	return nil
}

// benchSkills reads --skills: off, or built-in (also on) for the skill
// tool with Kyro's built-in skills.
func benchSkills(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "off":
		return false, nil
	case "built-in", "builtin", "on":
		return true, nil
	}
	return false, fmt.Errorf("--skills takes off or built-in, not %q", v)
}

// taskNames reads --tasks: names split by commas, or @file for the names
// in a file, one a line (a line starting with # is a comment).
func taskNames(v string) (string, error) {
	file, ok := strings.CutPrefix(strings.TrimSpace(v), "@")
	if !ok {
		return v, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("--tasks: %v", err)
	}
	var names []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			names = append(names, l)
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("--tasks: %s names no task", file)
	}
	return strings.Join(names, ","), nil
}

// benchPick reads the tasks and keeps those of the set, or those named: a
// name is found in any set unless --set says which.
func benchPick(dir, set, names string) ([]*bench.Task, error) {
	tasks, err := bench.LoadTasks(dir)
	if err != nil {
		return nil, err
	}
	if set == "" {
		set = bench.SetBasic
		if names != "" {
			set = bench.SetAll
		}
	}
	if tasks, err = bench.InSet(tasks, set); err != nil || names == "" {
		return tasks, err
	}
	return bench.Select(tasks, strings.Split(names, ","))
}

func benchList(args []string) error {
	fs, dir := benchFlags("list")
	set := fs.String("set", bench.SetAll, "the set to list: basic, hard or all")
	if _, err := parseInterspersed(fs, args); err != nil {
		return benchFlagError(err)
	}
	all, err := benchPick(filepath.Join(*dir, "tasks"), *set, "")
	if err != nil {
		return err
	}
	for _, s := range []string{bench.SetBasic, bench.SetHard} {
		if tasks, _ := bench.InSet(all, s); len(tasks) > 0 {
			benchListSet(s, tasks)
		}
	}
	return nil
}

func benchListSet(set string, tasks []*bench.Task) {
	limit := 0
	fmt.Printf("The %s set\n\n", set)
	fmt.Printf("%-26s %-14s %-5s %5s %8s  %s\n", "Task", "Category", "Mode", "Steps", "Timeout", "Request")
	for _, t := range tasks {
		line := t.Prompt
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		if len(line) > 70 {
			line = line[:70] + "…"
		}
		fmt.Printf("%-26s %-14s %-5s %5d %7ds  %s\n", t.Name, t.Meta.Category, t.Meta.Mode, t.Meta.MaxSteps, t.Meta.TimeoutSec, line)
		limit += t.Meta.TimeoutSec
	}
	fmt.Printf("\n%d tasks, at most %d minutes one after the other\n\n", len(tasks), (limit+59)/60)
}

func benchReport(args []string) error {
	fs, dir := benchFlags("report")
	against := fs.String("against", "", "the result to compare with (default: the one before)")
	rest, err := parseInterspersed(fs, args)
	if err != nil {
		return benchFlagError(err)
	}
	resultsDir := filepath.Join(*dir, "results")
	var path string
	if len(rest) > 0 {
		path = rest[0]
		resultsDir = filepath.Dir(path)
	} else {
		files := bench.ResultFiles(resultsDir)
		if len(files) == 0 {
			return fmt.Errorf("no results in %s yet: run kyro bench run first", resultsDir)
		}
		path = files[len(files)-1]
	}
	res, err := bench.Load(path)
	if err != nil {
		return err
	}
	cmp := bench.CompareWithPrevious(resultsDir, path, res)
	if *against != "" {
		before, err := bench.Load(*against)
		if err != nil {
			return err
		}
		cmp = bench.Compare(before, res, *against)
	}
	fmt.Print(bench.Report(res, cmp))
	return nil
}

func benchSpeed(args []string) error {
	fs := newBenchFlagSet("speed")
	runs := fs.Int("runs", 20, "start-up runs")
	asJSON := fs.Bool("json", false, "print the measurements as JSON")
	noModel := fs.Bool("no-model", false, "do not ask the model for the prompt size")
	modelFlag := fs.String("model", "", "model to count the prompt with")
	work := fs.String("work", "", "folder for temporary files")
	if err := fs.Parse(args); err != nil {
		return benchFlagError(err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	wd := *work
	if wd == "" {
		wd = os.Getenv("KYRO_BENCH_WORK")
	}
	if wd != "" {
		os.MkdirAll(wd, 0o755)
	}
	o := bench.SpeedOptions{
		Exe: exe, Runs: *runs, WorkDir: wd,
		Tools: tools.NewRegistry(tools.All()...).Defs(nil),
	}
	o.System = speedSystem()
	s, err := config.Load()
	if err == nil && len(s.Providers) > 0 {
		o.Settings = config.SettingsPath()
		if !*noModel {
			ref := s.Model
			if *modelFlag != "" {
				ref = parseModelFlag(*modelFlag, s)
			}
			if m, err := connectModel(s, ref); err == nil {
				o.Model = &m
			} else {
				fmt.Fprintln(os.Stderr, "  ! prompt size not measured: "+err.Error())
			}
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	sp, err := bench.MeasureSpeed(ctx, o)
	if err != nil {
		return err
	}
	if o.Model != nil {
		for i, n := range sp.Notes { // keep the server address out of saved output
			sp.Notes[i] = strings.ReplaceAll(n, o.Model.Client.BaseURL, "[server]")
		}
	}
	if *asJSON {
		b, _ := json.MarshalIndent(sp, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Print(bench.SpeedReport(sp))
	return nil
}

func shortCount(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func msText(ms int64) string {
	if ms < 60_000 {
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	s := (ms + 500) / 1000
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

// speedSystem is the system prompt kyro bench speed sends: a session's, for
// a project folder of its own, as every session's with no date and no memory.
func speedSystem() string {
	return agent.SystemPrompt(filepath.Join(os.TempDir(), "project"), tools.DefaultShell(), "", "", "", "")
}
