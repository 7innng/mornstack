package main

import (
	"context"
	"embed"
	"log/slog"
	"os"
	stdruntime "runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/7innng/mornstack/internal/ctl"
)

//go:embed all:frontend/dist
var assets embed.FS

func buildAppMenu() *menu.Menu {
	appMenu := menu.NewMenu()
	if stdruntime.GOOS == "darwin" {
		appMenu.Append(menu.AppMenu())
		appMenu.Append(menu.EditMenu())
		appMenu.Append(menu.WindowMenu())
	}
	return appMenu
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "ctl" {
		os.Exit(ctl.Run(context.Background(), os.Args[2:], os.Stdout, os.Stderr))
	}
	initialWindow := loadWindowState()
	app := NewApp()
	app.winState = initialWindow

	startState := options.Normal
	if initialWindow.Maximised {
		startState = options.Maximised
	}

	err := wails.Run(&options.App{
		Title:             "Mornstack",
		Width:             initialWindow.Width,
		Height:            initialWindow.Height,
		MinWidth:          minWindowWidth,
		MinHeight:         minWindowHeight,
		WindowStartState:  startState,
		HideWindowOnClose: stdruntime.GOOS == "darwin",
		BackgroundColour:  &options.RGBA{R: 244, G: 245, B: 247, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		Menu:          buildAppMenu(),
		OnStartup:     app.Startup,
		OnDomReady:    app.DomReady,
		OnBeforeClose: app.BeforeClose,
		OnShutdown:    app.Shutdown,
		Bind: []any{
			app,
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarHiddenInset(),
			Appearance:           mac.NSAppearanceNameAqua,
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			About: &mac.AboutInfo{
				Title:   "Mornstack",
				Message: "Drop chats & screenshots today.\nWake up to codebase-aware, agent-ready plans tomorrow.\n\nVersion 0.1.0",
			},
		},
		Windows: &windows.Options{
			Theme:                windows.Light,
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
	if err != nil {
		slog.Error("mornstack desktop exited with error", "error", err)
		os.Exit(1)
	}
}
