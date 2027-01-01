package main

import (
	"embed"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

const AppTitle = "To Do Dashboard"

//go:embed all:frontend/dist
var assets embed.FS

func hasStartupFlag() bool {
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(strings.TrimSpace(arg), "--startup") {
			return true
		}
	}
	return false
}

func main() {
	removeOldVBS()
	refreshStartupEntry()

	app := NewApp()
	cfg := loadAppConfig()
	startHidden := cfg.StartMinimized && hasStartupFlag()
	startW, startH := getStartWindowSize()

	err := wails.Run(&options.App{
		Title:       AppTitle,
		Width:       startW,
		Height:      startH,
		MinWidth:    880,
		MinHeight:   560,
		Frameless:   true,
		StartHidden: startHidden,
		BackgroundColour: &options.RGBA{
			R: 11,
			G: 12,
			B: 27,
			A: 255,
		},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "com.ariexis.tododashboard.singleinstance.v22",
			OnSecondInstanceLaunch: app.onSecondInstanceLaunch,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
			Theme:                windows.Dark,
		},
	})

	if err != nil {
		logFatal(err.Error())
	}
}
