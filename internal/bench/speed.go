package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Targets Kyro aims for.
const (
	TargetStartMS    = 50
	TargetIdleMB     = 40
	TargetToolTokens = 2000
)

// SpeedOptions set up the speed and footprint measurements.
type SpeedOptions struct {
	Exe      string        // the kyro binary to measure
	Runs     int           // start-up runs (default 20; the screen gets a quarter of them)
	WorkDir  string        // temporary folders go here
	Settings string        // settings.json to copy for the "model connected" start; "" skips it
	Idle     time.Duration // how long the screen idles before its memory is read (default 3 s)

	Model  *agent.Model // used for the prompt size; nil skips the live count
	System string       // the system prompt of an empty project
	Tools  []provider.ToolDef
}

// Stat is a set of timings in milliseconds.
type Stat struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	Max    float64 `json:"max"`
	Runs   int     `json:"runs"`
}

func stat(ms []float64) Stat {
	if len(ms) == 0 {
		return Stat{}
	}
	s := append([]float64(nil), ms...)
	sort.Float64s(s)
	med := s[len(s)/2]
	if len(s)%2 == 0 {
		med = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	return Stat{Min: s[0], Median: med, Max: s[len(s)-1], Runs: len(s)}
}

// Speed is the outcome of the measurements.
type Speed struct {
	Version     string `json:"version"`
	BinaryBytes int64  `json:"binary_bytes"`

	VersionStart Stat `json:"version_start_ms"` // kyro version, start to exit

	// The screen in a pseudo-terminal, to the first frame of the start screen,
	// with the terminal's own start-up taken off.
	ScreenNoModel   Stat    `json:"screen_no_model_ms"`
	ScreenWithModel Stat    `json:"screen_with_model_ms"`
	TerminalMS      float64 `json:"terminal_overhead_ms"`
	// SilentTerminalMS is the start when the terminal does not answer
	// Kyro's colour question (0 when not measured).
	SilentTerminalMS float64 `json:"silent_terminal_ms,omitempty"`

	IdleRSSKB  int `json:"idle_rss_kb"`  // the idle screen after Idle, no model set up
	IdlePeakKB int `json:"idle_peak_kb"` // its peak so far, where the system says
	// The same with a model connected.
	IdleModelRSSKB  int `json:"idle_model_rss_kb,omitempty"`
	IdleModelPeakKB int `json:"idle_model_peak_kb,omitempty"`

	SystemTokens  int      `json:"system_tokens,omitempty"` // system prompt and a short message, measured
	PromptTokens  int      `json:"prompt_tokens,omitempty"` // the same with every tool, measured
	ToolTokens    int      `json:"tool_tokens,omitempty"`   // the difference: tool definitions
	ToolTokensEst int      `json:"tool_tokens_est"`         // estimate from the definitions' size
	ToolCount     int      `json:"tool_count"`              // tools sent to the model
	ToolChars     int      `json:"tool_chars"`              // size of their JSON
	SystemChars   int      `json:"system_chars"`            // size of the system prompt
	Notes         []string `json:"notes,omitempty"`
}

// MeasureSpeed runs every measurement it can on this system.
func MeasureSpeed(ctx context.Context, o SpeedOptions) (*Speed, error) {
	if o.Exe == "" {
		return nil, errors.New("no binary to measure")
	}
	if o.Runs <= 0 {
		o.Runs = 20
	}
	if o.Idle <= 0 {
		o.Idle = 3 * time.Second
	}
	if o.WorkDir == "" {
		o.WorkDir = os.TempDir()
	}
	sp := &Speed{}
	if fi, err := os.Stat(o.Exe); err == nil {
		sp.BinaryBytes = fi.Size()
	}
	if out, err := exec.Command(o.Exe, "version").Output(); err == nil {
		if f := strings.Fields(string(out)); len(f) > 1 { // "kyro v0.1.74 (held …)"
			sp.Version = f[1]
		}
	}

	// kyro version
	var vs []float64
	for i := 0; i < o.Runs; i++ {
		start := time.Now()
		if err := exec.Command(o.Exe, "version").Run(); err != nil {
			return nil, fmt.Errorf("kyro version failed: %v", err)
		}
		vs = append(vs, ms(time.Since(start)))
	}
	sp.VersionStart = stat(vs)

	// Tool definitions and system prompt sizes.
	defs, _ := json.Marshal(o.Tools)
	sp.ToolCount = len(o.Tools)
	sp.ToolChars = len(defs)
	sp.ToolTokensEst = len(defs) * 10 / 35 // Kyro's own estimate: 3.5 characters per token
	sp.SystemChars = len(o.System)
	if o.Model != nil && o.Model.Client != nil {
		if err := countPrompt(ctx, o, sp); err != nil {
			sp.Notes = append(sp.Notes, "prompt size not measured: "+err.Error())
		}
	} else {
		sp.Notes = append(sp.Notes, "prompt size not measured: no model connected (the tool size is an estimate)")
	}

	// The screen in a pseudo-terminal.
	if _, err := exec.LookPath("script"); err != nil {
		sp.Notes = append(sp.Notes, "screen not measured: the script command is missing")
		return sp, nil
	}
	dir, err := os.MkdirTemp(o.WorkDir, "kyro-speed-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	proj := filepath.Join(dir, "project")
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	trust, _ := json.Marshal(map[string]string{proj: time.Now().Format(time.RFC3339)})

	homeEmpty := filepath.Join(dir, "home-empty")
	os.MkdirAll(homeEmpty, 0o700)
	os.WriteFile(filepath.Join(homeEmpty, "trusted.json"), trust, 0o600)

	screenRuns := max(o.Runs/4, 3)
	var over []float64
	for i := 0; i < screenRuns; i++ {
		r, err := screenRun(ctx, "", proj, homeEmpty, 0, true)
		if err != nil {
			sp.Notes = append(sp.Notes, "terminal start-up not measured: "+err.Error())
			break
		}
		over = append(over, r.frame)
	}
	sp.TerminalMS = stat(over).Median

	var noModel []float64
	for i := 0; i < screenRuns; i++ {
		idle := time.Duration(0)
		if i == screenRuns-1 {
			idle = o.Idle
		}
		r, err := screenRun(ctx, o.Exe, proj, homeEmpty, idle, true)
		if err != nil {
			sp.Notes = append(sp.Notes, "screen not measured: "+err.Error())
			break
		}
		noModel = append(noModel, max(r.frame-sp.TerminalMS, 0))
		if idle > 0 {
			sp.IdleRSSKB, sp.IdlePeakKB = r.rssKB, r.peakKB
			if r.rssKB == 0 {
				sp.Notes = append(sp.Notes, "idle memory not measured: could not find the screen's process")
			}
		}
	}
	sp.ScreenNoModel = stat(noModel)

	if r, err := screenRun(ctx, o.Exe, proj, homeEmpty, 0, false); err == nil {
		sp.SilentTerminalMS = max(r.frame-sp.TerminalMS, 0)
	}

	if o.Settings != "" {
		if b, err := os.ReadFile(o.Settings); err == nil {
			homeModel := filepath.Join(dir, "home-model")
			os.MkdirAll(homeModel, 0o700)
			os.WriteFile(filepath.Join(homeModel, "settings.json"), b, 0o600)
			os.WriteFile(filepath.Join(homeModel, "trusted.json"), trust, 0o600)
			var wm []float64
			for i := 0; i < screenRuns; i++ {
				idle := time.Duration(0)
				if i == screenRuns-1 {
					idle = o.Idle
				}
				r, err := screenRun(ctx, o.Exe, proj, homeModel, idle, true)
				if err != nil {
					sp.Notes = append(sp.Notes, "screen with a model not measured: "+err.Error())
					break
				}
				wm = append(wm, max(r.frame-sp.TerminalMS, 0))
				if idle > 0 {
					sp.IdleModelRSSKB, sp.IdleModelPeakKB = r.rssKB, r.peakKB
				}
			}
			sp.ScreenWithModel = stat(wm)
		}
	}
	return sp, nil
}

// countPrompt asks the model twice, with and without tools, and reads the
// prompt sizes from the usage it reports.
func countPrompt(ctx context.Context, o SpeedOptions, sp *Speed) error {
	ask := func(withTools bool) (int, error) {
		req := provider.Request{
			Model:     o.Model.Info.ID,
			Messages:  []provider.Message{{Role: "system", Content: o.System}, {Role: "user", Content: "Reply with OK."}},
			MaxTokens: 16,
		}
		if withTools {
			req.Tools = o.Tools
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		res, err := o.Model.Client.Complete(cctx, req)
		if err != nil {
			return 0, err
		}
		if res.Usage.PromptTokens == 0 {
			return 0, errors.New("the server reported no usage")
		}
		return res.Usage.PromptTokens, nil
	}
	without, err := ask(false)
	if err != nil {
		return err
	}
	with, err := ask(true)
	if err != nil {
		return err
	}
	sp.SystemTokens, sp.PromptTokens, sp.ToolTokens = without, with, with-without
	return nil
}

type screenResult struct {
	firstByte, frame float64 // milliseconds
	rssKB, peakKB    int
}

// startMarker is text on Kyro's start screen.
const startMarker = "Kyro Code"

// screenRun starts exe in a pseudo-terminal (via script) and times the
// start screen. With exe "" it times the terminal itself, printing the
// marker straight away. answer makes the terminal reply to Kyro's colour
// and cursor questions, as a real terminal does.
func screenRun(ctx context.Context, exe, dir, home string, idle time.Duration, answer bool) (screenResult, error) {
	var res screenResult
	inner := "exec printf '" + startMarker + "\\n'; "
	if exe != "" {
		inner = "exec " + shQuote(exe)
	}
	line := "stty cols 120 rows 40 2>/dev/null; " + inner
	var args []string
	if runtime.GOOS == "linux" {
		args = []string{"-q", "-e", "-c", line, "/dev/null"}
	} else {
		args = []string{"-q", "/dev/null", "/bin/sh", "-c", line}
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "script", args...)
	cmd.Dir = dir
	cmd.Env = append(withoutVar(os.Environ(), "KYRO_HOME"), "KYRO_HOME="+home, "TERM=xterm-256color", "SHELL=/bin/sh", "COLORTERM=truecolor")
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return res, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	found := make(chan struct{})
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return res, err
	}
	defer func() {
		if pid := findChild(cmd.Process.Pid, exe); pid > 0 {
			if p, err := os.FindProcess(pid); err == nil {
				p.Kill()
			}
		}
		cmd.Process.Kill()
		stdin.Close()
		cmd.Wait()
	}()
	go func() {
		var seen bytes.Buffer
		buf := make([]byte, 32<<10)
		var once, osc, dsr bool
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				if seen.Len() == 0 {
					res.firstByte = ms(time.Since(start))
				}
				seen.Write(buf[:n])
				if answer {
					if !osc && bytes.Contains(seen.Bytes(), []byte("\x1b]11;?")) {
						osc = true
						io.WriteString(stdin, "\x1b]11;rgb:1c1c/1c1c/1c1c\x1b\\")
					}
					if !dsr && bytes.Contains(seen.Bytes(), []byte("\x1b[6n")) {
						dsr = true
						io.WriteString(stdin, "\x1b[1;1R")
					}
				}
				if !once && bytes.Contains(seen.Bytes(), []byte(startMarker)) {
					once = true
					res.frame = ms(time.Since(start))
					close(found)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-found:
	case <-cctx.Done():
		return res, errors.New("the start screen did not appear within 20 seconds")
	}
	if idle > 0 && exe != "" {
		select {
		case <-time.After(idle):
		case <-ctx.Done():
			return res, ctx.Err()
		}
		if pid := findChild(cmd.Process.Pid, exe); pid > 0 {
			res.rssKB, res.peakKB = memoryOf(pid)
		}
	}
	return res, nil
}

// findChild finds the process running exe below parent.
func findChild(parent int, exe string) int {
	if exe == "" {
		return 0
	}
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "comm=").Output()
	if err != nil {
		return 0
	}
	kids := map[int][]int{}
	comm := map[int]string{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		kids[ppid] = append(kids[ppid], pid)
		comm[pid] = strings.Join(f[2:], " ")
	}
	name := filepath.Base(exe)
	if len(name) > 15 { // Linux keeps 15 characters of the name
		name = name[:15]
	}
	queue := []int{parent}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, k := range kids[p] {
			if filepath.Base(comm[k]) == name || strings.HasPrefix(filepath.Base(comm[k]), name) {
				return k
			}
			queue = append(queue, k)
		}
	}
	return 0
}

// memoryOf reads a process's resident memory and its peak, in KB.
func memoryOf(pid int) (rss, peak int) {
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid)); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			switch f[0] {
			case "VmRSS:":
				rss, _ = strconv.Atoi(f[1])
			case "VmHWM:":
				peak, _ = strconv.Atoi(f[1])
			}
		}
		if rss > 0 {
			return rss, peak
		}
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err == nil {
		rss, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	return rss, 0
}

func withoutVar(env []string, name string) []string {
	var out []string
	for _, e := range env {
		if !strings.HasPrefix(e, name+"=") {
			out = append(out, e)
		}
	}
	return out
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// SpeedReport writes the measurements against the targets.
func SpeedReport(sp *Speed) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Kyro %s speed and footprint\n\n", sp.Version)
	row := func(name, value, target string, ok *bool) {
		verdict := ""
		if ok != nil {
			verdict = "meets the target"
			if !*ok {
				verdict = "MISSES the target"
			}
		}
		fmt.Fprintf(&b, "  %-32s %-34s %-19s %s\n", name, value, target, verdict)
	}
	okp := func(v bool) *bool { return &v }
	fmt.Fprintf(&b, "  %-32s %-34s %-19s %s\n", "Measure", "Value", "Target", "Verdict")
	row("Start-up: kyro version", fmt.Sprintf("%.1f ms median (%.1f to %.1f)", sp.VersionStart.Median, sp.VersionStart.Min, sp.VersionStart.Max),
		fmt.Sprintf("under %d ms", TargetStartMS), okp(sp.VersionStart.Median < TargetStartMS))
	if sp.ScreenNoModel.Runs > 0 {
		row("Start screen, no model set up", fmt.Sprintf("%.1f ms median (%.1f to %.1f)", sp.ScreenNoModel.Median, sp.ScreenNoModel.Min, sp.ScreenNoModel.Max),
			fmt.Sprintf("under %d ms", TargetStartMS), okp(sp.ScreenNoModel.Median < TargetStartMS))
	}
	if sp.ScreenWithModel.Runs > 0 {
		row("Start screen, model connected", fmt.Sprintf("%.1f ms median (%.1f to %.1f)", sp.ScreenWithModel.Median, sp.ScreenWithModel.Min, sp.ScreenWithModel.Max),
			fmt.Sprintf("under %d ms", TargetStartMS), okp(sp.ScreenWithModel.Median < TargetStartMS))
	}
	if sp.SilentTerminalMS > 0 {
		row("Start screen, silent terminal", fmt.Sprintf("%.0f ms", sp.SilentTerminalMS), fmt.Sprintf("under %d ms", TargetStartMS), okp(sp.SilentTerminalMS < TargetStartMS))
	}
	mem := func(name string, rss, peak int) {
		if rss == 0 {
			return
		}
		v := fmt.Sprintf("%.1f MB", float64(rss)/1024)
		if peak > 0 {
			v += fmt.Sprintf(" (peak %.1f)", float64(peak)/1024)
		}
		row(name, v, fmt.Sprintf("under %d MB", TargetIdleMB), okp(rss < TargetIdleMB*1024))
	}
	mem("Idle memory, no model set up", sp.IdleRSSKB, sp.IdlePeakKB)
	mem("Idle memory, model connected", sp.IdleModelRSSKB, sp.IdleModelPeakKB)
	if sp.ToolTokens > 0 {
		row("Tool definitions", fmt.Sprintf("%d tokens (%d tools)", sp.ToolTokens, sp.ToolCount), fmt.Sprintf("under %d tokens", TargetToolTokens), okp(sp.ToolTokens < TargetToolTokens))
		row("System prompt and tools", fmt.Sprintf("%d tokens", sp.PromptTokens), "", nil)
		row("System prompt alone", fmt.Sprintf("%d tokens", sp.SystemTokens), "", nil)
	} else {
		row("Tool definitions (estimate)", fmt.Sprintf("about %d tokens (%d tools)", sp.ToolTokensEst, sp.ToolCount), fmt.Sprintf("under %d tokens", TargetToolTokens), okp(sp.ToolTokensEst < TargetToolTokens))
	}
	row("Binary size", fmt.Sprintf("%.1f MB", float64(sp.BinaryBytes)/(1<<20)), "", nil)
	if sp.TerminalMS > 0 {
		fmt.Fprintf(&b, "\n  Screen times have the terminal's own start-up (%.1f ms) taken off.\n", sp.TerminalMS)
	}
	for _, n := range sp.Notes {
		fmt.Fprintf(&b, "  Note: %s\n", n)
	}
	return b.String()
}
