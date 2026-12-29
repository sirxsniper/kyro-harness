package bg

import (
	"bytes"
	"debug/buildinfo"
	"debug/pe"
	"encoding/binary"
	"runtime/debug"
	"strings"
	"unicode/utf16"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Kyro Code's own Go build: the main package every release and every build
// of cmd/kyro carries in its build info. Release builds keep it:
// -trimpath and -ldflags "-s -w" strip symbols and debug data, not the
// build info. A -trimpath build records no -ldflags, so its version is the
// module's when the build stamped one from git; a release build stamps
// none (-buildvcs=false, so the same commit builds the same bytes), and a
// Windows one names its version in its version resource instead; else the
// version is not known.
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
	return resourceVersion(path), true
}

// resourceVersion is the product version a Windows program's version
// resource names (release.sh's and Kyro Desktop's builds carry one), or ""
// for none: the value after the UTF-16 key ProductVersion in the program's
// .rsrc section, past the padding to the next 32-bit boundary.
func resourceVersion(path string) string {
	f, err := pe.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil || s.Size > 8<<20 {
		return ""
	}
	data, err := s.Data()
	if err != nil {
		return ""
	}
	key := make([]byte, 0, 2*len("ProductVersion")+2)
	for _, c := range "ProductVersion\x00" {
		key = binary.LittleEndian.AppendUint16(key, uint16(c))
	}
	i := bytes.Index(data, key)
	if i < 0 {
		return ""
	}
	rest := data[i+len(key):]
	for len(rest) >= 2 && rest[0] == 0 && rest[1] == 0 {
		rest = rest[2:]
	}
	var u []uint16
	for len(rest) >= 2 && len(u) <= 64 {
		c := binary.LittleEndian.Uint16(rest)
		if c == 0 {
			break
		}
		u = append(u, c)
		rest = rest[2:]
	}
	v := string(utf16.Decode(u))
	if len(u) > 64 || strings.TrimFunc(v, versionChar) != "" {
		return ""
	}
	return v
}

// versionChar is a character a version such as v0.1.81 or
// v0.1.82-rc.1+build.5 is written with.
func versionChar(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || strings.ContainsRune(".-+_", r)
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
