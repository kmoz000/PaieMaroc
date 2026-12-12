package main

import (
	"embed"
	"runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Swap in a staged update (or roll back a broken one) before anything
	// else runs, in particular before the database opens.
	if applyUpdateAtLaunch() {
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
	}

	err := wails.Run(&options.App{
		Title:       "PaieMaroc — Paie, CNSS et virements",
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
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		OnDomReady: app.domReady,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Erreur:", err.Error())
	}
}
