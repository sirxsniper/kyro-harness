package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The version is bumped everywhere at once, to the release being made (the
// newest release notes in docs/desktop/releases): the window's development
// version, the programs' file details and manifests (build.ps1 and
// package.ps1 pass the manifests to wails as they are), the frontend's and
// E2E's packages, and the scripts' and the release workflow's defaults.
// Where the notes for 0.1.3 were written and every file still said 0.1.2.
func TestVersionEverywhere(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	notes, _ := filepath.Glob(filepath.Join(root, "docs", "desktop", "releases", "desktop-v*.md"))
	want, newest := "", 0
	for _, n := range notes {
		m := regexp.MustCompile(`^desktop-v(\d+)\.(\d+)\.(\d+)\.md$`).FindStringSubmatch(filepath.Base(n))
		if m == nil {
			continue
		}
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		c, _ := strconv.Atoi(m[3])
		if v := a<<20 | b<<10 | c; v > newest {
			want, newest = m[1]+"."+m[2]+"."+m[3], v
		}
	}
	if want == "" {
		t.Fatal("no release notes")
	}
	if devVersion != want+"-dev" {
		t.Errorf("devVersion %q, the release being made is %s", devVersion, want)
	}
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, p := range []string{"desktop/build/windows/info.json", "desktop/build/windows/core-info.json", "desktop/build/installer/setup-info.json"} {
		var info struct {
			Fixed map[string]string            `json:"fixed"`
			Info  map[string]map[string]string `json:"info"`
		}
		if err := json.Unmarshal([]byte(read(p)), &info); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if info.Fixed["file_version"] != want || info.Fixed["product_version"] != want {
			t.Errorf("%s: %v", p, info.Fixed)
		}
		for lang, kv := range info.Info {
			if kv["FileVersion"] != want || kv["ProductVersion"] != want {
				t.Errorf("%s %s: %s, %s", p, lang, kv["FileVersion"], kv["ProductVersion"])
			}
		}
	}
	for _, p := range []string{"desktop/build/windows/kyro-desktop.exe.manifest", "desktop/build/windows/kyro-desktop-core.exe.manifest", "desktop/build/installer/setup.exe.manifest"} {
		if m := regexp.MustCompile(`assemblyIdentity[^>]*version="([^"]+)"`).FindStringSubmatch(read(p)); m == nil || m[1] != want+".0" {
			t.Errorf("%s: %v", p, m)
		}
	}
	for _, p := range []string{"desktop/frontend/package.json", "desktop/e2e/package.json"} {
		var pkg struct{ Version string }
		json.Unmarshal([]byte(read(p)), &pkg)
		if pkg.Version != want {
			t.Errorf("%s: %s", p, pkg.Version)
		}
	}
	for _, p := range []string{"desktop/scripts/build.ps1", "desktop/scripts/package.ps1"} {
		s := read(p)
		if !strings.Contains(s, `[string]$Version = "`+want+`-dev"`) || !strings.Contains(s, `{ $num = "`+want+`" }`) {
			t.Errorf("%s: its default and fallback are not %s", p, want)
		}
	}
	if s := read(".github/workflows/desktop-release.yml"); !strings.Contains(s, `version="`+want+`-dev"`) || !strings.Contains(s, "else "+want+"-dev)") {
		t.Errorf("desktop-release.yml: its version off a tag is not %s-dev", want)
	}
}
