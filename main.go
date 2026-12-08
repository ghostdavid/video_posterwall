package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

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
			BackgroundColor: "#f3f6fa",
			Content:         ui.View(view.view),
		})
		view.window = window
		window.OnClose(view.closeRequested)
		done := make(chan struct{})
		window.OnClosed(func() { close(done) })
		go func() {
			for {
				select {
				case <-app.changes:
					window.Invalidate()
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
