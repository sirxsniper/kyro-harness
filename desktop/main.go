// Command kyro-desktop is Kyro Desktop: the desktop app of the Kyro coding
// agent, for working on a Windows (and later Linux) desktop. It is its own
// app with its own name, folder and sessions; Kyro Code stays the terminal
// app. Its window (Wails v3, WebView2 on Windows) shows the sessions; each
// session runs in a session core of its own (kyro-desktop-core: the same
// engine as Kyro Code, so every tool, mode, check and setting is the same).
// docs/desktop/ARCHITECTURE.md says how it fits together.
//
//	kyro-desktop [folder]   open the app (and that folder)
//	kyro-desktop --quit     close a running Kyro Desktop (its sessions end as /exit ends them)
package main

import (
	"embed"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/desktop/internal/ui"
)

//go:embed all:frontend/dist
var dist embed.FS

//go:embed build/appicon.png
var icon []byte

func main() {
	paths := ui.NewPaths()
	svc := ui.New(paths)
	prefs := ui.PrefsOf(svc)
	if folder := folderArg(os.Args[1:]); folder != "" {
		ui.ShowAtBoot(svc, api.OpenEvent{Folder: folder})
	}
	web, err := fs.Sub(dist, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	var win *application.WebviewWindow
	app := application.New(application.Options{
		Name:        "Kyro Desktop",
		Description: "The Kyro coding agent on your desktop",
		Icon:        icon,
		LogLevel:    slog.LevelWarn,
		Services:    []application.Service{application.NewService(svc)},
		Assets:      application.AssetOptions{Handler: ui.Assets(web, paths)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: paths.InstanceID(),
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				args := data.Args
				if len(args) > 0 {
					args = args[1:]
				}
				if hasArg(args, "--quit") {
					svc.Quit(true)
					return
				}
				if win != nil {
					win.Restore()
					win.Show()
					win.Focus()
				}
				if folder := folderIn(args, data.WorkingDir); folder != "" {
					app := application.Get()
					app.Event.Emit(api.EvOpen, api.OpenEvent{Folder: folder})
				}
			},
		},
		Windows: application.WindowsOptions{WebviewUserDataPath: paths.WebView, AdditionalBrowserArgs: paths.BrowserArgs()},
		Mac:     application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	// Past New, this is the only Kyro Desktop of this home folder (a second
	// one hands its arguments to the first and exits inside New): with
	// --quit there is nothing to close.
	if hasArg(os.Args[1:], "--quit") {
		return
	}
	place := prefs.Window
	opts := application.WebviewWindowOptions{
		Name: "main", Title: "Kyro Desktop",
		Width: 1440, Height: 920, MinWidth: 880, MinHeight: 560,
		Frameless:        true, // the window draws its own title bar, in the app's theme
		BackgroundColour: background(prefs.Theme),
		URL:              "/",
		EnableFileDrop:   true,
		Windows: application.WindowsWindow{
			Theme: map[string]application.Theme{"dark": application.Dark, "light": application.Light}[prefs.Theme],
		},
	}
	if place.Known && place.Width >= 600 && place.Height >= 400 {
		opts.Width, opts.Height = place.Width, place.Height
		opts.InitialPosition, opts.X, opts.Y = application.WindowXY, place.X, place.Y
		if place.Maximised {
			opts.StartState = application.WindowStateMaximised
		}
	}
	win = app.Window.NewWithOptions(opts)
	ui.Bind(svc, app, win)
	keep := func(*application.WindowEvent) {
		if win.IsMinimised() {
			return
		}
		p := api.WindowPlace{Maximised: win.IsMaximised(), Known: true}
		if p.Maximised {
			p = prefs.Window // the size it goes back to stays as it was
			p.Maximised, p.Known = true, true
		} else {
			b := win.Bounds()
			p.X, p.Y, p.Width, p.Height = b.X, b.Y, b.Width, b.Height
			prefs.Window = p
		}
		ui.KeepWindowPlace(svc, p)
	}
	win.OnWindowEvent(events.Common.WindowDidMove, keep)
	win.OnWindowEvent(events.Common.WindowDidResize, keep)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// background is the window's colour before the page draws, so it never
// flashes white in the dark theme (or dark in the light one).
func background(theme string) application.RGBA {
	if theme == "light" {
		return application.NewRGB(0xF6, 0xF8, 0xFA)
	}
	return application.NewRGB(0x0D, 0x11, 0x17)
}

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

// folderArg is the folder named on the command line ("" for none).
func folderArg(args []string) string {
	wd, _ := os.Getwd()
	return folderIn(args, wd)
}

func folderIn(args []string, wd string) string {
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if !filepath.IsAbs(a) && wd != "" {
			a = filepath.Join(wd, a)
		}
		if st, err := os.Stat(a); err == nil && st.IsDir() {
			return filepath.Clean(a)
		}
	}
	return ""
}
