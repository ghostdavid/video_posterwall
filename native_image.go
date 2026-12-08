package main

import (
	"os"

	"github.com/egoist/mygo/ui"
	"video_posterwall_go/internal/core"
)

type previewSlot struct {
	path    string
	bitmap  *ui.Bitmap
	loading bool
	err     string
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (u *nativeUI) showPreview(c *ui.Context, slot *previewSlot, path, empty string, width, height float32) {
	if slot.path != path {
		*slot = previewSlot{path: path}
	}
	box := ui.Box(c).Height(height).Center().Clip().Radius(4).Background(ui.Hex("#f3f6fa")).Border(1, ui.Hex("#d8e0ea"))
	if width > 0 {
		box.Width(width)
	} else {
		box.FillWidth()
	}
	if path != "" && slot.bitmap == nil && slot.err == "" && !slot.loading {
		slot.loading = true
		if u.window == nil {
			slot.loading = false
			slot.err = "预览窗口尚未就绪"
		} else {
			go func() {
				value, err := core.LoadImage(path)
				u.window.Update(func() {
					if slot.path != path {
						return
					}
					slot.loading = false
					if err != nil {
						slot.err = err.Error()
						return
					}
					slot.bitmap = ui.NewBitmap(value)
				})
			}()
		}
	}
	box.Children(func() {
		switch {
		case slot.bitmap != nil:
			ui.Image(c, slot.bitmap).Fill().Fit(ui.Contain).Label("封面预览")
		case slot.loading:
			ui.Text(c, "正在读取封面…").FontSize(11).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
		case slot.err != "":
			ui.Text(c, "图片无法预览").FontSize(11).TextColor(c.Theme().Danger).TextAlign(ui.Center).Tooltip(slot.err)
		default:
			ui.Text(c, empty).FontSize(11).TextColor(c.Theme().TextMuted).TextAlign(ui.Center).Padding(4)
		}
	})
}
