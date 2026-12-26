// Command winres writes the Windows version resource of Kyro Code's release
// builds: one .syso file for each Windows processor, which go build links
// into kyro.exe while it lies in cmd/kyro. Windows shows it in the file's
// Properties, Details (product name, version, copyright), and code signing
// checks its product name and version.
//
//	go run ./internal/winres -version v0.1.81 -out cmd/kyro
//
// It is plain Go and needs nothing from Windows, so scripts/release.sh
// makes the files on any system before it builds. They are named
// zz_kyro_code_windows_<arch>.syso; the release removes them after its
// builds, since a .syso left in cmd/kyro goes into every Windows build of it
// (.gitignore keeps them out of git).
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/sirxsniper/kyro-harness/internal/version"
)

func main() {
	v := flag.String("version", version.Version, "the version to stamp, as the release tag names it (v0.1.81)")
	out := flag.String("out", "cmd/kyro", "the folder the .syso files go in")
	arches := flag.String("arch", "amd64,arm64", "the Windows processors to make them for, comma separated (amd64, arm64, 386)")
	flag.Parse()
	names, err := write(*v, *out, strings.Split(*arches, ","))
	if err != nil {
		fmt.Fprintln(os.Stderr, "winres:", err)
		os.Exit(1)
	}
	for _, n := range names {
		fmt.Println(n)
	}
}

// fileName is the .syso for arch, named so go build takes it only for that
// processor's Windows builds.
func fileName(arch string) string { return "zz_kyro_code_windows_" + arch + ".syso" }

// write makes the resource for version v and writes a .syso into dir for
// each processor, returning the files' paths.
func write(v, dir string, arches []string) ([]string, error) {
	ver, err := parseVersion(v)
	if err != nil {
		return nil, err
	}
	res, err := versionResource(ver)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, a := range arches {
		obj, err := object(res, strings.TrimSpace(a))
		if err != nil {
			return nil, err
		}
		p := filepath.Join(dir, fileName(strings.TrimSpace(a)))
		if err := os.WriteFile(p, obj, 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// ver is a version as Windows keeps it.
type ver struct {
	given string    // as given, the product version: v0.1.81
	nums  [4]uint16 // the fixed file and product version: 0.1.81.0
	file  string    // the file version's text: 0.1.81
	pre   bool      // a pre-release or a build from the source (-rc.1, -dev)
}

var versionRe = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:\.([0-9]+))?(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

// parseVersion reads a version such as v0.1.81, 0.1.81, v0.1.81-rc.1 or
// 0.1.0-dev. Windows keeps four numbers of at most 65535.
func parseVersion(v string) (ver, error) {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return ver{}, fmt.Errorf("%q is not a version such as v0.1.81", v)
	}
	out := ver{given: v, pre: m[5] != ""}
	for i := range 4 {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.ParseUint(m[i+1], 10, 16)
		if err != nil {
			return ver{}, fmt.Errorf("%q: %s is more than Windows keeps in a version (65535)", v, m[i+1])
		}
		out.nums[i] = uint16(n)
	}
	out.file = fmt.Sprintf("%d.%d.%d", out.nums[0], out.nums[1], out.nums[2])
	if m[4] != "" {
		out.file += "." + strconv.Itoa(int(out.nums[3]))
	}
	return out, nil
}

// texts are what the resource says of Kyro Code, in the order Windows'
// own tools write them.
func texts(v ver) [][2]string {
	return [][2]string{
		{"Comments", "The terminal coding agent for any model"},
		{"CompanyName", "Daniel Cojocaru"},
		{"FileDescription", "Kyro Code"},
		{"FileVersion", v.file},
		{"InternalName", "kyro"},
		{"LegalCopyright", "© 2026 Daniel Cojocaru"},
		{"OriginalFilename", "kyro.exe"},
		{"ProductName", "Kyro Code"},
		{"ProductVersion", v.given},
	}
}

// The resource's language and code page: English (United States), Unicode.
const (
	langEnUS    = 0x0409
	codePageUTF = 0x04B0
)

// versionResource is the VS_VERSIONINFO resource for v: the fixed part
// (VS_FIXEDFILEINFO) with the numbers, then the texts in a StringFileInfo
// and the language in a VarFileInfo.
func versionResource(v ver) ([]byte, error) {
	const (
		signature      = 0xFEEF04BD
		structVersion  = 0x00010000
		flagsMask      = 0x3F
		flagPrerelease = 0x2
		osNTWindows32  = 0x00040004
		typeApp        = 0x1
	)
	ms := uint32(v.nums[0])<<16 | uint32(v.nums[1])
	ls := uint32(v.nums[2])<<16 | uint32(v.nums[3])
	var flags uint32
	if v.pre {
		flags = flagPrerelease
	}
	fixed := new(bytes.Buffer)
	binary.Write(fixed, binary.LittleEndian, [13]uint32{
		signature, structVersion,
		ms, ls, // file version
		ms, ls, // product version
		flagsMask, flags, osNTWindows32, typeApp, 0,
		0, 0, // no date
	})
	var strs []block
	for _, t := range texts(v) {
		strs = append(strs, textBlock(t[0], t[1]))
	}
	lang := new(bytes.Buffer)
	binary.Write(lang, binary.LittleEndian, [2]uint16{langEnUS, codePageUTF})
	root := block{key: "VS_VERSION_INFO", value: fixed.Bytes(), children: []block{
		{key: "StringFileInfo", text: true, children: []block{
			{key: fmt.Sprintf("%04X%04X", langEnUS, codePageUTF), text: true, children: strs},
		}},
		{key: "VarFileInfo", text: true, children: []block{
			{key: "Translation", value: lang.Bytes()},
		}},
	}}
	return root.encode()
}

// block is one entry of a version resource: a key, a value and the entries
// under it.
type block struct {
	key      string
	text     bool   // the value is text
	value    []byte // UTF-16 with its closing 0 for text
	children []block
}

func textBlock(key, value string) block {
	return block{key: key, text: true, value: utf16z(value)}
}

// encode writes the entry as Windows reads it: its length, the value's
// length (in characters for text), its type, the key, then the value and
// each entry under it, each starting on a 4-byte boundary. The length
// counts the padding between them, not after the last.
func (b block) encode() ([]byte, error) {
	out := make([]byte, 6, 256)
	out = append(out, utf16z(b.key)...)
	out = pad4(out)
	out = append(out, b.value...)
	for _, c := range b.children {
		e, err := c.encode()
		if err != nil {
			return nil, err
		}
		out = append(pad4(out), e...)
	}
	if len(out) > 0xFFFF {
		return nil, fmt.Errorf("the version resource's %s is %d bytes, more than Windows reads", b.key, len(out))
	}
	valueLen, kind := len(b.value), uint16(0)
	if b.text {
		valueLen, kind = len(b.value)/2, 1
	}
	binary.LittleEndian.PutUint16(out[0:], uint16(len(out)))
	binary.LittleEndian.PutUint16(out[2:], uint16(valueLen))
	binary.LittleEndian.PutUint16(out[4:], kind)
	return out, nil
}

func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2*len(u)+2)
	for _, c := range u {
		out = binary.LittleEndian.AppendUint16(out, c)
	}
	return append(out, 0, 0)
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// machines are the processors a .syso is made for, with the relocation
// that turns an offset in the section into an address in the program.
var machines = map[string]struct {
	machine uint16
	reloc   uint16
}{
	"amd64": {pe.IMAGE_FILE_MACHINE_AMD64, 0x0003}, // IMAGE_REL_AMD64_ADDR32NB
	"arm64": {pe.IMAGE_FILE_MACHINE_ARM64, 0x0002}, // IMAGE_REL_ARM64_ADDR32NB
	"386":   {pe.IMAGE_FILE_MACHINE_I386, 0x0007},  // IMAGE_REL_I386_DIR32NB
}

// The section's layout: three directory levels (type, name, language) of
// one entry each, the data entry, then the resource.
const (
	rtVersion   = 16
	dirSize     = 16 + 8 // a directory with one entry
	dataEntryAt = 3 * dirSize
	resourceAt  = dataEntryAt + 16
	subdir      = 1 << 31 // an entry that leads to another directory
)

// object is a COFF object file (.syso) for arch holding res as the program's
// version resource (RT_VERSION 1, English) in a .rsrc section, the form go
// build links into a Windows program. It has no date, so the same version
// always makes the same bytes.
func object(res []byte, arch string) ([]byte, error) {
	m, ok := machines[arch]
	if !ok {
		return nil, fmt.Errorf("no Windows resource for the processor %q (amd64, arm64 or 386)", arch)
	}
	if len(res) == 0 {
		return nil, errors.New("no resource")
	}
	le := binary.LittleEndian
	sec := new(bytes.Buffer)
	dir := func(id, to uint32) {
		binary.Write(sec, le, struct {
			Characteristics, TimeDateStamp uint32
			Major, Minor, Named, IDs       uint16
			ID, To                         uint32
		}{IDs: 1, ID: id, To: to})
	}
	dir(rtVersion, subdir|dirSize)
	dir(1, subdir|2*dirSize)
	dir(langEnUS, dataEntryAt)
	// The data entry: where the resource is (an offset in the section, made
	// an address by the relocation), its size, and no code page.
	binary.Write(sec, le, [4]uint32{resourceAt, uint32(len(res)), 0, 0})
	sec.Write(res)
	raw := pad4(sec.Bytes())

	const headers = 20 + 40 // the file header and one section header
	relocsAt := headers + len(raw)
	symbolsAt := relocsAt + 10 // one relocation
	f := new(bytes.Buffer)
	binary.Write(f, le, pe.FileHeader{
		Machine:              m.machine,
		NumberOfSections:     1,
		PointerToSymbolTable: uint32(symbolsAt),
		NumberOfSymbols:      1,
	})
	binary.Write(f, le, pe.SectionHeader32{
		Name:                 [8]uint8{'.', 'r', 's', 'r', 'c'},
		SizeOfRawData:        uint32(len(raw)),
		PointerToRawData:     headers,
		PointerToRelocations: uint32(relocsAt),
		NumberOfRelocations:  1,
		Characteristics:      pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ,
	})
	f.Write(raw)
	binary.Write(f, le, pe.Reloc{VirtualAddress: dataEntryAt, SymbolTableIndex: 0, Type: m.reloc})
	// The one symbol, the section itself, which the relocation is against.
	binary.Write(f, le, pe.COFFSymbol{
		Name:          [8]uint8{'.', 'r', 's', 'r', 'c'},
		SectionNumber: 1,
		StorageClass:  3, // IMAGE_SYM_CLASS_STATIC
	})
	binary.Write(f, le, uint32(4)) // an empty string table
	return f.Bytes(), nil
}
