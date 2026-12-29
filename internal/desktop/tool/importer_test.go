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

// With sharing, Kyro Code's imports (kyro skill add) are Kyro Desktop's
// already: the offer counts them apart and the import copies only Kyro
// Code's other plugins, so no copy of an import replaces the shared one
// (a frozen fork whose Update, Go back and Remove would act on Kyro Code's).
// With sharing off every plugin is copied, as before.
func TestImportLeavesSharedImports(t *testing.T) {
	code, desk := desktopHomes(t)
	write(t, filepath.Join(code, "plugins", "hookdemo", ".kyro-source.json"), `{"kind":"folder","source":"C:/x","format":"claude-plugin"}`)
	write(t, filepath.Join(code, "plugins", "hookdemo", "plugin.json"), `{"name":"hookdemo"}`)
	write(t, filepath.Join(code, "plugins", "hookdemo", "skills", "hd", "SKILL.md"), "---\nname: hd\ndescription: A skill.\n---\nB\n")
	write(t, filepath.Join(code, "plugins", "mine", "plugin.json"), `{"name":"mine"}`)
	write(t, filepath.Join(code, "plugins", "mine", "skills", "ms", "SKILL.md"), "---\nname: ms\ndescription: Mine.\n---\nB\n")
	before := treeSum(t, code)

	off, err := Offer(false)
	if err != nil {
		t.Fatal(err)
	}
	if off.Plugins != 1 || off.PluginsShared != 1 {
		t.Fatalf("offer: plugins %d, shared %d", off.Plugins, off.PluginsShared)
	}
	res, err := Import(ImportChoice{Plugins: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(desk, "plugins", "hookdemo")); err == nil {
		t.Fatal("a shared import was copied")
	}
	if _, err := os.Stat(filepath.Join(desk, "plugins", "mine", "plugin.json")); err != nil {
		t.Fatal("the plugin of Kyro Code's own was not copied")
	}
	if got := strings.Join(res.Copied, "\n"); !strings.Contains(got, "Imports: shared with Kyro Code") {
		t.Fatalf("copied %q", res.Copied)
	}
	if after := treeSum(t, code); after != before {
		t.Fatal("Kyro Code's folder changed")
	}

	write(t, filepath.Join(desk, "settings.json"), `{"share_with_kyro_code": false}`)
	if off, _ = Offer(false); off.Plugins != 2 || off.PluginsShared != 0 {
		t.Fatalf("not shared: plugins %d, shared %d", off.Plugins, off.PluginsShared)
	}
	if _, err := Import(ImportChoice{Plugins: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(desk, "plugins", "hookdemo", "plugin.json")); err != nil {
		t.Fatal("not copied with sharing off")
	}
}
