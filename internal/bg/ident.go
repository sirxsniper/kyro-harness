package bg

import (
	"debug/buildinfo"
	"runtime/debug"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Kyro Code's own Go build: the main package every release and every build
// of cmd/kyro carries in its build info. Release builds keep it:
// -trimpath and -ldflags "-s -w" strip symbols and debug data, not the
// build info. A -trimpath build records no -ldflags, so its version is the
// module's when the build stamped one, else not known.
const (
	MainPackage = "github.com/sirxsniper/kyro-harness/cmd/kyro"
	Module      = "github.com/sirxsniper/kyro-harness"
	versionVar  = Module + "/internal/version.Version="
)

// Identify reports whether the program file at path is Kyro Code, and its
// version when the build gives one. The file is read, never run: running
// an unknown kyro.exe to ask could start the engine. A C or C++ program
// (the Kyro engine's kyro.exe), a script, an empty file, any other Go
// program, another main package of this module and go test's binary of
// cmd/kyro (whose path is cmd/kyro.test) are none of them Kyro Code.
func Identify(path string) (version string, ok bool) {
	bi, err := buildinfo.ReadFile(path)
	if err != nil || bi.Path != MainPackage || bi.Main.Path != Module {
		return "", false
	}
	// cmd/kyro built with the desktop tag is Kyro Desktop's session core:
	// Kyro Desktop's, never Kyro Code's (kyro --kill leaves it alone), and
	// the other way round.
	if desktopBuild(bi.Settings) != !product.Terminal() {
		return "", false
	}
	for _, s := range bi.Settings {
		if s.Key != "-ldflags" {
			continue
		}
		if i := strings.Index(s.Value, versionVar); i >= 0 {
			v := s.Value[i+len(versionVar):]
			if j := strings.IndexAny(v, " '\""); j >= 0 {
				v = v[:j]
			}
			return v, true
		}
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v, true
	}
	return "", true
}

// desktopBuild reports a build made with the desktop tag.
func desktopBuild(settings []debug.BuildSetting) bool {
	for _, s := range settings {
		if s.Key != "-tags" {
			continue
		}
		for _, t := range strings.Split(s.Value, ",") {
			if strings.TrimSpace(t) == "desktop" {
				return true
			}
		}
	}
	return false
}
