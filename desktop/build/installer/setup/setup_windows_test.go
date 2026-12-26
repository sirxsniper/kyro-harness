//go:build windows

package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/sys/windows/registry"
)

func gz(s string) []byte {
	var b bytes.Buffer
	w, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	w.Write([]byte(s))
	w.Close()
	return b.Bytes()
}

// An install into a test target puts the files, the uninstaller, the Start
// menu entry and the registry entries in place, and the uninstall takes
// them all away (the data folders only with purge). Nothing real is
// touched: every folder is the test's, every key under
// HKCU\Software\KyroDesktopTest.
func TestInstallAndUninstall(t *testing.T) {
	root := t.TempDir()
	tg := TestTarget(root)
	p, err := ReadPayload(fstest.MapFS{
		"version.txt":              {Data: []byte("0.1.0-test\n")},
		"kyro-desktop.exe.gz":      {Data: gz("the window")},
		"kyro-desktop-core.exe.gz": {Data: gz("the core")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != "0.1.0-test" || len(p.Files) != 2 {
		t.Fatalf("payload %+v", p)
	}
	defer deleteTree(tg.RegBase)
	if err := Install(tg, p, Options{Silent: true, Desktop: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(tg.Dir, "kyro-desktop.exe")); string(b) != "the window" {
		t.Fatalf("the window's file: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(tg.Dir, "kyro-desktop-core.exe")); string(b) != "the core" {
		t.Fatalf("the core's file: %q", b)
	}
	for _, f := range []string{filepath.Join(tg.Dir, Uninstaller), filepath.Join(tg.StartMenu, AppName+".lnk"), filepath.Join(tg.Desktop, AppName+".lnk")} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("missing %s", f)
		}
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, tg.uninstallKey(), registry.QUERY_VALUE)
	if err != nil {
		t.Fatal("no uninstall entry:", err)
	}
	name, _, _ := k.GetStringValue("DisplayName")
	ver, _, _ := k.GetStringValue("DisplayVersion")
	quiet, _, _ := k.GetStringValue("QuietUninstallString")
	k.Close()
	if name != AppName || ver != "0.1.0-test" || !strings.Contains(quiet, "/uninstall /S") {
		t.Fatalf("uninstall entry: %q %q %q", name, ver, quiet)
	}
	c, err := registry.OpenKey(registry.CURRENT_USER, tg.folderMenuKeys()[1]+`\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal("no folder menu:", err)
	}
	cmd, _, _ := c.GetStringValue("")
	c.Close()
	if !strings.Contains(cmd, `kyro-desktop.exe" "%V"`) {
		t.Fatalf("folder menu command %q", cmd)
	}

	// Installing again over it works (an update).
	if err := Install(tg, p, Options{Silent: true}); err != nil {
		t.Fatal("again:", err)
	}

	// The data folders stay without purge.
	for _, d := range tg.Data {
		os.MkdirAll(d, 0o700)
		os.WriteFile(filepath.Join(d, "settings.json"), []byte("{}"), 0o600)
	}
	if err := Uninstall(tg, false); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{tg.Dir, filepath.Join(tg.StartMenu, AppName+".lnk"), filepath.Join(tg.Desktop, AppName+".lnk")} {
		if _, err := os.Stat(gone); err == nil {
			t.Fatalf("%s is still there", gone)
		}
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, tg.uninstallKey(), registry.QUERY_VALUE); err == nil {
		t.Fatal("the uninstall entry is still there")
	}
	for _, d := range tg.Data {
		if _, err := os.Stat(filepath.Join(d, "settings.json")); err != nil {
			t.Fatal("the data went without purge")
		}
	}
	// With purge they go.
	if err := Uninstall(tg, true); err != nil {
		t.Fatal(err)
	}
	for _, d := range tg.Data {
		if _, err := os.Stat(d); err == nil {
			t.Fatal("the data stayed with purge")
		}
	}
}

func TestArgs(t *testing.T) {
	s, u, p, d, dir, from := parseArgs([]string{"/S", "/uninstall", "/purge", "/desktop", `/D=C:\Apps\Kyro`, `/from=C:\x`})
	if !s || !u || !p || !d || dir != `C:\Apps\Kyro` || from != `C:\x` {
		t.Fatal(s, u, p, d, dir, from)
	}
}

func TestNoPayloadSaysSo(t *testing.T) {
	if _, err := ReadPayload(payload()); err == nil {
		t.Fatal("a setup built without its payload did not say so")
	}
}
