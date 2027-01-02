package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/flock"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Keys live in the system key store: the macOS Keychain, the Linux Secret
// Service through secret-tool, or Windows Credential Manager. Where there is
// none (Linux without secret-tool), or it refuses a key, they go in keys.json
// in Kyro's folder (readable only by the user where OnlyYou says so). On
// Windows only the app's own folder uses the store (credHome): any other
// folder (KYRO_HOME, KYRO_DESKTOP_HOME, the portable Kyro Desktop's) keeps
// its keys in its keys.json. They are never written to settings files, and
// never passed on a command line.

const keyService = "kyro-harness"

// macSecurity is macOS's Keychain tool by its own path: a program named
// security that the user's PATH puts first (Kyro Desktop takes the login
// shell's) never gets a key.
const macSecurity = "/usr/bin/security"

// keySvc names this app's keys in the macOS Keychain and the Secret
// Service: Kyro Code's kyro-harness, Kyro Desktop's kyro-desktop.
func keySvc() string {
	if s := product.Get().KeyService; s != "" {
		return s
	}
	return keyService
}

// GetKey returns a stored key by name, or the value of env if set.
func GetKey(name, env string) string {
	if env != "" {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	if name == "" {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command(macSecurity, "find-generic-password", "-s", keySvc(), "-a", name, "-w").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err == nil {
			out, err := exec.Command("secret-tool", "lookup", "service", keySvc(), "account", name).Output()
			if err == nil {
				return strings.TrimSpace(string(out))
			}
		}
	case "windows":
		// A key in keys.json is the newer one: it goes there when the store
		// refuses it, and an older Kyro Code writes only there. The file is
		// read again last, for a key that has just gone from the one to the
		// other.
		if v := fileKeys()[name]; v != "" {
			return v
		}
		if v := credGet(name); v != "" {
			return v
		}
	}
	return fileKeys()[name]
}

// KeyStore names where SetKey keeps keys on this system: the system key
// store, or keys.json where there is none, or where the last key went when
// the system store refused it.
func KeyStore() string {
	storeMu.Lock()
	inFile := lastInFile
	storeMu.Unlock()
	switch {
	case inFile:
		return fileStore()
	case runtime.GOOS == "darwin":
		return "the macOS Keychain"
	case runtime.GOOS == "linux" && hasSecretTool():
		return "the system key store"
	case runtime.GOOS == "windows" && credUsable():
		return winStoreName
	}
	return fileStore()
}

// KeyStoreNote says what else there is to know about where the keys are, ""
// for nothing: keys the system store does not hold, or a store that does
// not answer.
func KeyStoreNote() string {
	if credShut() {
		return winStoreName + " does not answer in this session (Windows keeps it shut to one signed in with an SSH key): keys kept there cannot be read or deleted from here, and a new key goes to " + fileStore()
	}
	if names := FileKeyNames(); len(names) > 0 && KeyStore() != fileStore() {
		return "still in " + fileStore() + ": " + strings.Join(names, ", ")
	}
	return ""
}

// KeysInSystemOnly reports keys in Windows Credential Manager that
// keys.json, all that Kyro Code up to v0.1.73 reads, does not have.
func KeysInSystemOnly() bool { return len(StoredKeyNames()) > len(FileKeyNames()) }

func fileStore() string {
	if OnlyYou(keysFile()) != "" {
		return keysFile() + " (readable only by you)"
	}
	return keysFile()
}

// OnlyYou is ", readable only by you" for a file Kyro keeps keys or a
// sign-in in, when that is so, else "". On macOS and Linux Kyro makes it so
// (the file 0600 in a 0700 folder). On Windows Kyro sets no permissions of
// its own: a file takes its folder's, which keep other accounts out in the
// user's own profile folder (~/.kyro, %APPDATA%\Kyro Desktop) and not
// necessarily anywhere else (a KYRO_HOME on another drive, the portable
// Kyro Desktop's folder beside it).
func OnlyYou(path string) string {
	if runtime.GOOS != "windows" || inProfile(path) {
		return ", readable only by you"
	}
	return ""
}

var (
	storeMu    sync.Mutex
	lastInFile bool // the last key SetKey stored went to keys.json
)

func hasSecretTool() bool {
	_, err := exec.LookPath("secret-tool")
	return err == nil
}

var keysMu sync.Mutex

func keysFile() string { return filepath.Join(Dir(), "keys.json") }

// lockKeys keeps other changes to the keys out until the returned function
// is called: this process's, and those of other Kyros, through a lock on
// keys.lock. It reports false when it goes on without that lock: there is no
// folder yet, or another Kyro has held it for 3 s.
func lockKeys() (unlock func(), alone bool) {
	keysMu.Lock()
	f, err := os.OpenFile(filepath.Join(Dir(), "keys.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return keysMu.Unlock, false
	}
	for i := 0; ; i++ {
		got, err := flock.Lock(f)
		if err != nil || !got && i >= 150 {
			f.Close()
			return keysMu.Unlock, false
		}
		if got {
			return func() {
				flock.Unlock(f)
				f.Close()
				keysMu.Unlock()
			}, true
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// FileKeyNames are the names of the keys in keys.json, sorted.
func FileKeyNames() []string {
	var out []string
	for name := range fileKeys() {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// StoredKeyNames are the names of the keys Kyro can list, sorted: those in
// keys.json, and on Windows those in Credential Manager.
func StoredKeyNames() []string {
	out, _ := credNames()
	out = append(out, FileKeyNames()...)
	sort.Strings(out)
	return slices.Compact(out)
}

// KeyStored reports whether a key is stored under name, in the system key
// store or in keys.json (no environment variable counts).
func KeyStored(name string) bool { return name != "" && GetKey(name, "") != "" }

func fileKeys() map[string]string {
	m, _ := readKeys()
	return m
}

// readKeys reads keys.json; no file is no key.
func readKeys() (map[string]string, error) {
	m := map[string]string{}
	b, err := ReadShared(keysFile())
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	json.Unmarshal(b, &m)
	return m, nil
}

// writeFileKey sets (or with value "" removes) a key in keys.json, which only
// the user can read. It returns what stopped it. Kyro calls it with lockKeys
// held.
func writeFileKey(name, value string) error {
	m, err := readKeys()
	if err != nil {
		return err // never write over keys that could not be read
	}
	if value == "" {
		if _, ok := m[name]; !ok {
			return nil
		}
		delete(m, name)
	} else {
		m[name] = value
	}
	return writeKeys(m)
}

// writeKeys puts m in keys.json. The file goes once it holds no key; where
// it cannot go (on Windows, while another program holds it open), it is left
// holding none.
func writeKeys(m map[string]string) error {
	if len(m) == 0 {
		err := retryShared(func() error { return removeFile(keysFile()) })
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return replaceKeys([]byte("{}"))
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return replaceKeys(b)
}

// removeFile removes a file; tests make it fail.
var removeFile = os.Remove

// replaceKeys puts data in keys.json: through a new file renamed over it,
// tried again a few times on Windows while another program holds the file;
// failing that, written over in place, which such a program allows when it
// shares writing.
func replaceKeys(data []byte) error {
	err := writeAtomic(keysFile(), data, 0o600)
	if err == nil {
		return nil
	}
	if werr := os.WriteFile(keysFile(), data, 0o600); werr != nil {
		return err
	}
	return nil
}

// retryShared runs f, and again up to 4 times over half a second while it
// fails because another program holds the file (sharingError: Windows
// only).
func retryShared(f func() error) error {
	err := f()
	for i := 0; i < 4 && err != nil && sharingError(err); i++ {
		time.Sleep(125 * time.Millisecond)
		err = f()
	}
	return err
}

// ReadShared reads a file another Kyro may be putting in place just now:
// on Windows it cannot be opened in that moment, so it is tried again.
func ReadShared(path string) (b []byte, err error) {
	err = retryShared(func() (err error) {
		b, err = os.ReadFile(path)
		return err
	})
	return b, err
}

// SetKey stores a key: in the system key store when there is one, else in
// keys.json, readable only by the user. KeyStore then names where it went.
func SetKey(name, value string) error {
	_, err := StoreKey(name, value)
	return err
}

// StoreKey is SetKey that also says where the key went, for the user.
func StoreKey(name, value string) (string, error) {
	os.MkdirAll(Dir(), 0o700) // for the lock
	unlock, _ := lockKeys()
	defer unlock()
	where := ""
	switch {
	case runtime.GOOS == "darwin":
		if keychainStore(name, value) == nil {
			where = "the macOS Keychain"
		}
	case runtime.GOOS == "linux" && hasSecretTool():
		cmd := exec.Command("secret-tool", "store", "--label="+product.Name()+" "+name, "service", keySvc(), "account", name)
		cmd.Stdin = strings.NewReader(value)
		if err := cmd.Run(); err == nil { // no running Secret Service: fall back to the file
			where = "the system key store"
		}
	case runtime.GOOS == "windows":
		if credSet(name, value) == nil {
			// An entry left in keys.json would count before the new key.
			if err := writeFileKey(name, ""); err != nil {
				return "", fmt.Errorf("the old key is still in %s: %w", keysFile(), err)
			}
			where = winStoreName
		}
	}
	if where == "" {
		if err := writeFileKey(name, value); err != nil {
			return "", err
		}
		credDelete(name) // the key it replaces
		where = fileStore()
	}
	storeMu.Lock()
	lastInFile = where == fileStore()
	storeMu.Unlock()
	return where, nil
}

// MoveKeys moves the keys in keys.json to Windows Credential Manager, which
// Kyro Code up to v0.1.73 did not use: each is stored and read back, and only
// then leaves the file, unless it was changed there meanwhile. A key the
// store refuses stays in the file and goes on working. Kyros started at the
// same time take turns. It returns the names it moved; with nothing to move,
// and on other systems, it does nothing.
func MoveKeys() []string {
	if len(fileKeys()) == 0 || !credUsable() {
		return nil
	}
	unlock, alone := lockKeys()
	defer unlock()
	if !alone {
		return nil
	}
	old, err := readKeys()
	if err != nil {
		return nil
	}
	for name, value := range old {
		if credSet(name, value) != nil {
			delete(old, name)
		}
	}
	now, err := readKeys()
	if err != nil {
		return nil
	}
	var moved []string
	for name, value := range old {
		if now[name] == value {
			delete(now, name)
			moved = append(moved, name)
		}
	}
	if len(moved) == 0 || writeKeys(now) != nil {
		return nil
	}
	sort.Strings(moved)
	return moved
}

// keychainStore adds or replaces a key in the macOS Keychain. The command
// goes to `security -i` on its standard input, so the key never shows in
// the list of running programs, and the key is read back to be sure.
func keychainStore(name, value string) error {
	line, ok := keychainLine(name, value)
	if !ok {
		return errors.New("the key has characters the Keychain command line cannot carry")
	}
	cmd := exec.Command(macSecurity, "-i")
	cmd.Stdin = strings.NewReader(line)
	if err := cmd.Run(); err != nil {
		return err
	}
	out, err := exec.Command(macSecurity, "find-generic-password", "-s", keySvc(), "-a", name, "-w").Output()
	if err != nil || strings.TrimSpace(string(out)) != value {
		exec.Command(macSecurity, "delete-generic-password", "-s", keySvc(), "-a", name).Run()
		return errors.New("the Keychain did not keep the key")
	}
	return nil
}

// keychainLine is the command that stores a key, for `security -i`. Each
// part is in single quotes; a part that is empty, has a quote, a backslash
// or a control character, or a line too long for security to read, gives
// false (the key then goes to keys.json).
func keychainLine(name, value string) (string, bool) {
	quote := func(v string) (string, bool) {
		if v == "" || !utf8.ValidString(v) {
			return "", false
		}
		for _, r := range v {
			if r < 0x20 || r == 0x7f || r == '\'' || r == '"' || r == '\\' {
				return "", false
			}
		}
		return "'" + v + "'", true
	}
	n, ok1 := quote(name)
	v, ok2 := quote(value)
	if !ok1 || !ok2 {
		return "", false
	}
	line := "add-generic-password -U -s " + keySvc() + " -a " + n + " -w " + v + "\n"
	if len(line) > 4000 { // security reads a line of at most 4 KB
		return "", false
	}
	return line, true
}

// DeleteKey removes a stored key: from the system key store, and from
// keys.json. It says when the key is still in keys.json afterwards, or in
// Windows' store, which did not let it go.
func DeleteKey(name string) error {
	if name == "" {
		return nil
	}
	unlock, _ := lockKeys()
	defer unlock()
	var kept error
	switch runtime.GOOS {
	case "darwin":
		exec.Command(macSecurity, "delete-generic-password", "-s", keySvc(), "-a", name).Run()
	case "linux":
		if hasSecretTool() {
			exec.Command("secret-tool", "clear", "service", keySvc(), "account", name).Run()
		}
	case "windows":
		if err := credDelete(name); err != nil {
			kept = fmt.Errorf("%s: %w", winStoreName, err)
		}
	}
	err := writeFileKey(name, "")
	if _, still := fileKeys()[name]; still {
		if err == nil {
			err = errors.New("it is still there")
		}
		return fmt.Errorf("%s: %w", keysFile(), err)
	}
	return kept
}

// DeleteAllKeys removes every key Kyro stored, whatever its name. It says
// when Windows' store did not let them go.
func DeleteAllKeys() error {
	unlock, _ := lockKeys()
	defer unlock()
	var kept error
	switch runtime.GOOS {
	case "darwin":
		for i := 0; i < 100; i++ { // one item per call, until none is left
			if exec.Command(macSecurity, "delete-generic-password", "-s", keySvc()).Run() != nil {
				break
			}
		}
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err == nil {
			exec.Command("secret-tool", "clear", "service", keySvc()).Run()
		}
	case "windows":
		names, err := credNames()
		for _, name := range names {
			err = errors.Join(err, credDelete(name))
		}
		if err != nil {
			kept = fmt.Errorf("%s: %w", winStoreName, err)
		}
	}
	os.Remove(keysFile())
	return kept
}

// Mask shows only the last 4 characters of a key.
func Mask(k string) string {
	if len(k) <= 4 {
		return "••••"
	}
	return "••••" + k[len(k)-4:]
}

// KyroCodeKey is the key Kyro Code keeps under name for its home folder
// home: its keys.json, else, for the user's own ~/.kyro, its entries in
// the system's store (kyro-harness:<name>). It only reads: Kyro Desktop's
// import copies Kyro Code's keys with it and changes nothing there.
func KyroCodeKey(home, name string) string {
	if name == "" || home == "" {
		return ""
	}
	if b, err := ReadShared(filepath.Join(home, "keys.json")); err == nil {
		m := map[string]string{}
		if json.Unmarshal(b, &m) == nil && m[name] != "" {
			return m[name]
		}
	}
	if !userKyroHome(home) {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		return credCodeGet(name)
	case "darwin":
		if out, err := exec.Command(macSecurity, "find-generic-password", "-s", keyService, "-a", name, "-w").Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	case "linux":
		if hasSecretTool() {
			if out, err := exec.Command("secret-tool", "lookup", "service", keyService, "account", name).Output(); err == nil {
				return strings.TrimSpace(string(out))
			}
		}
	}
	return ""
}

// userKyroHome reports whether home is the user's own ~/.kyro, whose keys
// Kyro Code keeps in the system's store.
func userKyroHome(home string) bool {
	h, err := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		if p := userProfile(); p != "" {
			h, err = p, nil
		}
	}
	return err == nil && h != "" && strings.EqualFold(filepath.Clean(home), filepath.Join(h, ".kyro"))
}
