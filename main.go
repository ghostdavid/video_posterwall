package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

//go:embed build/appicon.png
var appIcon []byte

//go:embed build/appicon.svg
var appIconSVG []byte

func main() {
	app := NewApp()
	app.startup()
	mygo.App.WhenReady(func() {
		view := newNativeUI(app)
		window := mygo.NewWindow(mygo.WindowOptions{
			Title:           core.AppName,
			Width:           1520,
			Height:          900,
			MinWidth:        960,
			MinHeight:       640,
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  nativeTitleBarHeight,
			BackgroundColor: "#f3f6fa",
			Content:         ui.View(view.view),
		})
		if err := window.SetIcon(appIcon); err != nil {
			log.Printf("设置窗口图标失败：%v", err)
		}
		view.window = window
		window.OnClose(view.closeRequested)
		done := make(chan struct{})
		window.OnClosed(func() { close(done) })
		go func() {
			for {
				select {
				case <-app.changes:
					snapshot := app.Snapshot()
					window.Update(func() { view.applySnapshot(snapshot) })
				case <-done:
					return
				}
			}
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Printf("应用运行失败：%v", err)
	}
}
