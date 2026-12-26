// Command setup is "Kyro Desktop Setup": the per-user installer and
// uninstaller of Kyro Desktop for Windows (no administrator rights). It
// carries the app (the window and the session core, compressed) and puts
// it in %LOCALAPPDATA%\Programs\Kyro Desktop, with a Start menu entry
// "Kyro Desktop", "Open in Kyro Desktop" on folders in Explorer, the App
// Paths entry (Win+R kyro-desktop) and its uninstall entry in Settings ›
// Apps, all under HKCU. Built by desktop/scripts/package.ps1.
//
// Its first box lists those changes, says that the app checks GitHub for
// a newer version and links the privacy policy, with a "Check for
// updates" tick that sets "updates" in the app's prefs.json ("off" when
// cleared). It starts from the choice an earlier install left there, and
// a silent install keeps that choice unless /noupdates is given.
//
//	KyroDesktop-Setup-x64.exe            ask, install, offer a desktop shortcut and to open it
//	KyroDesktop-Setup-x64.exe /S         silent (updates: the app runs it after its sessions end)
//	  /D=<folder>                         install elsewhere
//	  /desktop                            a desktop shortcut too
//	  /noupdates                          the update check off (ticked off in the box)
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
	"encoding/json"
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
	Prefs     string   // the app's prefs.json, where its "updates" setting is
	Test      bool     // a test target: no running app is asked to quit
}

// Options of an install.
type Options struct {
	Silent  bool
	Desktop bool // a desktop shortcut too
	// Updates is written as the app's "updates" setting after the install
	// ("off", or "notify" when the check is turned back on); "" leaves
	// the setting as it is.
	Updates string
}

// PrivacyURL is the privacy policy the first box links.
const PrivacyURL = "https://github.com/sirxsniper/kyro-harness/blob/main/docs/PRIVACY.md"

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

// Args are the setup's command line.
type Args struct {
	Silent    bool   // /S: no boxes
	Uninstall bool   // /uninstall
	Purge     bool   // /purge: the data folders go too
	Desktop   bool   // /desktop: a desktop shortcut too
	NoUpdates bool   // /noupdates: the update check off
	Dir       string // /D=<folder>
	From      string // /from=<folder>: the uninstaller's copy, removing that install
}

// parseArgs reads the Windows-style flags.
func parseArgs(args []string) Args {
	var r Args
	for _, a := range args {
		l := strings.ToLower(a)
		switch {
		case l == "/s" || l == "-s" || l == "--silent":
			r.Silent = true
		case l == "/uninstall" || l == "--uninstall":
			r.Uninstall = true
		case l == "/purge" || l == "--purge":
			r.Purge = true
		case l == "/desktop" || l == "--desktop":
			r.Desktop = true
		case l == "/noupdates" || l == "--noupdates" || l == "--no-updates":
			r.NoUpdates = true
		case strings.HasPrefix(l, "/d="):
			r.Dir = a[3:]
		case strings.HasPrefix(l, "/from="):
			r.From = a[6:]
		}
	}
	return r
}

// updateModes are the app's "updates" values (desktop/internal/api).
var updateModes = []string{"notify", "auto", "off"}

// readUpdates is the "updates" setting in the app's prefs.json: notify,
// auto or off, or "" when there is no file or no valid value (the app
// then takes notify).
func readUpdates(file string) string {
	if file == "" {
		return ""
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	var p struct {
		Updates string `json:"updates"`
	}
	if json.Unmarshal(b, &p) != nil {
		return ""
	}
	for _, m := range updateModes {
		if p.Updates == m {
			return m
		}
	}
	return ""
}

// writeUpdates sets "updates" in the app's prefs.json and keeps every
// other setting there; a missing file is made with that one setting (the
// app fills in the rest), and so is a broken one, which the app would
// not read anyway.
func writeUpdates(file, mode string) error {
	if file == "" {
		return errors.New("no prefs file")
	}
	valid := false
	for _, m := range updateModes {
		valid = valid || mode == m
	}
	if !valid {
		return fmt.Errorf("%q is not an updates setting", mode)
	}
	prefs := map[string]json.RawMessage{}
	switch b, err := os.ReadFile(file); {
	case err == nil:
		if json.Unmarshal(b, &prefs) != nil || prefs == nil {
			prefs = map[string]json.RawMessage{}
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	prefs["updates"], _ = json.Marshal(mode)
	b, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return replace(tmp, file)
}

// firstBoxText is the setup's first box: its question, what the install
// adds and where, and the update check with how to turn it off (howOff)
// and the privacy policy, which link writes (a task dialog's link, or the
// plain address in a message box).
func firstBoxText(version, user, dir string, want, have bool, howOff string, link func(text, url string) string) (instruction, changes, updates string) {
	instruction = fmt.Sprintf("Install %s %s?", AppName, version)
	if user == "" {
		user = "you"
	}
	shortcut := "a shortcut on your desktop, if you want one (asked next)"
	switch {
	case have:
		shortcut = "your desktop shortcut, kept up to date"
	case want:
		shortcut = "a shortcut on your desktop"
	}
	changes = fmt.Sprintf("For %s only, with no administrator rights. It goes in\n%s\nand adds:\n", user, dir) +
		"•  " + AppName + " to the Start menu\n" +
		"•  " + shortcut + "\n" +
		"•  “Open in " + AppName + "” on folders in Explorer\n" +
		"•  kyro-desktop to Win+R\n" +
		"•  " + AppName + " to Settings › Apps, where you uninstall it\n" +
		"Uninstalling removes them all."
	updates = AppName + " asks GitHub whether a newer version is out, a minute after it starts and then every two hours. " +
		"The request carries nothing about you or your work. To turn it off, " + howOff + ", or choose Off later in Settings › Updates and about. " +
		link("Privacy policy", PrivacyURL)
	return
}

// updatesChoice is what an install writes as the "updates" setting (""
// for nothing): check is whether the update check stays on, was the
// setting before it. Turned off, it is "off"; turned back on after
// "off", "notify"; else the earlier choice stays (auto stays auto).
func updatesChoice(check bool, was string) string {
	switch {
	case !check && was != "off":
		return "off"
	case check && was == "off":
		return "notify"
	}
	return ""
}
