//go:build darwin

package main

import (
	_ "embed"

	"github.com/sirxsniper/kyro-harness/desktop/internal/ui"
)

// trayTemplate is the menu bar's icon while the app works in the
// background: the K alone, black on nothing, a template image macOS draws
// in the menu bar's own colour (light, dark, and the selected item's), as
// every menu bar icon is.
//
//go:embed macos/trayicon.png
var trayTemplate []byte

func init() { ui.SetTrayTemplate(trayTemplate) }
