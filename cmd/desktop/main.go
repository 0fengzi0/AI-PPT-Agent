package main

import (
	"ai-ppt-agent/frontend"
	"ai-ppt-agent/internal/application"
	"ai-ppt-agent/internal/buildinfo"
	"ai-ppt-agent/internal/desktop"
	"flag"
	"fmt"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

func main() {
	root := flag.String("data-dir", "", "application data directory")
	flag.Parse()
	if *root == "" {
		dir, e := os.UserConfigDir()
		if e != nil {
			log.Fatal(e)
		}
		*root = filepath.Join(dir, "AI-PPT-Agent")
	}
	service, e := application.New(*root)
	if e != nil {
		log.Fatal(e)
	}
	app := &desktop.App{Service: service}
	assets, e := fs.Sub(frontend.Assets, "dist")
	if e != nil {
		log.Fatal(e)
	}
	e = wails.Run(&options.App{Title: "AI PPT Agent · " + buildinfo.String(), Width: 1440, Height: 940, MinWidth: 1024, MinHeight: 760, BackgroundColour: &options.RGBA{R: 244, G: 246, B: 250, A: 255}, AssetServer: &assetserver.Options{Assets: assets}, OnStartup: app.Startup, OnShutdown: app.Shutdown, Bind: []interface{}{app}})
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
