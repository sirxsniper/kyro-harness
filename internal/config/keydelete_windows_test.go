package config

import (
	"testing"

	"golang.org/x/sys/windows"
)

// On Windows another program may hold keys.json open without letting it be
// deleted (an editor, a backup or a virus scanner): the key still goes.
func TestDeleteKeyWithTheFileOpen(t *testing.T) {
	keysIn(t, "kyro", "exa")
	hold := func() windows.Handle {
		p, _ := windows.UTF16PtrFromString(keysFile())
		h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := hold()
	if err := DeleteKey("kyro"); err != nil {
		t.Fatalf("one of two keys: %v", err)
	}
	windows.CloseHandle(h)
	if KeyStored("kyro") || !KeyStored("exa") {
		t.Fatalf("after: %q", FileKeyNames())
	}
	h = hold()
	defer windows.CloseHandle(h)
	if err := DeleteKey("exa"); err != nil {
		t.Fatalf("the last key: %v", err)
	}
	if KeyStored("exa") || len(FileKeyNames()) != 0 {
		t.Fatalf("after the last: %q", FileKeyNames())
	}
}
