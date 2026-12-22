package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// caches are the folders build tools keep what they download and compile
// in, where the tools themselves look for them. Folders with programs the
// user runs (go/bin, ~/.cargo/bin) or with a tool's settings are not among
// them.
func caches(home string) []string {
	if home == "" {
		return nil
	}
	in := func(parts ...string) string { return filepath.Join(append([]string{home}, parts...)...) }
	env := func(name, def string) string {
		if v := filepath.SplitList(os.Getenv(name)); len(v) > 0 && filepath.IsAbs(v[0]) {
			return v[0]
		}
		return def
	}
	gopath, cargo, gradle := env("GOPATH", in("go")), env("CARGO_HOME", in(".cargo")), env("GRADLE_USER_HOME", in(".gradle"))
	type cache struct {
		dir  string
		tool string // with this program installed, a missing folder is made
	}
	list := []cache{
		{env("XDG_CACHE_HOME", in(".cache")), "sh"},
		{env("GOCACHE", ""), "go"},
		{env("GOMODCACHE", ""), "go"},
		{filepath.Join(gopath, "pkg"), "go"},
		{env("npm_config_cache", in(".npm")), "npm"},
		{in(".local", "share", "pnpm", "store"), "pnpm"},
		{in(".yarn", "berry"), "yarn"},
		{in(".bun", "install", "cache"), "bun"},
		{env("DENO_DIR", ""), "deno"},
		{env("PIP_CACHE_DIR", ""), "pip3"},
		{env("UV_CACHE_DIR", ""), "uv"},
		{filepath.Join(cargo, "registry"), "cargo"},
		{filepath.Join(cargo, "git"), "cargo"},
		{filepath.Join(cargo, ".package-cache"), ""}, // files cargo locks
		{filepath.Join(cargo, ".package-cache-mutate"), ""},
		{filepath.Join(cargo, ".global-cache"), ""},
		{in(".m2", "repository"), "mvn"},
		{filepath.Join(gradle, "caches"), "gradle"},
		{filepath.Join(gradle, "wrapper"), "gradle"},
		{filepath.Join(gradle, "native"), "gradle"},
		{filepath.Join(gradle, "daemon"), "gradle"},
		{in(".nuget", "packages"), "dotnet"},
		{in(".local", "share", "NuGet"), "dotnet"},
		{in(".ccache"), ""},
		{in(".composer", "cache"), ""},
		{in(".bundle", "cache"), ""},
		{in(".pub-cache"), ""},
	}
	if runtime.GOOS == "darwin" {
		// The C folder beside the user's temporary one is the compiler's cache.
		list = append(list, cache{in("Library", "Caches"), "sh"}, cache{filepath.Join(filepath.Dir(filepath.Clean(os.TempDir())), "C"), ""})
	}
	out := make([]string, 0, len(list))
	for _, c := range list {
		if c.dir == "" {
			continue
		}
		if _, err := os.Stat(c.dir); err != nil && c.tool != "" {
			// Only a folder that is there is opened: in place of a missing
			// one a command could put a link to anywhere.
			if _, err := exec.LookPath(c.tool); err == nil {
				os.MkdirAll(c.dir, 0o700)
			}
		}
		out = append(out, c.dir)
	}
	return out
}
