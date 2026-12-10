package main

import (
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestWindowsWindowAndTaskbarIcons(t *testing.T) {
	// Generated resources are intentionally untracked. A source-only test run
	// can skip this packaging check; build-desktop.ps1 generates them first.
	if _, err := os.Stat("appicon_windows_" + runtime.GOARCH + ".syso"); os.IsNotExist(err) {
		t.Skip("run go generate ./cmd/desktop to check Windows icon packaging")
	} else if err != nil {
		t.Fatal(err)
	}
	getModuleHandle := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
	module, _, err := getModuleHandle.Call(0)
	if module == 0 {
		t.Fatalf("GetModuleHandleW: %v", err)
	}
	loadIcon := syscall.NewLazyDLL("user32.dll").NewProc("LoadIconW")
	for _, resource := range []struct {
		name string
		id   uintptr
	}{
		{"window", 3},
		// Wails registers its window class with IDI_APPLICATION, then only
		// replaces ICON_SMALL with resource 3. The class supplies the large icon.
		{"taskbar_window_class", 32512},
	} {
		t.Run(resource.name, func(t *testing.T) {
			// Pass the application module, so a missing embedded icon cannot
			// silently resolve to the system's generic application icon.
			icon, _, err := loadIcon.Call(module, resource.id)
			if icon == 0 {
				t.Fatalf("Windows cannot load application icon resource %d: %v; run go generate ./cmd/desktop", resource.id, err)
			}
		})
	}
}
