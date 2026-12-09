package main

// Wails v2 loads Windows application icons from resource ID 3.
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in ../../build/windows/winres.json --out appicon --arch amd64,arm64,386
