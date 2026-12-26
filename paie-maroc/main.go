package main

import (
	"embed"
	"os"
	"runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// A panic on the main goroutine is written to the local crash log (and
	// queued only if crash reports are on) before the process dies.
	defer telemetry.Recover("main")
	// MCP stdio bridge for AI clients: no window, no database (mcp_stdio.go).
	if len(os.Args) > 1 && os.Args[1] == "mcp-stdio" {
		os.Exit(runMCPStdio())
	}
	// Move the pre-rename data folder first: the updater state lives in it.
	prepareDataDir()
	// Hidden headless check (test matrix, CI): no window, no update applied.
	if args, ok := parseSelfcheck(os.Args[1:]); ok {
		os.Exit(runSelfcheck(args))
	}
	// Swap in a staged update (or roll back a broken one) before anything
	// else runs, in particular before the database opens.
	if applyUpdateAtLaunch() {
		return
	}
	// Pre-rename installations take the new name once proven healthy.
	if rebrandInstallAtLaunch() {
		return
	}
	app := NewApp()

	// Standard menus give the webview the usual copy / paste / undo shortcuts
	// (Cmd+C/V on macOS), used by text fields and the navette grid.
	// Windows/Linux webviews handle Ctrl+C/V natively and the window is frameless there.
	var appMenu *menu.Menu
	if runtime.GOOS == "darwin" {
		appMenu = menu.NewMenu()
		appMenu.Append(menu.AppMenu())
		appMenu.Append(menu.EditMenu())
		// View › Show/Hide Sidebar with the standard macOS chord (⌃⌘S); the
		// frontend toggles the sidebar on the event (sidebar-toggle.tsx).
		view := appMenu.AddSubmenu("Présentation")
		view.AddText("Afficher/Masquer la barre latérale", keys.Combo("s", keys.CmdOrCtrlKey, keys.ControlKey), func(*menu.CallbackData) {
			if app.ctx != nil {
				wailsruntime.EventsEmit(app.ctx, "ui:toggle-sidebar")
			}
		})
	}

	err := wails.Run(&options.App{
		Title:       brand.DisplayName + " — Paie, CNSS et virements",
		Width:       1440,
		Height:      920,
		MinWidth:    1120,
		MinHeight:   720,
		StartHidden: startHidden(),
		Frameless:   runtime.GOOS != "darwin",
		Menu:        appMenu,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 2, G: 58, B: 116, A: 1},
		// Files dropped on the window reach Go (app_filepick.go OnFileDrop);
		// the window only asks for « the files just dropped » (no path from
		// JS). The webview keeps receiving the drop: on Windows Wails resolves
		// the paths from the webview's drop event (employee-documents.tsx registers the
		// runtime handler, which also stops a stray drop from navigating).
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
		// Production builds keep the native webview context menu and inspector hidden.
		EnableDefaultContextMenu: false,
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
		},
		Windows: &windows.Options{
			Theme:                             windows.Light,
			DisableFramelessWindowDecorations: false,
			BackdropType:                      windows.Mica,
		},
		// Every error returned to the UI goes through one translation: lost
		// database connections and OS failures (disk full, access denied…)
		// never show raw English driver or system text.
		ErrorFormatter: func(err error) any { return usererr.Message(err) },
		// Records the panics Wails recovers in bound methods (local crash log).
		Logger: newTelemetryLogger(),
		// One window per Windows account: a second launch (double click
		// while the first start is slow) brings the first window forward
		// instead of starting a second database client.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               singleInstanceID(),
			OnSecondInstanceLaunch: app.onSecondInstance,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		OnDomReady: app.domReady,
		Bind: []interface{}{
			app,
		},
	})
	// Closed before the database opened (slow first start): not held
	// against a fresh update.
	noteExitBeforeHealthy()

	if err != nil {
		println("Erreur:", err.Error())
	}
}
