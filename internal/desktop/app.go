package desktop

import (
	"ai-ppt-agent/internal/application"
	"context"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	Service *application.Service
	ctx     context.Context
}

func (a *App) Startup(ctx context.Context)                    { a.ctx = ctx; a.Service.Dialogs = a }
func (a *App) Shutdown(ctx context.Context)                   { a.Service.Close() }
func (a *App) Invoke(method, raw string) application.Response { return a.Service.Invoke(method, raw) }
func (a *App) Directory(title string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
}
func (a *App) OpenProject() (string, error) {
	return a.Directory("打开项目：请选择包含 project.db 的目录")
}
func (a *App) Save(name, format string) (string, error) {
	return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "保存演示文稿", DefaultFilename: name, Filters: []runtime.FileFilter{{DisplayName: format, Pattern: "*." + format}}})
}
