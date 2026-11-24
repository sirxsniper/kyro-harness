package config

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Keys live in the system key store (macOS Keychain, Linux Secret Service,
// Windows Credential Manager through cmdkey is not readable, so Windows uses
// environment variables). They are never written to settings files.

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
	return ""
}

// SetKey stores a key in the system key store.
func SetKey(name, value string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("security", "add-generic-password", "-U", "-s", keyService, "-a", name, "-w", value).Run()
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err != nil {
			return errors.New("no key store found (install libsecret-tools) — set the key in an environment variable instead")
		}
		cmd := exec.Command("secret-tool", "store", "--label=Kyro Harness "+name, "service", keyService, "account", name)
		cmd.Stdin = strings.NewReader(value)
		return cmd.Run()
	}
	return errors.New("no key store on this system — set the key in an environment variable instead")
}

// DeleteKey removes a stored key.
func DeleteKey(name string) {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("security", "delete-generic-password", "-s", keyService, "-a", name).Run()
	case "linux":
		exec.Command("secret-tool", "clear", "service", keyService, "account", name).Run()
	}
}

// DeleteAllKeys removes every key Kyro stored, whatever its name.
func DeleteAllKeys() {
	switch runtime.GOOS {
	case "darwin":
		for i := 0; i < 100; i++ { // one item per call, until none is left
			if exec.Command("security", "delete-generic-password", "-s", keyService).Run() != nil {
				return
			}
		}
	case "linux":
		if _, err := exec.LookPath("secret-tool"); err == nil {
			exec.Command("secret-tool", "clear", "service", keyService).Run()
		}
	}
}

// Mask shows only the last 4 characters of a key.
func Mask(k string) string {
	if len(k) <= 4 {
		return "••••"
	}
	return "••••" + k[len(k)-4:]
}
