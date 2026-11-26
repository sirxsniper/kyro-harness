package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Formatting after an edit (off unless turned on): the project's own
// formatter for the file's language, when it is installed, runs on the file
// Kyro just wrote, so the code keeps the project's layout.

// formatter is a command for one kind of file; {file} is the file's path.
type formatter struct {
	name  string
	argv  []string
	exts  []string
	needs []string // one of these must exist in the project (a config file), or nil
}

var formatters = []formatter{
	{name: "gofmt", argv: []string{"gofmt", "-w", "{file}"}, exts: []string{".go"}},
	{name: "ruff", argv: []string{"ruff", "format", "-q", "{file}"}, exts: []string{".py", ".pyi"}},
	{name: "black", argv: []string{"black", "-q", "{file}"}, exts: []string{".py", ".pyi"}},
	{name: "rustfmt", argv: []string{"rustfmt", "{file}"}, exts: []string{".rs"}},
	{name: "biome", argv: []string{"biome", "format", "--write", "{file}"}, exts: []string{".js", ".jsx", ".ts", ".tsx", ".json", ".css"}, needs: []string{"biome.json", "biome.jsonc"}},
	{name: "prettier", argv: []string{"prettier", "--write", "--log-level", "warn", "{file}"}, exts: []string{".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".json", ".css", ".scss", ".less", ".html", ".vue", ".svelte", ".md", ".yaml", ".yml"}},
	{name: "clang-format", argv: []string{"clang-format", "-i", "{file}"}, exts: []string{".c", ".h", ".cc", ".cpp", ".hpp", ".cxx"}, needs: []string{".clang-format", "_clang-format"}},
	{name: "shfmt", argv: []string{"shfmt", "-w", "{file}"}, exts: []string{".sh", ".bash"}},
	{name: "terraform", argv: []string{"terraform", "fmt", "{file}"}, exts: []string{".tf", ".tfvars"}},
	{name: "zig fmt", argv: []string{"zig", "fmt", "{file}"}, exts: []string{".zig"}},
	{name: "dart format", argv: []string{"dart", "format", "{file}"}, exts: []string{".dart"}},
	{name: "mix format", argv: []string{"mix", "format", "{file}"}, exts: []string{".ex", ".exs"}},
}

// findBin finds a formatter: the project's own install first
// (node_modules/.bin, .venv/bin), then the PATH.
func findBin(root, name string) string {
	for _, d := range []string{filepath.Join(root, "node_modules", ".bin"), filepath.Join(root, ".venv", "bin"), filepath.Join(root, "venv", "bin")} {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// FormatterFor is the command that formats path in root: the user's own
// for its extension (settings: "formatters": {".ext": "command {file}"}),
// else the first built-in one that is installed. "" when there is none.
func FormatterFor(root, path string, custom map[string]string) (name string, argv []string) {
	ext := strings.ToLower(filepath.Ext(path))
	if c := strings.TrimSpace(custom[ext]); c != "" {
		// The user's own command runs through the shell, as written.
		return strings.Fields(c)[0], []string{shellMark, c}
	}
	for _, f := range formatters {
		ok := false
		for _, e := range f.exts {
			if e == ext {
				ok = true
			}
		}
		if !ok {
			continue
		}
		if len(f.needs) > 0 {
			found := false
			for _, n := range f.needs {
				if _, err := os.Stat(filepath.Join(root, n)); err == nil {
					found = true
				}
			}
			if !found {
				continue
			}
		}
		if bin := findBin(root, f.argv[0]); bin != "" {
			argv := append([]string{bin}, f.argv[1:]...)
			return f.name, argv
		}
	}
	return "", nil
}

// formatFile runs the formatter on path and says whether it changed it.
func formatFile(ctx context.Context, env *Env, path string) (name string, changed bool, err error) {
	name, argv := FormatterFor(env.Root, path, env.Formatters)
	if name == "" {
		return "", false, nil
	}
	before, _ := os.ReadFile(path)
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if argv[0] == shellMark {
		shell := env.Shell
		if shell == "" {
			shell = DefaultShell()
		}
		cmd = shellCmd(cctx, shell, strings.ReplaceAll(argv[1], "{file}", quotePath(path)))
	} else {
		args := make([]string, len(argv))
		for i, a := range argv {
			args[i] = strings.ReplaceAll(a, "{file}", path)
		}
		cmd = exec.CommandContext(cctx, args[0], args[1:]...)
	}
	cmd.Dir = env.Root
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		msg, _ := Cap(strings.TrimSpace(out.String()), 600)
		return name, false, fmt.Errorf("%s did not format it: %v %s", name, err, msg)
	}
	after, _ := os.ReadFile(path)
	return name, !bytes.Equal(before, after), nil
}

// shellMark marks a formatter that is a shell command line.
const shellMark = "\x00shell"

// quotePath quotes a path for a shell command line.
func quotePath(p string) string {
	if runtime.GOOS == "windows" {
		return `"` + p + `"`
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}
