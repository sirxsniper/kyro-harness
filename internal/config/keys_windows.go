package config

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// sharingError reports a file another program holds open: Windows refuses
// to remove or replace it until it is closed.
func sharingError(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// Windows keeps the keys in its Credential Manager: generic credentials
// named kyro-harness:<name> (Kyro Desktop's: "Kyro Desktop/<name>"), kept
// on this computer for this user. Only the app's own folder uses it (the
// user's ~/.kyro, or %APPDATA%\Kyro Desktop): another folder (KYRO_HOME,
// KYRO_DESKTOP_HOME) keeps its keys in its own keys.json, so a throwaway
// one never touches the real keys.

const winStoreName = "Windows Credential Manager"

var (
	advapi32          = windows.NewLazySystemDLL("advapi32.dll")
	procCredWrite     = advapi32.NewProc("CredWriteW")
	procCredRead      = advapi32.NewProc("CredReadW")
	procCredDelete    = advapi32.NewProc("CredDeleteW")
	procCredEnumerate = advapi32.NewProc("CredEnumerateW")
	procCredFree      = advapi32.NewProc("CredFree")

	// credPrefix comes before a key's name in the store; the tests have
	// their own.
	credPrefix = keyService + ":"
	// userProfile is the signed-in user's own folder, whatever the
	// environment says; the tests name another.
	userProfile = func() string {
		dir, err := windows.GetCurrentProcessToken().GetUserProfileDirectory()
		if err != nil {
			return ""
		}
		return dir
	}
)

const (
	credGeneric      = 1    // CRED_TYPE_GENERIC
	credLocalMachine = 2    // CRED_PERSIST_LOCAL_MACHINE
	credMaxValue     = 2560 // CRED_MAX_CREDENTIAL_BLOB_SIZE, in bytes
)

// credential is Windows' CREDENTIALW.
type credential struct {
	Flags          uint32
	Type           uint32
	TargetName     *uint16
	Comment        *uint16
	LastWritten    windows.Filetime
	BlobSize       uint32
	Blob           *byte
	Persist        uint32
	AttributeCount uint32
	Attributes     uintptr
	TargetAlias    *uint16
	UserName       *uint16
}

// pfx is the prefix of this app's keys in the store: Kyro Code's
// kyro-harness: (credPrefix), Kyro Desktop's "Kyro Desktop/".
func pfx() string {
	if p := product.Get().CredPrefix; p != "" {
		return p
	}
	return credPrefix
}

// appData is the signed-in user's own roaming AppData folder, whatever the
// environment says; the tests name another.
var appData = func() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
	if err != nil {
		return ""
	}
	return p
}

// credHome reports whether Kyro's folder is the one whose keys live in the
// store: .kyro in the signed-in user's own folder (Kyro Code), or the
// app's own folder in the user's AppData (Kyro Desktop).
func credHome() bool {
	if id := product.Get(); id.HomeDefault != nil {
		a := appData()
		return a != "" && strings.EqualFold(filepath.Clean(Dir()), filepath.Join(a, id.Name))
	}
	p := userProfile()
	return p != "" && strings.EqualFold(filepath.Clean(Dir()), filepath.Join(p, ".kyro"))
}

// inProfile reports whether path is inside the signed-in user's own folder,
// whose permissions keep other accounts out.
func inProfile(path string) bool {
	p := userProfile()
	if p == "" || path == "" {
		return false
	}
	p, path = strings.ToLower(filepath.Clean(p)), strings.ToLower(filepath.Clean(path))
	return strings.HasPrefix(path, strings.TrimSuffix(p, `\`)+`\`)
}

// credUsable reports whether the store holds this folder's keys and answers.
// In a session signed in with an SSH key, Windows has no credentials to
// give: it then refuses every call.
func credUsable() bool {
	if !credHome() {
		return false
	}
	_, _, err := credRead(" ")
	return err == nil || errors.Is(err, windows.ERROR_NOT_FOUND)
}

// credShut reports a store that holds this folder's keys and does not
// answer.
func credShut() bool { return credHome() && !credUsable() }

// credRead reads the entry of a key: the name as it was stored (Windows
// finds it in any letter case) and the value.
func credRead(name string) (stored, value string, err error) {
	return credReadIn(pfx(), name)
}

// credReadIn is credRead for the keys under another prefix (Kyro Code's,
// read by Kyro Desktop's import).
func credReadIn(prefix, name string) (stored, value string, err error) {
	target, err := windows.UTF16PtrFromString(prefix + name)
	if err != nil {
		return "", "", err
	}
	var c *credential
	if r, _, e := procCredRead.Call(uintptr(unsafe.Pointer(target)), credGeneric, 0, uintptr(unsafe.Pointer(&c))); r == 0 {
		return "", "", e
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(c)))
	stored = strings.TrimPrefix(windows.UTF16PtrToString(c.TargetName), prefix)
	if c.BlobSize > 0 && c.Blob != nil {
		value = string(unsafe.Slice(c.Blob, c.BlobSize))
	}
	return stored, value, nil
}

// credGet is the key stored under exactly this name, "" for none.
func credGet(name string) string {
	if !credHome() {
		return ""
	}
	if stored, value, err := credRead(name); err == nil && stored == name {
		return value
	}
	return ""
}

// credSet stores a key and reads it back to be sure. It refuses a key the
// store cannot hold, and a name that differs from a stored one only in
// letter case, which would write over that one.
func credSet(name, value string) error {
	if !credHome() {
		return errors.New("this folder keeps its keys in a file")
	}
	if value == "" || len(value) > credMaxValue || !utf8.ValidString(value) {
		return errors.New("the store cannot hold this key")
	}
	if stored, _, err := credRead(name); err == nil && stored != name {
		return errors.New("the store has a key of the same name in other letter case")
	}
	target, err := windows.UTF16PtrFromString(pfx() + name)
	if err != nil {
		return err
	}
	user, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	blob := []byte(value)
	c := credential{Type: credGeneric, TargetName: target, UserName: user, Persist: credLocalMachine,
		BlobSize: uint32(len(blob)), Blob: &blob[0]}
	if r, _, e := procCredWrite.Call(uintptr(unsafe.Pointer(&c)), 0); r == 0 {
		return e
	}
	if credGet(name) != value {
		credDelete(name)
		return errors.New("the store did not keep the key")
	}
	return nil
}

// credDelete removes the key stored under exactly this name; one that is
// not there is no error.
func credDelete(name string) error {
	if !credHome() {
		return nil
	}
	stored, _, err := credRead(name)
	if errors.Is(err, windows.ERROR_NOT_FOUND) || err == nil && stored != name {
		return nil
	}
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(pfx() + name)
	if err != nil {
		return err
	}
	if r, _, e := procCredDelete.Call(uintptr(unsafe.Pointer(target)), credGeneric, 0); r == 0 && !errors.Is(e, windows.ERROR_NOT_FOUND) {
		return e
	}
	return nil
}

// credNames are the names of the keys in the store.
func credNames() ([]string, error) {
	if !credHome() {
		return nil, nil
	}
	filter, err := windows.UTF16PtrFromString(pfx() + "*")
	if err != nil {
		return nil, err
	}
	var n uint32
	var list **credential
	if r, _, e := procCredEnumerate.Call(uintptr(unsafe.Pointer(filter)), 0, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&list))); r == 0 {
		if errors.Is(e, windows.ERROR_NOT_FOUND) {
			return nil, nil
		}
		return nil, e
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(list)))
	var out []string
	for _, c := range unsafe.Slice(list, n) {
		if name, ok := strings.CutPrefix(windows.UTF16PtrToString(c.TargetName), pfx()); ok && c.Type == credGeneric {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// credCodeGet is Kyro Code's key of that name in the store, whichever app
// runs (Kyro Desktop's import reads it).
func credCodeGet(name string) string {
	if stored, value, err := credReadIn(credPrefix, name); err == nil && stored == name {
		return value
	}
	return ""
}
