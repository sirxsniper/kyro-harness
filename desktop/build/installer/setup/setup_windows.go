//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func pause(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func main() {
	a := parseArgs(os.Args[1:])
	t := realTarget()
	if root := os.Getenv("KD_SETUP_TEST_ROOT"); root != "" {
		t = TestTarget(root)
	}
	if a.Dir != "" {
		t.Dir = a.Dir
	}
	var err error
	if a.Uninstall {
		err = runUninstall(t, a.Silent, a.Purge, a.From)
	} else {
		err = runInstall(t, Options{Silent: a.Silent, Desktop: a.Desktop}, a.NoUpdates)
	}
	if err != nil {
		logLine("error: " + err.Error())
		if !a.Silent {
			box(err.Error(), AppName+" Setup", windows.MB_OK|windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

// realTarget is the user's own install.
func realTarget() Target {
	local, _ := os.UserCacheDir() // %LOCALAPPDATA%
	roaming, _ := os.UserConfigDir()
	home, _ := os.UserHomeDir()
	return Target{
		Dir:       filepath.Join(local, "Programs", AppName),
		StartMenu: filepath.Join(roaming, `Microsoft\Windows\Start Menu\Programs`),
		Desktop:   filepath.Join(home, "Desktop"),
		Data:      []string{filepath.Join(roaming, AppName), filepath.Join(local, AppName)},
		Prefs:     filepath.Join(roaming, AppName, "desktop", "prefs.json"),
	}
}

// TestTarget keeps everything inside root and under a test registry key.
func TestTarget(root string) Target {
	return Target{
		Dir:       filepath.Join(root, "Programs", AppName),
		StartMenu: filepath.Join(root, "StartMenu"),
		Desktop:   filepath.Join(root, "Desktop"),
		RegBase:   `Software\KyroDesktopTest\` + filepath.Base(root),
		Data:      []string{filepath.Join(root, "Roaming", AppName), filepath.Join(root, "Local", AppName)},
		Prefs:     filepath.Join(root, "Roaming", AppName, "desktop", "prefs.json"),
		Test:      true,
	}
}

// Registry keys under HKCU.
func (t Target) uninstallKey() string {
	if t.RegBase != "" {
		return t.RegBase + `\Uninstall\KyroDesktop`
	}
	return `Software\Microsoft\Windows\CurrentVersion\Uninstall\KyroDesktop`
}

func (t Target) appPathKey() string {
	if t.RegBase != "" {
		return t.RegBase + `\App Paths\kyro-desktop.exe`
	}
	return `Software\Microsoft\Windows\CurrentVersion\App Paths\kyro-desktop.exe`
}

func (t Target) classes() string {
	if t.RegBase != "" {
		return t.RegBase + `\Classes`
	}
	return `Software\Classes`
}

func (t Target) folderMenuKeys() []string {
	return []string{t.classes() + `\Directory\shell\KyroDesktop`, t.classes() + `\Directory\Background\shell\KyroDesktop`}
}

func runInstall(t Target, o Options, noUpdates bool) error {
	p, err := ReadPayload(payload())
	if err != nil {
		return err
	}
	// The update check stays as an earlier install left it, unless
	// /noupdates or the first box turns it off.
	was := readUpdates(t.Prefs)
	check := was != "off" && !noUpdates
	if !o.Silent {
		ok, on := firstBox(t, p, o, check)
		if !ok {
			return nil
		}
		check = on
		if !o.Desktop && !exists(filepath.Join(t.Desktop, AppName+".lnk")) {
			o.Desktop = box("Add a shortcut to "+AppName+" on your desktop?\n\nThe Start menu entry is added either way.", AppName+" Setup", windows.MB_YESNO|windows.MB_ICONQUESTION) == idYes
		}
	}
	o.Updates = updatesChoice(check, was)
	if err := Install(t, p, o); err != nil {
		return err
	}
	logLine("installed " + p.Version + " in " + t.Dir)
	webView := webView2Present()
	if !webView {
		msg := AppName + " is installed, but it needs the Microsoft Edge WebView2 Runtime to open, and this computer does not have it.\n\nGet the Evergreen Bootstrapper from Microsoft (no administrator rights needed):\nhttps://go.microsoft.com/fwlink/p/?LinkId=2124703\n\nThen open " + AppName + " from the Start menu."
		logLine(strings.ReplaceAll(msg, "\n", " "))
		if !o.Silent {
			box(msg, AppName+" Setup", windows.MB_OK|windows.MB_ICONWARNING)
		}
	}
	if !o.Silent && !t.Test && webView {
		if box(AppName+" is installed. Open it now?", AppName+" Setup", windows.MB_YESNO|windows.MB_ICONINFORMATION) == idYes {
			exec.Command(filepath.Join(t.Dir, "kyro-desktop.exe")).Start()
		}
	}
	return nil
}

// Install puts the app in place: files, uninstaller, shortcuts, registry.
func Install(t Target, p Payload, o Options) error {
	quitRunning(t)
	size, err := extract(p, t.Dir)
	if err != nil {
		return err
	}
	if err := copySelf(t.Dir); err != nil {
		return fmt.Errorf("the uninstaller: %w", err)
	}
	exe := filepath.Join(t.Dir, "kyro-desktop.exe")
	if err := shortcut(filepath.Join(t.StartMenu, AppName+".lnk"), exe, t.Dir); err != nil {
		return fmt.Errorf("the Start menu entry: %w", err)
	}
	if o.Desktop || exists(filepath.Join(t.Desktop, AppName+".lnk")) { // an update keeps the shortcut current
		if err := shortcut(filepath.Join(t.Desktop, AppName+".lnk"), exe, t.Dir); err != nil {
			return fmt.Errorf("the desktop shortcut: %w", err)
		}
	}
	un := filepath.Join(t.Dir, Uninstaller)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, t.uninstallKey(), registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("the uninstall entry: %w", err)
	}
	defer k.Close()
	for name, v := range map[string]string{
		"DisplayName": AppName, "DisplayVersion": p.Version, "Publisher": "Kyro", "DisplayIcon": exe + ",0",
		"InstallLocation": t.Dir, "UninstallString": `"` + un + `" /uninstall`, "QuietUninstallString": `"` + un + `" /uninstall /S`,
		"URLInfoAbout": "https://github.com/sirxsniper/kyro-harness", "InstallDate": time.Now().Format("20060102"),
	} {
		k.SetStringValue(name, v)
	}
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	k.SetDWordValue("EstimatedSize", uint32(size/1024))
	if a, _, err := registry.CreateKey(registry.CURRENT_USER, t.appPathKey(), registry.SET_VALUE); err == nil {
		a.SetStringValue("", exe)
		a.SetStringValue("Path", t.Dir)
		a.Close()
	}
	for i, key := range t.folderMenuKeys() {
		m, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf("the folder menu: %w", err)
		}
		m.SetStringValue("", "Open in "+AppName)
		m.SetStringValue("Icon", exe+",0")
		m.Close()
		c, _, err := registry.CreateKey(registry.CURRENT_USER, key+`\command`, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf("the folder menu: %w", err)
		}
		arg := "%1"
		if i == 1 {
			arg = "%V" // the folder whose background was clicked
		}
		c.SetStringValue("", `"`+exe+`" "`+arg+`"`)
		c.Close()
	}
	// The update choice, after the files: a running app asked to quit
	// above has ended once its program could be replaced, so it no longer
	// writes its prefs over this.
	if o.Updates != "" {
		if err := writeUpdates(t.Prefs, o.Updates); err != nil {
			return fmt.Errorf("%s is installed, but its update setting could not be saved (%v): change it in Settings › Updates and about", AppName, err)
		}
		logLine("updates: " + o.Updates)
	}
	return nil
}

func runUninstall(t Target, silent, purge bool, from string) error {
	if from != "" {
		t.Dir = from
	} else if self, err := os.Executable(); err == nil && strings.EqualFold(filepath.Dir(self), filepath.Clean(t.Dir)) {
		// Running from the install folder: go on from a copy in the
		// temporary folder, so this file can be removed too.
		tmp := filepath.Join(os.TempDir(), "kd-uninstall-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".exe")
		if err := copyFile(self, tmp); err != nil {
			return err
		}
		args := []string{"/uninstall", "/from=" + t.Dir}
		if silent {
			args = append(args, "/S")
		}
		if purge {
			args = append(args, "/purge")
		}
		cmd := exec.Command(tmp, args...)
		cmd.Env = os.Environ()
		return cmd.Start()
	}
	if !silent {
		if box("Remove "+AppName+" from this computer?", AppName+" Uninstall", windows.MB_YESNO|windows.MB_ICONQUESTION) != idYes {
			return nil
		}
		if !purge && len(t.Data) > 0 {
			// The data folders hold the Kyro account sign-ins (signin\); keys
			// and MCP sign-ins are in Credential Manager (but one it refused,
			// in keys.json), which this never touches. Memory and imports
			// shared with Kyro Code are in Kyro Code's folder, which this
			// never deletes either (kyro uninstall says so from its side).
			purge = box("Also delete your sessions, settings and Kyro account sign-ins?\n\n"+strings.Join(t.Data, "\n")+"\n\nThey are kept unless you say yes. Keys and MCP sign-ins kept in Windows Credential Manager stay there either way: remove them there. Memory and skills added from links that Kyro Desktop shares with Kyro Code are in Kyro Code's folder and stay with Kyro Code.", AppName+" Uninstall", windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2) == idYes
		}
	}
	err := Uninstall(t, purge)
	if from != "" {
		selfDeleteLater()
	}
	if err == nil && !silent {
		box(AppName+" is removed.", AppName+" Uninstall", windows.MB_OK|windows.MB_ICONINFORMATION)
	}
	return err
}

// Uninstall removes what Install made (and the data folders with purge).
func Uninstall(t Target, purge bool) error {
	quitRunning(t)
	pause(300)
	var firstErr error
	keep := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for i := 0; i < 20; i++ {
		err := os.RemoveAll(t.Dir)
		if err == nil {
			break
		}
		if i == 19 {
			keep(fmt.Errorf("%s could not be removed: %w", t.Dir, err))
		}
		pause(250)
	}
	os.Remove(filepath.Join(t.StartMenu, AppName+".lnk"))
	os.Remove(filepath.Join(t.Desktop, AppName+".lnk"))
	for _, key := range append(t.folderMenuKeys(), t.uninstallKey(), t.appPathKey()) {
		deleteTree(key)
	}
	if t.RegBase != "" {
		deleteTree(t.RegBase)
		registry.DeleteKey(registry.CURRENT_USER, filepath.Dir(t.RegBase)) // the tests' parent key, once empty
	}
	if purge {
		for _, d := range t.Data {
			keep(os.RemoveAll(d))
		}
	}
	return firstErr
}

// deleteTree removes a key under HKCU and everything under it.
func deleteTree(key string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, s := range subs {
		deleteTree(key + `\` + s)
	}
	registry.DeleteKey(registry.CURRENT_USER, key)
}

// quitRunning asks a running Kyro Desktop of this install to quit.
func quitRunning(t Target) {
	exe := filepath.Join(t.Dir, "kyro-desktop.exe")
	if t.Test {
		return // a test's payload is no app; the real one is never asked
	}
	if _, err := os.Stat(exe); err != nil {
		return
	}
	cmd := exec.Command(exe, "--quit")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if cmd.Start() == nil {
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
		}
	}
}

// shortcut writes a .lnk to target through Windows' own shell object.
func shortcut(lnk, target, workDir string) error {
	if err := os.MkdirAll(filepath.Dir(lnk), 0o755); err != nil {
		return err
	}
	// The shell object lives in this thread's apartment: every call stays
	// on the thread that joined it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		if oe, ok := err.(*ole.OleError); !ok || (oe.Code() != 1 && oe.Code() != 0) { // S_FALSE: already
			return err
		}
	}
	defer ole.CoUninitialize()
	unk, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return err
	}
	defer unk.Release()
	sh, err := unk.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer sh.Release()
	v, err := oleutil.CallMethod(sh, "CreateShortcut", lnk)
	if err != nil {
		return err
	}
	sc := v.ToIDispatch()
	defer sc.Release()
	for prop, val := range map[string]string{"TargetPath": target, "WorkingDirectory": workDir, "IconLocation": target + ",0", "Description": "The Kyro coding agent on your desktop"} {
		if _, err := oleutil.PutProperty(sc, prop, val); err != nil {
			return err
		}
	}
	_, err = oleutil.CallMethod(sc, "Save")
	return err
}

// webView2Present reports whether the WebView2 runtime is installed.
func webView2Present() bool {
	const id = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, k := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + id},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + id},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + id},
	} {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := key.GetStringValue("pv")
		key.Close()
		if err == nil && v != "" && v != "0.0.0.0" {
			return true
		}
	}
	return false
}

func box(text, caption string, style uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(caption)
	r, _ := windows.MessageBox(0, t, c, style)
	return r
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}

// selfDeleteLater removes this (temporary) program once it has ended.
func selfDeleteLater() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command("cmd.exe")
	// The command line as cmd reads it (Go's quoting of one argument is not cmd's).
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000,
		CmdLine: `cmd.exe /c ping -n 3 127.0.0.1 >nul & del /f /q "` + self + `"`}
	cmd.Start()
}

// logLine adds a line to %TEMP%\KyroDesktop-Setup.log.
func logLine(s string) {
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "KyroDesktop-Setup.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), s)
	f.Close()
}

// MessageBox answers.
const (
	idOK  = 1
	idYes = 6
)
