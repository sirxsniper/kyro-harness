package main

import (
	"fmt"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemVersionInfo is what Windows itself reads of the program's version
// (GetFileVersionInfo): the texts, and the fixed file version as "fixed".
func systemVersionInfo(t *testing.T, path string) map[string]string {
	t.Helper()
	n, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil {
		t.Fatalf("Windows finds no version in %s: %v", path, err)
	}
	buf := make([]byte, n)
	if err := windows.GetFileVersionInfo(path, 0, n, unsafe.Pointer(&buf[0])); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, k := range []string{"ProductName", "ProductVersion", "FileVersion", "FileDescription", "CompanyName", "LegalCopyright", "OriginalFilename"} {
		var p unsafe.Pointer
		var l uint32
		if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\StringFileInfo\040904B0\`+k, unsafe.Pointer(&p), &l) == nil && l > 0 {
			out[k] = windows.UTF16PtrToString((*uint16)(p))
		}
	}
	var p unsafe.Pointer
	var l uint32
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&p), &l) == nil && l >= uint32(unsafe.Sizeof(windows.VS_FIXEDFILEINFO{})) {
		f := (*windows.VS_FIXEDFILEINFO)(p)
		out["fixed"] = fmt.Sprintf("%d.%d.%d.%d", f.FileVersionMS>>16, f.FileVersionMS&0xFFFF, f.FileVersionLS>>16, f.FileVersionLS&0xFFFF)
	}
	return out
}
