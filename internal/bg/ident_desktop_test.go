package bg

import (
	"runtime/debug"
	"testing"
)

// TestDesktopBuildIsNotKyroCode: the desktop-tagged core is told apart by
// its build settings.
func TestDesktopBuildIsNotKyroCode(t *testing.T) {
	if !desktopBuild([]debug.BuildSetting{{Key: "-tags", Value: "desktop"}}) || !desktopBuild([]debug.BuildSetting{{Key: "-tags", Value: "netgo,desktop"}}) {
		t.Fatal("a desktop build was not seen")
	}
	if desktopBuild([]debug.BuildSetting{{Key: "-tags", Value: "desktopx"}}) || desktopBuild([]debug.BuildSetting{{Key: "-ldflags", Value: "desktop"}}) || desktopBuild(nil) {
		t.Fatal("a Kyro Code build was taken for a desktop one")
	}
}
