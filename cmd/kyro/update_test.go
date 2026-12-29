package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.9", true}, {"v0.1.10", "v0.1.9", true}, {"v1.0.0", "0.9.9", true},
		{"v0.1.0", "v0.1.0", false}, {"v0.1.0", "v0.2.0", false}, {"v0.2.0", "v0.2.0-test.1", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestDropKyroLines(t *testing.T) {
	bin := "/Users/me/.kyro/bin"
	// The installer's own comment, and the one written before the rename.
	for _, mark := range []string{"# Kyro Code", "# Kyro Harness"} {
		in := "export EDITOR=vim\n\n" + mark + "\nexport PATH=\"/Users/me/.kyro/bin:$PATH\"\nalias ll='ls -l'\n"
		out, changed := dropKyroLines(in, bin)
		if !changed || out != "export EDITOR=vim\nalias ll='ls -l'\n" {
			t.Fatalf("%s: changed=%v out=%q", mark, changed, out)
		}
	}
	if _, changed := dropKyroLines("export PATH=\"/opt/other/bin:$PATH\"\n", bin); changed {
		t.Fatal("other PATH lines must stay")
	}
}

// A release without checksums.txt is never installed: nothing is even
// downloaded.
func TestUpdateNeedsChecksums(t *testing.T) {
	rel := &release{Tag: "v9.9.9", Assets: []asset{{ID: 1, Name: assetName(), Size: 10}}}
	err := installRelease(context.Background(), rel, "", func(string) { t.Fatal("it started downloading") })
	if err == nil || !strings.Contains(err.Error(), "no checksums.txt") {
		t.Fatalf("err = %v", err)
	}
}

func TestVerifyDownload(t *testing.T) {
	data := []byte("the new kyro")
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	sums := []byte("0000 kyro-other\n" + strings.ToUpper(sum) + "  *kyro-linux-amd64\n")
	if err := verifyDownload(data, sums, "kyro-linux-amd64"); err != nil {
		t.Fatal(err)
	}
	if err := verifyDownload([]byte("the new kyr"), sums, "kyro-linux-amd64"); err == nil {
		t.Fatal("a changed download passes")
	}
	if err := verifyDownload(data, []byte(sum+"  kyro-darwin-arm64\n"), "kyro-linux-amd64"); err == nil || !strings.Contains(err.Error(), "no checksum for") {
		t.Fatalf("no line for the build: %v", err)
	}
}

// A download cut short (by the server or the size limit) is refused.
func TestReadDownloadRefusesCutDownloads(t *testing.T) {
	if b, err := readDownload(strings.NewReader("12345"), "kyro", 5, 5); err != nil || string(b) != "12345" {
		t.Fatalf("whole download: %q %v", b, err)
	}
	if _, err := readDownload(strings.NewReader("123"), "kyro", 5, -1); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("shorter than the release says: %v", err)
	}
	if _, err := readDownload(strings.NewReader("123"), "kyro", 0, 5); err == nil {
		t.Fatal("shorter than the server said")
	}
	if _, err := readDownload(io.LimitReader(zeros{}, maxDownload+10), "kyro", 0, -1); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("past the limit: %v", err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Replacing the program: in place elsewhere; on Windows the running one is
// moved aside under a name of its own, copies moved aside before are
// cleared where they can be, and a failed swap puts the old one back.
func TestReplaceProgram(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "kyro.exe")
	os.WriteFile(self, []byte("old"), 0o755)
	if err := replaceProgram(self, []byte("new"), false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(self); string(b) != "new" {
		t.Fatalf("program = %q", b)
	}

	os.WriteFile(self+".old", []byte("from an older update"), 0o755)
	busy := self + ".old-1"
	os.MkdirAll(filepath.Join(busy, "x"), 0o755) // cannot be removed, like a copy still running
	if err := replaceProgram(self, []byte("newer"), true); err != nil {
		t.Fatalf("an update while an older copy still runs: %v", err)
	}
	if b, _ := os.ReadFile(self); string(b) != "newer" {
		t.Fatalf("program = %q", b)
	}
	if _, err := os.Stat(self + ".old"); err == nil {
		t.Fatal("the copy from an older update is still there")
	}
	if b, _ := os.ReadFile(fmt.Sprintf("%s.old-%d", self, os.Getpid())); string(b) != "new" {
		t.Fatalf("moved aside: %q", b)
	}
	// Twice in one run: a second name of its own.
	if err := replaceProgram(self, []byte("newest"), true); err != nil {
		t.Fatal(err)
	}

	// The new program cannot be put in place: the old one comes back.
	if err := swapProgram(self, filepath.Join(dir, "missing"), true); err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(self); string(b) != "newest" {
		t.Fatalf("after a failed swap the program is %q", b)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".new-") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

// kyro uninstall on Windows: the line goes to cmd.exe as written, each path
// in plain double quotes.
func TestDeleteLaterCommand(t *testing.T) {
	got := deleteLaterCommand(`C:\Users\Ann Lee\.kyro\bin\kyro.exe`, []string{`C:\Users\Ann Lee\.kyro\bin`})
	want := `cmd.exe /d /c ping -n 3 127.0.0.1 >nul & del /f /q "C:\Users\Ann Lee\.kyro\bin\kyro.exe" & rmdir "C:\Users\Ann Lee\.kyro\bin" 2>nul`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// Uninstalling removes the links the installer made to Kyro's program, in a
// folder on PATH or one it tries, and leaves every other kyro alone.
func TestUninstallRemovesOnlyItsOwnLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the installer makes no links on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	binDir := filepath.Join(home, ".kyro", "bin")
	ours, other, file, local := t.TempDir(), t.TempDir(), t.TempDir(), filepath.Join(home, ".local", "bin")
	for _, d := range []string{binDir, local} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(binDir, "kyro"), []byte("kyro"), 0o755)
	os.Symlink(filepath.Join(binDir, "kyro"), filepath.Join(ours, "kyro"))
	os.Symlink(filepath.Join(binDir, "kyro"), filepath.Join(local, "kyro")) // not on PATH: a folder the installer tries
	os.Symlink("/opt/other/kyro", filepath.Join(other, "kyro"))
	os.WriteFile(filepath.Join(file, "kyro"), []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", strings.Join([]string{ours, other, file, binDir}, string(os.PathListSeparator)))

	got := removeLinks(binDir)
	if len(got) != 2 || got[0] != ours || got[1] != local {
		t.Fatalf("removed from %v, want %s and %s", got, ours, local)
	}
	for _, p := range []string{filepath.Join(ours, "kyro"), filepath.Join(local, "kyro")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", p)
		}
	}
	for _, p := range []string{filepath.Join(other, "kyro"), filepath.Join(file, "kyro"), filepath.Join(binDir, "kyro")} {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("%s went: %v", p, err)
		}
	}
}

// kyro uninstall --all says, before it removes everything, that Kyro
// Desktop uses this folder's memory and imports, when it is on this
// computer and shares them.
func TestUninstallSaysDesktopShares(t *testing.T) {
	was := product.Get()
	defer product.Set(was)
	product.Set(product.KyroCode)
	desk := t.TempDir()
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	if got := desktopSharesNote(); got != "" {
		t.Fatalf("Kyro Desktop never started: %q", got)
	}
	writeTestFile(t, filepath.Join(desk, "settings.json"), `{"theme": "dark"}`)
	if got := desktopSharesNote(); !strings.Contains(got, "removes Kyro Desktop's memory notes and the skills it added from links") {
		t.Fatalf("sharing: %q", got)
	}
	writeTestFile(t, filepath.Join(desk, "settings.json"), `{"share_with_kyro_code": false}`)
	if got := desktopSharesNote(); got != "" {
		t.Fatalf("not sharing: %q", got)
	}
}
