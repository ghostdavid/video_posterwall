package main

import (
	"context"
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"video_posterwall_go/internal/core"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()
	err := wails.Run(&options.App{
		Title: core.AppName, Width: 1520, Height: 900, MinWidth: 960, MinHeight: 640,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 243, G: 246, B: 250, A: 1},
		OnStartup:        app.startup,
		OnBeforeClose: func(ctx context.Context) bool {
			if !app.IsBusy() {
				return false
			}
			answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
				Type: runtime.QuestionDialog, Title: "仍有任务在运行",
				Message: "后台任务尚未结束，现在关闭窗口可能留下未完成的写盘结果。仍要退出吗？",
				Buttons: []string{"否", "是"}, DefaultButton: "否", CancelButton: "否",
			})
			if err != nil || answer != "是" {
				return true
			}
			app.Cancel()
			return false
		},
		Bind: []interface{}{app},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
