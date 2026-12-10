package main

// Wails v2 loads the small window icon from resource ID 3, but registers the
// window class with IDI_APPLICATION (32512). Embed both so the taskbar and
// Alt+Tab can also resolve the large icon through the window class.
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in ../../build/windows/winres.json --out appicon --arch amd64,arm64,386
