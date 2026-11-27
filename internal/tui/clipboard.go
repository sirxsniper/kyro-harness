package tui

import (
	"bytes"
	"encoding/base64"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// errNoImage means the clipboard holds no picture.
var errNoImage = errors.New("no image on the clipboard")

// clipboardImage saves a picture from the clipboard as a PNG in dir and
// returns its path.
func clipboardImage(dir string) (string, error) {
	data, err := readClipboardPNG()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "pasted-"+time.Now().Format("20060102-150405")+".png")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return "", err
	}
	return p, nil
}

func readClipboardPNG() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	run := func(name string, args ...string) ([]byte, error) {
		var out bytes.Buffer
		c := exec.CommandContext(ctx, name, args...)
		c.Stdout = &out
		err := c.Run()
		return out.Bytes(), err
	}
	switch runtime.GOOS {
	case "darwin":
		out, err := run("osascript", "-e", "the clipboard as «class PNGf»")
		if err != nil {
			return nil, errNoImage
		}
		return parseOSAPNG(string(out))
	case "windows":
		// Windows PowerShell reads the clipboard's picture (a Win+Shift+S
		// screenshot) and writes it as base64 PNG.
		script := "Add-Type -AssemblyName System.Windows.Forms,System.Drawing; $i=[System.Windows.Forms.Clipboard]::GetImage(); if($i){$m=New-Object System.IO.MemoryStream; $i.Save($m,[System.Drawing.Imaging.ImageFormat]::Png); [Convert]::ToBase64String($m.ToArray())}"
		out, err := run("powershell", "-NoProfile", "-STA", "-NonInteractive", "-Command", script)
		if err != nil {
			return nil, errNoImage
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
		if err != nil || !bytes.HasPrefix(data, pngMagic) {
			return nil, errNoImage
		}
		return data, nil
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			if out, err := run("wl-paste", "--no-newline", "--type", "image/png"); err == nil && bytes.HasPrefix(out, pngMagic) {
				return out, nil
			}
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		if out, err := run("xclip", "-selection", "clipboard", "-t", "image/png", "-o"); err == nil && bytes.HasPrefix(out, pngMagic) {
			return out, nil
		}
	}
	return nil, errNoImage
}

// parseOSAPNG reads osascript's «data PNGf89504E47…» answer.
func parseOSAPNG(out string) ([]byte, error) {
	const head = "«data PNGf"
	i := strings.Index(out, head)
	if i < 0 {
		return nil, errNoImage
	}
	rest := out[i+len(head):]
	j := strings.Index(rest, "»")
	if j < 0 {
		return nil, errNoImage
	}
	data, err := hex.DecodeString(strings.TrimSpace(rest[:j]))
	if err != nil {
		return nil, fmt.Errorf("the clipboard picture could not be read: %v", err)
	}
	if !bytes.HasPrefix(data, pngMagic) {
		return nil, errNoImage
	}
	return data, nil
}
