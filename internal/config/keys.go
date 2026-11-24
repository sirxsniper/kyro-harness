package config

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Keys live in the system key store: the macOS Keychain, or the Linux Secret
// Service through secret-tool. Where there is none (Windows, or Linux without
// secret-tool), they go in keys.json in Kyro's folder, readable only by the
// user. They are never written to settings files.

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

// KeyStore names where SetKey keeps keys on this system.
func KeyStore() string {
	switch {
	case runtime.GOOS == "darwin":
		return "the macOS Keychain"
	case runtime.GOOS == "linux" && hasSecretTool():
		return "the system key store"
	}
	return keysFile() + " (readable only by you)"
}

func hasSecretTool() bool {
	_, err := exec.LookPath("secret-tool")
	return err == nil
}

var keysMu sync.Mutex

func keysFile() string { return filepath.Join(Dir(), "keys.json") }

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
// the user can read.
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
		os.Remove(keysFile())
		return nil
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := keysFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, keysFile())
}

// SetKey stores a key: in the system key store when there is one, else in
// keys.json, readable only by the user.
func SetKey(name, value string) error {
	switch {
	case runtime.GOOS == "darwin":
		if err := exec.Command("security", "add-generic-password", "-U", "-s", keyService, "-a", name, "-w", value).Run(); err == nil {
			return nil
		}
	case runtime.GOOS == "linux" && hasSecretTool():
		cmd := exec.Command("secret-tool", "store", "--label=Kyro Harness "+name, "service", keyService, "account", name)
		cmd.Stdin = strings.NewReader(value)
		if err := cmd.Run(); err == nil { // no running Secret Service: fall back to the file
			return nil
		}
	}
	return writeFileKey(name, value)
}

// DeleteKey removes a stored key.
func DeleteKey(name string) {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("security", "delete-generic-password", "-s", keyService, "-a", name).Run()
	case "linux":
		exec.Command("secret-tool", "clear", "service", keyService, "account", name).Run()
	}
	writeFileKey(name, "")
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
