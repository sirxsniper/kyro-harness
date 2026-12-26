package product

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultIsKyroCode(t *testing.T) {
	if got := Get(); got.ID != "kyro-code" || got.Name != "Kyro Code" || !got.Terminal || got.HomeEnv != "KYRO_HOME" {
		t.Fatalf("default identity = %+v", got)
	}
}

func TestHomeFollowsTheApp(t *testing.T) {
	defer Set(KyroCode)
	t.Setenv("KYRO_HOME", filepath.Join(t.TempDir(), "code"))
	t.Setenv("KYRO_DESKTOP_HOME", filepath.Join(t.TempDir(), "desk"))
	if d, _ := Home(); d != os.Getenv("KYRO_HOME") {
		t.Fatalf("Kyro Code home = %s", d)
	}
	Set(KyroDesktop)
	if d, _ := Home(); d != os.Getenv("KYRO_DESKTOP_HOME") {
		t.Fatalf("Kyro Desktop home = %s, want $KYRO_DESKTOP_HOME", d)
	}
	t.Setenv("KYRO_DESKTOP_HOME", "")
	d, ok := Home()
	if !ok || d == "" || filepath.Base(d) == ".kyro" {
		t.Fatalf("Kyro Desktop default home = %q, %v", d, ok)
	}
}
