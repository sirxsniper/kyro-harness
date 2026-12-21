package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Keys live in the system key store: the macOS Keychain, or the Linux Secret
// Service through secret-tool. Where there is none (Windows, or Linux without
// secret-tool), or it refuses a key, they go in keys.json in Kyro's folder,
// readable only by the user. They are never written to settings files, and
// never passed on a command line.

const keyService = "kyro-harness"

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
		out, err := exec.Command("security", "find-generic-password", "-s", keyService, "-a", name, "-w").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err == nil {
			out, err := exec.Command("secret-tool", "lookup", "service", keyService, "account", name).Output()
			if err == nil {
				return strings.TrimSpace(string(out))
			}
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
	}
	return fileStore()
}

func fileStore() string { return keysFile() + " (readable only by you)" }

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

// FileKeyNames are the names of the keys in keys.json, sorted.
func FileKeyNames() []string {
	var out []string
	for name := range fileKeys() {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// KeyStored reports whether a key is stored under name, in the system key
// store or in keys.json (no environment variable counts).
func KeyStored(name string) bool { return name != "" && GetKey(name, "") != "" }

func fileKeys() map[string]string {
	keysMu.Lock()
	defer keysMu.Unlock()
	m := map[string]string{}
	if b, err := os.ReadFile(keysFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// writeFileKey sets (or with value "" removes) a key in keys.json, which only
// the user can read. The file goes once it holds no key; where it cannot
// go (on Windows, while another program holds it open), it is left holding
// none. It returns what stopped it.
func writeFileKey(name, value string) error {
	keysMu.Lock()
	defer keysMu.Unlock()
	m := map[string]string{}
	if b, err := os.ReadFile(keysFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	if value == "" {
		if _, ok := m[name]; !ok {
			return nil
		}
		delete(m, name)
	} else {
		m[name] = value
	}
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

// readShared reads a file another Kyro may be putting in place just now:
// on Windows it cannot be opened in that moment, so it is tried again.
func readShared(path string) (b []byte, err error) {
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
	where := ""
	switch {
	case runtime.GOOS == "darwin":
		if keychainStore(name, value) == nil {
			where = "the macOS Keychain"
		}
	case runtime.GOOS == "linux" && hasSecretTool():
		cmd := exec.Command("secret-tool", "store", "--label=Kyro Code "+name, "service", keyService, "account", name)
		cmd.Stdin = strings.NewReader(value)
		if err := cmd.Run(); err == nil { // no running Secret Service: fall back to the file
			where = "the system key store"
		}
	}
	if where == "" {
		if err := writeFileKey(name, value); err != nil {
			return "", err
		}
		where = fileStore()
	}
	storeMu.Lock()
	lastInFile = where == fileStore()
	storeMu.Unlock()
	return where, nil
}

// keychainStore adds or replaces a key in the macOS Keychain. The command
// goes to `security -i` on its standard input, so the key never shows in
// the list of running programs, and the key is read back to be sure.
func keychainStore(name, value string) error {
	line, ok := keychainLine(name, value)
	if !ok {
		return errors.New("the key has characters the Keychain command line cannot carry")
	}
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader(line)
	if err := cmd.Run(); err != nil {
		return err
	}
	out, err := exec.Command("security", "find-generic-password", "-s", keyService, "-a", name, "-w").Output()
	if err != nil || strings.TrimSpace(string(out)) != value {
		exec.Command("security", "delete-generic-password", "-s", keyService, "-a", name).Run()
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
	line := "add-generic-password -U -s " + keyService + " -a " + n + " -w " + v + "\n"
	if len(line) > 4000 { // security reads a line of at most 4 KB
		return "", false
	}
	return line, true
}

// DeleteKey removes a stored key: from the system key store, and from
// keys.json. It says when the key is still in keys.json afterwards.
func DeleteKey(name string) error {
	if name == "" {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		exec.Command("security", "delete-generic-password", "-s", keyService, "-a", name).Run()
	case "linux":
		if hasSecretTool() {
			exec.Command("secret-tool", "clear", "service", keyService, "account", name).Run()
		}
	}
	err := writeFileKey(name, "")
	if _, still := fileKeys()[name]; still {
		if err == nil {
			err = errors.New("it is still there")
		}
		return fmt.Errorf("%s: %w", keysFile(), err)
	}
	return nil
}

// DeleteAllKeys removes every key Kyro stored, whatever its name.
func DeleteAllKeys() {
	switch runtime.GOOS {
	case "darwin":
		for i := 0; i < 100; i++ { // one item per call, until none is left
			if exec.Command("security", "delete-generic-password", "-s", keyService).Run() != nil {
				break
			}
		}
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err == nil {
			exec.Command("secret-tool", "clear", "service", keyService).Run()
		}
	}
	os.Remove(keysFile())
}

// Mask shows only the last 4 characters of a key.
func Mask(k string) string {
	if len(k) <= 4 {
		return "••••"
	}
	return "••••" + k[len(k)-4:]
}
