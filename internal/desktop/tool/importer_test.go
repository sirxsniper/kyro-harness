package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With Kyro Desktop sharing Kyro Code's memory (the installed app's
// default), the first run's offer says so and copies none of it; with
// sharing off, the notes are copied as before.
func TestImportOfferSharedMemory(t *testing.T) {
	code, desk := desktopHomes(t)
	write(t, filepath.Join(code, "memory", "site-0a1b2c3d", "20261201-090000.md"), "The site deploys with make ship.\n")
	write(t, filepath.Join(code, "memory", "user", "20261201-090100.md"), "---\nkind: user\n---\nI use a Pixel 9.\n")
	before := treeSum(t, code)

	off, err := Offer(false)
	if err != nil {
		t.Fatal(err)
	}
	if !off.MemoryShared || off.Memory != 2 || off.Available {
		t.Fatalf("shared: %+v", off)
	}
	res, err := Import(ImportChoice{Memory: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(desk, "memory")); err == nil {
		t.Fatal("memory was copied onto itself")
	}
	if got := strings.Join(res.Copied, "\n"); !strings.Contains(got, "uses Kyro Code's memory, so nothing was copied") {
		t.Fatalf("copied %q", res.Copied)
	}

	write(t, filepath.Join(desk, "settings.json"), `{"share_with_kyro_code": false}`)
	off, _ = Offer(false)
	if off.MemoryShared || off.Memory != 2 || !off.Available {
		t.Fatalf("not shared: %+v", off)
	}
	if _, err := Import(ImportChoice{Memory: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(desk, "memory", "site-0a1b2c3d", "20261201-090000.md")); err != nil {
		t.Fatal("not copied with sharing off")
	}
	if after := treeSum(t, code); after != before {
		t.Fatal("Kyro Code's folder changed")
	}
}
