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
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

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
	ui.SetTrayIcon(icon)
	if folder := folderArg(os.Args[1:]); folder != "" {
		ui.ShowAtBoot(svc, api.OpenEvent{Folder: folder})
	}
	web, err := fs.Sub(dist, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	services := []application.Service{application.NewService(svc)}
	// The system's notifications, as Kyro Desktop. They register the app
	// with Windows (its name and a click handler for this program), so a
	// throwaway home (the tests) has none unless asked.
	var notes *notifications.NotificationService
	if !paths.Isolated || os.Getenv("KYRO_DESKTOP_NOTIFY") == "1" {
		notes = notifications.New()
		services = append(services, application.NewService(notes))
	}
	app := application.New(application.Options{
		Name:        "Kyro Desktop",
		Description: "The Kyro coding agent on your desktop",
		Icon:        icon,
		LogLevel:    slog.LevelWarn,
		Services:    services,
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
				ui.OpenFromSecond(svc, folderIn(args, data.WorkingDir))
			},
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: paths.WebView,
			// --expose-gc: the page gives its garbage back after a burst of
			// work (frontend lib/ui/memory.ts); WebView2 collects only as it
			// allocates, so an idle window kept 50 MB and more of it.
			AdditionalBrowserArgs: append(paths.BrowserArgs(), "--js-flags=--expose-gc"),
			// Skia's Graphite renderer (Dawn) holds about 10 MB more in the
			// GPU process than the one it replaces, with no gain for a page
			// of text.
			DisabledFeatures: []string{"SkiaGraphite"},
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	// Past New, this is the only Kyro Desktop of this home folder (a second
	// one hands its arguments to the first and exits inside New): with
	// --quit there is nothing to close.
	if hasArg(os.Args[1:], "--quit") {
		return
	}
	if notes != nil {
		ui.SetNotifier(svc, func(session, title, body string) error {
			return notes.SendNotification(notifications.NotificationOptions{
				ID: "kd-" + session + "-" + strconv.FormatInt(int64(nextNote.Add(1)), 10), Title: title, Body: body,
				Data: map[string]any{"session": session},
			})
		})
		notes.OnNotificationResponse(func(r notifications.NotificationResult) {
			if r.Error != nil {
				return
			}
			s, _ := r.Response.UserInfo["session"].(string)
			ui.NotificationClicked(svc, s)
		})
	}
	place := prefs.Window
	opts := windowOptions(prefs.Theme, "main")
	if place.Known && place.Width >= 600 && place.Height >= 400 {
		opts.Width, opts.Height = place.Width, place.Height
		opts.InitialPosition, opts.X, opts.Y = application.WindowXY, place.X, place.Y
		if place.Maximised {
			opts.StartState = application.WindowStateMaximised
		}
	}
	win := app.Window.NewWithOptions(opts)
	var count atomic.Int64
	ui.Bind(svc, app, win, func() *application.WebviewWindow {
		n := count.Add(1) + 1
		return app.Window.NewWithOptions(windowOptions(ui.PrefsOf(svc).Theme, "window-"+strconv.FormatInt(n, 10)))
	})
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

var nextNote atomic.Int64

// windowOptions are a window of the app: frameless (it draws its own title
// bar, in the app's theme), painted in the theme's background before the
// page draws so it never flashes.
func windowOptions(theme, name string) application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Name: name, Title: "Kyro Desktop",
		Width: 1440, Height: 920, MinWidth: 880, MinHeight: 560,
		Frameless:        true,
		BackgroundColour: background(theme),
		URL:              "/",
		EnableFileDrop:   true,
		Windows: application.WindowsWindow{
			Theme: map[string]application.Theme{"dark": application.Dark, "light": application.Light}[theme],
		},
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
