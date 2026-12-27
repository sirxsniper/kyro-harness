package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]struct {
		nums [4]uint16
		file string
		pre  bool
	}{
		"v0.1.81":       {[4]uint16{0, 1, 81, 0}, "0.1.81", false},
		"0.1.81":        {[4]uint16{0, 1, 81, 0}, "0.1.81", false},
		"v1.2.3.4":      {[4]uint16{1, 2, 3, 4}, "1.2.3.4", false},
		"v0.1.81-rc.1":  {[4]uint16{0, 1, 81, 0}, "0.1.81", true},
		"0.1.0-dev":     {[4]uint16{0, 1, 0, 0}, "0.1.0", true},
		"v2.0.0+build7": {[4]uint16{2, 0, 0, 0}, "2.0.0", false},
		"v65535.0.1":    {[4]uint16{65535, 0, 1, 0}, "65535.0.1", false},
	} {
		v, err := parseVersion(in)
		if err != nil || v.nums != want.nums || v.file != want.file || v.pre != want.pre || v.given != in {
			t.Errorf("%s: %+v, %v", in, v, err)
		}
	}
	for _, in := range []string{"", "dev", "v0.1", "v0.1.81.2.3", "x0.1.81", "v0.1.81 ", "v65536.0.0", "v0.1.81-"} {
		if v, err := parseVersion(in); err == nil {
			t.Errorf("%q passed: %+v", in, v)
		}
	}
}

// The resource carries the product's name and the version as given, and
// the numbers in its fixed part; a pre-release says so.
func TestVersionResource(t *testing.T) {
	for _, tc := range []struct {
		v    string
		ms   uint32
		ls   uint32
		file string
		pre  bool
	}{
		{"v0.1.81", 0x00000001, 0x00510000, "0.1.81", false},
		{"v1.2.3-rc.1", 0x00010002, 0x00030000, "1.2.3", true},
	} {
		v, _ := parseVersion(tc.v)
		res, err := versionResource(v)
		if err != nil {
			t.Fatal(err)
		}
		got := readVersion(t, res)
		want := map[string]string{
			"ProductName": "Kyro Code", "ProductVersion": tc.v, "FileVersion": tc.file, "FileDescription": "Kyro Code",
			"CompanyName": "Daniel Cojocaru", "LegalCopyright": "© 2026 Daniel Cojocaru", "OriginalFilename": "kyro.exe",
			"InternalName": "kyro", "Comments": "The terminal coding agent for any model",
		}
		if fmt.Sprint(got.texts) != fmt.Sprint(want) {
			t.Fatalf("%s: texts %v", tc.v, got.texts)
		}
		if got.fileMS != tc.ms || got.fileLS != tc.ls || got.productMS != tc.ms || got.productLS != tc.ls {
			t.Fatalf("%s: fixed %+v", tc.v, got)
		}
		if got.pre != tc.pre || got.translation != [2]uint16{0x0409, 0x04B0} {
			t.Fatalf("%s: pre-release %v, translation %04x", tc.v, got.pre, got.translation)
		}
	}
}

// The .syso is a COFF object go build takes: one .rsrc section whose data
// entry points at the resource through one relocation, the right one for
// each processor, against the section's own symbol.
func TestObject(t *testing.T) {
	v, _ := parseVersion("v0.1.81")
	res, _ := versionResource(v)
	for arch, want := range map[string][2]uint16{
		"amd64": {pe.IMAGE_FILE_MACHINE_AMD64, 3},
		"arm64": {pe.IMAGE_FILE_MACHINE_ARM64, 2},
		"386":   {pe.IMAGE_FILE_MACHINE_I386, 7},
	} {
		obj, err := object(res, arch)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := object(res, arch)
		if !bytes.Equal(obj, again) {
			t.Fatalf("%s: the same version made other bytes", arch)
		}
		f, err := pe.NewFile(bytes.NewReader(obj))
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		s := f.Section(".rsrc")
		if f.Machine != want[0] || len(f.Sections) != 1 || s == nil || len(f.Symbols) != 1 {
			t.Fatalf("%s: machine %#x, %d sections, %d symbols", arch, f.Machine, len(f.Sections), len(f.Symbols))
		}
		if sym := f.COFFSymbols[0]; sym.SectionNumber != 1 || sym.StorageClass != 3 || sym.Type != 0 || string(bytes.TrimRight(sym.Name[:], "\x00")) != ".rsrc" {
			t.Fatalf("%s: symbol %+v", arch, sym)
		}
		if len(s.Relocs) != 1 || s.Relocs[0].VirtualAddress != dataEntryAt || s.Relocs[0].Type != want[1] || s.Relocs[0].SymbolTableIndex != 0 {
			t.Fatalf("%s: relocations %+v", arch, s.Relocs)
		}
		if s.Characteristics != pe.IMAGE_SCN_CNT_INITIALIZED_DATA|pe.IMAGE_SCN_MEM_READ {
			t.Fatalf("%s: characteristics %#x", arch, s.Characteristics)
		}
		data, _ := s.Data()
		// Before linking, the data entry holds the resource's offset in the
		// section; the relocation adds the section's address.
		if got := resourceIn(t, data, 0); !bytes.Equal(got, res) {
			t.Fatalf("%s: the resource in the section differs", arch)
		}
	}
	if _, err := object(res, "riscv64"); err == nil {
		t.Fatal("an unknown processor passed")
	}
}

// write names each file for its processor, so go build takes it only there.
func TestWriteNamesFilesByProcessor(t *testing.T) {
	dir := t.TempDir()
	paths, err := write("v0.1.81", dir, []string{"amd64", " arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || filepath.Base(paths[0]) != "zz_kyro_code_windows_amd64.syso" || filepath.Base(paths[1]) != "zz_kyro_code_windows_arm64.syso" {
		t.Fatalf("paths %v", paths)
	}
	if _, err := write("dev", dir, []string{"amd64"}); err == nil {
		t.Fatal("dev passed")
	}
}

// Linked by go build into a Windows program, for both processors Kyro Code
// is released for, the resource is where Windows looks: the data entry now
// holds the resource's address in the program. On Windows, Windows itself
// reads it back.
func TestLinkedIntoAWindowsProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two programs")
	}
	// go test puts its own Go first on the PATH.
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command to build with")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module winrestest\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	if _, err := write("v0.1.81", dir, []string{"amd64", "arm64"}); err != nil {
		t.Fatal(err)
	}
	v, _ := parseVersion("v0.1.81")
	res, _ := versionResource(v)
	for _, arch := range []string{"amd64", "arm64"} {
		exe := filepath.Join(dir, "kyro-"+arch+".exe")
		cmd := exec.Command(goTool, "build", "-trimpath", "-ldflags=-s -w", "-o", exe, ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", arch, err, out)
		}
		f, err := pe.Open(exe)
		if err != nil {
			t.Fatal(err)
		}
		s := f.Section(".rsrc")
		if s == nil {
			f.Close()
			t.Fatalf("%s: no .rsrc section", arch)
		}
		data, _ := s.Data()
		f.Close()
		if got := resourceIn(t, data, s.VirtualAddress); !bytes.Equal(got, res) {
			t.Fatalf("%s: the program's version resource differs from the one made", arch)
		}
		if sys := systemVersionInfo(t, exe); sys != nil {
			want := map[string]string{"ProductName": "Kyro Code", "ProductVersion": "v0.1.81", "FileVersion": "0.1.81", "fixed": "0.1.81.0"}
			for k, w := range want {
				if sys[k] != w {
					t.Errorf("%s: Windows reads %s %q, want %q", arch, k, sys[k], w)
				}
			}
		}
	}
}

// resourceIn follows a .rsrc section's directories to its version resource
// and returns it; base is the section's address, which the data entry's
// address is counted from (0 before linking).
func resourceIn(t *testing.T, sec []byte, base uint32) []byte {
	t.Helper()
	le := binary.LittleEndian
	find := func(at uint32, id uint32) uint32 {
		if int(at)+16 > len(sec) {
			t.Fatalf("directory at %d is outside the section", at)
		}
		n := uint32(le.Uint16(sec[at+12:])) + uint32(le.Uint16(sec[at+14:]))
		for i := range n {
			e := at + 16 + 8*i
			if id == 0 || le.Uint32(sec[e:]) == id {
				return le.Uint32(sec[e+4:])
			}
		}
		t.Fatalf("no entry %d in the directory at %d", id, at)
		return 0
	}
	name := find(0, rtVersion)
	if name&subdir == 0 {
		t.Fatal("the version entry leads to no directory")
	}
	lang := find(name&^subdir, 1)
	if lang&subdir == 0 {
		t.Fatal("the name entry leads to no directory")
	}
	entry := find(lang&^subdir, 0)
	if entry&subdir != 0 || int(entry)+16 > len(sec) {
		t.Fatalf("bad data entry %#x", entry)
	}
	addr, size := le.Uint32(sec[entry:]), le.Uint32(sec[entry+4:])
	if addr < base || int(addr-base)+int(size) > len(sec) {
		t.Fatalf("the resource at %#x (%d bytes) is outside the section at %#x", addr, size, base)
	}
	return sec[addr-base : addr-base+size]
}

// readInfo is what a version resource says.
type readInfo struct {
	texts                                map[string]string
	fileMS, fileLS, productMS, productLS uint32
	pre                                  bool
	translation                          [2]uint16
}

// readVersion reads a VS_VERSIONINFO the way Windows does, checking each
// entry's lengths and alignment on the way.
func readVersion(t *testing.T, res []byte) readInfo {
	t.Helper()
	key, text, value, children := readBlock(t, res, 0)
	if key != "VS_VERSION_INFO" || text || len(value) != 52 {
		t.Fatalf("root: %q text=%v value %d bytes", key, text, len(value))
	}
	le := binary.LittleEndian
	if le.Uint32(value[0:]) != 0xFEEF04BD {
		t.Fatalf("signature %#x", le.Uint32(value[0:]))
	}
	v := readInfo{
		texts:  map[string]string{},
		fileMS: le.Uint32(value[8:]), fileLS: le.Uint32(value[12:]),
		productMS: le.Uint32(value[16:]), productLS: le.Uint32(value[20:]),
		pre: le.Uint32(value[28:])&0x2 != 0,
	}
	for _, c := range children {
		key, _, _, kids := readBlock(t, res, c)
		switch key {
		case "StringFileInfo":
			for _, table := range kids {
				if k, _, _, strs := readBlock(t, res, table); k == "040904B0" {
					for _, s := range strs {
						k, text, val, _ := readBlock(t, res, s)
						if !text {
							t.Fatalf("%s is not text", k)
						}
						v.texts[k] = utf16String(val)
					}
				}
			}
		case "VarFileInfo":
			for _, c := range kids {
				if k, _, val, _ := readBlock(t, res, c); k == "Translation" && len(val) == 4 {
					v.translation = [2]uint16{le.Uint16(val), le.Uint16(val[2:])}
				}
			}
		}
	}
	return v
}

// readBlock reads the entry at off in res: its key, whether it is text, its
// value and where the entries under it start.
func readBlock(t *testing.T, res []byte, off int) (key string, text bool, value []byte, children []int) {
	t.Helper()
	le := binary.LittleEndian
	if off%4 != 0 || off+6 > len(res) {
		t.Fatalf("entry at %d: not aligned or outside", off)
	}
	length, valueLen, kind := int(le.Uint16(res[off:])), int(le.Uint16(res[off+2:])), le.Uint16(res[off+4:])
	end := off + length
	if end > len(res) || length < 6 {
		t.Fatalf("entry at %d: length %d", off, length)
	}
	p := off + 6
	var k []uint16
	for ; ; p += 2 {
		c := le.Uint16(res[p:])
		if c == 0 {
			p += 2
			break
		}
		k = append(k, c)
	}
	key, text = string(utf16.Decode(k)), kind == 1
	p = (p + 3) &^ 3
	size := valueLen
	if text {
		size *= 2
	}
	if p+size > end {
		t.Fatalf("%s: value of %d bytes past its end", key, size)
	}
	value = res[p : p+size]
	for p = (p + size + 3) &^ 3; p < end; {
		children = append(children, p)
		n := int(le.Uint16(res[p:]))
		if n < 6 || p+n > end {
			t.Fatalf("%s: an entry at %d runs past it", key, p)
		}
		p = (p + n + 3) &^ 3
	}
	return key, text, value, children
}

func utf16String(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, binary.LittleEndian.Uint16(b[i:]))
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00")
}
