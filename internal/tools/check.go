package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ---- verify -------------------------------------------------------------------

type Verify struct{}

func (Verify) Name() string { return "verify" }
func (Verify) Description() string {
	return "Run the project's checks (build, tests, lint, types) and report pass or fail. Work is not done until verify passes after the last change; a screen change also needs a screenshot."
}
func (Verify) Schema() map[string]any {
	return schema(nil, map[string]any{
		"checks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Commands to run instead of the detected ones (optional)."},
	})
}

// DetectChecks finds the usual checks for a project.
func DetectChecks(root string) []string {
	has := func(f string) bool { _, err := os.Stat(filepath.Join(root, f)); return err == nil }
	var cs []string
	if has("go.mod") {
		// vet and test compile every package; "go build ./..." would leave a
		// program behind in a one-package project.
		cs = append(cs, "go vet ./...", "go test ./...")
	}
	if has("package.json") {
		pm := "npm run"
		switch {
		case has("pnpm-lock.yaml"):
			pm = "pnpm run"
		case has("yarn.lock"):
			pm = "yarn"
		case has("bun.lockb") || has("bun.lock"):
			pm = "bun run"
		}
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if b, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
			json.Unmarshal(b, &pkg)
		}
		for _, s := range []string{"typecheck", "lint", "test", "build"} {
			if v, ok := pkg.Scripts[s]; ok && !strings.Contains(v, "no test specified") {
				cs = append(cs, pm+" "+s)
			}
		}
	}
	if has("Cargo.toml") {
		cs = append(cs, "cargo build", "cargo test")
	}
	if has("pyproject.toml") || has("pytest.ini") || has("setup.py") {
		if _, err := exec.LookPath("pytest"); err == nil {
			cs = append(cs, "pytest -q")
		}
	}
	if has("composer.json") && has("vendor/bin/phpunit") {
		cs = append(cs, "vendor/bin/phpunit")
	}
	if len(cs) == 0 && has("Makefile") {
		if b, err := os.ReadFile(filepath.Join(root, "Makefile")); err == nil && bytes.Contains(b, []byte("\ntest:")) {
			cs = append(cs, "make test")
		}
	}
	return cs
}

func (Verify) Run(ctx context.Context, env *Env, args map[string]any) Result {
	var checks []string
	if raw, ok := args["checks"].([]any); ok {
		for _, c := range raw {
			if s, ok := c.(string); ok && strings.TrimSpace(s) != "" {
				checks = append(checks, s)
			}
		}
	}
	if len(checks) == 0 {
		checks = env.Checks
	}
	if len(checks) == 0 {
		checks = DetectChecks(env.Root)
	}
	if len(checks) == 0 {
		return errResult("no checks found for this project. Pass checks explicitly, or add a '## Checks' list to KYRO.md. If nothing can be checked, say 'Not verified' and why in your final message.")
	}
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	var out strings.Builder
	allOK := true
	var passed []string
	for _, c := range checks {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		cmd := shellCmd(cctx, shell, c)
		cmd.Dir = env.Root
		cmd.Env = append(os.Environ(), "KYRO=1", "NO_COLOR=1", "CI=1", "TERM=dumb")
		setProcGroup(cmd)
		var buf bytes.Buffer
		cmd.Stdout = &capped{w: &buf, max: 2 << 20}
		cmd.Stderr = cmd.Stdout
		start := time.Now()
		err := cmd.Run()
		cancel()
		took := time.Since(start).Round(100 * time.Millisecond)
		if err != nil {
			allOK = false
			tail, _ := Cap(buf.String(), 6000)
			fmt.Fprintf(&out, "FAIL  %s  (%s)\n%s\n\n", c, took, strings.TrimSpace(tail))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		passed = append(passed, c)
		fmt.Fprintf(&out, "PASS  %s  (%s)\n", c, took)
	}
	tree := ""
	if env.Tree != nil {
		tree = env.Tree()
	}
	if !allOK {
		out.WriteString("\nVerify failed. Fix the failures above, then run verify again.")
		return Result{Content: out.String(), Display: fmt.Sprintf("%d of %d checks passed", len(passed), len(checks)), IsError: true}
	}
	ok, needShot := env.State.RecordChecks(true, tree, strings.Join(passed, ", ")+" passed")
	switch {
	case needShot:
		out.WriteString("\nAll checks passed, but a changed file draws a screen: take a screenshot of it to finish verifying.")
	case ok:
		out.WriteString("\nVerified: all checks passed.")
	}
	return Result{Content: out.String(), Display: fmt.Sprintf("%d checks passed", len(passed))}
}

// ---- screenshot ---------------------------------------------------------------

type Screenshot struct{}

func (Screenshot) Name() string { return "screenshot" }
func (Screenshot) Description() string {
	return "Open a web page in a headless browser and return a picture of it, to check how it looks. Check desktop (1280×800) and phone (390×844) widths for layout changes."
}
func (Screenshot) Schema() map[string]any {
	return schema([]string{"url"}, map[string]any{
		"url":     prop("string", "Page to open: http(s) URL or a local file path."),
		"width":   prop("integer", "Window width in pixels (default 1280)."),
		"height":  prop("integer", "Window height in pixels (default 800)."),
		"wait_ms": prop("integer", "Extra time to let the page settle, in milliseconds (default 1500)."),
	})
}

// FindBrowser looks for Chrome, Chromium, Edge or Brave.
func FindBrowser() string {
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		cands = []string{
			filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
		}
	default:
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge"} {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
	}
	if p := os.Getenv("KYRO_BROWSER"); p != "" {
		return p
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func (Screenshot) Run(ctx context.Context, env *Env, args map[string]any) Result {
	target := strings.TrimSpace(str(args, "url"))
	if target == "" {
		return errResult("url is required")
	}
	if !strings.Contains(target, "://") {
		p := Resolve(env.Root, target)
		if _, err := os.Stat(p); err != nil {
			return errResult("%s is neither a URL nor an existing file", target)
		}
		target = (&url.URL{Scheme: "file", Path: p}).String()
	}
	w, h := num(args, "width", 1280), num(args, "height", 800)
	w, h = clamp(w, 320, 3840), clamp(h, 320, 4000)
	wait := clamp(num(args, "wait_ms", 1500), 0, 15000)
	browser := FindBrowser()
	if browser == "" {
		return errResult("no Chrome, Chromium, Edge or Brave found; install one to use screenshots (or set KYRO_BROWSER)")
	}
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	out := filepath.Join(dir, fmt.Sprintf("shot-%d.png", time.Now().UnixNano()))
	profile, _ := os.MkdirTemp(dir, "browser-")
	defer os.RemoveAll(profile)
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, browser, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
		"--no-default-browser-check", "--user-data-dir="+profile,
		fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--virtual-time-budget=%d", wait),
		"--screenshot="+out, target)
	if runtime.GOOS == "linux" {
		cmd.Args = append(cmd.Args[:1], append([]string{"--no-sandbox"}, cmd.Args[1:]...)...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil && !fileExists(out) {
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			msg = "the page took more than 45 seconds"
		}
		return errResult("screenshot failed: %v %s", err, firstLine(msg, 200))
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return errResult("screenshot failed: no picture was written")
	}
	note := fmt.Sprintf("screenshot of %s at %d×%d", str(args, "url"), w, h)
	verified := env.State.RecordShot(note)
	msg := fmt.Sprintf("Screenshot attached (%d×%d), saved at %s. Look at it and say what is right and what is wrong.", w, h, out)
	if verified {
		msg += " Verified: checks had already passed and the screen is now checked."
	}
	return Result{Content: msg, Images: []Image{{MIME: "image/png", Data: b, Note: note}}, Display: fmt.Sprintf("%s · %d×%d", firstLine(str(args, "url"), 60), w, h)}
}

func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Size() > 0 }

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

// ---- view_image ---------------------------------------------------------------

type ViewImage struct{}

func (ViewImage) Name() string { return "view_image" }
func (ViewImage) Description() string {
	return "Look at an image file (png, jpg, gif, webp)."
}
func (ViewImage) Schema() map[string]any {
	return schema([]string{"file_path"}, map[string]any{"file_path": prop("string", "Path to the image.")})
}

func (ViewImage) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := Resolve(env.Root, str(args, "file_path"))
	m, ok := imageExt[strings.ToLower(filepath.Ext(p))]
	if !ok {
		return errResult("%s is not a png, jpg, gif or webp image", Rel(env.Root, p))
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return errResult("cannot read %s: %v", Rel(env.Root, p), err)
	}
	if len(b) > 8<<20 {
		return errResult("image is over 8 MB")
	}
	return Result{Content: "Image attached: " + Rel(env.Root, p), Images: []Image{{MIME: m, Data: b, Note: Rel(env.Root, p)}}, Display: Rel(env.Root, p)}
}

// ---- agent (subagent) -----------------------------------------------------------

type AgentTool struct{}

func (AgentTool) Name() string { return "agent" }
func (AgentTool) Description() string {
	return "Hand a task to a subagent with its own clean context; it returns only its final report. Roles: reviewer (fresh-eyes review of the changes), critic (tries to break the change), explorer (finds things in a large codebase). Subagents can read and run commands but cannot edit files."
}
func (AgentTool) Schema() map[string]any {
	return schema([]string{"role", "task"}, map[string]any{
		"role": map[string]any{"type": "string", "enum": []string{"reviewer", "critic", "explorer"}},
		"task": prop("string", "The complete task: what to look at, what to report. The subagent sees nothing else."),
	})
}

func (AgentTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Spawn == nil {
		return errResult("subagents are not available here")
	}
	role, task := str(args, "role"), str(args, "task")
	if strings.TrimSpace(task) == "" {
		return errResult("task is required")
	}
	rep, err := env.Spawn(ctx, role, task)
	if err != nil {
		return errResult("the %s subagent failed: %v", role, err)
	}
	return Result{Content: rep, Display: role + " · " + fmt.Sprintf("%d lines", strings.Count(rep, "\n")+1)}
}

// All returns every built-in tool in the order they are shown to the model.
func All() []Tool {
	return []Tool{
		ReadFile{}, WriteFile{}, Edit{}, Glob{}, GrepSearch{}, RunShell{},
		TodoWrite{}, WorkflowTool{}, AskUser{}, WebSearch{}, WebFetch{},
		Screenshot{}, ViewImage{}, Verify{}, SaveMemory{}, AgentTool{}, LSP{},
	}
}
