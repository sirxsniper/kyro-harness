// Command setup is "Kyro Desktop Setup": the per-user installer and
// uninstaller of Kyro Desktop for Windows (no administrator rights). It
// carries the app (the window and the session core, compressed) and puts
// it in %LOCALAPPDATA%\Programs\Kyro Desktop, with a Start menu entry
// "Kyro Desktop", "Open in Kyro Desktop" on folders in Explorer, the App
// Paths entry (Win+R kyro-desktop) and its uninstall entry in Settings ›
// Apps, all under HKCU. Built by desktop/scripts/package.ps1.
//
//	KyroDesktop-Setup-x64.exe            ask, install, offer a desktop shortcut and to open it
//	KyroDesktop-Setup-x64.exe /S         silent (updates: the app runs it after its sessions end)
//	  /D=<folder>                         install elsewhere
//	  /desktop                            a desktop shortcut too
//	"Uninstall Kyro Desktop.exe" /uninstall [/S] [/purge]
//	                                      remove it; /purge (or yes to the question)
//	                                      also deletes %APPDATA%\Kyro Desktop and
//	                                      %LOCALAPPDATA%\Kyro Desktop
//
// A running Kyro Desktop is asked to quit (kyro-desktop --quit) before its
// files are replaced or removed. KD_SETUP_TEST_ROOT (tests only) puts every
// folder and registry key it touches inside that folder and under
// HKCU\Software\KyroDesktopTest\<name>, never the real ones.
package main

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// AppName is the app's name everywhere the installer shows it.
const AppName = "Kyro Desktop"

// Target is where an install goes.
type Target struct {
	Dir       string   // the install folder
	StartMenu string   // the Start menu's Programs folder
	Desktop   string   // the desktop folder
	RegBase   string   // "" = the real keys under HKCU; else a test key under HKCU
	Data      []string // the app's data folders (deleted only with purge)
	Test      bool     // a test target: no running app is asked to quit
}

// Options of an install.
type Options struct {
	Silent  bool
	Desktop bool // a desktop shortcut too
}

// Payload is the app's files: <name>.gz entries and version.txt.
type Payload struct {
	FS      fs.FS
	Version string
	Files   []string // the program files' names (kyro-desktop.exe, kyro-desktop-core.exe)
}

// ReadPayload reads a payload folder.
func ReadPayload(fsys fs.FS) (Payload, error) {
	p := Payload{FS: fsys}
	v, err := fs.ReadFile(fsys, "version.txt")
	if err != nil {
		return p, errors.New("this setup carries no app (built without its payload)")
	}
	p.Version = strings.TrimSpace(string(v))
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return p, err
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".gz") {
			p.Files = append(p.Files, strings.TrimSuffix(e.Name(), ".gz"))
		}
	}
	if len(p.Files) == 0 {
		return p, errors.New("the payload has no files")
	}
	return p, nil
}

// Uninstaller is the uninstaller's file name in the install folder.
const Uninstaller = "Uninstall Kyro Desktop.exe"

// extract writes the payload's files into dir, each through a .new file
// renamed over the old one (a file still in use fails the install, not
// half of it).
func extract(p Payload, dir string) (int64, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	var total int64
	var written []string
	for _, name := range p.Files {
		f, err := p.FS.Open(path.Join(".", name+".gz"))
		if err != nil {
			return total, err
		}
		zr, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return total, fmt.Errorf("%s: %w", name, err)
		}
		tmp := filepath.Join(dir, name+".new")
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			zr.Close()
			f.Close()
			return total, err
		}
		n, err := io.Copy(out, zr)
		cerr := out.Close()
		zr.Close()
		f.Close()
		if err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(tmp)
			return total, fmt.Errorf("%s: %w", name, err)
		}
		total += n
		written = append(written, name)
	}
	for _, name := range written {
		dst := filepath.Join(dir, name)
		if err := replace(filepath.Join(dir, name+".new"), dst); err != nil {
			return total, fmt.Errorf("%s is in use: close Kyro Desktop and run the setup again (%v)", dst, err)
		}
	}
	return total, nil
}

// copySelf puts this program in the install folder as the uninstaller.
func copySelf(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, Uninstaller)
	if sameFile(self, dst) {
		return nil
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return replace(tmp, dst)
}

func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

// replace renames src over dst, trying again for a few seconds while dst
// is still in use (a window that is closing).
func replace(src, dst string) error {
	var err error
	for i := 0; i < 20; i++ {
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
		pause(250)
	}
	os.Remove(src)
	return err
}

// parseArgs reads the Windows-style flags.
func parseArgs(args []string) (silent, uninstall, purge, desktop bool, dir, from string) {
	for _, a := range args {
		l := strings.ToLower(a)
		switch {
		case l == "/s" || l == "-s" || l == "--silent":
			silent = true
		case l == "/uninstall" || l == "--uninstall":
			uninstall = true
		case l == "/purge" || l == "--purge":
			purge = true
		case l == "/desktop" || l == "--desktop":
			desktop = true
		case strings.HasPrefix(l, "/d="):
			dir = a[3:]
		case strings.HasPrefix(l, "/from="):
			from = a[6:]
		}
	}
	return
}
